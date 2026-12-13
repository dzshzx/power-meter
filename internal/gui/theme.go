// Package gui 使用 mygo 原生界面库绘制功率计主窗口、设置浮层与托盘图标，
// 风格参照 Miuix（HyperOS）：浅色白灰底配纯白卡片、深色纯黑底配深灰卡片，
// 连续圆角与 MiSans 字体搭配 HyperOS 蓝强调色，仅在提示警告时使用琥珀色、
// 传感器出错或更新红点时使用红色。本包只负责按 meter.View 的指示绘制，
// 显示规则均定义在 meter 包中；所有几何尺寸均以 DIP 为单位，由 mygo 按窗口
// DPI 自动缩放。
package gui

import (
	"github.com/dzshzx/power-meter/internal/fonts"
	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// palette 保存单套外观主题的配色方案；窗口会跟随系统浅色或深色模式切换。
type palette struct {
	dark       bool
	page       s.Color // 底层主面板背景色（Miuix surface）
	group      s.Color // 圆角分组卡片背景色（Miuix surfaceContainer）
	popup      s.Color // 面板上方的弹出浮层与弹窗背景色（Miuix surfaceContainer）
	insetBlock s.Color // 弹窗内嵌文本块底色
	border     s.Color // 面板外框描边色
	ink        s.Color // 主文本色（Miuix onSurface）
	inkSoft    s.Color // 估算主读数文本色（Miuix onSurfaceSecondary）
	ink2       s.Color // 说明文字、单位与辅助数值色（Miuix onSurfaceVariantSummary）
	ink3       s.Color // 占位符与坐标轴标签色（Miuix onSurfaceContainerVariant）
	faint      s.Color // 趋势图水平刻度线颜色
	divider    s.Color // 分隔细线（Miuix dividerLine）
	hover      s.Color
	press      s.Color
	accent     s.Color // 主题蓝填充（Miuix primary）
	accentText s.Color // 主题蓝文字（Miuix onTertiaryContainer）
	accentSoft s.Color // 主题蓝淡底容器（Miuix tertiaryContainer）
	warn       s.Color // 提示卡片警告图标色
	danger     s.Color // 异常警示与更新红点色（Miuix error）
	track      s.Color // 分段控件轨道底色
	indicator  s.Color // 分段控件当前选中项底色
	switchOff  s.Color // 开关关闭轨道色（Miuix secondary）
	button     s.Color // 次级按钮填充色（Miuix secondaryVariant）
	shadow     s.Color
}

func argb(v uint32) s.Color {
	return s.RGBA(uint8(v>>16), uint8(v>>8), uint8(v), float32(uint8(v>>24))/255)
}

var lightPalette = palette{
	page:       argb(0xFFF7F7F7),
	group:      argb(0xFFFFFFFF),
	popup:      argb(0xFFFFFFFF),
	insetBlock: argb(0xFFF7F7F7),
	border:     argb(0x14000000),
	ink:        argb(0xFF000000),
	inkSoft:    argb(0xCC000000),
	ink2:       argb(0x99000000),
	ink3:       argb(0xFF959595),
	faint:      argb(0x12000000),
	divider:    argb(0xFFE0E0E0),
	hover:      argb(0x0A000000),
	press:      argb(0x14000000),
	accent:     argb(0xFF3482FF),
	accentText: argb(0xFF3482FF),
	accentSoft: argb(0xFFEAF2FF),
	warn:       argb(0xFFD98E04),
	danger:     argb(0xFFE94634),
	track:      argb(0xFFF0F0F0),
	indicator:  argb(0xFFFFFFFF),
	switchOff:  argb(0xFFE6E6E6),
	button:     argb(0xFFF0F0F0),
	shadow:     argb(0x24000000),
}

var darkPalette = palette{
	dark:       true,
	page:       argb(0xFF000000),
	group:      argb(0xFF242424),
	popup:      argb(0xFF242424),
	insetBlock: argb(0xFF1A1A1A),
	border:     argb(0x1FFFFFFF),
	ink:        argb(0xFFF2F2F2),
	inkSoft:    argb(0xCCFFFFFF),
	ink2:       argb(0x80FFFFFF),
	ink3:       argb(0xFF737373),
	faint:      argb(0x14FFFFFF),
	divider:    argb(0xFF393939),
	hover:      argb(0x10FFFFFF),
	press:      argb(0x1CFFFFFF),
	accent:     argb(0xFF277AF7),
	accentText: argb(0xFF4788FF),
	accentSoft: argb(0xFF2B3B54),
	warn:       argb(0xFFF2B33D),
	danger:     argb(0xFFF12522),
	track:      argb(0xFF2D2D2D),
	indicator:  argb(0xFF434343),
	switchOff:  argb(0xFF505050),
	button:     argb(0xFF434343),
	shadow:     argb(0x99000000),
}

func paletteFor(dark bool) *palette {
	if dark {
		return &darkPalette
	}
	return &lightPalette
}

func adaptivePalette(light, dark palette) palette {
	ld := s.LightDark
	return palette{
		page:       ld(light.page, dark.page),
		group:      ld(light.group, dark.group),
		popup:      ld(light.popup, dark.popup),
		insetBlock: ld(light.insetBlock, dark.insetBlock),
		border:     ld(light.border, dark.border),
		ink:        ld(light.ink, dark.ink),
		inkSoft:    ld(light.inkSoft, dark.inkSoft),
		ink2:       ld(light.ink2, dark.ink2),
		ink3:       ld(light.ink3, dark.ink3),
		faint:      ld(light.faint, dark.faint),
		divider:    ld(light.divider, dark.divider),
		hover:      ld(light.hover, dark.hover),
		press:      ld(light.press, dark.press),
		accent:     ld(light.accent, dark.accent),
		accentText: ld(light.accentText, dark.accentText),
		accentSoft: ld(light.accentSoft, dark.accentSoft),
		warn:       ld(light.warn, dark.warn),
		danger:     ld(light.danger, dark.danger),
		track:      ld(light.track, dark.track),
		indicator:  ld(light.indicator, dark.indicator),
		switchOff:  ld(light.switchOff, dark.switchOff),
		button:     ld(light.button, dark.button),
		shadow:     ld(light.shadow, dark.shadow),
	}
}

// colors 为自适应浅深色外观的语义调色板，供保留式样式属性与绘制回调使用。
var colors = adaptivePalette(lightPalette, darkPalette)

func uiTheme(base *ui.Theme, p palette) *ui.Theme {
	t := *base
	t.Dark = p.dark
	t.Background = s.Transparent
	t.Surface = p.group
	t.SurfaceHover = p.hover
	t.SurfacePressed = p.press
	t.Border = p.border
	t.Text = p.ink
	t.TextMuted = p.ink2
	t.Accent = p.accent
	t.AccentText = white
	t.Danger = p.danger
	t.Warning = p.warn
	t.Inverse = p.popup
	t.InverseText = p.ink
	t.Focus = p.accent.Alpha(0.55)
	t.Font = textFont
	t.FontSize = bodySize
	return &t
}

var (
	lightUITheme = uiTheme(ui.LightTheme(), lightPalette)
	darkUITheme  = uiTheme(ui.DarkTheme(), darkPalette)
)

// 托盘磁贴采用深色实底，确保在深浅两种任务栏下 16 px 白色数字均清晰可读，一眼可辨供电状态。
var (
	trayCharging    = argb(0xFF059669)
	trayDischarging = argb(0xFFD97706)
	trayNeutral     = argb(0xFF6B7280)
	appTile         = argb(0xFF059669)
	closeHover      = argb(0xFFC42B1C)
	white           = argb(0xFFFFFFFF)
)

// 字体配置：三种字重的 MiSans（未注册时回退到微软雅黑 UI），
// 对每秒刷新的数值启用等宽数字特性（tnum）。
const (
	textFont   = fonts.Regular + ", Microsoft YaHei UI, Segoe UI"
	mediumFont = fonts.Medium + ", Microsoft YaHei UI, Segoe UI"
	figureFont = fonts.Semibold + ", Microsoft YaHei UI, Segoe UI"
	tabular    = "tnum"
)

// 布局度量。窗口由主面板及其周围预留的阴影空间组成。所有圆角均采用连续圆角（见 squircle），
// 嵌套圆角保持同心：内嵌卡片的圆角半径等于面板圆角减去内边距。
const (
	panelWidth   = 360
	panelRadius  = 28
	shadowSide   = 16
	shadowTop    = 10
	shadowBottom = 24
	inset        = 12 // 面板边缘到卡片的边距，以及卡片之间的间距
	groupRadius  = 16 // Miuix 分组卡片标准圆角（16 DIP）
	dialogRadius = 24 // Miuix 对话框标准连续圆角（24 DIP）
	buttonRadius = 14 // Miuix 实心按钮标准圆角（14 DIP）
	groupPadding = 18
	titleBar     = 48
	footerHeight = titleBar // 页脚高度与标题栏对称
	// titleDrop 将标题微调下移：Semibold 字重的中文标题若按行框垂直居中，
	// 视觉上会比旁边的细线条图标按钮偏高。
	titleDrop   = 1.5
	rowHeight   = 46
	chartHeight = 96

	captionSize = 12
	bodySize    = 14
	tabSize     = 15
	titleSize   = 16
	headSize    = 44
	axisSize    = 11
)

// tone 根据读数语义与高亮状态返回文字颜色：常规主色、估算主读数的浅一档主色、
// 辅助信息的次级灰、无数据时的浅灰，以及传感器错误时的红色。
func (p *palette) tone(t meter.Tone, a power.Accent) s.Color {
	switch t {
	case meter.ToneMuted:
		return p.ink2
	case meter.ToneUnavailable:
		return p.ink3
	case meter.ToneNumericMuted:
		return p.inkSoft
	case meter.ToneAccent:
		if a == power.AccentError {
			return p.danger
		}
	}
	return p.ink
}

// trayTile 返回供电状态对应的托盘磁贴底色。
func trayTile(a power.Accent) s.Color {
	switch a {
	case power.AccentCharging:
		return trayCharging
	case power.AccentDischarging:
		return trayDischarging
	default:
		return trayNeutral
	}
}
