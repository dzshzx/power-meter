package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestVerifyFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sample.bin")
	data := []byte("power-meter payload")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyFile(p, sha256Hex(data)); err != nil {
		t.Fatalf("VerifyFile valid failed: %v", err)
	}
	if err := VerifyFile(p, sha256Hex([]byte("other"))); err == nil {
		t.Fatal("VerifyFile should reject mismatched hash")
	}
	if err := VerifyFile(p, "not-a-hash"); err == nil {
		t.Fatal("VerifyFile should reject malformed hash")
	}
}

func TestDownloadFallbackCacheAndCleanup(t *testing.T) {
	payload := bytes.Repeat([]byte("PowerMeter-Binary-Data-"), 4096)
	wantHash := sha256Hex(payload)

	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/bad-status":
			w.WriteHeader(http.StatusInternalServerError)
		case "/bad-hash":
			_, _ = w.Write([]byte("corrupted bytes"))
		case "/http-redirect":
			http.Redirect(w, r, "http://insecure.example/file.exe", http.StatusFound)
		case "/good":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(payload)
		}
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	asset := Asset{
		Name:   "PowerMeter-v1.6.8-windows.exe",
		Size:   int64(len(payload)),
		SHA256: wantHash,
		URLs: []string{
			srv.URL + "/bad-status",
			srv.URL + "/bad-hash",
			srv.URL + "/http-redirect",
			srv.URL + "/good",
		},
	}

	// 预先写入损坏缓存文件，验证会删除后重下。
	cachedPath := filepath.Join(cacheDir, asset.Name)
	if err := os.WriteFile(cachedPath, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	var maxFrac float32
	var progressCount int
	gotPath, err := Download(context.Background(), srv.Client(), asset, cacheDir, func(p Progress) {
		progressCount++
		if p.Fraction > maxFrac {
			maxFrac = p.Fraction
		}
	})
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	if gotPath != cachedPath {
		t.Fatalf("got path %q, want %q", gotPath, cachedPath)
	}
	if progressCount == 0 || maxFrac > 0.99 {
		t.Fatalf("unexpected progress: count=%d maxFrac=%v", progressCount, maxFrac)
	}
	if err := VerifyFile(gotPath, wantHash); err != nil {
		t.Fatalf("downloaded file failed verification: %v", err)
	}
	if _, err := os.Stat(cachedPath + ".download"); !os.IsNotExist(err) {
		t.Fatal("temporary .download file should not remain")
	}

	// 再次下载应直接复用缓存，不发起任何网络请求。
	before := hits.Load()
	reusedPath, err := Download(context.Background(), srv.Client(), asset, cacheDir, nil)
	if err != nil || reusedPath != cachedPath || hits.Load() != before {
		t.Fatalf("expected cache reuse without HTTP calls: path=%q err=%v hits=%d->%d", reusedPath, err, before, hits.Load())
	}
}

func TestDownloadAllFailRemovesTemp(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("wrong"))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	asset := Asset{
		Name:   "PowerMeter-v1.6.8-windows.exe",
		Size:   5,
		SHA256: sha256Hex([]byte("right")),
		URLs:   []string{srv.URL + "/one"},
	}
	if _, err := Download(context.Background(), srv.Client(), asset, cacheDir, nil); err == nil {
		t.Fatal("expected download failure when hash mismatches")
	}
	if _, err := os.Stat(filepath.Join(cacheDir, asset.Name)); !os.IsNotExist(err) {
		t.Fatal("target file must not exist after failed download")
	}
	if _, err := os.Stat(filepath.Join(cacheDir, asset.Name+".download")); !os.IsNotExist(err) {
		t.Fatal("temp file must be removed after failed download")
	}
}

func TestReplaceExecutable(t *testing.T) {
	dir := t.TempDir()
	oldData := []byte("old-exe")
	newData := []byte("new-exe-v1.6.8")
	target := filepath.Join(dir, "PowerMeter.exe")
	src := filepath.Join(dir, "downloaded.exe")
	if err := os.WriteFile(target, oldData, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, newData, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPath, err := replaceExecutable(src, target, sha256Hex(newData))
	if err != nil {
		t.Fatalf("replaceExecutable failed: %v", err)
	}
	if oldPath != target+".old" {
		t.Fatalf("unexpected oldPath: %q", oldPath)
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, newData) {
		t.Fatalf("target content mismatch: %q", got)
	}
	if got, _ := os.ReadFile(oldPath); !bytes.Equal(got, oldData) {
		t.Fatalf("old backup content mismatch: %q", got)
	}
}
