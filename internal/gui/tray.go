package gui

import (
	"bytes"
	"image"
	"image/png"
	"sync"

	"github.com/dzshzx/power-meter/internal/fonts"
	"github.com/dzshzx/power-meter/internal/power"
	"github.com/egoist/mygo/ui"
)

// TrayIconSize 为托盘图标边长（像素）；Windows 会将其缩放到通知区域尺寸。
const TrayIconSize = 64

// TrayIcon 绘制托盘图标：在对应供电状态底色的圆角磁贴上绘制白色功率数字。
func TrayIcon(glyph string, accent power.Accent) []byte {
	ensureFonts()
	p := &trayPainter
	p.Lock()
	defer p.Unlock()
	p.image = trayImage{glyph: glyph, tile: trayTile(accent)}
	if p.tester == nil {
		p.tester = ui.NewTester(p.image.view, TrayIconSize, TrayIconSize)
	}
	p.tester.Frame()
	return encode(p.tester.Image())
}

// trayPainter 复用进程级单个渲染器持续绘制每一帧托盘图标：读取 Psys 时托盘图标每秒
// 都会刷新，复用单个渲染器可避免每次重绘反复创建和回收画布与文本系统（内存回归测试见
// internal/gui/tray_windows_test.go，历史背景见 egoist/mygo#1902）。
var trayPainter struct {
	sync.Mutex
	tester *ui.Tester
	image  trayImage
}

// trayImage 表示单张托盘图标要绘制的内容。
type trayImage struct {
	glyph string
	tile  ui.Color
}

func (m *trayImage) view(c *ui.Context) {
	transparent(c)
	ui.Column(c).Fill().Background(ui.Transparent).Draw(func(pt *ui.Painter, r ui.Rect) {
		drawTrayIcon(pt, r, m.glyph, m.tile)
	})
}

// AppIcon 按指定像素尺寸绘制应用标志，用于窗口标题栏、安装程序及首帧读数前的托盘图标。
func AppIcon(size int) []byte {
	return encode(ui.Render(func(c *ui.Context) {
		transparent(c)
		ui.Column(c).Fill().Background(ui.Transparent).Draw(func(pt *ui.Painter, r ui.Rect) {
			drawAppMark(pt, r)
		})
	}, size, size, 1))
}

func drawTrayIcon(pt *ui.Painter, r ui.Rect, glyph string, tile ui.Color) {
	inset := r.W * 3 / 64
	box := ui.Rect{X: r.X + inset, Y: r.Y + inset, W: r.W - 2*inset, H: r.H - 2*inset}
	pt.Fill(box, tile, r.W*15/64)
	size := r.W * 34 / 64
	if len([]rune(glyph)) > 2 {
		size = r.W * 26 / 64
	}
	s := ui.Span{Text: glyph, Font: figureFont, Size: size, Color: white}
	w, h := pt.MeasureText(0, s)
	pt.RichText(r.X+(r.W-w)/2, r.Y+(r.H-h)/2+r.H/64, 0, s)
}

// drawAppMark 绘制应用标志：绿色圆角底块配白色电池图标。
func drawAppMark(pt *ui.Painter, r ui.Rect) {
	inset := r.W / 32
	box := ui.Rect{X: r.X + inset, Y: r.Y + inset, W: r.W - 2*inset, H: r.H - 2*inset}
	pt.Fill(box, appTile, box.W*14/60)
	glyph := box.W * 0.72
	pt.Icon(icon(iconBatteryMedium, 2), ui.Rect{X: r.X + (r.W-glyph)/2, Y: r.Y + (r.H-glyph)/2, W: glyph, H: glyph}, white)
}

// ensureFonts 在首次绘制前注册 MiSans 字体；若失败则回退到系统字体。
func ensureFonts() { _ = fonts.Register() }

// transparent 将窗口背景设为透明，使图标四角透出底层背景。
func transparent(c *ui.Context) {
	t := *c.Theme()
	t.Background = ui.Transparent
	c.SetTheme(&t)
}

func encode(img *image.RGBA) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}
