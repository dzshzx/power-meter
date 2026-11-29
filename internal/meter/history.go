// Package meter 将功率快照转换为窗口和托盘所需的数据，包括统计值、30 分钟走势及本地化视图。
// 所有展示规则均集中在此包内，便于在不创建窗口的情况下进行校验。
package meter

import (
	"math"
	"strings"

	"github.com/dzshzx/power-meter/internal/num"
	"github.com/dzshzx/power-meter/internal/power"
)

// Mode 表示主读数、托盘和统计栏当前展示的功率边界。
type Mode int

const (
	WholeSystem Mode = iota
	Battery
)

// String 返回用于持久化存储的模式名称。
func (m Mode) String() string {
	if m == Battery {
		return "Battery"
	}
	return "WholeSystem"
}

// ParseMode 解析存储的模式名称；除 "Battery" 外均视为默认的整机模式。
func ParseMode(stored string) Mode {
	if stored == "Battery" {
		return Battery
	}
	return WholeSystem
}

// 统计时间窗口（单位：秒）。标题文案键名直接写明了 10 分钟和 5 分钟（"10 分钟均值"、"/10分"、"/5分"），
// 修改窗口时长时须同步更新对应文案键名。
const (
	MaximumGap    = 5.0
	AverageWindow = 600.0
	PeakWindow    = 300.0
	retention     = AverageWindow
)

type timedPower struct {
	seconds float64
	watts   float64
	ok      bool
}

// History 保存所选功率边界的近期读数，用于计算 10 分钟时间加权均值与 5 分钟峰值。
// 切换模式、供电状态变化、时钟回退或间隔超过 MaximumGap 时会重新开始记录。
type History struct {
	points []timedPower
	mode   Mode
	supply power.SupplyState
}

// Clear 清空所有已记录的读数。
func (h *History) Clear() { h.points = h.points[:0] }

// Len 返回当前保存的读数条数。
func (h *History) Len() int { return len(h.points) }

// Add 按采集时钟 seconds 记录一次读数。
func (h *History) Add(seconds float64, mode Mode, supply power.SupplyState, sample *power.Sample) {
	if n := len(h.points); n > 0 {
		last := h.points[n-1].seconds
		if h.mode != mode || h.supply != supply || seconds <= last || seconds-last > MaximumGap {
			h.Clear()
		}
	}
	h.mode, h.supply = mode, supply
	watts, ok := sample.Value()
	h.points = append(h.points, timedPower{seconds: seconds, watts: watts, ok: ok})
	// 保留前一个读数，用于截断计算首个加权时间区间。
	drop := 0
	for len(h.points)-drop > 1 && h.points[drop+1].seconds <= seconds-retention {
		drop++
	}
	h.points = h.points[drop:]
}

// Duration 返回当前读数在指定时间窗口内覆盖的时长。
func (h *History) Duration(window float64) float64 {
	n := len(h.points)
	if n < 2 {
		return 0
	}
	return math.Min(window, h.points[n-1].seconds-h.points[0].seconds)
}

// Average 返回 10 分钟时间加权均值及其覆盖的有效秒数。
// 每次读数按左端保持至下一次读数；任一端缺失读数的时间段予以剔除，不跨越未知时段做插值或估算。
func (h *History) Average() (mean float64, ok bool, coverage float64) {
	n := len(h.points)
	if n < 2 || !h.points[n-1].ok {
		return 0, false, 0
	}
	cutoff := h.points[n-1].seconds - AverageWindow
	energy := 0.0
	for i := 1; i < n; i++ {
		left, right := h.points[i-1], h.points[i]
		duration := right.seconds - math.Max(left.seconds, cutoff)
		if duration <= 0 || !left.ok || !right.ok {
			continue
		}
		energy += left.watts * duration
		coverage += duration
	}
	if coverage <= 0 {
		return 0, false, coverage
	}
	return energy / coverage, true, coverage
}

// Peak 返回最近 5 分钟内绝对值最大的读数，并保留原始正负号。
func (h *History) Peak() (float64, bool) {
	n := len(h.points)
	if n == 0 || !h.points[n-1].ok {
		return 0, false
	}
	cutoff := h.points[n-1].seconds - PeakWindow
	peak, found := 0.0, false
	for _, p := range h.points {
		if p.seconds >= cutoff && p.ok && (!found || power.ExceedsPeak(p.watts, peak)) {
			peak, found = p.watts, true
		}
	}
	return peak, found
}

// Minus 是界面展示数值使用的排版减号；CLI 报告、日志与存储值保持使用 ASCII 减号。
const Minus = "−"

// Number 将界面展示数值格式化为 decimals 位小数，并使用排版减号。
func Number(v float64, decimals int) string {
	text := num.Fixed(v, decimals)
	if rest, ok := strings.CutPrefix(text, "-"); ok {
		return Minus + rest
	}
	return text
}
