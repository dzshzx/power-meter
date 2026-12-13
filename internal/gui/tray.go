package gui

import (
	"bytes"
	"image"
	"image/png"
	"sync"

	"github.com/dzshzx/power-meter/internal/fonts"
	"github.com/dzshzx/power-meter/internal/power"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TrayIconSize 为托盘图标边长（像素）；Windows 会将其缩放到通知区域尺寸。
const TrayIconSize = 64

// TrayIcon 绘制托盘图标：在对应供电状态底色的圆角磁贴上绘制白色功率数字。
// 内部复用 mygo 渲染器，仅限主线程（或非并发窗口运行期间）调用。
func TrayIcon(glyph string, accent power.Accent) []byte {
	ensureFonts()
	p := &trayPainter
	p.Lock()
	defer p.Unlock()
	p.image = trayImage{glyph: glyph, tile: trayTile(accent)}
	if p.tester == nil {
		p.tester = ui.NewTester(func() {
			trayCanvas(func(pt *ui.Painter, r ui.Rect) {
				drawTrayIcon(pt, r, p.image.glyph, p.image.tile)
			}).Ref(&p.box)
		}, TrayIconSize, TrayIconSize)
	} else {
		p.box.Repaint()
		p.tester.Frame()
	}
	return encode(p.tester.Image())
}

// trayPainter 复用进程级单个渲染器持续绘制每一帧托盘图标：读取 Psys 时托盘图标每秒
// 都会刷新，复用单个渲染器可避免每次重绘反复创建和回收画布与文本系统（内存回归测试见
// internal/gui/tray_windows_test.go，历史背景见 egoist/mygo#1902）。
var trayPainter struct {
	sync.Mutex
	tester *ui.Tester
	box    ui.Element
	image  trayImage
}

// trayImage 表示单张托盘图标要绘制的内容。
type trayImage struct {
	glyph string
	tile  s.Color
}

func (m trayImage) view() {
	trayCanvas(func(pt *ui.Painter, r ui.Rect) {
		drawTrayIcon(pt, r, m.glyph, m.tile)
	})
}

func trayCanvas(draw func(*ui.Painter, ui.Rect)) ui.Element {
	ui.Current().SetTheme(transparentTheme)
	return ui.Column().Style(s.Size(s.Fill, s.Fill), s.Background(s.Transparent)).Draw(draw)
}

// AppIcon 按指定像素尺寸绘制应用标志，用于窗口标题栏、安装程序及首帧读数前的托盘图标。
func AppIcon(size int) []byte {
	return encode(ui.Render(func() {
		trayCanvas(drawAppMark)
	}, size, size, 1))
}

var (
	trayGlyphStyle        = s.Of(s.Font(figureFont), s.FontSize(TrayIconSize*34/64))
	trayGlyphCompactStyle = s.Of(s.Font(figureFont), s.FontSize(TrayIconSize*26/64))
)

func drawTrayIcon(pt *ui.Painter, r ui.Rect, glyph string, tile s.Color) {
	inset := r.W * 3 / 64
	box := ui.Rect{X: r.X + inset, Y: r.Y + inset, W: r.W - 2*inset, H: r.H - 2*inset}
	pt.Fill(box, tile, r.W*15/64)
	compact := len([]rune(glyph)) > 2
	var styleAttr s.Attr
	if r.W == TrayIconSize {
		styleAttr = trayGlyphStyle
		if compact {
			styleAttr = trayGlyphCompactStyle
		}
	} else {
		size := r.W * 34 / 64
		if compact {
			size = r.W * 26 / 64
		}
		styleAttr = s.Of(s.Font(figureFont), s.FontSize(size))
	}
	l := pt.ShapeText(glyph, styleAttr, 0)
	pt.Text(l, r.X+(r.W-l.Width)/2, r.Y+(r.H-l.Height)/2+r.H/64, white)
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

// transparentTheme 将窗口背景设为透明，使图标四角透出底层背景。
var transparentTheme = func() *ui.Theme {
	t := ui.LightTheme()
	t.Background = s.Transparent
	return t
}()

func encode(img *image.RGBA) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}
