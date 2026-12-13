package gui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/power-meter/internal/fonts"
	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
	"github.com/egoist/mygo/ui"
)

type recorder struct {
	model   *Model
	actions []string
}

func newRecorder(scenario string) *recorder {
	v, mode := fixture(scenario)
	r := &recorder{}
	record := func(name string) { r.actions = append(r.actions, name) }
	r.model = NewModel(ModelInit{
		View: v, Mode: mode, Pinned: true, Language: i18n.System,
		Autostart: Autostart{Enabled: true},
		Actions: Actions{
			SetMode:       func(m meter.Mode) { record("mode " + m.String()) },
			SetPinned:     func(on bool) { record("pin " + strconv.FormatBool(on)) },
			Minimize:      func() { record("minimize") },
			Close:         func() { record("close") },
			SetAutostart:  func(on bool) { record("autostart " + strconv.FormatBool(on)) },
			SetLanguage:   func(l string) { record("language " + l) },
			Elevate:       func() { record("elevate") },
			CheckUpdate:   func() { record("check") },
			StartUpdate:   func() { record("download") },
			SkipUpdate:    func() { record("skip") },
			DismissUpdate: func() { record("dismiss") },
		},
	})
	return r
}

func (r *recorder) click(t *testing.T, tt *ui.Tester, label string, want ...string) {
	t.Helper()
	r.actions = nil
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.actions, want) {
		t.Fatalf("click %q: got %q, want %q", label, r.actions, want)
	}
}

func (r *recorder) view() { Build(r.model) }

func (r *recorder) tester() *ui.Tester {
	return ui.NewTester(r.view, Width, float32(Height(r.model)))
}

func assertReactiveClean(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) > 0 {
		t.Errorf("unexpected Untracked reads: %v", got)
	}
	if got := tt.StaticEffects(); len(got) > 0 {
		t.Errorf("unexpected StaticEffects: %v", got)
	}
	if got := tt.OwnedWrites(); len(got) > 0 {
		t.Errorf("unexpected OwnedWrites: %v", got)
	}
}

func eachLanguage(t *testing.T, fn func(t *testing.T)) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		t.Run(lang, func(t *testing.T) {
			if err := i18n.Select(lang); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = i18n.Select(i18n.Chinese) }()
			fn(t)
		})
	}
}

var cjk = regexp.MustCompile(`\p{Han}`)

func TestScenariosFitTheWindow(t *testing.T) {
	eachLanguage(t, func(t *testing.T) {
		for _, scenario := range scenarios {
			r := newRecorder(scenario)
			tt := r.tester()
			m := r.model
			wantNotice := scenario == "unavailable"
			if got := m.notice() != ""; got != wantNotice {
				t.Errorf("%s: notice shown %v", scenario, got)
			}
			restart := i18n.Get("以管理员身份重新启动")
			if tt.HasText(restart) != wantNotice {
				t.Errorf("%s: the restart action belongs to the elevation-gated notice", scenario)
			}
			// 主读数的功率边界只在顶部主卡片显示一次，下方列表仅展示其余三项辅助数据。
			for _, name := range []string{i18n.Get("电池端净功率"), i18n.Get("CPU 包功率"), i18n.Get("平台功率"), m.View.Peek().WholeCaption} {
				if n := count(tt.Texts(), name); n != 1 {
					t.Errorf("%s: %q shows %d times: %q", scenario, name, n, tt.Texts())
				}
			}
			if !i18n.IsChinese() {
				for _, text := range tt.Texts() {
					if cjk.MatchString(text) {
						t.Errorf("%s: untranslated text %q", scenario, text)
					}
				}
			}
			assertFits(t, scenario, tt, float32(Height(m)))
			assertReactiveClean(t, tt)
			tt.Close()
		}
	})
}

// assertFits 检查所有文本均位于窗口边界之内且互不重叠，以验证固定区域高度足以容纳内容。
func assertFits(t *testing.T, scenario string, tt *ui.Tester, height float32) {
	t.Helper()
	type box struct {
		text string
		r    ui.Rect
	}
	var boxes []box
	for _, text := range tt.Texts() {
		r, ok := tt.Find(text)
		if !ok || strings.TrimSpace(text) == "" {
			continue
		}
		if r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > Width+0.5 || r.Y+r.H > height+0.5 {
			t.Errorf("%s: %q is clipped or outside the window: %+v", scenario, text, r)
		}
		boxes = append(boxes, box{text, r})
	}
	for i, a := range boxes {
		for _, b := range boxes[i+1:] {
			if a.text != b.text && overlaps(a.r, b.r) && !contains(a.r, b.r) && !contains(b.r, a.r) {
				t.Errorf("%s: %q %+v overlaps %q %+v", scenario, a.text, a.r, b.text, b.r)
			}
		}
	}
}

// contains 判断外层带标签容器（如分段切换轨道）是否完全包含内层文本矩形。
func contains(a, b ui.Rect) bool {
	return a.X <= b.X && a.Y <= b.Y && a.X+a.W >= b.X+b.W && a.Y+a.H >= b.Y+b.H
}

func overlaps(a, b ui.Rect) bool {
	return a.X < b.X+b.W-0.5 && b.X < a.X+a.W-0.5 && a.Y < b.Y+b.H-0.5 && b.Y < a.Y+a.H-0.5
}

func count(texts []string, s string) int {
	n := 0
	for _, text := range texts {
		if text == s {
			n++
		}
	}
	return n
}

func TestFullWindowCaptions(t *testing.T) {
	eachLanguage(t, func(t *testing.T) {
		tt := newRecorder("idle").tester()
		for _, key := range []string{"10 分钟均值", "5 分钟峰值"} {
			if !tt.HasText(i18n.Get(key)) {
				t.Errorf("a full window has the concise caption %q: %q", i18n.Get(key), tt.Texts())
			}
		}
		assertReactiveClean(t, tt)
		tt.Close()

		warming := newRecorder("warming")
		tt = warming.tester()
		defer tt.Close()
		avg, peak := warming.model.View.Peek().AverageCaption, warming.model.View.Peek().PeakCaption
		if !strings.Contains(avg, i18n.Format("{0}分", "2")) && !strings.Contains(avg, "2m") ||
			!tt.HasText(avg) || !tt.HasText(peak) || strings.HasPrefix(warming.model.View.Peek().AverageValue, "--") {
			t.Errorf("a partial window shows its coverage and averages what it has: %q %q %q", avg, peak, warming.model.View.Peek().AverageValue)
		}
		assertReactiveClean(t, tt)
	})
}

func TestActions(t *testing.T) {
	eachLanguage(t, func(t *testing.T) {
		r := newRecorder("unavailable")
		tt := r.tester()
		r.click(t, tt, i18n.Get("置顶"), "pin false")
		r.click(t, tt, i18n.Get("最小化"), "minimize")
		r.click(t, tt, i18n.Get("关闭"), "close")
		r.click(t, tt, i18n.Get("电池端"), "mode Battery")
		r.click(t, tt, i18n.Get("以管理员身份重新启动"), "elevate")
		r.click(t, tt, i18n.Get("设置"))
		if !r.model.SettingsOpen.Peek() || !tt.HasText(i18n.Get("开机自启")) || !tt.HasText(i18n.Get("普通模式")) {
			t.Fatalf("settings open with the startup switch and the permission: %q", tt.Texts())
		}
		r.click(t, tt, i18n.Get("开机自启"), "autostart true")
		r.click(t, tt, i18n.Get("语言")+" / Language")
		r.click(t, tt, "English", "language en")
		assertReactiveClean(t, tt)
		tt.Close()
	})
}

func TestElevatedWindowOffersNoRestart(t *testing.T) {
	r := newRecorder("unavailable")
	r.model.Elevated = true
	tt := r.tester()
	if tt.HasText(i18n.Get("以管理员身份重新启动")) || r.model.offersElevation() {
		t.Error("an elevated window offers no restart")
	}
	if err := tt.Click(i18n.Get("设置")); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(i18n.Get("管理员模式")) || tt.HasText(i18n.Get("以管理员身份重新启动")) {
		t.Errorf("elevated settings show the mode without the restart: %q", tt.Texts())
	}
	assertReactiveClean(t, tt)
	tt.Close()
}

// startupEnabled 为开启自启后展示的确认提示文案。
const startupEnabled = "已启用开机自启：登录后以管理员权限运行受保护副本，在托盘显示。"

func TestNoticeWarnsUnlessItOnlyConfirms(t *testing.T) {
	onlyConfirms := func(m *Model) bool {
		return confirmsOnlyFor(m.StartupNotice.Peek().Confirmed, m.ElevationNotice.Peek(), m.View.Peek())
	}
	if !onlyConfirms(previewRecorder("startup").model) {
		t.Error("a confirmed startup change alone shows no warning")
	}
	failed := newRecorder("charging")
	failed.model.StartupNotice.Set(StartupNotice{Text: "自启设置未完成：拒绝访问。"})
	withReason := previewRecorder("startup")
	withReason.model.ElevationNotice.Set("已取消管理员权限请求。")
	withProblem := newRecorder("unavailable")
	withProblem.model.StartupNotice.Set(StartupNotice{Text: startupEnabled, Confirmed: true})
	for name, r := range map[string]*recorder{"failed change": failed, "elevation reason": withReason, "diagnostics": withProblem} {
		if onlyConfirms(r.model) {
			t.Errorf("%s: the card keeps its warning", name)
		}
	}
}

func TestDisabledAutostartIgnoresClicks(t *testing.T) {
	r := newRecorder("idle")
	r.model.Autostart.Set(Autostart{Enabled: false, Tooltip: "why"})
	r.model.SettingsOpen.Set(true)
	tt := r.tester()
	defer tt.Close()
	r.click(t, tt, i18n.Get("开机自启"))
	assertReactiveClean(t, tt)
}

func TestUpdateInteractions(t *testing.T) {
	eachLanguage(t, func(t *testing.T) {
		r := previewRecorder("settings-update")
		tt := r.tester()
		r.click(t, tt, i18n.Get("检查更新"), "check")
		assertReactiveClean(t, tt)
		tt.Close()

		r = previewRecorder("update-available")
		tt = r.tester()
		for _, want := range []string{i18n.Get("发现新版本"), "v1.6.7 → v1.6.8", i18n.Format("发布时间：{0}", "2026-12-03 16:00")} {
			if !tt.HasText(want) {
				t.Errorf("update dialog missing %q in %q", want, tt.Texts())
			}
		}
		r.click(t, tt, i18n.Get("下载并安装"), "download")
		r.click(t, tt, i18n.Get("跳过此版本"), "skip")
		r.click(t, tt, i18n.Get("稍后"), "dismiss")
		assertReactiveClean(t, tt)
		tt.Close()

		r = previewRecorder("update-downloading")
		tt = r.tester()
		defer tt.Close()
		r.click(t, tt, i18n.Format("下载中 {0}", "62%"))
		r.click(t, tt, i18n.Get("跳过此版本"))
		r.click(t, tt, i18n.Get("稍后"))

		u := r.model.Update.Peek()
		u.Phase = UpdateError
		u.ErrorText = "download error"
		r.model.Update.Set(u)
		tt.Frame()
		r.click(t, tt, i18n.Get("重试下载"), "download")
		assertReactiveClean(t, tt)
	})
}

func TestRetainedSignalUpdates(t *testing.T) {
	if err := i18n.Select(i18n.Chinese); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = i18n.Select(i18n.Chinese) }()

	r := newRecorder("idle")
	tt := r.tester()
	defer tt.Close()

	chargingView, _ := fixture("charging")
	chargingView.Headline.Text = "≈ 47.26 W"
	chargingView.Updated = "14:38:16"
	r.model.View.Set(chargingView)
	tt.Frame()
	if !tt.HasExactText("47.26") || !tt.HasExactText("14:38:16") || tt.HasExactText("14:38:15") {
		t.Fatalf("headline or update time did not refresh: %q", tt.Texts())
	}

	r.model.Mode.Set(meter.Battery)
	r.model.Pinned.Set(false)
	tt.Frame()
	if !tt.HasText(chargingView.WholeCaption) || tt.HasText(i18n.Get("电池端净功率")) {
		t.Fatalf("mode switch did not update rows: %q", tt.Texts())
	}
	if tt.Checked(i18n.Get("置顶")) {
		t.Fatal("Pinned.Set(false) did not uncheck pin button")
	}

	r.model.SettingsOpen.Set(true)
	tt.Frame()
	if !tt.HasText(i18n.Get("开机自启")) {
		t.Fatalf("settings popover did not open: %q", tt.Texts())
	}
	r.model.Autostart.Set(Autostart{Checked: true, Enabled: true})
	tt.Frame()
	if !tt.Checked(i18n.Get("开机自启")) {
		t.Fatal("Autostart.Set(Checked=true) did not check switch")
	}

	if err := i18n.Select(i18n.English); err != nil {
		t.Fatal(err)
	}
	r.model.Language.Set(i18n.English)
	r.model.View.Set(meter.NewSession(meter.Battery).Render())
	tt.Frame()
	if !tt.HasText(i18n.Get("开机自启")) || !tt.HasText(i18n.Get("普通模式")) {
		t.Fatalf("language switch did not translate retained settings: %q", tt.Texts())
	}
	r.model.SettingsOpen.Set(false)
	tt.Frame()

	u := Update{Phase: UpdateDownloading, DialogOpen: true, CurrentVersion: "1.6.7", LatestVersion: "1.6.8"}
	for _, percent := range []int{62, 90} {
		u.Progress = float32(percent) / 100
		u.ProgressText = strconv.Itoa(percent) + "%"
		r.model.Update.Set(u)
		tt.Frame()
		if !tt.HasExactText(i18n.Format("下载中 {0}", u.ProgressText)) {
			t.Fatalf("update dialog progress did not refresh: %q", tt.Texts())
		}
	}
	r.model.Update.Set(Update{CurrentVersion: "1.6.7", Phase: UpdateIdle})
	tt.Frame()
	if tt.HasText(i18n.Get("发现新版本")) {
		t.Fatalf("update dialog did not close: %q", tt.Texts())
	}

	r.model.StartupNotice.Set(StartupNotice{Text: startupEnabled, Confirmed: true})
	tt.Frame()
	if !tt.HasText(i18n.Diagnostic(startupEnabled)) {
		t.Fatalf("startup confirmation notice did not appear: %q", tt.Texts())
	}
	r.model.StartupNotice.Set(StartupNotice{})
	tt.Frame()
	if tt.HasText(i18n.Diagnostic(startupEnabled)) {
		t.Fatalf("startup confirmation notice did not clear: %q", tt.Texts())
	}
	assertReactiveClean(t, tt)
}

func TestSplitFigure(t *testing.T) {
	cases := map[string]figure{
		"≈ 19.39 W": {"≈", "19.39", "W"},
		"−17.50 W":  {"", "−17.50", "W"},
		"98%":       {"", "98", "%"},
		"--%":       {"", "--", "%"},
		"N/A":       {"", "N/A", ""},
		"--":        {"", "--", ""},
		"≈ 2.23 A":  {"≈", "2.23", "A"},
	}
	for text, want := range cases {
		if got := splitFigure(text); got != want {
			t.Errorf("splitFigure(%q) = %+v, want %+v", text, got, want)
		}
	}
}

func TestTrayIcons(t *testing.T) {
	for _, tc := range []struct {
		accent power.Accent
		tile   color.RGBA
	}{
		{power.AccentCharging, color.RGBA{0x05, 0x96, 0x69, 0xff}},
		{power.AccentDischarging, color.RGBA{0xd9, 0x77, 0x06, 0xff}},
		{power.AccentIdle, color.RGBA{0x6b, 0x72, 0x80, 0xff}},
	} {
		var prev []byte
		for _, glyph := range []string{"8", "42", "99+", "--"} {
			data := TrayIcon(glyph, tc.accent)
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds() != image.Rect(0, 0, 64, 64) || color.RGBAModel.Convert(img.At(32, 6)) != tc.tile {
				t.Fatalf("tray %q state %d: bounds %v, tile %v", glyph, tc.accent, img.Bounds(), img.At(32, 6))
			}
			if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
				t.Errorf("tray %q: opaque corner", glyph)
			}
			if bytes.Equal(data, prev) {
				t.Errorf("tray glyph did not change for %q", glyph)
			}
			prev = data
		}
	}
}

// TestTrayIconRedrawsEachReading 验证不同读数绘制出不同托盘图标，且穿插绘制其他读数后
// 再次绘制同一读数仍得到完全一致的结果。
func TestTrayIconRedrawsEachReading(t *testing.T) {
	first := TrayIcon("11", power.AccentCharging)
	wide := TrayIcon("99+", power.AccentDischarging)
	idle := TrayIcon("--", power.AccentIdle)
	if bytes.Equal(first, wide) || bytes.Equal(first, idle) || bytes.Equal(wide, idle) {
		t.Fatal("distinct readings produced identical tray icons")
	}
	if again := TrayIcon("11", power.AccentCharging); !bytes.Equal(again, first) {
		t.Error("tray icon output changed after drawing other readings")
	}
}

// previewRecorder 返回用于生成预览图的 recorder：对应预设场景，或加载充电场景并
// 打开设置浮层（"settings"）、展示自启确认提示（"startup"）。
func previewRecorder(scenario string) *recorder {
	switch scenario {
	case "settings":
		r := newRecorder("charging")
		r.model.SettingsOpen.Set(true)
		r.model.Update.Set(Update{CurrentVersion: "1.6.7"})
		return r
	case "settings-update":
		r := newRecorder("charging")
		r.model.SettingsOpen.Set(true)
		r.model.Update.Set(Update{
			CurrentVersion: "1.6.7",
			Phase:          UpdateAvailable,
			HasBadge:       true,
			LatestVersion:  "1.6.8",
		})
		return r
	case "update-available":
		r := newRecorder("charging")
		r.model.Update.Set(Update{
			CurrentVersion: "1.6.7",
			Phase:          UpdateAvailable,
			HasBadge:       true,
			DialogOpen:     true,
			LatestVersion:  "1.6.8",
			PublishedAt:    "2026-12-03 16:00",
			Changelog:      "主要更新：\n• 新增应用内自动与手动检查更新，支持多源下载与 SHA-256 校验\n• 升级界面框架至 mygo v0.11.1，降低常驻内存波动\n• 润色诊断提示与安装程序文案\n• 修复高分屏跨显示器切换时的局部排版偏差",
		})
		return r
	case "update-downloading":
		r := newRecorder("charging")
		r.model.Update.Set(Update{
			CurrentVersion: "1.6.7",
			Phase:          UpdateDownloading,
			HasBadge:       true,
			DialogOpen:     true,
			LatestVersion:  "1.6.8",
			PublishedAt:    "2026-12-03 16:00",
			Changelog:      "主要更新：\n• 新增应用内自动与手动检查更新，支持多源下载与 SHA-256 校验\n• 升级界面框架至 mygo v0.11.1",
			Progress:       0.62,
			ProgressText:   "62%",
		})
		return r
	case "startup":
		r := newRecorder("charging")
		r.model.Elevated = true
		r.model.StartupNotice.Set(StartupNotice{Text: startupEnabled, Confirmed: true})
		return r
	}
	return newRecorder(scenario)
}

func TestPreviews(t *testing.T) {
	dir := os.Getenv("POWERMETER_PREVIEW_DIR")
	if dir == "" {
		t.Skip("POWERMETER_PREVIEW_DIR is not set")
	}
	if !fonts.Embedded() {
		t.Fatal("MiSans is missing: run go run ./tools/fonts first")
	}
	write := func(t *testing.T, name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name+".png"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	eachLanguage(t, func(t *testing.T) {
		for _, scenario := range append(scenarios, "settings", "settings-update", "update-available", "update-downloading", "startup") {
			for _, appearance := range []string{"light", "dark"} {
				for _, scale := range []int{100, 175} {
					name := scenario + "-" + appearance + "-" + strconv.Itoa(scale)
					t.Run(name, func(t *testing.T) {
						m := previewRecorder(scenario).model
						write(t, i18n.Preference()+"-"+name, Render(m, float32(scale)/100, appearance == "dark"))
					})
				}
			}
		}
	})
	t.Run("icons", func(t *testing.T) {
		for _, accent := range []power.Accent{power.AccentCharging, power.AccentDischarging, power.AccentIdle} {
			write(t, "tray-"+strconv.Itoa(int(accent)), TrayIcon("42", accent))
		}
		write(t, "app-256", AppIcon(256))
	})
}

func TestSelfTestCases(t *testing.T) {
	for _, c := range SelfTest() {
		if !c.Pass() {
			t.Errorf("self-test case failed: %s", c.Name)
		}
	}
}

// TestTrayIconUpdatesInsideUIHandler 验证在界面事件批处理（如点击切换口径）内调用 TrayIcon 时，
// 仍立即返回新图标而非延迟后的上一帧旧图标。
func TestTrayIconUpdatesInsideUIHandler(t *testing.T) {
	if err := i18n.Select(i18n.Chinese); err != nil {
		t.Fatal(err)
	}
	before := TrayIcon("58", power.AccentDischarging)
	var during []byte
	r := newRecorder("charging")
	r.model.Actions.SetMode = func(meter.Mode) {
		during = TrayIcon("18", power.AccentDischarging)
	}
	tt := r.tester()
	defer tt.Close()
	if err := tt.Click("电池端"); err != nil {
		t.Fatalf("click battery tab: %v", err)
	}
	if len(during) == 0 {
		t.Fatal("SetMode did not run")
	}
	if bytes.Equal(during, before) {
		t.Fatal("TrayIcon returned stale icon when invoked inside UI event batch")
	}
	want := TrayIcon("18", power.AccentDischarging)
	if !bytes.Equal(during, want) || !bytes.Equal(before, TrayIcon("58", power.AccentDischarging)) {
		t.Fatal("TrayIcon output inside UI event batch differs from standalone call")
	}
	assertReactiveClean(t, tt)
}

// TestRejectedControlChangeCanRetry 验证当外部回调未采纳变更时，控件内部信号立即回正，
// 用户再次点击同一选项仍可触发回调重试。
func TestRejectedControlChangeCanRetry(t *testing.T) {
	if err := i18n.Select(i18n.Chinese); err != nil {
		t.Fatal(err)
	}
	r := newRecorder("charging")
	tt := r.tester()
	defer tt.Close()

	for range 2 {
		r.click(t, tt, "电池端", "mode Battery")
	}
	r.click(t, tt, "设置")
	for range 2 {
		r.click(t, tt, "语言 / Language")
		r.click(t, tt, "English", "language en")
	}
	assertReactiveClean(t, tt)
}

// TestRenderDoesNotCacheStaleState 验证复用同一 Model 指针修改信号后多次调用 Render 始终绘制最新值。
func TestRenderDoesNotCacheStaleState(t *testing.T) {
	m := newRecorder("charging").model
	first := Render(m, 1, false)
	changed := *m.View.Peek()
	changed.Headline.Text = "≈ 12.34 W"
	m.View.Set(&changed)
	second := Render(m, 1, false)
	if bytes.Equal(first, second) {
		t.Fatal("reusing Model across Render calls produced identical image after updating View")
	}
}

// TestBuildWithNilViewDoesNotPanic 验证 Model.View 为 nil 或运行期被置为 nil 时，
// Height、Build 与 Render 均可安全执行而不发生空指针崩溃。
func TestBuildWithNilViewDoesNotPanic(t *testing.T) {
	m := NewModel(ModelInit{})
	if h := Height(m); h <= 0 {
		t.Fatalf("Height(nil view) = %d, want > 0", h)
	}
	if pngBytes := Render(m, 1, false); len(pngBytes) == 0 {
		t.Fatal("Render(nil view) returned empty PNG")
	}
	tt := ui.NewTester(func() { Build(m) }, Width, float32(Height(m)))
	defer tt.Close()
	charging, _ := fixture("charging")
	m.View.Set(charging)
	tt.Frame()
	m.View.Set(nil)
	tt.Frame()
	assertReactiveClean(t, tt)
}
