// Package app 负责运行功率计主流程：在非主线程上每秒采集一次，并驱动
// session、窗口与托盘。窗口只负责按模型绘制界面，实际操作均由本包执行。
//
// 窗口仅在首次显示时创建，因此启动到托盘时不创建窗口；仅在可见时重绘，
// 隐藏到托盘时不触发绘制，mygo 随后会释放帧缓冲。界面采用 CPU 渲染，
// 这个小窗口每秒只绘一帧，并通过 GDI 按像素 alpha 透明混合
// （winapp.BlendPixels）显示，而不使用 mygo 自带的透明窗口：后者依赖
// DirectComposition，其 Direct3D 设备会常驻数十 MB 驱动内存，mygo 的
// GPU 渲染器亦然。
package app

import (
	"fmt"
	"os"
	"runtime/debug"
	"time"

	"github.com/dzshzx/power-meter/internal/autostart"
	"github.com/dzshzx/power-meter/internal/cli"
	"github.com/dzshzx/power-meter/internal/gui"
	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
	"github.com/dzshzx/power-meter/internal/sensors"
	"github.com/dzshzx/power-meter/internal/settings"
	"github.com/dzshzx/power-meter/internal/updater"
	"github.com/dzshzx/power-meter/internal/winapp"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Options 保存命令行参数与提权决策的结果。
type Options struct {
	StartHidden bool
	Elevated    bool
	// ElevationNotice 说明当前窗口为何以普通权限运行。
	ElevationNotice string
	// Elevate 用于启动提权后的副本；返回 Started 为 true 时退出当前进程。
	Elevate func() cli.ElevationResult
	// Listen 注册二次启动时触发的回调，并在独立 goroutine 中调用以恢复窗口。
	Listen func(onRestore func()) error
}

type app struct {
	opts    Options
	session *meter.Session
	sources *sensors.Sources
	state   gui.ModelInit
	model   *gui.Model
	// win 在首次显示后保存窗口实例，否则为 nil。
	win    *mygo.Window
	tray   *mygo.Tray
	menu   *mygo.Menu
	done   chan struct{}
	fitted fit
	glyph  string
	accent power.Accent
	// startupBusy 表示开机自启切换正在进行；lastChange 为结果提示，
	// lastDone 表示该更改已生效。
	startupBusy bool
	lastChange  string
	lastDone    bool
	updater     *updater.Manager
	autoTimer   *time.Timer
	updateLabel string
}

// fit 记录窗口最近一次适配时的内容高度及所在显示器的工作区与缩放比。
type fit struct {
	content int
	area    mygo.Rectangle
	scale   float64
}

// Run 运行功率计直到用户退出，并返回退出码。
func Run(o Options) int {
	a := &app{
		opts:    o,
		session: meter.NewSession(settings.Mode()),
		sources: sensors.New(),
		done:    make(chan struct{}),
		glyph:   "\x00",
	}
	defer a.sources.Close()
	a.updater = updater.NewManager(updater.Config{
		CurrentVersion: winapp.AppVersion(),
		Mode:           updater.DetectMode(),
		OnChange:       a.onUpdateChange,
		OnManualResult: a.onManualUpdateResult,
		OnInstalled:    func() { mygo.RunOnMain(mygo.App.Quit) },
	})
	a.state = gui.ModelInit{
		View:            a.session.Render(),
		Mode:            a.session.Mode(),
		Pinned:          true,
		Elevated:        o.Elevated,
		Language:        i18n.Preference(),
		ElevationNotice: o.ElevationNotice,
		Update:          toGUIUpdate(a.updater.State()),
		Actions: gui.Actions{
			SetMode:       a.setMode,
			SetPinned:     a.setPinned,
			Minimize:      a.hide,
			Close:         mygo.App.Quit,
			SetAutostart:  a.setStartup,
			SetLanguage:   a.setLanguage,
			Elevate:       a.elevate,
			CheckUpdate:   a.checkUpdate,
			StartUpdate:   a.updater.StartDownloadAndInstall,
			SkipUpdate:    a.updater.Skip,
			DismissUpdate: a.updater.Dismiss,
		},
	}
	a.model = gui.NewModel(a.state)
	// 按文档约定切换到 mygo 的 CPU 渲染器（docs/ui/rendering.md），
	// 每个窗口创建渲染器时会读取该环境变量。
	_ = os.Setenv("MYGO_GPU", "0")
	// mygo 创建隐藏应用窗口时未对 TaskbarCreated 放行 UIPI；须在 App.Run 之前
	// 无条件放行（UIPI 按令牌完整性级别而非管理员组判定），以便高完整性实例恢复
	// 托盘图标（上游 mygo 改用 ChangeWindowMessageFilterEx 后可删）。
	_ = winapp.AllowTaskbarCreated()
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.stop() })
	mygo.App.WhenReady(a.start)
	if err := mygo.App.Run(); err != nil {
		return 1
	}
	a.stop()
	return 0
}

func (a *app) stop() {
	select {
	case <-a.done:
	default:
		close(a.done)
	}
	if a.autoTimer != nil {
		a.autoTimer.Stop()
	}
	if a.updater != nil {
		a.updater.Close()
	}
}

func (a *app) start() {
	if !a.opts.StartHidden {
		a.show()
	}
	a.buildTray()
	if a.opts.Listen != nil {
		_ = a.opts.Listen(func() { mygo.RunOnMain(a.show) })
	}
	a.refreshStartup()
	a.autoTimer = time.AfterFunc(3*time.Second, func() {
		select {
		case <-a.done:
			return
		default:
			a.updater.CheckAuto()
		}
	})
	go a.capture()
}

// openWindow 创建并居中显示窗口。仅限主线程调用。
func (a *app) openWindow() {
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:             i18n.AppName(),
		Content:           ui.View(func() { gui.Build(a.model) }),
		Width:             gui.Width,
		Height:            gui.Height(a.model),
		UseContentSize:    true,
		Frameless:         true,
		DisableShadow:     true,
		DisableResize:     true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		AlwaysOnTop:       a.state.Pinned,
	})
	_ = winapp.BlendPixels(a.win.NativeHandle())
	_ = a.win.SetIcon(gui.AppIcon(256))
	a.win.OnMinimize(a.hide)
	a.win.OnFocus(a.refreshStartup)
}

// shows 判断窗口当前是否可见。隐藏后的窗口不再请求绘制帧；最小化后的
// 窗口仍会被 mygo 要求绘制，因此 Windows 最小化时会直接隐藏到托盘。
func (a *app) shows() bool { return a.win != nil && a.win.IsVisible() }

// capture 每秒读取一次传感器数据源，直到应用退出。读取 WMI 需耗时数十毫秒，
// 因此放在非主线程中执行。
func (a *app) capture() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		snapshot, failure := a.read()
		mygo.RunOnMain(func() {
			if failure != "" {
				a.present(a.session.Fail(failure))
			} else {
				a.present(a.session.Observe(snapshot))
			}
		})
		select {
		case <-a.done:
			return
		case <-tick.C:
		}
	}
}

// read 采集一次快照；数据源发生的 panic 会转为失败信息交给 session 展示。
func (a *app) read() (s *power.Snapshot, failure string) {
	defer func() {
		if r := recover(); r != nil {
			s, failure = nil, fmt.Sprint(r)
		}
	}()
	return a.sources.Capture(), ""
}

// present 将新视图应用到应用快照，并在窗口可见时写入模型信号，同时调整窗口高度与托盘。仅限主线程调用。
// 窗口隐藏在托盘期间只保存最新快照而不触发界面信号与重绘请求，待再次显示时由 show 同步。
func (a *app) present(v *meter.View) {
	a.state.View = v
	if a.shows() {
		a.model.View.Set(v)
	}
	a.resize()
	a.updateTray()
}

// resize 在当前显示器的工作区内使窗口尺寸适配内容；屏幕较矮时允许内容滚动。
// 每次刷新视图都会调用，但仅在内容高度、工作区或显示器缩放比变化时才调整，
// 这样更改缩放比后一秒内即可重新适配，而用户拖动的窗口位置保持不变。
// 隐藏的窗口会在重新显示时适配。
func (a *app) resize() {
	if !a.shows() {
		return
	}
	x, y := a.win.Position()
	d := mygo.Screen.DisplayNearestPoint(mygo.Point{X: x, Y: y})
	f := fit{content: gui.Height(a.model), area: d.WorkArea, scale: d.ScaleFactor}
	if f == a.fitted {
		return
	}
	a.fitted = f
	a.win.SetContentSize(gui.Width, fitHeight(f.content, f.area.Height))
	a.setInputRegion()
	_, wh := a.win.Size()
	if top := fitTop(y, wh, d.WorkArea.Y, d.WorkArea.Height); top != y {
		a.win.SetPosition(x, top)
	}
}

// fitTop 计算高度为 wh 的窗口顶边坐标，使其留在从 top 起、高为 height 的
// 工作区内：超出底边时上移，高于顶边时下移；窗口高于工作区时保留标题栏可见。
func fitTop(y, wh, top, height int) int {
	return max(top, min(y, top+height-wh))
}

// fitHeight 返回在高度为 workHeight 的工作区内窗口的内容高度：
// 能放下则取完整内容高度，否则取工作区高度减去少量边距。
func fitHeight(content, workHeight int) int {
	if limit := workHeight - 16; limit > 0 && content > limit {
		return limit
	}
	return content
}

// setInputRegion 让面板周围用于绘制阴影的透明区域不拦截鼠标事件，
// 点击可直接穿透到下方窗口。
func (a *app) setInputRegion() {
	x, y, w, h := gui.Panel(a.model)
	a.win.SetInputRegion([]mygo.Rectangle{{X: x, Y: y, Width: w, Height: h}})
}

func (a *app) setMode(m meter.Mode) {
	if m != a.session.Mode() {
		_ = settings.SaveMode(m)
	}
	a.state.Mode = m
	if a.shows() {
		a.model.Mode.Set(m)
	}
	a.present(a.session.SetMode(m))
	a.checkMenu()
}

func (a *app) setPinned(on bool) {
	a.state.Pinned = on
	if a.shows() {
		a.model.Pinned.Set(on)
	}
	if a.win != nil {
		a.win.SetAlwaysOnTop(on)
	}
}

// hide 将窗口收进托盘：再次显示前不在任务栏出现图标。
func (a *app) hide() {
	a.state.SettingsOpen = false
	if a.shows() {
		a.model.SettingsOpen.Set(false)
	}
	a.win.Hide()
	// 窗口停止绘制两秒后，mygo 会释放其帧缓冲（见 ui 包中的 frameIdle）；
	// 随后主动归还空闲内存给系统，避免常驻托盘时等待数分钟后的下次 GC。
	time.AfterFunc(5*time.Second, debug.FreeOSMemory)
}

func (a *app) show() {
	if a.win == nil {
		a.syncModel()
		a.openWindow()
	} else if !a.shows() {
		a.syncModel()
	}
	a.win.Show()
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.resize()
	a.win.Focus()
}

// syncModel 将应用内部快照同步到模型信号，供隐藏窗口重新显示或首次创建前批量追平状态。
func (a *app) syncModel() {
	a.model.View.Set(a.state.View)
	a.model.Mode.Set(a.state.Mode)
	a.model.Pinned.Set(a.state.Pinned)
	a.model.Language.Set(a.state.Language)
	a.model.Autostart.Set(a.state.Autostart)
	a.model.ElevationNotice.Set(a.state.ElevationNotice)
	a.model.StartupNotice.Set(a.state.StartupNotice)
	a.model.SettingsOpen.Set(a.state.SettingsOpen)
	a.model.Update.Set(a.state.Update)
}

func (a *app) setLanguage(lang string) {
	if err := i18n.Select(lang); err != nil {
		return
	}
	_ = settings.SaveLanguage(lang)
	a.state.Language = lang
	if a.shows() {
		a.model.Language.Set(lang)
	}
	if a.win != nil {
		a.win.SetTitle(i18n.AppName())
	}
	a.refreshStartup()
	a.present(a.session.Render())
	a.translateMenu()
}

func (a *app) elevate() {
	if a.opts.Elevate == nil {
		return
	}
	r := a.opts.Elevate()
	if r.Started {
		mygo.App.Quit()
		return
	}
	a.state.ElevationNotice = r.Message
	if a.shows() {
		a.model.ElevationNotice.Set(r.Message)
	}
	a.resize()
}

// refreshStartup 在非主线程读取开机自启状态，避免计划任务程序与文件系统操作阻塞界面。
func (a *app) refreshStartup() {
	go func() {
		status := autostart.ReadStatus()
		mygo.RunOnMain(func() { a.applyStartup(status) })
	}()
}

// setStartup 请求开启或关闭登录后开机自启。修改期间开关处于禁用状态；
// 若需替换其他安装位置的自启项，会先弹窗确认。
func (a *app) setStartup(on bool) {
	if a.startupBusy {
		return
	}
	a.startupBusy = true
	cur := a.state.Autostart
	cur.Enabled = false
	a.state.Autostart = cur
	if a.shows() {
		a.model.Autostart.Set(cur)
	}
	if a.menu != nil {
		a.menu.ItemByID("autostart").SetEnabled(false)
	}
	go func() {
		notice, done := autostart.Change(on, a.confirm)
		status := autostart.ReadStatus()
		mygo.RunOnMain(func() {
			a.startupBusy = false
			a.lastChange, a.lastDone = notice, done
			a.applyStartup(status)
		})
	}()
}

// confirm 在窗口可见时在其上方弹出是/否确认框。在执行修改的 goroutine 中调用。
func (a *app) confirm(title, question string) bool {
	var parent *mygo.Window
	mygo.RunOnMain(func() {
		if a.shows() {
			parent = a.win
		}
	})
	r, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        parent,
		Type:          mygo.MessageQuestion,
		Title:         title,
		Message:       question,
		Buttons:       []string{i18n.Get("是"), i18n.Get("否")},
		DefaultButton: 1,
		CancelButton:  1,
	})
	return err == nil && r.Button == 0
}

// applyStartup 更新自启开关状态与提示文案：优先显示持续存在的问题，
// 否则显示最近一次修改的结果。
func (a *app) applyStartup(s autostart.Status) {
	as := gui.Autostart{
		Checked: s.On,
		Enabled: !a.startupBusy,
		Tooltip: s.Tooltip,
	}
	msg, confirmed := s.Notice, false
	if msg == "" {
		msg, confirmed = a.lastChange, a.lastDone
	}
	sn := gui.StartupNotice{Text: msg, Confirmed: confirmed}
	a.state.Autostart = as
	a.state.StartupNotice = sn
	if a.shows() {
		a.model.Autostart.Set(as)
		a.model.StartupNotice.Set(sn)
	}
	if a.menu != nil {
		item := a.menu.ItemByID("autostart")
		item.SetChecked(as.Checked)
		item.SetEnabled(as.Enabled)
	}
	a.resize()
}

func (a *app) checkUpdate() {
	if a.updater == nil {
		return
	}
	if a.updater.State().Busy() {
		a.state.SettingsOpen = false
		if a.shows() {
			a.model.SettingsOpen.Set(false)
		}
		a.show()
	}
	a.updater.CheckManual()
}

func (a *app) onUpdateChange(s updater.State) {
	select {
	case <-a.done:
		return
	default:
	}
	mygo.RunOnMain(func() { a.applyUpdate(s) })
}

func (a *app) applyUpdate(s updater.State) {
	u := toGUIUpdate(s)
	a.state.Update = u
	if s.DialogOpen {
		a.state.SettingsOpen = false
	}
	if a.shows() {
		a.model.Update.Set(u)
		if s.DialogOpen {
			a.model.SettingsOpen.Set(false)
		}
	}
	a.syncUpdateMenu()
}

func (a *app) onManualUpdateResult(res updater.ManualResult) {
	select {
	case <-a.done:
		return
	default:
	}
	var visible bool
	mygo.RunOnMain(func() {
		visible = a.shows()
		if res.Outcome == updater.OutcomeAvailable {
			a.state.SettingsOpen = false
			a.state.Update.DialogOpen = true
			if visible {
				a.model.SettingsOpen.Set(false)
				a.model.Update.Set(a.state.Update)
			}
			a.show()
		}
	})
	if visible || res.Outcome == updater.OutcomeAvailable || res.Outcome == updater.OutcomeNone {
		return
	}
	go showUpdateDialog(res)
}

func showUpdateDialog(res updater.ManualResult) {
	switch res.Outcome {
	case updater.OutcomeUpToDate:
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Type:    mygo.MessageInfo,
			Title:   i18n.Get("已是最新版本"),
			Message: i18n.Format("当前已是最新版本（v{0}）。", res.CurrentVersion),
		})
	case updater.OutcomeError:
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Type:    mygo.MessageError,
			Title:   i18n.Get("检查更新"),
			Message: i18n.Format("检查更新失败：{0}", res.ErrorText),
		})
	}
}

func toGUIUpdate(s updater.State) gui.Update {
	return gui.Update{
		CurrentVersion: s.CurrentVersion,
		Phase:          toGUIUpdatePhase(s.Phase),
		HasBadge:       s.HasBadge,
		DialogOpen:     s.DialogOpen,
		LatestVersion:  s.LatestVersion,
		PublishedAt:    s.PublishedAt,
		Changelog:      s.Changelog,
		Progress:       s.Progress,
		ProgressText:   s.ProgressText,
		ErrorText:      s.ErrorText,
	}
}

func toGUIUpdatePhase(p updater.Phase) gui.UpdatePhase {
	switch p {
	case updater.PhaseChecking:
		return gui.UpdateChecking
	case updater.PhaseUpToDate:
		return gui.UpdateUpToDate
	case updater.PhaseAvailable:
		return gui.UpdateAvailable
	case updater.PhaseDownloading:
		return gui.UpdateDownloading
	case updater.PhaseVerifying:
		return gui.UpdateVerifying
	case updater.PhaseInstalling:
		return gui.UpdateInstalling
	case updater.PhaseError:
		return gui.UpdateError
	default:
		return gui.UpdateIdle
	}
}
