package meter

import (
	"math"

	"github.com/dzshzx/power-meter/internal/power"
)

// TrendWindow 是走势窗口的时长（单位：秒）。
const TrendWindow = 1800.0

// trendPoint 表示记录的每秒数据。缺失值记为 N/A；
// breakBefore 标记其前存在采集失败或时间断档，防止折线跨过未知时段直接相连。
type trendPoint struct {
	seconds     float64
	whole       float64
	wholeOK     bool
	battery     float64
	batteryOK   bool
	breakBefore bool
}

// Trend 保存最近 30 分钟内两种展示边界的数据；无论当前选择哪种模式，均从第一次读数起同步记录。
// 数据仅存于内存，重启后重新记录。
type Trend struct {
	points       []trendPoint
	firstSeconds float64
	hasFirst     bool
	pendingBreak bool
}

// Count 返回当前保存的读数条数。
func (t *Trend) Count() int { return len(t.points) }

// Add 记录一次同时包含两种功率边界的读数。
func (t *Trend) Add(seconds float64, whole, battery *power.Sample) {
	if n := len(t.points); n > 0 && seconds <= t.points[n-1].seconds {
		// 采集时钟已重置，早先的时间戳不再连续。
		t.points = t.points[:0]
		t.hasFirst = false
	}
	gap := t.pendingBreak
	if n := len(t.points); n > 0 && seconds-t.points[n-1].seconds > MaximumGap {
		gap = true
	}
	t.pendingBreak = false
	if !t.hasFirst {
		t.firstSeconds, t.hasFirst = seconds, true
	}
	p := trendPoint{seconds: seconds, breakBefore: gap}
	p.whole, p.wholeOK = whole.Value()
	p.battery, p.batteryOK = battery.Value()
	t.points = append(t.points, p)
	drop := 0
	for drop < len(t.points)-1 && t.points[drop].seconds < seconds-TrendWindow {
		drop++
	}
	t.points = t.points[drop:]
}

// Break 标记一次采集失败，下一次有效读数将另起一段折线。
func (t *Trend) Break() {
	if len(t.points) > 0 {
		t.pendingBreak = true
	}
}

// Series 复制指定功率边界的走势序列。
func (t *Trend) Series(mode Mode) *TrendSeries {
	n := len(t.points)
	s := &TrendSeries{seconds: make([]float64, n), values: make([]float64, n), ok: make([]bool, n), breaks: make([]bool, n)}
	for i, p := range t.points {
		s.seconds[i] = p.seconds
		if mode == Battery {
			s.values[i], s.ok[i] = p.battery, p.batteryOK
		} else {
			s.values[i], s.ok[i] = p.whole, p.wholeOK
		}
		s.breaks[i] = p.breakBefore
	}
	if n > 0 {
		first := 0.0
		if t.hasFirst {
			first = t.firstSeconds
		}
		s.Now = s.seconds[n-1]
		s.Recorded = s.Now - first
		s.Start = first
		if s.Recorded >= TrendWindow {
			s.Start = s.Now - TrendWindow
		}
	}
	return s
}

// TrendBucket 表示走势图中的一列像素：包含该时段内读数的上下界包络与均值。
type TrendBucket struct {
	HasData bool
	Min     float64
	Max     float64
	Mean    float64
	// Seconds 是该列内读数的平均时刻，使折线经过实际采样位置。
	Seconds float64
	// ConnectedToPrevious 在出现 N/A 读数、采集失败或时间断档后为 false。
	ConnectedToPrevious bool
}

// TrendSeries 是单个功率边界走势数据的只读副本。记录满 30 分钟前，窗口从第一次读数开始向右填充；
// 满 30 分钟后，窗口右端对齐最新读数。数据不会在横轴上被拉伸填满。
type TrendSeries struct {
	seconds  []float64
	values   []float64
	ok       []bool
	breaks   []bool
	Now      float64
	Start    float64
	Recorded float64
}

// End 返回窗口右边界对应的时刻。
func (s *TrendSeries) End() float64 { return s.Start + TrendWindow }

// Full 返回是否已记录满 30 分钟。
func (s *TrendSeries) Full() bool { return s.Recorded >= TrendWindow }

// Count 返回读数总条数（含不可用读数）。
func (s *TrendSeries) Count() int { return len(s.seconds) }

// HasData 返回窗口内是否至少包含一条有效读数。
func (s *TrendSeries) HasData() bool {
	for i := range s.values {
		if s.ok[i] && s.seconds[i] >= s.Start {
			return true
		}
	}
	return false
}

// Latest 返回最新一次有效读数（若可用）。
func (s *TrendSeries) Latest() (float64, bool) {
	n := len(s.values)
	if n == 0 {
		return 0, false
	}
	return s.values[n-1], s.ok[n-1]
}

// Peak 返回窗口内绝对值最大的读数及其时刻和正负号，规则与 5 分钟峰值一致；
// 绝对值相同时取较早的读数。
func (s *TrendSeries) Peak() (at, watts float64, found bool) {
	for i, v := range s.values {
		if !s.ok[i] || s.seconds[i] < s.Start {
			continue
		}
		if !found || power.ExceedsPeak(v, watts) {
			at, watts, found = s.seconds[i], v, true
		}
	}
	return at, watts, found
}

// Buckets 将窗口划分为等宽时间列（最多每 2 秒一列，保证 1 Hz 采样在连续时段内不会出现空列）。
// 每列保留最小值、最大值和均值，使降采样后的包络线仍能反映峰值。
func (s *TrendSeries) Buckets(columns int) []TrendBucket {
	count := max(1, min(columns, int(TrendWindow/2)))
	buckets := make([]TrendBucket, count)
	sums := make([]float64, count)
	times := make([]float64, count)
	counts := make([]int, count)
	width := TrendWindow / float64(count)
	last := -1
	gap := false
	for i, at := range s.seconds {
		if at < s.Start {
			continue
		}
		if s.breaks[i] || !s.ok[i] {
			gap = true
		}
		if !s.ok[i] {
			continue
		}
		v := s.values[i]
		index := min(count-1, max(0, int(math.Floor((at-s.Start)/width))))
		b := &buckets[index]
		if index != last {
			// 仅当两列之间没有缺失读数时，当前列的首个读数才与上一列相连。
			*b = TrendBucket{HasData: true, Min: v, Max: v, ConnectedToPrevious: last >= 0 && !gap}
			gap = false
			last = index
		} else {
			// 同一列内部若出现断档，需保持断开标记，使折线在此列之后断开。
			b.Min = math.Min(b.Min, v)
			b.Max = math.Max(b.Max, v)
		}
		sums[index] += v
		times[index] += at
		counts[index]++
	}
	for i := range buckets {
		if counts[i] > 0 {
			buckets[i].Mean = sums[i] / float64(counts[i])
			buckets[i].Seconds = times[i] / float64(counts[i])
		}
	}
	return buckets
}

// Ticks 返回覆盖 [lo, hi] 的等距取整坐标轴刻度。
func Ticks(lo, hi float64, intervals int) []float64 {
	intervals = max(intervals, 1)
	if math.IsNaN(lo) || math.IsNaN(hi) {
		return []float64{0, 1}
	}
	if hi-lo < 1e-9 {
		pad := math.Max(1, math.Abs(hi)*0.05)
		lo -= pad
		hi += pad
	}
	raw := (hi - lo) / float64(intervals)
	magnitude := math.Pow(10, math.Floor(math.Log10(raw)))
	step := magnitude
	for _, factor := range []float64{1, 2, 2.5, 5, 10} {
		step = factor * magnitude
		if step >= raw {
			break
		}
	}
	low := math.Floor(lo/step+1e-9) * step
	high := math.Ceil(hi/step-1e-9) * step
	n := max(1, int(math.Round((high-low)/step)))
	ticks := make([]float64, n+1)
	for i := range ticks {
		ticks[i] = math.RoundToEven((low+float64(i)*step)*1e6) / 1e6
	}
	return ticks
}
