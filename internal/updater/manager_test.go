package updater

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagerDevSkipsAutoCheck(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	mgr := NewManager(Config{
		CurrentVersion: "0.0.0",
		Client:         srv.Client(),
		Sources:        []MetadataSource{{URL: srv.URL + "/update.json", Authoritative: true}},
		CacheDir:       t.TempDir(),
		ReadSkipped:    func() string { return "" },
		SaveSkipped:    func(string) error { return nil },
	})
	defer mgr.Close()

	mgr.CheckAuto()
	if hits.Load() != 0 {
		t.Fatal("dev build must skip automatic update check")
	}
}

func TestManagerAutoCheckJoinsManualAndRespectsSkip(t *testing.T) {
	payload := []byte("portable-payload-1.6.8")
	hash := sha256Hex(payload)

	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	var manifestHits atomic.Int32

	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/update.json" {
			manifestHits.Add(1)
			select {
			case started <- struct{}{}:
			default:
			}
			<-gate
			m := sampleManifest("1.6.8", hash, hash)
			m.Assets.Portable.Size = int64(len(payload))
			m.Assets.Portable.URLs = []string{srv.URL + "/portable.exe"}
			m.Assets.Installer.Size = int64(len(payload))
			m.Assets.Installer.URLs = []string{srv.URL + "/setup.exe"}
			_ = json.NewEncoder(w).Encode(m)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	manualDone := make(chan ManualResult, 2)
	var skippedMu sync.Mutex
	skipped := "1.6.8"

	mgr := NewManager(Config{
		CurrentVersion: "1.6.7",
		Mode:           ModePortable,
		Client:         srv.Client(),
		Sources:        []MetadataSource{{URL: srv.URL + "/update.json", Authoritative: true}},
		CacheDir:       t.TempDir(),
		Location:       time.UTC,
		ReadSkipped: func() string {
			skippedMu.Lock()
			defer skippedMu.Unlock()
			return skipped
		},
		SaveSkipped: func(v string) error {
			skippedMu.Lock()
			defer skippedMu.Unlock()
			skipped = v
			return nil
		},
		OnManualResult: func(r ManualResult) { manualDone <- r },
	})
	defer mgr.Close()

	// 先触发自动检查，等待请求发出后再触发手动检查，验证共用同一请求且绕过 SkippedVersion。
	mgr.CheckAuto()
	<-started
	mgr.CheckManual()
	close(gate)

	res := <-manualDone
	if res.Outcome != OutcomeAvailable || res.LatestVersion != "1.6.8" {
		t.Fatalf("unexpected manual result: %+v", res)
	}
	if manifestHits.Load() != 1 {
		t.Fatalf("expected shared in-flight request, got %d hits", manifestHits.Load())
	}
	st := mgr.State()
	if st.Phase != PhaseAvailable || !st.HasBadge || !st.DialogOpen || st.PublishedAt != "2026-12-03 08:00" {
		t.Fatalf("unexpected state after joined manual check: %+v", st)
	}

	// Dismiss 关弹层但保留红点。
	mgr.Dismiss()
	st = mgr.State()
	if st.DialogOpen || !st.HasBadge {
		t.Fatalf("Dismiss should close dialog and keep badge: %+v", st)
	}

	// Skip 写入 SkippedVersion、关弹层并清红点。
	mgr.Skip()
	st = mgr.State()
	if st.DialogOpen || st.HasBadge || st.Phase != PhaseIdle {
		t.Fatalf("Skip should clear badge and return to idle: %+v", st)
	}
	skippedMu.Lock()
	gotSkipped := skipped
	skippedMu.Unlock()
	if gotSkipped != "1.6.8" {
		t.Fatalf("skipped version = %q, want 1.6.8", gotSkipped)
	}
}

func TestManagerDownloadVerifyApplyAndRetry(t *testing.T) {
	setupBytes := []byte("installer-binary-1.6.8")
	setupHash := sha256Hex(setupBytes)

	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update.json":
			m := sampleManifest("1.6.8", setupHash, testHashPortableA)
			m.Assets.Installer.Size = int64(len(setupBytes))
			m.Assets.Installer.URLs = []string{srv.URL + "/setup.exe"}
			_ = json.NewEncoder(w).Encode(m)
		case "/setup.exe":
			_, _ = w.Write(setupBytes)
		}
	}))
	defer srv.Close()

	manualDone := make(chan ManualResult, 1)
	errState := make(chan State, 1)
	installed := make(chan struct{}, 1)
	var applyAttempts atomic.Int32

	mgr := NewManager(Config{
		CurrentVersion: "1.6.7",
		Mode:           ModeInstaller,
		Client:         srv.Client(),
		Sources:        []MetadataSource{{URL: srv.URL + "/update.json", Authoritative: true}},
		CacheDir:       t.TempDir(),
		ReadSkipped:    func() string { return "" },
		SaveSkipped:    func(string) error { return nil },
		Apply: func(_ context.Context, path, wantSHA256 string, mode InstallMode) error {
			if mode != ModeInstaller || wantSHA256 != setupHash {
				t.Errorf("unexpected Apply args: mode=%v hash=%s", mode, wantSHA256)
			}
			if err := VerifyFile(path, wantSHA256); err != nil {
				return err
			}
			if applyAttempts.Add(1) == 1 {
				return errors.New("installer busy")
			}
			return nil
		},
		OnChange: func(s State) {
			if s.Phase == PhaseError {
				select {
				case errState <- s:
				default:
				}
			}
		},
		OnManualResult: func(r ManualResult) { manualDone <- r },
		OnInstalled:    func() { installed <- struct{}{} },
	})
	defer mgr.Close()

	mgr.CheckManual()
	if res := <-manualDone; res.Outcome != OutcomeAvailable {
		t.Fatalf("manual check failed: %+v", res)
	}

	// 第一次安装失败：应停留在弹层并展示错误，随后允许重试。
	mgr.StartDownloadAndInstall()
	st := <-errState
	if !st.DialogOpen || st.ErrorText == "" {
		t.Fatalf("expected error shown inside dialog: %+v", st)
	}

	// 重试安装应成功并触发 OnInstalled。
	mgr.StartDownloadAndInstall()
	<-installed
	if applyAttempts.Load() != 2 {
		t.Fatalf("expected 2 apply attempts, got %d", applyAttempts.Load())
	}
}

func TestManagerAutoCheckSilentOnSkippedUpToDateAndError(t *testing.T) {
	t.Run("skipped stays silent", func(t *testing.T) {
		done := make(chan struct{})
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(sampleManifest("1.6.8", testHashInstallerA, testHashPortableA))
		}))
		defer srv.Close()

		mgr := NewManager(Config{
			CurrentVersion: "1.6.7",
			Client:         srv.Client(),
			Sources:        []MetadataSource{{URL: srv.URL + "/update.json", Authoritative: true}},
			CacheDir:       t.TempDir(),
			ReadSkipped:    func() string { return "1.6.8" },
			SaveSkipped:    func(string) error { return nil },
			OnChange: func(State) {
				select {
				case done <- struct{}{}:
				default:
				}
			},
		})
		defer mgr.Close()

		mgr.CheckAuto()
		<-done
		st := mgr.State()
		if st.HasBadge || st.DialogOpen || st.Phase != PhaseIdle {
			t.Fatalf("skipped version should remain silent: %+v", st)
		}
	})

	t.Run("up to date manual reports outcome", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(sampleManifest("1.6.7", testHashInstallerA, testHashPortableA))
		}))
		defer srv.Close()

		manualDone := make(chan ManualResult, 1)
		mgr := NewManager(Config{
			CurrentVersion: "1.6.7",
			Client:         srv.Client(),
			Sources:        []MetadataSource{{URL: srv.URL + "/update.json", Authoritative: true}},
			CacheDir:       t.TempDir(),
			ReadSkipped:    func() string { return "" },
			SaveSkipped:    func(string) error { return nil },
			OnManualResult: func(r ManualResult) { manualDone <- r },
		})
		defer mgr.Close()

		mgr.CheckManual()
		res := <-manualDone
		if res.Outcome != OutcomeUpToDate || mgr.State().Phase != PhaseUpToDate {
			t.Fatalf("expected OutcomeUpToDate: %+v state=%+v", res, mgr.State())
		}
	})
}
