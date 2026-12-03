package updater

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testHashInstallerA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testHashPortableA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testHashInstallerB = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	testHashPortableB  = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
)

func sampleManifest(version, instHash, portHash string) Manifest {
	return Manifest{
		SchemaVersion: 1,
		Version:       version,
		Tag:           "v" + version,
		PublishedAt:   "2026-12-03T08:00:00Z",
		Changelog:     "source_commit: deadbeef\n## What's Changed\n- **New** [updater](https://example.com)\n",
		ReleaseURL:    "https://github.com/dzshzx/power-meter/releases/tag/v" + version,
		Assets: Assets{
			Installer: Asset{
				Name:   "PowerMeter-v" + version + "-windows-setup.exe",
				Size:   1024,
				SHA256: instHash,
				URLs:   []string{"https://mirror.example/setup.exe", "https://mirror.example/setup.exe", "https://github.com/setup.exe"},
			},
			Portable: Asset{
				Name:   "PowerMeter-v" + version + "-windows.exe",
				Size:   2048,
				SHA256: portHash,
				URLs:   []string{"https://github.com/portable.exe"},
			},
		},
	}
}

func TestDefaultMetadataSources(t *testing.T) {
	sources := DefaultMetadataSources()
	if len(sources) != 6 {
		t.Fatalf("got %d sources, want 6", len(sources))
	}
	if !sources[0].Authoritative || !sources[0].GitHubAPI || !strings.Contains(sources[0].URL, "ref=update-manifest") {
		t.Fatalf("unexpected authoritative source: %+v", sources[0])
	}
	for i, s := range sources {
		if !strings.HasPrefix(s.URL, "https://") || !strings.Contains(s.URL, "update-manifest") {
			t.Errorf("source[%d] invalid: %+v", i, s)
		}
	}
}

func TestValidateManifest(t *testing.T) {
	m := sampleManifest("1.6.8", testHashInstallerA, testHashPortableA)
	if err := ValidateManifest(&m); err != nil {
		t.Fatalf("valid manifest failed: %v", err)
	}
	if len(m.Assets.Installer.URLs) != 2 {
		t.Fatalf("expected deduplicated URLs, got %v", m.Assets.Installer.URLs)
	}

	cases := []struct {
		name   string
		mutate func(*Manifest)
	}{
		{"wrong schema", func(m *Manifest) { m.SchemaVersion = 2 }},
		{"dev version", func(m *Manifest) { m.Version = "0.0.0" }},
		{"bad version", func(m *Manifest) { m.Version = "invalid" }},
		{"path traversal name", func(m *Manifest) { m.Assets.Installer.Name = "../evil.exe" }},
		{"zero size", func(m *Manifest) { m.Assets.Portable.Size = 0 }},
		{"uppercase sha256", func(m *Manifest) { m.Assets.Installer.SHA256 = strings.ToUpper(testHashInstallerA) }},
		{"short sha256", func(m *Manifest) { m.Assets.Portable.SHA256 = "abcd" }},
		{"http url", func(m *Manifest) { m.Assets.Installer.URLs = []string{"http://insecure.example/a.exe"} }},
		{"empty urls", func(m *Manifest) { m.Assets.Portable.URLs = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := sampleManifest("1.6.8", testHashInstallerA, testHashPortableA)
			tc.mutate(&bad)
			if err := ValidateManifest(&bad); err == nil {
				t.Errorf("expected error for %s", tc.name)
			}
		})
	}
}

func TestDecodeGitHubContentsWrapper(t *testing.T) {
	m := sampleManifest("1.6.8", testHashInstallerA, testHashPortableA)
	raw, _ := json.Marshal(m)
	b64 := base64.StdEncoding.EncodeToString(raw)
	env, _ := json.Marshal(map[string]string{
		"encoding": "base64",
		"content":  b64[:16] + "\n" + b64[16:] + "\n",
	})
	got, err := DecodeManifestPayload(env, true)
	if err != nil {
		t.Fatalf("DecodeManifestPayload wrapper failed: %v", err)
	}
	if got.Version != "1.6.8" || got.Assets.Installer.SHA256 != testHashInstallerA {
		t.Fatalf("unexpected decoded manifest: %+v", got)
	}
	if _, err := DecodeManifestPayload(env, false); err == nil {
		t.Fatal("wrapper should be rejected when allowGitHubWrapper=false")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResponse(status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

func TestFetchManifestAuthoritative(t *testing.T) {
	m168, _ := json.Marshal(sampleManifest("1.6.8", testHashInstallerA, testHashPortableA))
	m167, _ := json.Marshal(sampleManifest("1.6.7", testHashInstallerB, testHashPortableB))

	var sawAuthHeaders atomic.Bool
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("_t") == "" || r.Header.Get("Cache-Control") != "no-cache" || r.Header.Get("User-Agent") != "PowerMeter/1.6.7" {
			t.Errorf("missing expected headers/query on %s", r.URL.String())
		}
		switch r.URL.Host {
		case "api.example":
			if r.URL.Query().Get("ref") == "update-manifest" && r.Header.Get("Accept") == "application/vnd.github.raw+json" {
				sawAuthHeaders.Store(true)
			}
			return jsonResponse(http.StatusOK, m168), nil
		case "mirror.example":
			// 镜像滞后一个版本不构成同版本哈希冲突。
			return jsonResponse(http.StatusOK, m167), nil
		default:
			return jsonResponse(http.StatusOK, m168), nil
		}
	})}
	sources := []MetadataSource{
		{URL: "https://api.example/update.json?ref=update-manifest", Authoritative: true, GitHubAPI: true},
		{URL: "https://mirror.example/update.json"},
		{URL: "https://cdn.example/update.json"},
	}
	got, err := FetchManifest(context.Background(), client, sources, "PowerMeter/1.6.7")
	if err != nil {
		t.Fatalf("FetchManifest failed: %v", err)
	}
	if got.Version != "1.6.8" || !sawAuthHeaders.Load() {
		t.Fatalf("unexpected result: version=%s sawAuth=%v", got.Version, sawAuthHeaders.Load())
	}
}

func TestFetchManifestConflictRejected(t *testing.T) {
	m168, _ := json.Marshal(sampleManifest("1.6.8", testHashInstallerA, testHashPortableA))
	m168Conflict, _ := json.Marshal(sampleManifest("1.6.8", testHashInstallerB, testHashPortableA))

	authClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.example" {
			return jsonResponse(http.StatusOK, m168), nil
		}
		return jsonResponse(http.StatusOK, m168Conflict), nil
	})}
	if _, err := FetchManifest(context.Background(), authClient, []MetadataSource{
		{URL: "https://api.example/update.json", Authoritative: true, GitHubAPI: true},
		{URL: "https://mirror.example/update.json"},
	}, "PowerMeter/1.6.7"); err == nil {
		t.Fatal("expected SHA-256 conflict error with authoritative source")
	}

	mirrorClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "api.example":
			return jsonResponse(http.StatusServiceUnavailable, nil), nil
		case "m1.example":
			return jsonResponse(http.StatusOK, m168), nil
		default:
			return jsonResponse(http.StatusOK, m168Conflict), nil
		}
	})}
	if _, err := FetchManifest(context.Background(), mirrorClient, []MetadataSource{
		{URL: "https://api.example/update.json", Authoritative: true, GitHubAPI: true},
		{URL: "https://m1.example/update.json"},
		{URL: "https://m2.example/update.json"},
	}, "PowerMeter/1.6.7"); err == nil {
		t.Fatal("expected conflict error across mirrors")
	}
}

func TestFetchManifestFallbackToHighestMirror(t *testing.T) {
	m168, _ := json.Marshal(sampleManifest("1.6.8", testHashInstallerA, testHashPortableA))
	m169, _ := json.Marshal(sampleManifest("1.6.9", testHashInstallerB, testHashPortableB))

	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "api.example":
			return jsonResponse(http.StatusBadGateway, nil), nil
		case "m1.example":
			return jsonResponse(http.StatusOK, m168), nil
		default:
			return jsonResponse(http.StatusOK, m169), nil
		}
	})}
	got, err := FetchManifest(context.Background(), client, []MetadataSource{
		{URL: "https://api.example/update.json", Authoritative: true, GitHubAPI: true},
		{URL: "https://m1.example/update.json"},
		{URL: "https://m2.example/update.json"},
	}, "PowerMeter/1.6.7")
	if err != nil {
		t.Fatalf("expected fallback to highest mirror: %v", err)
	}
	if got.Version != "1.6.9" {
		t.Fatalf("got version %s, want 1.6.9", got.Version)
	}
}

func TestFetchManifestRejectsOversizedAndHTTPRedirect(t *testing.T) {
	oversized := bytes.Repeat([]byte("a"), MaxManifestBytes+5)
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, oversized), nil
	})}
	if _, err := FetchManifest(context.Background(), client, []MetadataSource{{URL: "https://big.example/update.json"}}, ""); err == nil {
		t.Fatal("expected oversized response to fail")
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://insecure.example/update.json", http.StatusFound)
	}))
	defer srv.Close()
	if _, err := FetchManifest(context.Background(), srv.Client(), []MetadataSource{{URL: srv.URL + "/update.json"}}, ""); err == nil {
		t.Fatal("expected HTTP redirect to be rejected")
	}
}

func TestFormatPublishedAt(t *testing.T) {
	shanghai := time.FixedZone("CST", 8*3600)
	if got := FormatPublishedAt("2026-12-03T08:00:00Z", shanghai); got != "2026-12-03 16:00" {
		t.Fatalf("got %q, want 2026-12-03 16:00", got)
	}
	if got := FormatPublishedAt("2026-12-03T10:30:00+02:00", time.UTC); got != "2026-12-03 08:30" {
		t.Fatalf("got %q, want 2026-12-03 08:30", got)
	}
	for _, bad := range []string{"", "2026-12-03 08:00:00", "2026-12-03T08:00:00", "not-a-time"} {
		if got := FormatPublishedAt(bad, shanghai); got != "" {
			t.Errorf("FormatPublishedAt(%q) = %q, want empty", bad, got)
		}
	}
}

func TestCleanChangelog(t *testing.T) {
	raw := "source_commit: 0123456789abcdef\r\n\r\n## 主要更新\r\n\r\n- **新增** `自更新` 功能，详见 [发布页](https://github.com/dzshzx/power-meter)\n* 修复问题\n\n\n+ 改进性能\n"
	want := "主要更新\n\n• 新增 自更新 功能，详见 发布页\n• 修复问题\n\n• 改进性能"
	if got := CleanChangelog(raw); got != want {
		t.Fatalf("CleanChangelog mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}
