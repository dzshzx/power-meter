package gui

import (
	"strings"

	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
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
}

// notice 汇总提示卡片的展示文本，每条消息占一行；返回空字符串时隐藏卡片。
func (m *Model) notice() string {
	var lines []string
	for _, line := range append([]string{m.ElevationNotice, m.StartupNotice}, m.View.Diagnostics...) {
		if line != "" {
			lines = append(lines, i18n.Diagnostic(line))
		}
	}
	return strings.Join(lines, "\n")
}

// confirmsOnly 判断提示卡片是否仅包含开机自启生效确认（此时不显示警告图标）。
func (m *Model) confirmsOnly() bool {
	return m.StartupConfirmed && m.ElevationNotice == "" && len(m.View.Diagnostics) == 0
}

// offersElevation 判断当前是否未提权且提权有助于获取平台功率等指标。
func (m *Model) offersElevation() bool {
	return !m.Elevated && (m.View.ElevationHelps || m.ElevationNotice != "")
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

// textWidth 计算单行文本 s 在指定字体与字号下的排版宽度。
func textWidth(s, family string, size float32) float32 {
	var w float32
	for _, g := range ui.Shape(s, ui.Font{Family: family, Size: size, Features: tabular}) {
		w = max(w, g.X+g.Advance)
	}
	return w
}

func batteryLine(v *meter.View) string {
	return strings.Join([]string{v.Voltage, v.Current, v.Percentage}, " · ")
}

// heroHeight 计算视图 v 对应的主卡片高度。
func heroHeight(v *meter.View) int {
	l := layoutFor(v)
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

// Build 根据模型 m 构建窗口视图树供 mygo 渲染。窗口背景透明，由主面板自行绘制
// 连续圆角、细边线与阴影。
func Build(c *ui.Context, m *Model) {
	ensureFonts()
	p := paletteFor(c.Theme().Dark)
	t := *c.Theme()
	t.Background, t.Text, t.TextMuted, t.Accent, t.Font = ui.Transparent, p.ink, p.ink2, p.accent, textFont
	t.Inverse, t.InverseText = p.popup, p.ink
	c.SetTheme(&t)
	ui.Column(c).Fill().Background(ui.Transparent).Padding(shadowTop, shadowSide, shadowBottom, shadowSide).Children(func() {
		ui.Column(c).Grow(1).Draw(panelShape(p)).Font(textFont).TextColor(p.ink).Children(func() {
			titleBarView(c, p, m)
			ui.Scroll(c.Key("page")).Grow(1).Children(func() {
				ui.Column(c).Padding(0, inset, 0, inset).Gap(inset).Children(func() {
					hero(c, p, m)
					rows(c, p, m)
					if text := m.notice(); text != "" {
						notice(c, p, m, text)
					}
				})
			})
			footer(c, p, m)
		})
	})
	if m.Update.DialogOpen {
		updateDialog(c, p, m)
	}
}

// panelShape 绘制主面板：带连续圆角的阴影、底色与细边线。
func panelShape(p *palette) func(*ui.Painter, ui.Rect) {
	return func(pt *ui.Painter, r ui.Rect) {
		pt.Shadow(r, panelRadius, 0, 8, 22, 0, p.shadow)
		outlined(p.page, p.border, panelRadius)(pt, r)
	}
}

func titleBarView(c *ui.Context, p *palette, m *Model) {
	ui.Row(c).Height(titleBar).Padding(0, 14, 0, 22).AlignItems(ui.Center).Gap(4).DragWindow().Children(func() {
		ui.Text(c, i18n.AppName()).Font(figureFont).FontSize(titleSize).TextColor(p.ink).SingleLine().
			Margin(2*titleDrop, 0, 0, 0)
		ui.Spacer(c)
		pin := iconButton(c, p, iconPin, i18n.Get("置顶"), m.Pinned, false).Checked(m.Pinned)
		if pin.Clicked() && m.Actions.SetPinned != nil {
			m.Actions.SetPinned(!m.Pinned)
		}
		if iconButton(c, p, iconMinus, i18n.Get("最小化"), false, false).Clicked() && m.Actions.Minimize != nil {
			m.Actions.Minimize()
		}
		if iconButton(c, p, iconX, i18n.Get("关闭"), false, true).Clicked() && m.Actions.Close != nil {
			m.Actions.Close()
		}
	})
}

// tabs 绘制顶部口径切换标签（ColorOS 页面标签风格）：当前选中项用主文本色，
// 未选中项采用更淡的字体颜色，两者共用同一字重。
func tabs(c *ui.Context, p *palette, m *Model) {
	selected := int(m.Mode)
	parts := ui.SegmentedBase(c.Key("mode"), &selected, 2)
	parts.Track.Gap(16).AlignItems(ui.Center).Label(i18n.Get("功率显示口径")).Children(func() {
		for i, key := range []string{"整机功率", "电池端"} {
			tab := parts.Segment(i).FocusRing(false)
			color := p.ink3
			switch {
			case i == selected:
				color = p.ink
			case tab.Hovered():
				color = p.ink2
			}
			tab.Children(func() {
				ui.Text(c, i18n.Get(key)).Font(mediumFont).FontSize(tabSize).TextColor(color).SingleLine()
			})
		}
	})
	if next := meter.Mode(selected); next != m.Mode && m.Actions.SetMode != nil {
		m.Actions.SetMode(next)
	}
}

// hero 构建顶部主卡片：口径标签与当前功率边界说明、主读数、供电状态与电池参数、
// 30 分钟趋势图及其均值/峰值统计。
func hero(c *ui.Context, p *palette, m *Model) {
	v := m.View
	l := layoutFor(v)
	group(c, p).Height(float32(heroHeight(v))).Padding(16, groupPadding, 16, groupPadding).Children(func() {
		ui.Row(c).Height(24).AlignItems(ui.Center).Gap(12).Children(func() {
			tabs(c, p, m)
			ui.Spacer(c)
			label(c, v.Title.Text, captionSize, p.ink2).Shrink(1).Ellipsis("…").Tooltip(v.Title.Tooltip)
		})
		ui.Column(c).Margin(8, 0, 0, 0).Children(func() {
			figureText(c, p, v.Headline.Text, headSize, 18, figureFont, p.tone(v.Headline.Tone, v.Accent)).
				Tooltip(v.Headline.Tooltip)
		})
		battery := func() ui.Element {
			return label(c, batteryLine(v), captionSize, p.ink2).FontFeatures(tabular).
				Tooltip(v.VoltageCaption + " · " + v.CurrentCaption + " · " + i18n.Get("电池电量"))
		}
		ui.Row(c).Height(stateHeight).Margin(4, 0, 0, 0).AlignItems(ui.Center).Gap(stateGap / 2).Children(func() {
			supply(c, p, v)
			ui.Spacer(c)
			if !l.stackBattery {
				battery()
			}
		})
		if l.stackBattery {
			battery().Height(18).Margin(0, 0, 0, 20)
		}
		view := v.Trend
		ui.Column(c).Height(chartHeight).Margin(14, 0, 0, 0).Tooltip(view.Tooltip).
			Draw(chart{p: p, view: &view}.draw)
		ui.Spacer(c)
		ui.Row(c).Margin(statsGap, 0, 0, 0).Gap(16).Children(func() {
			statistic(c, p, v.AverageCaption, v.AverageValue, v.AverageTone, v.AverageTooltip, l.stackStats)
			statistic(c, p, v.PeakCaption, v.PeakValue, v.PeakTone, v.PeakTooltip, l.stackStats)
		})
	})
}

// supply 绘制供电状态图标与文字：平时采用次级灰，仅传感器异常时显示红色。
func supply(c *ui.Context, p *palette, v *meter.View) {
	color := p.ink2
	if v.Accent == power.AccentError {
		color = p.danger
	}
	ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(1).Tooltip(v.Supply.Tooltip).Children(func() {
		if body := supplyIconBody(v.SupplyIcon); body != "" {
			ui.Icon(c, icon(body, 1.75)).Size(14, 14).TextColor(color)
		}
		label(c, v.Supply.Text, captionSize, color).Shrink(1).Ellipsis("…")
	})
}

// statistic 绘制占半宽的统计项（标题与数值）：放得下时同行基线对齐，否则上下堆叠。
func statistic(c *ui.Context, p *palette, caption, value string, tone meter.Tone, tooltip string, stacked bool) {
	var box ui.Element
	if stacked {
		box = ui.Column(c).AlignItems(ui.Start).Gap(2)
	} else {
		box = ui.Row(c).AlignItems(ui.Baseline).Gap(8)
	}
	box.Grow(1).Basis(0).Tooltip(tooltip).Children(func() {
		label(c, caption, captionSize, p.ink2).Ellipsis("…")
		figureText(c, p, value, 15, captionSize, mediumFont, p.tone(tone, 0))
	})
}

// rows 列出其余三项辅助功率读数，自动隐藏顶部主读数当前展示的那一项。
func rows(c *ui.Context, p *palette, m *Model) {
	v := m.View
	names := [4]string{i18n.Get("电池端净功率"), i18n.Get("CPU 包功率"), i18n.Get("平台功率"), v.WholeCaption}
	tips := [4]string{"", "", "", v.WholeCaptionTooltip}
	hidden := meter.WholeSystemRow
	if m.Mode == meter.Battery {
		hidden = meter.BatteryRow
	}
	group(c, p).Padding(0, groupPadding, 0, groupPadding).Children(func() {
		first := true
		for i, row := range v.Rows {
			if i == hidden {
				continue
			}
			if !first {
				hairline(c, p)
			}
			first = false
			ui.Row(c).Height(rowHeight - 1).AlignItems(ui.Center).Gap(12).Children(func() {
				label(c, names[i], bodySize, p.ink).Shrink(1).Ellipsis("…").Tooltip(tips[i])
				ui.Spacer(c)
				figureText(c, p, row.Text, bodySize, captionSize, mediumFont, p.tone(row.Tone, v.Accent)).Tooltip(row.Tooltip)
			})
		}
	})
}

// notice 绘制 COUI 风格提示卡片：说明缺失读数或自启受限的原因，并在有帮助时提供提权重启按钮。
func notice(c *ui.Context, p *palette, m *Model, text string) {
	h := float32(noticeHeight)
	if m.offersElevation() {
		h += noticeActionHeight
	}
	glyph, tone := iconTriangleAlert, p.warn
	if m.confirmsOnly() {
		glyph, tone = iconCircleCheck, p.ink2
	}
	group(c, p).Height(h).Padding(10, groupPadding, 10, 16).Justify(ui.Center).Gap(4).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, icon(glyph, 1.75)).Size(14, 14).TextColor(tone).Margin(2, 0, 0, 0)
			ui.Text(c, text).Font(textFont).FontSize(captionSize).LineHeight(1.5).TextColor(p.ink2).MaxLines(2).
				Ellipsis("…").Grow(1).Shrink(1).Tooltip(text)
		})
		if m.offersElevation() {
			link := ui.ButtonBase(c).Height(20).Margin(0, 0, 0, 22).AlignSelf(ui.Start).TextColor(p.accentText).FocusRing(false)
			if link.Hovered() {
				link.TextColor(withAlpha(p.accentText, 0.75))
			}
			link.Children(func() {
				ui.Text(c, i18n.Get("以管理员身份重新启动")).Font(mediumFont).FontSize(captionSize).SingleLine()
			})
			if link.Clicked() && m.Actions.Elevate != nil {
				m.Actions.Elevate()
			}
		}
	})
}

func footer(c *ui.Context, p *palette, m *Model) {
	ui.Row(c).Height(footerHeight).Padding(0, 14, 0, 22).AlignItems(ui.Center).Gap(6).Children(func() {
		if m.View.Updated != "" {
			label(c, i18n.Get("更新于"), captionSize, p.ink3)
			label(c, m.View.Updated, captionSize, p.ink3).FontFeatures(tabular)
		}
		ui.Spacer(c)
		gear := iconButton(c, p, iconSettings, i18n.Get("设置"), m.SettingsOpen, false)
		if m.Update.HasBadge {
			gear.Children(func() {
				ui.Column(c).Absolute().Top(4).Right(4).Size(8, 8).Draw(func(pt *ui.Painter, r ui.Rect) {
					pt.Fill(r, p.page, 4)
					pt.Fill(ui.Rect{X: r.X + 1.5, Y: r.Y + 1.5, W: r.W - 3, H: r.H - 3}, p.danger, 2.5)
				})
			})
		}
		if gear.Clicked() {
			m.SettingsOpen = !m.SettingsOpen
		}
		settings(c, p, m, gear)
	})
}
