package gui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// figure 将读数拆分为排版分段：估算符号与单位以较小字号和较淡颜色对齐数字基线。
type figure struct {
	prefix, number, unit string
}

// splitFigure 解析 "≈ 19.39 W"、"−17.50 W"、"98%"、"N/A" 与 "--" 等读数文本。
func splitFigure(text string) figure {
	f := figure{number: text}
	if rest, ok := strings.CutPrefix(f.number, "≈ "); ok {
		f.prefix, f.number = "≈", rest
	}
	if i := strings.LastIndexByte(f.number, ' '); i > 0 {
		f.number, f.unit = f.number[:i], f.number[i+1:]
	} else if rest, ok := strings.CutSuffix(f.number, "%"); ok && rest != "" {
		f.number, f.unit = rest, "%"
	}
	return f
}

// figureText 按同一基线排版读数：主体数字使用指定字号、字体与颜色，
// 估算符号与单位使用常规体和小字号（unitSize），色彩更柔和。
func figureText[C s.ColorValue](text func() string, size, unitSize float32, font string, color C) ui.Element {
	fig := ui.NewMemo(func() figure { return splitFigure(text()) })
	gap := max(unitSize*0.3, 3)
	return ui.Row().Style(s.Align(s.Baseline), s.FontFeatures(tabular)).Children(func() {
		ui.Show(func() bool { return fig.Get().prefix != "" }, func() {
			ui.Text(func() string { return fig.Get().prefix }).Style(
				s.Font(textFont),
				s.FontSize(unitSize),
				s.TextColor(colors.ink3),
				s.SingleLine(true),
				s.Margin(0, gap, 0, 0),
			)
		})
		ui.Text(func() string { return fig.Get().number }).Style(
			s.Font(font),
			s.FontSize(size),
			s.LineHeight(1.15),
			s.TextColor(color),
			s.SingleLine(true),
		)
		ui.Show(func() bool { return fig.Get().unit != "" }, func() {
			ui.Text(func() string { return fig.Get().unit }).Style(
				s.Font(textFont),
				s.FontSize(unitSize),
				s.TextColor(colors.ink2),
				s.SingleLine(true),
				s.Margin(0, 0, 0, gap),
			)
		})
	})
}

// label 绘制一行常规字体的文本。
func label[V ui.StringValue, C s.ColorValue](text V, size float32, color C) ui.Element {
	return ui.Text(text).Style(s.Font(textFont), s.FontSize(size), s.TextColor(color), s.SingleLine(true))
}

// group 绘制 COUI 风格分组卡片：承载一组数据行，其连续圆角与外层面板保持同心。
func group() ui.Element {
	return ui.Column().Draw(shape(colors.group, groupRadius))
}

// iconButton 绘制无边框圆形图标按钮，仅在交互时显示背景高亮。
// on 为 true 时保持激活底色（如置顶按钮开启状态）；closeBtn 为 true 时悬停显示红色（遵循 Windows 关闭按钮惯例）。
func iconButton[V ui.StringValue, B ui.BoolValue](body string, name V, on B, closeBtn bool) ui.Element {
	const size = 30
	b := ui.ButtonBase().Style(
		s.Size(size, size),
		s.Radius(size/2),
		s.Justify(s.Center),
		s.Align(s.Center),
		s.TextColor(colors.ink2),
	).Label(name).Tooltip(name).FocusRing(false)
	if closeBtn {
		b.Style(
			s.Hover(s.Background(closeHover), s.TextColor(white)),
			s.Pressed(s.Background(closeHover.Alpha(0.8)), s.TextColor(white)),
		)
	} else {
		b.Checked(on).Style(
			s.Hover(s.Background(colors.hover), s.TextColor(colors.ink)),
			s.Pressed(s.Background(colors.press), s.TextColor(colors.ink)),
			s.Checked(s.Background(colors.track), s.TextColor(colors.ink)),
		)
	}
	b.Children(func() {
		ui.Icon(icon(body, 1.75)).Style(s.Size(16, 16))
	})
	return b
}

// hairline 绘制一条 1 个设备像素高的分隔细线。
func hairline() ui.Element {
	return ui.Column().Style(s.Height(1)).Draw(func(pt *ui.Painter, r ui.Rect) {
		h := 1 / pt.Scale()
		pt.Fill(ui.Rect{X: r.X, Y: r.Y + (r.H-h)/2, W: r.W, H: h}, colors.divider, 0)
	})
}
