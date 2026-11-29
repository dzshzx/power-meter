// Package power 定义功率数值、电气边界、供电状态及每次采样的快照合成逻辑。术语遵循 GLOSSARY.md。
package power

import (
	"math"
	"time"
)

// Boundary 表示功率数值对应的电气边界。不同传感器的测量边界不可互换，每个展示数值均须标明所属边界。
type Boundary int

const (
	BatteryTerminal Boundary = iota
	CPUPackage
	Platform
	SystemLoad
	EstimatedSystemInput
)

// Label 返回功率边界的中文名称，同时用作本地化翻译键名。
func (b Boundary) Label() string {
	switch b {
	case BatteryTerminal:
		return "电池端净功率"
	case CPUPackage:
		return "CPU 包功率"
	case Platform:
		return "平台功率"
	case SystemLoad:
		return "系统负载功率"
	case EstimatedSystemInput:
		return "估算整机输入功率"
	default:
		return "未知口径"
	}
}

// Kind 标明数值的测量类别：直接来自硬件或固件读取（实测），还是由多个实测值推导得出（估算）。
// 估算值绝不按实测值展示。
type Kind int

const (
	Measured Kind = iota
	Estimated
)

// Sample 表示单个功率数值及其来源信息。不可用时仅携带原因而不提供数值，
// 调用方绝不用相邻边界的数值顶替；nil 表示未产生任何采样结果。
type Sample struct {
	Available         bool
	UnavailableReason string
	Watts             float64
	Boundary          Boundary
	Kind              Kind
	Source            string
	Window            time.Duration
}

// FromValue 构造一个可用的功率采样；若 watts 不是有限数值，则返回不可用采样。
func FromValue(boundary Boundary, kind Kind, watts float64, source string, window time.Duration) *Sample {
	if math.IsNaN(watts) || math.IsInf(watts, 0) {
		return Unsupported(boundary, "采样数值无效")
	}
	return &Sample{Available: true, Boundary: boundary, Kind: kind, Watts: watts, Source: source, Window: window}
}

// Unsupported 构造一个无有效数值但附带不可用原因的采样。
func Unsupported(boundary Boundary, reason string) *Sample {
	kind := Measured
	if boundary == EstimatedSystemInput {
		kind = Estimated
	}
	return &Sample{Boundary: boundary, Kind: kind, UnavailableReason: reason}
}

// Value 返回以瓦为单位的读数；无有效数值时返回 false。
func (s *Sample) Value() (float64, bool) {
	if s == nil || !s.Available {
		return 0, false
	}
	return s.Watts, true
}

// IsAvailable 返回 s 是否包含有效数值。
func (s *Sample) IsAvailable() bool {
	return s != nil && s.Available
}

// ExceedsPeak 定义 5 分钟统计与 30 分钟走势共用的峰值比较规则：
// 取绝对值最大者并保留正负号（因此放电峰值是最负的读数）；绝对值相等时保留较早的读数。
func ExceedsPeak(candidate, peak float64) bool {
	return math.Abs(candidate) > math.Abs(peak)
}

// ReasonElevationRequired 表示以管理员身份重启即可读取平台功率的不可用原因。
const ReasonElevationRequired = "需要以管理员身份运行才能读取平台功率"
