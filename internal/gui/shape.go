package gui

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// smoothing 表示每个连续圆角沿着边线超出同半径圆弧的比例（相对于圆角半径）：
// 对应 ColorOS 与 iOS 的连续圆角，其曲率从直线边平滑过渡，而非直接跳变到圆弧曲率。
const smoothing = 0.6

// curve 描述矩形连续圆角的几何参数：每个角在进入顶点前距角点 p 处由直线切入，
// 依次经过一段三次贝塞尔曲线、一段用单条三次贝塞尔曲线近似的半径为 R 的圆弧，
// 再经一段三次贝塞尔曲线在出角点后 p 处汇入下一条边。这是 Figma 用于圆角平滑的
// 三次曲线-圆弧-三次曲线构造法。
type curve struct{ p, b, c, d, arcLen, R, arc float64 }

func curveOf(r ui.Rect, radius float32) curve {
	limit := float64(min(r.W, r.H) / 2)
	R := math.Min(float64(radius), limit)
	s := smoothing
	p := (1 + s) * R
	if p > limit {
		s = math.Max(limit/R-1, 0)
		p = limit
	}
	arc := 90 * (1 - s)
	arcLen := math.Sin(rad(arc/2)) * R * math.Sqrt2
	alpha := (90 - arc) / 2
	p34 := R * math.Tan(rad(alpha/2))
	beta := 45 * s
	c := p34 * math.Cos(rad(beta))
	d := c * math.Tan(rad(beta))
	b := (p - arcLen - c - d) / 3
	return curve{p: p, b: b, c: c, d: d, arcLen: arcLen, R: R, arc: arc}
}

func rad(deg float64) float64 { return deg * math.Pi / 180 }

// corner 表示矩形的角点 k，按顺时针方向以 u 为入边方向、v 为出边方向。
type corner struct{ kx, ky, ux, uy, vx, vy float64 }

// at 返回沿入边前进 u（负值表示退回角点前）、沿出边前进 v 的坐标点。
func (k corner) at(u, v float64) (float64, float64) {
	return k.kx + u*k.ux + v*k.vx, k.ky + u*k.uy + v*k.vy
}

// pt 将 at 返回的坐标转换为路径所需的 float32 坐标。
func (k corner) pt(u, v float64) (float32, float32) {
	x, y := k.at(u, v)
	return float32(x), float32(y)
}

// cornersOf 按从右上角开始的顺时针顺序返回矩形 r 的四个角点。
func cornersOf(r ui.Rect) [4]corner {
	x0, y0, x1, y1 := float64(r.X), float64(r.Y), float64(r.X+r.W), float64(r.Y+r.H)
	return [4]corner{
		{x1, y0, 1, 0, 0, 1},   // 右上角：先沿顶边向右，再向下
		{x1, y1, 0, 1, -1, 0},  // 右下角
		{x0, y1, -1, 0, 0, -1}, // 左下角
		{x0, y0, 0, -1, 1, 0},  // 左上角
	}
}

// trace 向 path 追加角点 k 的连续圆角曲线：起点位于 k.at(-p, 0)，终点位于 k.at(0, p)。
func (cv curve) trace(path *ui.Path, k corner) {
	p, b, c, d, arcLen := cv.p, cv.b, cv.c, cv.d, cv.arcLen
	a := 2 * b
	// 从入边平滑切入圆弧的三次贝塞尔曲线段。
	c1x, c1y := k.pt(-p+a, 0)
	c2x, c2y := k.pt(-p+a+b, 0)
	ax, ay := k.at(-p+a+b+c, d)
	f := func(v float64) float32 { return float32(v) }
	path.CubeTo(c1x, c1y, c2x, c2y, f(ax), f(ay))
	// 以单段三次贝塞尔曲线近似的圆弧段。
	ex, ey := k.at(-p+a+b+c+arcLen, d+arcLen)
	cx, cy := k.at(-cv.R, cv.R)
	k4 := 4.0 / 3 * math.Tan(rad(cv.arc)/4)
	t1x, t1y := tangent(ax-cx, ay-cy, k.ux+k.vx, k.uy+k.vy)
	t2x, t2y := tangent(ex-cx, ey-cy, k.ux+k.vx, k.uy+k.vy)
	path.CubeTo(f(ax+k4*t1x), f(ay+k4*t1y), f(ex-k4*t2x), f(ey-k4*t2y), f(ex), f(ey))
	// 从圆弧平滑切出到下一条边的三次贝塞尔曲线段。
	c3x, c3y := k.pt(-p+a+b+c+arcLen+d, d+arcLen+c)
	c4x, c4y := k.pt(0, p-a)
	endx, endy := k.pt(0, p)
	path.CubeTo(c3x, c3y, c4x, c4y, endx, endy)
}

// tangent 将半径向量 (x, y) 旋转 90 度，使其指向路径前进方向 (dx, dy)。
func tangent(x, y, dx, dy float64) (float64, float64) {
	tx, ty := -y, x
	if tx*dx+ty*dy < 0 {
		tx, ty = -tx, -ty
	}
	return tx, ty
}

// squircle 向 path 追加带连续圆角（半径为 radius）的矩形闭合轮廓，
// 从左上角圆角终点起顺时针绘制。
func squircle(path *ui.Path, r ui.Rect, radius float32) {
	cv := curveOf(r, radius)
	ks := cornersOf(r)
	path.MoveTo(ks[3].pt(0, cv.p))
	for _, k := range ks {
		path.LineTo(k.pt(-cv.p, 0))
		cv.trace(path, k)
	}
	path.Close()
}

// 窗口分段绘制超椭圆圆角矩形。路径渲染会按其包围盒生成掩码并缓存在与字形共享的
// 进程级图集中，且该图集只增不缩：若将整个面板的填充与描边作为完整路径绘制，图集会
// 涨到 4096×4096（16 MB）；即便只把单条边当作 1 像素宽的路径绘制，也会占满整层高度的
// 图集空间。因此仅四个角点使用路径绘制（各自限定在曲线所在的小方块内），其余直线与边缘
// 部分则改用无需掩码的纯矩形填充，非整像素边缘按像素覆盖比例折算 alpha。各分块严格
// 对齐像素边界衔接，像素覆盖效果与完整路径一致。

// grid 记录分段超椭圆圆角矩形在设备像素网格上的接缝坐标（单位为 DIP）：
// 四个角方块止于接缝 xl、xr、yt、yb，各边缘的非整像素边界位于 ix0、ix1、iy0、iy1。
type grid struct {
	x0, y0, x1, y1     float32
	xl, xr, yt, yb     float32
	ix0, ix1, iy0, iy1 float32
}

// gridOf 按每 DIP 对应 scale 个设备像素的比例计算矩形 r（圆角沿边占长 p）的接缝坐标；
// 若四角之间没有整像素空间，则返回 false。
func gridOf(r ui.Rect, p float64, scale float32) (grid, bool) {
	s := float64(scale)
	up := func(v float64) float32 { return float32(math.Ceil(v*s-1e-4) / s) }
	down := func(v float64) float32 { return float32(math.Floor(v*s+1e-4) / s) }
	x0, y0, x1, y1 := float64(r.X), float64(r.Y), float64(r.X+r.W), float64(r.Y+r.H)
	g := grid{
		x0: r.X, y0: r.Y, x1: r.X + r.W, y1: r.Y + r.H,
		xl: up(x0 + p), xr: down(x1 - p), yt: up(y0 + p), yb: down(y1 - p),
		ix0: up(x0), ix1: down(x1), iy0: up(y0), iy1: down(y1),
	}
	return g, g.xl <= g.xr && g.yt <= g.yb
}

// seams 返回角点 i（按 cornersOf 顺序）所在方块沿入边与出边各自延伸的距离。
func (g grid) seams(i int) (into, out float64) {
	right, top := float64(g.x1-g.xr), float64(g.yt-g.y0)
	bottom, left := float64(g.y1-g.yb), float64(g.xl-g.x0)
	switch i {
	case 0:
		return right, top
	case 1:
		return bottom, right
	case 2:
		return left, bottom
	}
	return top, left
}

// piece 向 path 追加角点 k 的局部轮廓：从入边退回 into 处起，经圆角曲线到达出边 out 处。
func (cv curve) piece(path *ui.Path, k corner, into, out float64) {
	path.MoveTo(k.pt(-into, 0))
	path.LineTo(k.pt(-cv.p, 0))
	cv.trace(path, k)
	path.LineTo(k.pt(0, out))
}

// fillSquircle 填充带连续圆角（半径为 radius）的矩形 r，轮廓与 squircle 一致。
func fillSquircle(pt *ui.Painter, r ui.Rect, radius float32, color s.Color) {
	color = pt.Theme().Resolve(color)
	cv := curveOf(r, radius)
	g, ok := gridOf(r, cv.p, pt.Scale())
	if !ok {
		var path ui.Path
		squircle(&path, r, radius)
		pt.FillPath(&path, color)
		return
	}
	for i, k := range cornersOf(r) {
		into, out := g.seams(i)
		var path ui.Path
		cv.piece(&path, k, into, out)
		path.LineTo(k.pt(-into, out))
		path.Close()
		pt.FillPath(&path, color)
	}
	// 整像素区域：中间主矩形（顶到底）与四角之间的左右侧条带。
	fillPixels(pt, g.xl, g.iy0, g.xr, g.iy1, color)
	fillPixels(pt, g.ix0, g.yt, g.xl, g.yb, color)
	fillPixels(pt, g.xr, g.yt, g.ix1, g.yb, color)
	// 四条边上被部分覆盖的边缘像素。
	fillBand(pt, g.xl, g.y0, g.xr, g.iy0, color)
	fillBand(pt, g.xl, g.iy1, g.xr, g.y1, color)
	fillBand(pt, g.x0, g.yt, g.ix0, g.yb, color)
	fillBand(pt, g.ix1, g.yt, g.x1, g.yb, color)
}

// strokeSquircle 沿 squircle 轮廓以宽度 width（单位 DIP）描边连续圆角矩形 r，
// 分块方式与 fillSquircle 相同。
func strokeSquircle(pt *ui.Painter, r ui.Rect, radius, width float32, color s.Color) {
	color = pt.Theme().Resolve(color)
	cv := curveOf(r, radius)
	g, ok := gridOf(r, cv.p, pt.Scale())
	if !ok {
		var path ui.Path
		squircle(&path, r, radius)
		pt.StrokePath(&path, width, color)
		return
	}
	for i, k := range cornersOf(r) {
		into, out := g.seams(i)
		var path ui.Path
		path.Cap(ui.ButtCap)
		cv.piece(&path, k, into, out)
		pt.StrokePath(&path, width, color)
	}
	// 四角之间的直边描边，与角部描边无缝衔接。
	h := width / 2
	fillBand(pt, g.xl, g.y0-h, g.xr, g.y0+h, color)
	fillBand(pt, g.xl, g.y1-h, g.xr, g.y1+h, color)
	fillBand(pt, g.x0-h, g.yt, g.x0+h, g.yb, color)
	fillBand(pt, g.x1-h, g.yt, g.x1+h, g.yb, color)
}

// fillPixels 填充对齐到像素边界的矩形，不占用图集掩码。
func fillPixels(pt *ui.Painter, x0, y0, x1, y1 float32, color s.Color) {
	if x1 > x0 && y1 > y0 {
		pt.Fill(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, color, 0)
	}
}

// fillBand 不用掩码填充非像素对齐的细条带：拆分为整像素对齐的矩形，
// 按该条带覆盖对应像素的比例调整 alpha。
func fillBand(pt *ui.Painter, x0, y0, x1, y1 float32, color s.Color) {
	s := pt.Scale()
	for _, x := range spans(x0, x1, s) {
		for _, y := range spans(y0, y1, s) {
			if cover := x.cover * y.cover; cover > 1e-3 && x.to > x.from && y.to > y.from {
				pt.Fill(ui.Rect{X: x.from, Y: y.from, W: x.to - x.from, H: y.to - y.from}, color.Alpha(cover), 0)
			}
		}
	}
}

// span 表示一段设备像素区间（以 DIP 计）及目标范围对其的覆盖比例。
type span struct{ from, to, cover float32 }

// spans 计算在每 DIP 对应 scale 个设备像素下，v0 到 v1 跨越的像素区间：
// 两端可能被部分覆盖的像素，以及中间完整覆盖的像素段。
func spans(v0, v1, scale float32) [3]span {
	s := float64(scale)
	a, b := float64(v0)*s, float64(v1)*s
	px := func(v float64) float32 { return float32(v / s) }
	lo, hi := math.Ceil(a-1e-4), math.Floor(b+1e-4)
	if hi < lo {
		// 落在同一个像素内部。
		p := math.Floor(a)
		return [3]span{{px(p), px(p + 1), float32(b - a)}}
	}
	return [3]span{
		{px(lo - 1), px(lo), float32(lo - a)},
		{px(lo), px(hi), 1},
		{px(hi), px(hi + 1), float32(b - hi)},
	}
}

// shape 用连续圆角填充元素矩形区域，作为背景绘制回调。
func shape(color s.Color, radius float32) func(*ui.Painter, ui.Rect) {
	return func(pt *ui.Painter, r ui.Rect) {
		fillSquircle(pt, r, radius, color)
	}
}

// outlined 用连续圆角填充元素矩形区域并绘制 1 像素细边线，用于浮层表面。
func outlined(fill, line s.Color, radius float32) func(*ui.Painter, ui.Rect) {
	return func(pt *ui.Painter, r ui.Rect) {
		fillSquircle(pt, r, radius, fill)
		strokeSquircle(pt, r, radius, 1/pt.Scale(), line)
	}
}
