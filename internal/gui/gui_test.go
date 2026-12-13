package gui

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/power-meter/internal/fonts"
	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
	"github.com/egoist/mygo/ui"
)

// recorder 封装测试用模型，记录窗口发出的各项操作请求。
type recorder struct {
	model           *Model
	modes           []meter.Mode
	pinned          []bool
	minimized       int
	closed          int
	autostart       []bool
	languages       []string
	elevated        int
	checkedUpdate   int
	startedUpdate   int
	skippedUpdate   int
	dismissedUpdate int
}

func newRecorder(scenario string) *recorder {
	v, mode := fixture(scenario)
	r := &recorder{}
	r.model = NewModel(ModelInit{
		View:      v,
		Mode:      mode,
		Pinned:    true,
		Language:  i18n.System,
		Autostart: Autostart{Enabled: true},
		Actions: Actions{
			SetMode:       func(m meter.Mode) { r.modes = append(r.modes, m) },
			SetPinned:     func(on bool) { r.pinned = append(r.pinned, on) },
			Minimize:      func() { r.minimized++ },
			Close:         func() { r.closed++ },
			SetAutostart:  func(on bool) { r.autostart = append(r.autostart, on) },
			SetLanguage:   func(l string) { r.languages = append(r.languages, l) },
			Elevate:       func() { r.elevated++ },
			CheckUpdate:   func() { r.checkedUpdate++ },
			StartUpdate:   func() { r.startedUpdate++ },
			SkipUpdate:    func() { r.skippedUpdate++ },
			DismissUpdate: func() { r.dismissedUpdate++ },
		},
	})
	return r
}

func (r *recorder) view() { Build(r.model) }

func (r *recorder) tester(dark bool) *ui.Tester {
	return ui.NewTesterWith(r.view, Width, float32(Height(r.model)), ui.TesterOptions{Dark: dark})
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
			tt := r.tester(false)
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
			if i18n.IsChinese() == false {
				for _, text := range tt.Texts() {
					if cjk.MatchString(text) {
						t.Errorf("%s: untranslated text %q", scenario, text)
					}
				}
			}
			assertFits(t, scenario, tt)
			assertReactiveClean(t, tt)
			tt.Close()
		}
	})
}

// assertFits 检查所有文本均位于窗口边界之内且互不重叠，以验证固定区域高度足以容纳内容。
func assertFits(t *testing.T, scenario string, tt *ui.Tester) {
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
		if r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > Width+0.5 {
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
		tt := newRecorder("idle").tester(false)
		for _, key := range []string{"10 分钟均值", "5 分钟峰值"} {
			if !tt.HasText(i18n.Get(key)) {
				t.Errorf("a full window has the concise caption %q: %q", i18n.Get(key), tt.Texts())
			}
		}
		assertReactiveClean(t, tt)
		tt.Close()

		warming := newRecorder("warming")
		tt = warming.tester(false)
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
		tt := r.tester(false)
		for _, label := range []string{"置顶", "最小化", "关闭", "电池端", "以管理员身份重新启动"} {
			if err := tt.Click(i18n.Get(label)); err != nil {
				t.Fatalf("click %s: %v", label, err)
			}
		}
		if len(r.pinned) != 1 || r.pinned[0] || r.minimized != 1 || r.closed != 1 ||
			len(r.modes) != 1 || r.modes[0] != meter.Battery || r.elevated != 1 {
			t.Errorf("caption buttons, the mode and the restart reach the app: %+v", r)
		}
		if err := tt.Click(i18n.Get("设置")); err != nil {
			t.Fatal(err)
		}
		if !r.model.SettingsOpen.Peek() || !tt.HasText(i18n.Get("开机自启")) || !tt.HasText(i18n.Get("普通模式")) {
			t.Fatalf("settings open with the startup switch and the permission: %q", tt.Texts())
		}
		if err := tt.Click(i18n.Get("开机自启")); err != nil {
			t.Fatal(err)
		}
		if len(r.autostart) != 1 || !r.autostart[0] {
			t.Errorf("the switch asks to enable startup: %v", r.autostart)
		}
		if err := tt.Click(i18n.Get("语言") + " / Language"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("English"); err != nil {
			t.Fatalf("choose English: %v (%q)", err, tt.Texts())
		}
		if len(r.languages) != 1 || r.languages[0] != i18n.English {
			t.Errorf("the language choice reaches the app: %v", r.languages)
		}
		assertReactiveClean(t, tt)
		tt.Close()
	})
}

func TestElevatedWindowOffersNoRestart(t *testing.T) {
	r := newRecorder("unavailable")
	r.model.Elevated = true
	tt := r.tester(false)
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
	if !previewRecorder("startup").model.confirmsOnly() {
		t.Error("a confirmed startup change alone shows no warning")
	}
	failed := newRecorder("charging")
	failed.model.StartupNotice.Set(StartupNotice{Text: "自启设置未完成：拒绝访问。"})
	withReason := previewRecorder("startup")
	withReason.model.ElevationNotice.Set("已取消管理员权限请求。")
	withProblem := newRecorder("unavailable")
	withProblem.model.StartupNotice.Set(StartupNotice{Text: startupEnabled, Confirmed: true})
	for name, r := range map[string]*recorder{"failed change": failed, "elevation reason": withReason, "diagnostics": withProblem} {
		if r.model.confirmsOnly() {
			t.Errorf("%s: the card keeps its warning", name)
		}
	}
}

func TestDisabledAutostartIgnoresClicks(t *testing.T) {
	r := newRecorder("idle")
	r.model.Autostart.Set(Autostart{Enabled: false, Tooltip: "why"})
	r.model.SettingsOpen.Set(true)
	tt := r.tester(false)
	defer tt.Close()
	_ = tt.Click(i18n.Get("开机自启"))
	if len(r.autostart) != 0 {
		t.Error("a disabled switch does not ask")
	}
	assertReactiveClean(t, tt)
}

func TestUpdateInteractions(t *testing.T) {
	eachLanguage(t, func(t *testing.T) {
		r := previewRecorder("settings-update")
		tt := r.tester(false)
		if err := tt.Click(i18n.Get("检查更新")); err != nil {
			t.Fatalf("click check update: %v", err)
		}
		if r.checkedUpdate != 1 {
			t.Fatalf("clicking update row with badge triggers check: checked=%d", r.checkedUpdate)
		}
		assertReactiveClean(t, tt)
		tt.Close()

		// 打开新版本弹层并依次验证下载、跳过与稍后回调。
		r = previewRecorder("update-available")
		tt = r.tester(false)
		for _, want := range []string{i18n.Get("发现新版本"), "v1.6.7 → v1.6.8", i18n.Format("发布时间：{0}", "2026-12-03 16:00")} {
			if !tt.HasText(want) {
				t.Errorf("update dialog missing %q in %q", want, tt.Texts())
			}
		}
		for _, label := range []string{"下载并安装", "跳过此版本", "稍后"} {
			if err := tt.Click(i18n.Get(label)); err != nil {
				t.Fatalf("click %s: %v", label, err)
			}
		}
		if r.startedUpdate != 1 || r.skippedUpdate != 1 || r.dismissedUpdate != 1 {
			t.Fatalf("update dialog callbacks mismatch: start=%d skip=%d dismiss=%d", r.startedUpdate, r.skippedUpdate, r.dismissedUpdate)
		}
		assertReactiveClean(t, tt)
		tt.Close()

		// 下载中禁用跳过与稍后按钮。
		r = previewRecorder("update-downloading")
		tt = r.tester(false)
		defer tt.Close()
		_ = tt.Click(i18n.Get("跳过此版本"))
		_ = tt.Click(i18n.Get("稍后"))
		if r.skippedUpdate != 0 || r.dismissedUpdate != 0 {
			t.Fatalf("busy update dialog must ignore skip/later clicks: skip=%d dismiss=%d", r.skippedUpdate, r.dismissedUpdate)
		}

		// 出错时展示重试按钮并可触发重新下载。
		u := r.model.Update.Peek()
		u.Phase = UpdateError
		u.ErrorText = "download error"
		r.model.Update.Set(u)
		tt.Frame()
		if err := tt.Click(i18n.Get("重试下载")); err != nil {
			t.Fatalf("click retry: %v", err)
		}
		if r.startedUpdate != 1 {
			t.Fatalf("retry click should trigger StartUpdate, got %d", r.startedUpdate)
		}
		assertReactiveClean(t, tt)
	})
}

func TestRetainedSignalUpdates(t *testing.T) {
	if err := i18n.Select(i18n.Chinese); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = i18n.Select(i18n.Chinese) }()

	r := newRecorder("idle")
	tt := r.tester(false)
	defer tt.Close()

	// 1. 每秒视图采样更新主读数与更新时间，保留式树不重建仍自动更新。
	chargingView, _ := fixture("charging")
	r.model.View.Set(chargingView)
	tt.Frame()
	if !tt.HasText("19.39") {
		t.Fatalf("expected updated headline after View.Set, got %q", tt.Texts())
	}

	// 2. 切换功率口径与置顶状态，自动切换辅助行与按钮状态。
	r.model.Mode.Set(meter.Battery)
	r.model.Pinned.Set(false)
	tt.Frame()
	if !tt.HasText(chargingView.WholeCaption) || tt.HasText(i18n.Get("电池端净功率")) {
		t.Fatalf("mode switch did not update rows: %q", tt.Texts())
	}
	if tt.Checked(i18n.Get("置顶")) {
		t.Fatal("Pinned.Set(false) did not uncheck pin button")
	}

	// 3. 打开设置浮层，切换开机自启与语言，以及深色主题。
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
	r.model.View.Set(fixtureView(meter.Battery))
	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText(i18n.Get("开机自启")) || !tt.HasText(i18n.Get("普通模式")) {
		t.Fatalf("language switch did not translate retained settings: %q", tt.Texts())
	}
	r.model.SettingsOpen.Set(false)
	tt.Frame()

	// 4. 更新弹窗打开与实时进度变化。
	r.model.Update.Set(Update{
		CurrentVersion: "1.6.7",
		Phase:          UpdateDownloading,
		HasBadge:       true,
		DialogOpen:     true,
		LatestVersion:  "1.6.8",
		Progress:       0.62,
		ProgressText:   "62%",
	})
	tt.Frame()
	if !tt.HasText(i18n.Format("下载中 {0}", "62%")) {
		t.Fatalf("update dialog progress missing: %q", tt.Texts())
	}
	r.model.Update.Set(Update{
		CurrentVersion: "1.6.7",
		Phase:          UpdateDownloading,
		HasBadge:       true,
		DialogOpen:     true,
		LatestVersion:  "1.6.8",
		Progress:       0.90,
		ProgressText:   "90%",
	})
	tt.Frame()
	if !tt.HasText(i18n.Format("下载中 {0}", "90%")) {
		t.Fatalf("update dialog progress did not refresh: %q", tt.Texts())
	}
	r.model.Update.Set(Update{CurrentVersion: "1.6.7", Phase: UpdateIdle})
	tt.Frame()
	if tt.HasText(i18n.Get("发现新版本")) {
		t.Fatalf("update dialog did not close: %q", tt.Texts())
	}

	// 5. 提示卡片出现与消失（自启确认 -> 清空）。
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

func fixtureView(mode meter.Mode) *meter.View {
	s := meter.NewSession(mode)
	return s.Render()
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
	for _, glyph := range []string{"8", "42", "99+", "--"} {
		for _, accent := range []power.Accent{power.AccentCharging, power.AccentDischarging, power.AccentIdle} {
			img, err := png.Decode(strings.NewReader(string(TrayIcon(glyph, accent))))
			if err != nil || img.Bounds().Dx() != TrayIconSize {
				t.Fatalf("tray icon %q: %v", glyph, err)
			}
			tile := img.At(TrayIconSize/2, 6)
			if _, _, _, a := tile.RGBA(); a == 0 {
				t.Errorf("tray icon %q has no tile", glyph)
			}
			if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
				t.Errorf("tray icon %q has an opaque corner", glyph)
			}
		}
	}
}

// TestTrayIconRedrawsEachReading 验证每次重绘的托盘图标都与独立渲染器新绘的结果完全一致，
// 不会受到此前绘制过其他读数的影响。
func TestTrayIconRedrawsEachReading(t *testing.T) {
	for _, c := range []struct {
		glyph  string
		accent power.Accent
	}{{"11", power.AccentCharging}, {"99+", power.AccentDischarging}, {"11", power.AccentCharging}, {"--", power.AccentIdle}} {
		fresh := trayImage{glyph: c.glyph, tile: trayTile(c.accent)}
		want := encode(ui.Render(fresh.view, TrayIconSize, TrayIconSize, 1))
		if got := TrayIcon(c.glyph, c.accent); !bytes.Equal(got, want) {
			t.Errorf("tray icon %q, accent %d differs from a fresh drawing", c.glyph, c.accent)
		}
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

// TestPreviews 将全部场景按双语、深浅外观与两档缩放输出到 $POWERMETER_PREVIEW_DIR，
// 以便与上一版本截图对比评审。需要预先嵌入 MiSans 字体，使 Linux 下也能绘出与 Windows
// 一致的字体效果；未嵌入字体时直接报错，防止产出失真预览。
func TestPreviews(t *testing.T) {
	dir := os.Getenv("POWERMETER_PREVIEW_DIR")
	if dir == "" {
		t.Skip("POWERMETER_PREVIEW_DIR is not set")
	}
	if !fonts.Embedded() {
		t.Fatal("MiSans is missing: run go run ./tools/fonts first")
	}
	eachLanguage(t, func(t *testing.T) {
		lang := "zh-CN"
		if !i18n.IsChinese() {
			lang = "en"
		}
		for _, scenario := range append(scenarios, "settings", "settings-update", "update-available", "update-downloading", "startup") {
			for _, dark := range []bool{false, true} {
				for _, scale := range []float32{1, 1.75} {
					r := previewRecorder(scenario)
					tt := r.tester(dark)
					tt.SetScale(scale)
					tt.Frame()
					appearance := "light"
					if dark {
						appearance = "dark"
					}
					path := filepath.Join(dir, lang+"-"+scenario+"-"+appearance+"-"+strconv.Itoa(int(scale*100))+".png")
					writePNG(t, path, tt.Image())
					tt.Close()
				}
			}
		}
	})
	for _, accent := range []power.Accent{power.AccentCharging, power.AccentDischarging, power.AccentIdle} {
		if err := os.WriteFile(filepath.Join(dir, "tray-"+strconv.Itoa(int(accent))+".png"), TrayIcon("42", accent), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "app-256.png"), AppIcon(256), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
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
	before := TrayIcon("58", power.AccentCharging)
	var during []byte
	r := newRecorder("charging")
	r.model.Actions.SetMode = func(meter.Mode) {
		during = TrayIcon("18", power.AccentDischarging)
	}
	tt := r.tester(false)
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
	want := encode(ui.Render(trayImage{glyph: "18", tile: trayTile(power.AccentDischarging)}.view, TrayIconSize, TrayIconSize, 1))
	if !bytes.Equal(during, want) {
		t.Fatal("TrayIcon output inside UI event batch differs from fresh drawing")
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
	tt := r.tester(false)
	defer tt.Close()

	// 两次点击「电池端」但 SetMode 回调不修改 Model.Mode，两次均须送达。
	for range 2 {
		if err := tt.Click("电池端"); err != nil {
			t.Fatalf("click battery tab: %v", err)
		}
	}
	if len(r.modes) != 2 {
		t.Fatalf("rejected mode change should remain retryable, got %d clicks", len(r.modes))
	}

	// 打开设置并连续两次选择 English，SetLanguage 不更新 Model.Language 时两次均须送达。
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := tt.Click("语言 / Language"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("English"); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.languages) != 2 {
		t.Fatalf("rejected language change should remain retryable, got %d clicks", len(r.languages))
	}
	assertReactiveClean(t, tt)
}

// TestRenderDoesNotCacheStaleState 验证复用同一 Model 指针修改信号后多次调用 Render 始终绘制最新值。
func TestRenderDoesNotCacheStaleState(t *testing.T) {
	m := NewModel(ModelInit{View: newRecorder("charging").model.View.Peek()})
	first := Render(m, 1, false)
	m.View.Set(newRecorder("discharging").model.View.Peek())
	second := Render(m, 1, false)
	if bytes.Equal(first, second) {
		t.Fatal("reusing Model across Render calls produced identical image after updating View")
	}
}
