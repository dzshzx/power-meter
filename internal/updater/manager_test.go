package updater

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestManagerDevSkipsAutoCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hits := 0
		mgr := NewManager(Config{
			CurrentVersion: "0.0.0",
			Sources:        []MetadataSource{{URL: "https://example.com/update.json"}},
			Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				hits++
				return jsonResponse(http.StatusInternalServerError, nil), nil
			})},
		})
		defer mgr.Close()
		mgr.CheckAuto()
		synctest.Wait()
		if hits != 0 {
			t.Fatal("开发版不应自动检查更新")
		}
		mgr.CheckManual()
		synctest.Wait()
		if hits != 1 {
			t.Fatalf("开发版手动检查请求次数 = %d，期望 1", hits)
		}
	})
}

func TestManagerAutoCheckJoinsManualAndRespectsSkip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body, err := json.Marshal(sampleManifest("1.6.8", testHashInstallerA, testHashPortableA))
		if err != nil {
			t.Fatal(err)
		}
		gate := make(chan struct{})
		var hits atomic.Int32
		var saved string
		var res ManualResult
		mgr := NewManager(Config{
			CurrentVersion: "1.6.7",
			Location:       time.UTC,
			Sources:        []MetadataSource{{URL: "https://example.com/update.json"}},
			Client: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				hits.Add(1)
				select {
				case <-req.Context().Done():
					return nil, req.Context().Err()
				case <-gate:
					return jsonResponse(http.StatusOK, body), nil
				}
			})},
			ReadSkipped:    func() string { return "1.6.8" },
			SaveSkipped:    func(v string) error { saved = v; return nil },
			OnManualResult: func(r ManualResult) { res = r },
		})
		defer mgr.Close()

		mgr.CheckAuto()
		synctest.Wait()
		if hits.Load() != 1 {
			t.Fatal("自动检查未发出单次请求")
		}
		mgr.CheckManual()
		close(gate)
		synctest.Wait()
		if res.Outcome != OutcomeAvailable || res.LatestVersion != "1.6.8" {
			t.Fatalf("unexpected manual result: %+v", res)
		}
		if hits.Load() != 1 {
			t.Fatalf("expected shared in-flight request, got %d hits", hits.Load())
		}
		st := mgr.State()
		if st.Phase != PhaseAvailable || !st.HasBadge || !st.DialogOpen || st.PublishedAt != "2026-12-03 08:00" {
			t.Fatalf("unexpected state after joined manual check: %+v", st)
		}

		mgr.Dismiss()
		st = mgr.State()
		if st.DialogOpen || !st.HasBadge {
			t.Fatalf("Dismiss should close dialog and keep badge: %+v", st)
		}

		mgr.Skip()
		st = mgr.State()
		if st.DialogOpen || st.HasBadge || st.Phase != PhaseIdle {
			t.Fatalf("Skip should clear badge and return to idle: %+v", st)
		}
		if saved != "1.6.8" {
			t.Fatalf("保存的跳过版本 = %q，期望 1.6.8", saved)
		}
	})
}

func TestManagerAutoAndManualChecks(t *testing.T) {
	for _, tc := range []struct {
		name, version, skipped string
		autoPhase, manualPhase Phase
		outcome                ManualOutcome
	}{
		{"新版", "1.6.8", "", PhaseAvailable, PhaseAvailable, OutcomeAvailable},
		{"已跳过", "1.6.8", "1.6.8", PhaseIdle, PhaseAvailable, OutcomeAvailable},
		{"已是最新", "1.6.7", "", PhaseIdle, PhaseUpToDate, OutcomeUpToDate},
		{"请求失败", "", "", PhaseIdle, PhaseError, OutcomeError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var results []ManualResult
				hits := 0
				mgr := NewManager(Config{
					CurrentVersion: "1.6.7",
					Sources:        []MetadataSource{{URL: "https://example.com/update.json"}},
					Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
						hits++
						if tc.version == "" {
							return jsonResponse(http.StatusInternalServerError, nil), nil
						}
						body, err := json.Marshal(sampleManifest(tc.version, testHashInstallerA, testHashPortableA))
						return jsonResponse(http.StatusOK, body), err
					})},
					ReadSkipped:    func() string { return tc.skipped },
					OnManualResult: func(r ManualResult) { results = append(results, r) },
				})
				defer mgr.Close()
				mgr.CheckAuto()
				synctest.Wait()
				mgr.CheckAuto()
				synctest.Wait()
				st := mgr.State()
				if hits != 1 || st.Phase != tc.autoPhase || st.HasBadge != (tc.autoPhase == PhaseAvailable) || st.DialogOpen || st.ErrorText != "" || len(results) != 0 {
					t.Fatalf("自动检查请求 %d 次，状态 %+v，手动结果 %+v", hits, st, results)
				}
				mgr.CheckManual()
				synctest.Wait()
				st = mgr.State()
				if hits != 2 || st.Phase != tc.manualPhase || len(results) != 1 || results[0].Outcome != tc.outcome {
					t.Fatalf("手动检查后共请求 %d 次，状态 %+v，手动结果 %+v", hits, st, results)
				}
				if (st.ErrorText != "") != (tc.outcome == OutcomeError) || st.ErrorText != results[0].ErrorText {
					t.Fatalf("状态错误信息 %q，手动结果 %+v", st.ErrorText, results[0])
				}
			})
		})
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
