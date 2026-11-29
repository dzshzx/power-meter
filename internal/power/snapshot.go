package power

import (
	"fmt"
	"math"
	"time"

	"github.com/dzshzx/power-meter/internal/num"
)

// Snapshot 表示单次采样得到的全套功率数值，各项均附带电气边界。
// 所有快照仅通过 Compose 构造，确保正式运行与测试遵循相同的电池端净功率与整机功率合成规则。
type Snapshot struct {
	Timestamp       time.Time
	ElapsedSeconds  float64
	Battery         *BatteryReading
	BatteryTerminal *Sample
	CPUPackage      *Sample
	Platform        *Sample
	// WholeSystem 在纯电池供电时为实测的系统负载功率，接外电时为估算整机输入功率；
	// 调用方应读取其 Boundary 字段，而非预设其口径。
	WholeSystem *Sample
}

// Compose 合成一次采样的功率快照。传入的平台功率采样须已完成交叉验证（或处于不可用状态）；
// 单位校验依赖 MSR 封装读数，因此归采集层负责。
func Compose(timestamp time.Time, elapsedSeconds float64, battery *BatteryReading, cpuPackage, platform *Sample) *Snapshot {
	return &Snapshot{
		Timestamp:       timestamp,
		ElapsedSeconds:  elapsedSeconds,
		Battery:         battery,
		BatteryTerminal: batterySample(battery),
		CPUPackage:      cpuPackage,
		Platform:        platform,
		WholeSystem:     deriveWholeSystem(platform, battery),
	}
}

func batterySample(battery *BatteryReading) *Sample {
	switch {
	case battery == nil:
		return Unsupported(BatteryTerminal, "电池状态不可用")
	case !battery.StatusAvailable():
		return Unsupported(BatteryTerminal, battery.StatusUnavailableReason)
	case !battery.RateAvailable:
		return Unsupported(BatteryTerminal, battery.RateUnavailableReason)
	}
	return FromValue(BatteryTerminal, Measured, battery.PowerWatts, "WMI BatteryStatus；固件采样窗口与内部时间戳未知", 0)
}

// deriveWholeSystem 根据供电状态推导整机边界的功率（不同供电状态对应不同边界）：
//
// 纯电池供电时，机器消耗的每一瓦均从电池端子流出，因此系统负载功率可直接实测；整机输入功率按定义为零。
//
// 接外部电源时，按「平台功率 + 带符号的电池端净功率」得出估算整机输入功率。
// 若适配器功率不足而由电池补充供电，负的电池端净功率必须扣除，截断为零会高估估算整机输入功率。
// 该和值仍未计入充电路径与机内转换损耗，因此读数偏低，始终标注为估算。
func deriveWholeSystem(platform *Sample, battery *BatteryReading) *Sample {
	if battery == nil {
		return Unsupported(SystemLoad, "电池状态不可用")
	}
	if !battery.StatusAvailable() {
		reason := battery.StatusUnavailableReason
		if reason == "" {
			reason = "电池状态不可用"
		}
		return Unsupported(SystemLoad, reason)
	}
	if !battery.PowerOnline() {
		if !battery.RateAvailable {
			return Unsupported(SystemLoad, "电池放电速率不可用")
		}
		return FromValue(SystemLoad, Measured, -battery.PowerWatts, "电池端放电功率", 0)
	}
	if platform == nil {
		return Unsupported(EstimatedSystemInput, "平台功率不可用")
	}
	if !platform.Available {
		return Unsupported(EstimatedSystemInput, platform.UnavailableReason)
	}
	if !battery.RateAvailable {
		return Unsupported(EstimatedSystemInput, "电池速率不可用")
	}
	estimated := platform.Watts + battery.PowerWatts
	if math.IsNaN(estimated) || math.IsInf(estimated, 0) {
		return Unsupported(EstimatedSystemInput, "估算数值无效")
	}
	if estimated < 0 {
		return Unsupported(EstimatedSystemInput, "估算结果为负，数据边界或采样窗口不一致")
	}
	return FromValue(EstimatedSystemInput, Estimated, estimated, "平台功率 + 电池端净功率", platform.Window)
}

// 错误的 RAPL 能量单位会导致成倍的数值偏差；容差只需拦截这类量级错误，
// 同时保持足够宽松以容忍两路传感器采样窗口略有错位带来的正常误差。
const (
	absoluteToleranceWatts = 1.5
	relativeTolerance      = 0.08
)

// ValidatePlatform 通过将 MSR CPU 包功率与独立接口读取的 EMI CPU 包功率对比，校验 RAPL 能量单位是否正确。
// 若两者偏差超出容差，则不提供平台功率数值；若本机没有 EMI，不影响 Psys 可用性，仅标注为未交叉验证。
func ValidatePlatform(platform, emiPackage *Sample, msrPackageWatts float64) *Sample {
	if !emiPackage.IsAvailable() {
		validated := *platform
		if validated.Source == "" {
			validated.Source = "未交叉验证"
		} else {
			validated.Source += "（EMI 未交叉验证）"
		}
		return &validated
	}
	difference := math.Abs(msrPackageWatts - emiPackage.Watts)
	tolerance := math.Max(absoluteToleranceWatts, math.Abs(emiPackage.Watts)*relativeTolerance)
	if difference > tolerance {
		return Unsupported(Platform, fmt.Sprintf("单位换算校验失败（MSR %s W vs EMI %s W）",
			num.Fixed(msrPackageWatts, 2), num.Fixed(emiPackage.Watts, 2)))
	}
	return platform
}
