package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/power-meter/internal/updater"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProbeAssetURLsSelectionAndFallback(t *testing.T) {
	payload := []byte("real-release-binary-content")
	sum := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(sum[:])
	wantSize := int64(len(payload))
	official := "https://github.com/dzshzx/power-meter/releases/download/v1.6.8/PowerMeter-v1.6.8-windows.exe"

	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hdr := make(http.Header)
		hdr.Set("Content-Type", "application/octet-stream")
		switch r.URL.Host {
		case "fast.example":
			if r.URL.Path == "/dup-host" {
				time.Sleep(5 * time.Millisecond)
			}
			return &http.Response{StatusCode: 200, Header: hdr, Request: r, Body: io.NopCloser(bytes.NewReader(payload))}, nil
		case "slow.example":
			time.Sleep(25 * time.Millisecond)
			return &http.Response{StatusCode: 200, Header: hdr, Request: r, Body: io.NopCloser(bytes.NewReader(payload))}, nil
		case "html.example":
			hdr.Set("Content-Type", "text/html; charset=utf-8")
			return &http.Response{StatusCode: 200, Header: hdr, Request: r, Body: io.NopCloser(bytes.NewReader(payload))}, nil
		case "badhash.example":
			return &http.Response{StatusCode: 200, Header: hdr, Request: r, Body: io.NopCloser(bytes.NewReader(bytes.Repeat([]byte("x"), len(payload))))}, nil
		case "err.example":
			return &http.Response{StatusCode: 502, Header: hdr, Request: r, Body: io.NopCloser(strings.NewReader(""))}, nil
		default:
			return &http.Response{StatusCode: 200, Header: hdr, Request: r, Body: io.NopCloser(bytes.NewReader(payload))}, nil
		}
	})}

	candidates := []string{
		"https://slow.example/a",
		"https://badhash.example/a",
		"https://html.example/a",
		"https://err.example/a",
		"https://fast.example/a",
		"https://fast.example/dup-host",
		"http://insecure.example/a",
	}
	var got []string
	synctest.Test(t, func(t *testing.T) {
		got = probeAssetURLs(t.Context(), client, candidates, official, wantSize, wantHash, 5)
	})
	if len(got) != 3 {
		t.Fatalf("got %v, want 3 entries (2 distinct hosts + official)", got)
	}
	if got[0] != "https://fast.example/a" {
		t.Errorf("got[0] = %q, want fast.example first (all=%v)", got[0], got)
	}
	if got[1] != "https://slow.example/a" || got[2] != official {
		t.Errorf("got = %v, want slow.example second and official last", got)
	}
}

func TestBuildManifestDryRunValidation(t *testing.T) {
	dir := t.TempDir()
	setup := []byte("setup-bytes")
	portable := []byte("portable-bytes")
	if err := os.WriteFile(filepath.Join(dir, installerAsset("1.6.8")), setup, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, portableAsset("1.6.8")), portable, 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := buildManifest(context.Background(), "1.6.8", dir, "dzshzx/power-meter", true, &http.Client{})
	if err != nil {
		t.Fatalf("buildManifest dry-run failed: %v", err)
	}
	if err := updater.ValidateManifest(m); err != nil {
		t.Fatalf("ValidateManifest rejected generated manifest: %v", err)
	}
	if m.Tag != "v1.6.8" || m.Assets.Installer.Size != int64(len(setup)) || m.Assets.Portable.Size != int64(len(portable)) {
		t.Fatalf("unexpected manifest fields: %+v", m)
	}
}

func TestPublishManifestBranchOrphanAndUpdate(t *testing.T) {
	t.Run("rejects master branch", func(t *testing.T) {
		if err := publishManifestBranch("o/r", "master", "1.6.8", []byte("{}")); err == nil {
			t.Fatal("must refuse to write to master")
		}
	})

	t.Run("creates orphan commit when branch is absent", func(t *testing.T) {
		fakeGH(t, map[string]string{
			"api repos/o/r/git/matching-refs/heads/update-manifest": "",
		})
		var recorded []struct {
			args string
			body map[string]any
		}
		saved := ghInput
		t.Cleanup(func() { ghInput = saved })
		ghInput = func(stdin []byte, args ...string) (string, error) {
			var body map[string]any
			_ = json.Unmarshal(stdin, &body)
			call := strings.Join(args, " ")
			recorded = append(recorded, struct {
				args string
				body map[string]any
			}{call, body})
			switch {
			case strings.Contains(call, "/git/blobs"):
				return "blob1", nil
			case strings.Contains(call, "/git/trees"):
				return "tree1", nil
			case strings.Contains(call, "/git/commits"):
				return "commit1", nil
			default:
				return "", nil
			}
		}

		if err := publishManifestBranch("o/r", "update-manifest", "1.6.8", []byte(`{"schemaVersion":1}`)); err != nil {
			t.Fatalf("publishManifestBranch failed: %v", err)
		}
		if len(recorded) != 4 {
			t.Fatalf("expected 4 Git Data API calls, got %d", len(recorded))
		}
		parents, ok := recorded[2].body["parents"].([]any)
		if !ok || len(parents) != 0 {
			t.Fatalf("orphan commit must have empty parents, got %#v", recorded[2].body["parents"])
		}
		if !strings.Contains(recorded[3].args, "--method POST repos/o/r/git/refs") {
			t.Fatalf("expected POST git/refs, got %q", recorded[3].args)
		}
	})

	t.Run("updates existing branch with parent commit", func(t *testing.T) {
		fakeGH(t, map[string]string{
			"api repos/o/r/git/matching-refs/heads/update-manifest": "refs/heads/update-manifest\tprevsha",
		})
		var commitParents []any
		var lastCall string
		saved := ghInput
		t.Cleanup(func() { ghInput = saved })
		ghInput = func(stdin []byte, args ...string) (string, error) {
			var body map[string]any
			_ = json.Unmarshal(stdin, &body)
			call := strings.Join(args, " ")
			lastCall = call
			if strings.Contains(call, "/git/commits") {
				commitParents, _ = body["parents"].([]any)
				return "commit2", nil
			}
			return "sha", nil
		}

		if err := publishManifestBranch("o/r", "update-manifest", "1.6.9", []byte(`{"schemaVersion":1}`)); err != nil {
			t.Fatalf("publishManifestBranch update failed: %v", err)
		}
		if len(commitParents) != 1 || commitParents[0] != "prevsha" {
			t.Fatalf("expected parent prevsha, got %#v", commitParents)
		}
		if !strings.Contains(lastCall, "--method PATCH repos/o/r/git/refs/heads/update-manifest") {
			t.Fatalf("expected PATCH ref update, got %q", lastCall)
		}
	})
}
