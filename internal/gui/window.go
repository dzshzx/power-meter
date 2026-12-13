package gui

import (
	"strings"
	"sync"

	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Autostart 表示设置中的开机自启开关状态：是否开启、当前是否允许修改，以及禁用时的原因提示。
type Autostart struct {
	Checked bool
	Enabled bool
	Tooltip string
}

// Actions 定义窗口向外部发出的操作回调。app 负责执行并更新模型；nil 回调会被忽略。
type Actions struct {
	SetMode       func(meter.Mode)
	SetPinned     func(bool)
	Minimize      func()
	Close         func()
	SetAutostart  func(bool)
	SetLanguage   func(string)
	Elevate       func()
	CheckUpdate   func()
	StartUpdate   func()
	SkipUpdate    func()
	DismissUpdate func()
}

// Model 表示窗口渲染所需的完整数据，包括功率计视图与周边应用状态。
// 动态变更应通过 Set* 或 Sync 方法写入，以通知保留式视图树局部更新。
type Model struct {
	View     *meter.View
	Mode     meter.Mode
	Pinned   bool
	Elevated bool
	// Language 为已保存的语言偏好：i18n.System、Chinese 或 English。
	Language  string
	Autostart Autostart
	// ElevationNotice 说明窗口为何未以管理员权限运行；StartupNotice 报告开机自启状态。
	// 无内容时为空字符串；两者均显示在视图诊断信息之前。
	ElevationNotice string
	StartupNotice   string
	// StartupConfirmed 为 true 时，StartupNotice 表示自启更改已生效的确认提示，而非报错。
	StartupConfirmed bool
	Actions          Actions
	// SettingsOpen 控制设置浮层的显示与隐藏。
	SettingsOpen bool
	// Update 保存应用内自更新的展示状态。
	Update Update

	state *modelState
}

type startupNoticeState struct {
	text      string
	confirmed bool
}

type modelState struct {
	m               *Model
	view            *ui.Signal[*meter.View]
	mode            *ui.Signal[meter.Mode]
	pinned          *ui.Signal[bool]
	language        *ui.Signal[string]
	autostart       *ui.Signal[Autostart]
	elevationNotice *ui.Signal[string]
	startupNotice   *ui.Signal[startupNoticeState]
	settingsOpen    *ui.Signal[bool]
	update          *ui.Signal[Update]
}

func (m *Model) signals() *modelState {
	if m.state != nil {
		return m.state
	}
	st := &modelState{
		m:               m,
		view:            ui.NewSignal(m.View),
		mode:            ui.NewSignal(m.Mode),
		pinned:          ui.NewSignal(m.Pinned),
		language:        ui.NewSignal(m.Language),
		autostart:       ui.NewSignal(m.Autostart),
		elevationNotice: ui.NewSignal(m.ElevationNotice),
		startupNotice:   ui.NewSignal(startupNoticeState{text: m.StartupNotice, confirmed: m.StartupConfirmed}),
		settingsOpen:    ui.NewSignal(m.SettingsOpen),
		update:          ui.NewSignal(m.Update),
	}
	m.state = st
	return st
}

func (ms *modelState) tr(key string) func() string {
	return func() string {
		ms.language.Get()
		return i18n.Get(key)
	}
}

func (m *Model) SetView(v *meter.View) {
	m.View = v
	if m.state != nil {
		m.state.view.Set(v)
	}
}

func (m *Model) SetMode(mode meter.Mode) {
	m.Mode = mode
	if m.state != nil {
		m.state.mode.Set(mode)
	}
}

func (m *Model) SetPinned(on bool) {
	m.Pinned = on
	if m.state != nil {
		m.state.pinned.Set(on)
	}
}

func (m *Model) SetLanguage(lang string) {
	m.Language = lang
	if m.state != nil {
		m.state.language.Set(lang)
	}
}

func (m *Model) SetAutostart(a Autostart) {
	m.Autostart = a
	if m.state != nil {
		m.state.autostart.Set(a)
	}
}

func (m *Model) SetElevationNotice(msg string) {
	m.ElevationNotice = msg
	if m.state != nil {
		m.state.elevationNotice.Set(msg)
	}
}

func (m *Model) SetStartupNotice(msg string, confirmed bool) {
	m.StartupNotice = msg
	m.StartupConfirmed = confirmed
	if m.state != nil {
		m.state.startupNotice.Set(startupNoticeState{text: msg, confirmed: confirmed})
	}
}

func (m *Model) SetSettingsOpen(open bool) {
	m.SettingsOpen = open
	if m.state != nil {
		m.state.settingsOpen.Set(open)
	}
}

func (m *Model) SetUpdate(u Update) {
	m.Update = u
	if m.state != nil {
		m.state.update.Set(u)
	}
}

// Sync 将 Model 导出字段的最新快照同步到内部信号，供隐藏窗口重新显示时批量追平状态。
func (m *Model) Sync() {
	if m.state == nil {
		return
	}
	m.state.view.Set(m.View)
	m.state.mode.Set(m.Mode)
	m.state.pinned.Set(m.Pinned)
	m.state.language.Set(m.Language)
	m.state.autostart.Set(m.Autostart)
	m.state.elevationNotice.Set(m.ElevationNotice)
	m.state.startupNotice.Set(startupNoticeState{text: m.StartupNotice, confirmed: m.StartupConfirmed})
	m.state.settingsOpen.Set(m.SettingsOpen)
	m.state.update.Set(m.Update)
}

func noticeFor(elev, startup string, v *meter.View) string {
	var diag []string
	if v != nil {
		diag = v.Diagnostics
	}
	if elev == "" && startup == "" && len(diag) == 0 {
		return ""
	}
	var b strings.Builder
	add := func(line string) {
		if line == "" {
			return
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(i18n.Diagnostic(line))
	}
	add(elev)
	add(startup)
	for _, line := range diag {
		add(line)
	}
	return b.String()
}

// notice 汇总提示卡片的展示文本，每条消息占一行；返回空字符串时隐藏卡片。
func (m *Model) notice() string {
	return noticeFor(m.ElevationNotice, m.StartupNotice, m.View)
}

func confirmsOnlyFor(confirmed bool, elevNotice string, v *meter.View) bool {
	return confirmed && elevNotice == "" && (v == nil || len(v.Diagnostics) == 0)
}

// confirmsOnly 判断提示卡片是否仅包含开机自启生效确认（此时不显示警告图标）。
func (m *Model) confirmsOnly() bool {
	return confirmsOnlyFor(m.StartupConfirmed, m.ElevationNotice, m.View)
}

func offersElevationFor(elevated bool, elevNotice string, v *meter.View) bool {
	return !elevated && ((v != nil && v.ElevationHelps) || elevNotice != "")
}

// offersElevation 判断当前是否未提权且提权有助于获取平台功率等指标。
func (m *Model) offersElevation() bool {
	return offersElevationFor(m.Elevated, m.ElevationNotice, m.View)
}

// 固定区块高度：窗口高度由各固定区块与行间并排测算结果（heroLayout）直接算出，
// 不依赖布局完成后的二次测量。
const (
	noticeHeight       = 58 // 两行提示文本的高度
	noticeActionHeight = 24
	rowsCount          = 3
	stateHeight        = 20
	stateGap           = 16 // 供电状态与电池参数之间的最小间距
	statsHeight        = 20
	statsGap           = 8 // 趋势图时间轴标签与统计行之间的间距
)

// heroLayout 记录主卡片内两对信息在当前卡片宽度下是否能并排显示（英文文案通常更长）。
type heroLayout struct {
	// stackBattery 为 true 时将电池参数换到供电状态下方显示。
	stackBattery bool
	// stackStats 为 true 时将统计数值换到各自标题下方显示。
	stackStats bool
}

// heroWidth 为主卡片内部可用宽度。
const heroWidth = panelWidth - 2*inset - 2*groupPadding

func layoutFor(v *meter.View) heroLayout {
	ensureFonts()
	supplyW := 14 + 6 + textWidth(v.Supply.Text, textFont, captionSize)
	batteryW := textWidth(batteryLine(v), textFont, captionSize)
	half := float32(heroWidth-16) / 2
	stat := func(caption, value string) float32 {
		f := splitFigure(value)
		return textWidth(caption, textFont, captionSize) + 8 + textWidth(f.prefix, textFont, captionSize) +
			textWidth(f.number, mediumFont, 15) + textWidth(f.unit, textFont, captionSize) + 8
	}
	return heroLayout{
		stackBattery: supplyW+stateGap+batteryW > heroWidth,
		stackStats:   stat(v.AverageCaption, v.AverageValue) > half || stat(v.PeakCaption, v.PeakValue) > half,
	}
}

type textWidthKey struct {
	text, family string
	size         float32
}

var textWidthCache struct {
	sync.Mutex
	m map[textWidthKey]float32
}

// textWidth 计算单行文本 text 在指定字体与字号下的排版宽度，带进程级有界缓存。
func textWidth(text, family string, size float32) float32 {
	if text == "" {
		return 0
	}
	key := textWidthKey{text: text, family: family, size: size}
	textWidthCache.Lock()
	if w, ok := textWidthCache.m[key]; ok {
		textWidthCache.Unlock()
		return w
	}
	textWidthCache.Unlock()

	var w float32
	for _, g := range ui.Shape(text, ui.Font{Family: family, Size: size, Features: tabular}) {
		w = max(w, g.X+g.Advance)
	}
	textWidthCache.Lock()
	if textWidthCache.m == nil {
		textWidthCache.m = make(map[textWidthKey]float32, 64)
	} else if len(textWidthCache.m) >= 256 {
		clear(textWidthCache.m)
	}
	textWidthCache.m[key] = w
	textWidthCache.Unlock()
	return w
}

func batteryLine(v *meter.View) string {
	return v.Voltage + " · " + v.Current + " · " + v.Percentage
}

// heroHeight 计算视图 v 对应的主卡片高度。
func heroHeight(v *meter.View) int {
	return heroHeightForLayout(layoutFor(v))
}

func heroHeightForLayout(l heroLayout) int {
	const headline = 51 // headSize 按 1.15 倍行高折算的高度
	h := 16 + 24 + 8 + headline + 4 + stateHeight + 14 + chartHeight + 10 + statsGap + statsHeight + 16
	if l.stackBattery {
		h += 18
	}
	if l.stackStats {
		h += 18
	}
	return h
}

// panelHeight 计算模型 m 对应的主面板高度（含条件显示的提示卡片）。
func panelHeight(m *Model) int {
	h := titleBar + heroHeight(m.View) + inset + rowsCount*rowHeight + footerHeight
	if m.notice() != "" {
		h += inset + noticeHeight
		if m.offersElevation() {
			h += noticeActionHeight
		}
	}
	return h
}

// Height 返回模型 m 对应的窗口内容高度（主面板高度加上下阴影预留空间）。
func Height(m *Model) int { return shadowTop + panelHeight(m) + shadowBottom }

// Width 为窗口内容宽度（主面板宽度加左右阴影预留空间）。
const Width = shadowSide + panelWidth + shadowSide

// Panel 返回主面板在窗口内的矩形区域（单位 DIP），即响应鼠标事件的区域；
// 其余阴影区域允许点击穿透。
func Panel(m *Model) (x, y, w, h int) {
	return shadowSide, shadowTop, panelWidth, panelHeight(m)
}

// Build 根据模型 m 构建保留式窗口视图树供 mygo 渲染。窗口背景透明，
// 由主面板自行绘制连续圆角、细边线与阴影；模型信号变化时自动局部更新界面。
func Build(m *Model) {
	ensureFonts()
	ui.Current().SetThemes(lightUITheme, darkUITheme)
	ms := m.signals()
	ui.OnCleanup(func() {
		if m.state == ms {
			m.state = nil
		}
	})
	ui.Watch(ms.settingsOpen.Get, func(open, _ bool) {
		m.SettingsOpen = open
	})
	noticeText := ui.NewMemo(func() string {
		ms.language.Get()
		return noticeFor(ms.elevationNotice.Get(), ms.startupNotice.Get().text, ms.view.Get())
	})
	offersElev := ui.NewMemo(func() bool {
		return offersElevationFor(ms.m.Elevated, ms.elevationNotice.Get(), ms.view.Get())
	})
	confirmsOnly := ui.NewMemo(func() bool {
		return confirmsOnlyFor(ms.startupNotice.Get().confirmed, ms.elevationNotice.Get(), ms.view.Get())
	})
	ui.Column().Style(
		s.Size(s.Fill, s.Fill),
		s.Background(s.Transparent),
		s.Padding(shadowTop, shadowSide, shadowBottom, shadowSide),
	).Children(func() {
		ui.Column().Style(
			s.Grow(1),
			s.Font(textFont),
			s.TextColor(colors.ink),
		).Draw(panelShape()).Children(func() {
			titleBarView(ms)
			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				ui.Column().Style(s.Padding(0, inset, 0, inset), s.Gap(inset)).Children(func() {
					hero(ms)
					rows(ms)
					ui.Show(func() bool { return noticeText.Get() != "" }, func() {
						notice(ms, noticeText, offersElev, confirmsOnly)
					})
				})
			})
			footer(ms)
		})
	})
	ui.Show(func() bool { return ms.update.Get().DialogOpen }, func() {
		updateDialog(ms)
	})
}

// panelShape 绘制主面板：带连续圆角的阴影、底色与细边线。
func panelShape() func(*ui.Painter, ui.Rect) {
	return func(pt *ui.Painter, r ui.Rect) {
		pt.Shadow(r, panelRadius, 0, 8, 22, 0, colors.shadow)
		outlined(colors.page, colors.border, panelRadius)(pt, r)
	}
}

func titleBarView(ms *modelState) {
	ui.Row().Style(
		s.Height(titleBar),
		s.Padding(0, 14, 0, 22),
		s.Align(s.Center),
		s.Gap(4),
	).DragWindow().Children(func() {
		ui.Text(func() string {
			ms.language.Get()
			return i18n.AppName()
		}).Style(
			s.Font(figureFont),
			s.FontSize(titleSize),
			s.TextColor(colors.ink),
			s.SingleLine(true),
			s.Margin(2*titleDrop, 0, 0, 0),
		)
		ui.Spacer()
		iconButton(iconPin, ms.tr("置顶"), ms.pinned, false).OnClick(func() {
			if fn := ms.m.Actions.SetPinned; fn != nil {
				fn(!ms.pinned.Peek())
			}
		})
		iconButton(iconMinus, ms.tr("最小化"), false, false).OnClick(func() {
			if fn := ms.m.Actions.Minimize; fn != nil {
				fn()
			}
		})
		iconButton(iconX, ms.tr("关闭"), false, true).OnClick(func() {
			if fn := ms.m.Actions.Close; fn != nil {
				fn()
			}
		})
	})
}

// tabs 绘制顶部口径切换标签（ColorOS 页面标签风格）：当前选中项用主文本色，
// 未选中项采用更淡的字体颜色，两者共用同一字重。
func tabs(ms *modelState) {
	selected := ui.NewSignal(int(ms.mode.Peek()))
	ui.Watch(ms.mode.Get, func(mode, _ meter.Mode) {
		selected.Set(int(mode))
	})
	parts := ui.SegmentedBase(selected)
	parts.Group.Style(s.Gap(16), s.Align(s.Center)).Label(ms.tr("功率显示口径")).OnChange(func() {
		next := meter.Mode(selected.Peek())
		selected.Set(int(ms.mode.Peek()))
		if fn := ms.m.Actions.SetMode; fn != nil {
			fn(next)
		}
	}).Children(func() {
		for _, key := range []string{"整机功率", "电池端"} {
			parts.Segment().Style(
				s.TextColor(colors.ink3),
				s.Hover(s.TextColor(colors.ink2)),
				s.Checked(s.TextColor(colors.ink)),
			).FocusRing(false).Children(func() {
				ui.Text(ms.tr(key)).Style(
					s.Font(mediumFont),
					s.FontSize(tabSize),
					s.SingleLine(true),
				)
			})
		}
	})
}

// hero 构建顶部主卡片：口径标签与当前功率边界说明、主读数、供电状态与电池参数、
// 30 分钟趋势图及其均值/峰值统计。
func hero(ms *modelState) {
	hm := ui.NewMemo(func() heroLayout {
		return layoutFor(ms.view.Get())
	})
	group().Style(
		s.Height(func() float32 { return float32(heroHeightForLayout(hm.Get())) }),
		s.Padding(16, groupPadding, 16, groupPadding),
	).Children(func() {
		ui.Row().Style(s.Height(24), s.Align(s.Center), s.Gap(12)).Children(func() {
			tabs(ms)
			ui.Spacer()
			label(func() string { return ms.view.Get().Title.Text }, captionSize, colors.ink2).Style(
				s.Shrink(1),
				s.Ellipsis("…"),
			).Tooltip(func() string { return ms.view.Get().Title.Tooltip })
		})
		ui.Column().Style(s.Margin(8, 0, 0, 0)).Children(func() {
			figureText(
				func() string { return ms.view.Get().Headline.Text },
				headSize, 18, figureFont,
				func() s.Color {
					v := ms.view.Get()
					return colors.tone(v.Headline.Tone, v.Accent)
				},
			).Tooltip(func() string { return ms.view.Get().Headline.Tooltip })
		})
		battery := func() ui.Element {
			return label(func() string { return batteryLine(ms.view.Get()) }, captionSize, colors.ink2).Style(
				s.FontFeatures(tabular),
			).Tooltip(func() string {
				v := ms.view.Get()
				ms.language.Get()
				return v.VoltageCaption + " · " + v.CurrentCaption + " · " + i18n.Get("电池电量")
			})
		}
		ui.Row().Style(
			s.Height(stateHeight),
			s.Margin(4, 0, 0, 0),
			s.Align(s.Center),
			s.Gap(stateGap/2),
		).Children(func() {
			supply(ms)
			ui.Spacer()
			ui.Show(func() bool { return !hm.Get().stackBattery }, func() {
				battery()
			})
		})
		ui.Show(func() bool { return hm.Get().stackBattery }, func() {
			battery().Style(s.Height(18), s.Margin(0, 0, 0, 20))
		})
		var chartBox ui.Element
		ui.Column().Ref(&chartBox).Style(
			s.Height(chartHeight),
			s.Margin(14, 0, 0, 0),
		).Tooltip(func() string { return ms.view.Get().Trend.Tooltip }).Draw(func(pt *ui.Painter, r ui.Rect) {
			view := ms.view.Peek().Trend
			chart{view: &view}.draw(pt, r)
		})
		ui.Effect(func() {
			ms.view.Get()
			chartBox.Repaint()
		})
		ui.Spacer()
		ui.Row().Style(s.Margin(statsGap, 0, 0, 0), s.Gap(16)).Children(func() {
			statistic(
				hm,
				func() string { return ms.view.Get().AverageCaption },
				func() string { return ms.view.Get().AverageValue },
				func() meter.Tone { return ms.view.Get().AverageTone },
				func() string { return ms.view.Get().AverageTooltip },
			)
			statistic(
				hm,
				func() string { return ms.view.Get().PeakCaption },
				func() string { return ms.view.Get().PeakValue },
				func() meter.Tone { return ms.view.Get().PeakTone },
				func() string { return ms.view.Get().PeakTooltip },
			)
		})
	})
}

// supply 绘制供电状态图标与文字：平时采用次级灰，仅传感器异常时显示红色。
func supply(ms *modelState) {
	color := func() s.Color {
		if ms.view.Get().Accent == power.AccentError {
			return colors.danger
		}
		return colors.ink2
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Shrink(1)).Tooltip(func() string {
		return ms.view.Get().Supply.Tooltip
	}).Children(func() {
		ui.Show(func() bool { return supplyIconBody(ms.view.Get().SupplyIcon) != "" }, func() {
			ui.Icon(func() *ui.SVG {
				return icon(supplyIconBody(ms.view.Get().SupplyIcon), 1.75)
			}).Style(s.Size(14, 14), s.TextColor(color))
		})
		label(func() string { return ms.view.Get().Supply.Text }, captionSize, color).Style(
			s.Shrink(1),
			s.Ellipsis("…"),
		)
	})
}

var statsStackStyle = s.Of(s.Direction(s.Vertical), s.Align(s.Start), s.Gap(2))

// statistic 绘制占半宽的统计项（标题与数值）：放得下时同行基线对齐，否则上下堆叠。
func statistic(hm *ui.Memo[heroLayout], caption, value func() string, tone func() meter.Tone, tooltip func() string) {
	ui.Row().Style(
		s.Grow(1),
		s.Basis(0),
		s.Align(s.Baseline),
		s.Gap(8),
		s.When(func() bool { return hm.Get().stackStats }, statsStackStyle),
	).Tooltip(tooltip).Children(func() {
		label(caption, captionSize, colors.ink2).Style(s.Ellipsis("…"))
		figureText(value, 15, captionSize, mediumFont, func() s.Color {
			return colors.tone(tone(), 0)
		})
	})
}

// rows 列出其余三项辅助功率读数，自动隐藏顶部主读数当前展示的那一项。
func rows(ms *modelState) {
	staticKeys := [3]string{"电池端净功率", "CPU 包功率", "平台功率"}
	dataRow := func(idx int, whole bool) {
		var name, tip func() string
		if whole {
			name = func() string { return ms.view.Get().WholeCaption }
			tip = func() string { return ms.view.Get().WholeCaptionTooltip }
		} else {
			name = ms.tr(staticKeys[idx])
			tip = func() string { return "" }
		}
		ui.Row().Style(s.Height(rowHeight-1), s.Align(s.Center), s.Gap(12)).Children(func() {
			label(name, bodySize, colors.ink).Style(s.Shrink(1), s.Ellipsis("…")).Tooltip(tip)
			ui.Spacer()
			figureText(
				func() string { return ms.view.Get().Rows[idx].Text },
				bodySize, captionSize, mediumFont,
				func() s.Color {
					v := ms.view.Get()
					return colors.tone(v.Rows[idx].Tone, v.Accent)
				},
			).Tooltip(func() string { return ms.view.Get().Rows[idx].Tooltip })
		})
	}
	group().Style(s.Padding(0, groupPadding, 0, groupPadding)).Children(func() {
		ui.Show(func() bool { return ms.mode.Get() == meter.WholeSystem }, func() {
			dataRow(meter.BatteryRow, false)
			hairline()
		})
		dataRow(meter.CPUPackageRow, false)
		hairline()
		dataRow(meter.PlatformRow, false)
		ui.Show(func() bool { return ms.mode.Get() == meter.Battery }, func() {
			hairline()
			dataRow(meter.WholeSystemRow, true)
		})
	})
}

// notice 绘制 COUI 风格提示卡片：说明缺失读数或自启受限的原因，并在有帮助时提供提权重启按钮。
func notice(ms *modelState, noticeText *ui.Memo[string], offersElev, confirmsOnly *ui.Memo[bool]) {
	group().Style(
		s.Height(func() float32 {
			if offersElev.Get() {
				return noticeHeight + noticeActionHeight
			}
			return noticeHeight
		}),
		s.Padding(10, groupPadding, 10, 16),
		s.Justify(s.Center),
		s.Gap(4),
	).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
			ui.Icon(func() *ui.SVG {
				if confirmsOnly.Get() {
					return icon(iconCircleCheck, 1.75)
				}
				return icon(iconTriangleAlert, 1.75)
			}).Style(
				s.Size(14, 14),
				s.TextColor(func() s.Color {
					if confirmsOnly.Get() {
						return colors.ink2
					}
					return colors.warn
				}),
				s.Margin(2, 0, 0, 0),
			)
			ui.Text(noticeText).Style(
				s.Font(textFont),
				s.FontSize(captionSize),
				s.LineHeight(1.5),
				s.TextColor(colors.ink2),
				s.MaxLines(2),
				s.Ellipsis("…"),
				s.Grow(1),
				s.Shrink(1),
			).Tooltip(noticeText)
		})
		ui.Show(offersElev.Get, func() {
			ui.ButtonBase().Style(
				s.Height(20),
				s.Margin(0, 0, 0, 22),
				s.AlignSelf(s.Start),
				s.TextColor(colors.accentText),
				s.Hover(s.TextColor(colors.accentText.Alpha(0.75))),
			).FocusRing(false).OnClick(func() {
				if fn := ms.m.Actions.Elevate; fn != nil {
					fn()
				}
			}).Children(func() {
				ui.Text(ms.tr("以管理员身份重新启动")).Style(
					s.Font(mediumFont),
					s.FontSize(captionSize),
					s.SingleLine(true),
				)
			})
		})
	})
}

func footer(ms *modelState) {
	ui.Row().Style(
		s.Height(footerHeight),
		s.Padding(0, 14, 0, 22),
		s.Align(s.Center),
		s.Gap(6),
	).Children(func() {
		ui.Show(func() bool { return ms.view.Get().Updated != "" }, func() {
			label(ms.tr("更新于"), captionSize, colors.ink3)
			label(func() string { return ms.view.Get().Updated }, captionSize, colors.ink3).Style(s.FontFeatures(tabular))
		})
		ui.Spacer()
		gear := iconButton(iconSettings, ms.tr("设置"), ms.settingsOpen, false).OnClick(func() {
			ms.settingsOpen.Set(!ms.settingsOpen.Peek())
		}).Children(func() {
			ui.Show(func() bool { return ms.update.Get().HasBadge }, func() {
				ui.Column().Style(
					s.Position(s.Absolute),
					s.Top(4),
					s.Right(4),
					s.Size(8, 8),
				).Draw(func(pt *ui.Painter, r ui.Rect) {
					pt.Fill(r, colors.page, 4)
					pt.Fill(ui.Rect{X: r.X + 1.5, Y: r.Y + 1.5, W: r.W - 3, H: r.H - 3}, colors.danger, 2.5)
				})
			})
		})
		settings(ms, gear)
	})
}
