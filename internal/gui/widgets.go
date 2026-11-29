package gui

import (
	"strings"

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
func figureText(c *ui.Context, p *palette, text string, size, unitSize float32, font string, color ui.Color) ui.Element {
	f := splitFigure(text)
	gap := max(unitSize*0.3, 3)
	return ui.Row(c).AlignItems(ui.Baseline).FontFeatures(tabular).Children(func() {
		if f.prefix != "" {
			ui.Text(c, f.prefix).Font(textFont).FontSize(unitSize).TextColor(p.ink3).SingleLine().Margin(0, gap, 0, 0)
		}
		ui.Text(c, f.number).Font(font).FontSize(size).LineHeight(1.15).TextColor(color).SingleLine()
		if f.unit != "" {
			ui.Text(c, f.unit).Font(textFont).FontSize(unitSize).TextColor(p.ink2).SingleLine().Margin(0, 0, 0, gap)
		}
	})
}

// label 绘制一行常规字体的文本。
func label(c *ui.Context, text string, size float32, color ui.Color) ui.Element {
	return ui.Text(c, text).Font(textFont).FontSize(size).TextColor(color).SingleLine()
}

// group 绘制 COUI 风格分组卡片：承载一组数据行，其连续圆角与外层面板保持同心。
func group(c *ui.Context, p *palette) ui.Element {
	return ui.Column(c).Draw(shape(p.group, groupRadius))
}

// iconButton 绘制无边框圆形图标按钮，仅在交互时显示背景高亮。
// on 为 true 时保持激活底色（如置顶按钮开启状态）；close 为 true 时悬停显示红色（遵循 Windows 关闭按钮惯例）。
func iconButton(c *ui.Context, p *palette, body string, name string, on, close bool) ui.Element {
	const size = 30
	b := ui.ButtonBase(c).Size(size, size).Radius(size / 2).Justify(ui.Center).AlignItems(ui.Center).
		Label(name).Tooltip(name).TextColor(p.ink2).FocusRing(false)
	switch {
	case close && b.Pressed():
		b.Background(withAlpha(closeHover, 0.8)).TextColor(white)
	case close && b.Hovered():
		b.Background(closeHover).TextColor(white)
	case b.Pressed():
		b.Background(p.press).TextColor(p.ink)
	case on:
		b.Background(p.track).TextColor(p.ink)
	case b.Hovered():
		b.Background(p.hover).TextColor(p.ink)
	}
	b.Children(func() {
		ui.Icon(c, icon(body, 1.75)).Size(16, 16)
	})
	return b
}

// hairline 绘制一条 1 个设备像素高的分隔细线。
func hairline(c *ui.Context, p *palette) ui.Element {
	return ui.Column(c).Height(1).Draw(func(pt *ui.Painter, r ui.Rect) {
		h := 1 / pt.Scale()
		pt.Fill(ui.Rect{X: r.X, Y: r.Y + (r.H-h)/2, W: r.W, H: h}, p.divider, 0)
	})
}
