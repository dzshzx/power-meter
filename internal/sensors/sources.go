// Package sensors 读取本机各路功率数据源，并报告当前设备支持与不支持测量的部分。
// 术语遵循 GLOSSARY.md；各 Windows 接口能提供的功率边界详见 docs/research/system-input-power.md。
//
// 每次采样由三路数据源共同合成一个 power.Snapshot：
//
//   - 电池端净功率：来自 WMI root\WMI BatteryStatus（聚合所有在用电池包）及系统电量百分比；
//   - CPU 包功率：来自能量计接口（EMI），无需安装驱动或管理员权限；
//   - 平台功率（Intel Psys，MSR 0x64D）：通过用户自行安装的 PawnIO 驱动及 IntelMSR 模块读取，
//     需要管理员权限，并由 power.ValidatePlatform 对比 EMI 读数交叉校验能量单位。
//
// 所有数据源均在运行时探测，不可用时返回明确原因，绝不用其他数值顶替。用法：
//
//	src := sensors.New()
//	defer src.Close()
//	snapshot := src.Capture() // 每秒采集一次
//
// Probe 生成 --power-probe 诊断报告。在非 Windows 平台上，New 返回全部分支均不可用的实例，以便跨平台编译。
package sensors

import (
	"slices"
	"sync"
	"time"

	"github.com/dzshzx/power-meter/internal/power"
)

// StatusAvailable 表示数据源已成功探测并打开。
const StatusAvailable = "可用"

// Sources 持有各可选功率数据源并在每次采样时合成快照，其方法可并发安全调用。
type Sources struct {
	mu      sync.Mutex
	battery func() (*power.BatteryReading, error)
	emi     *emiSensor
	pawnIO  *pawnIOSensor
	start   time.Time
	now     func() time.Time
}

func newSources(battery func() (*power.BatteryReading, error), emi *emiSensor, pawnIO *pawnIOSensor) *Sources {
	return &Sources{battery: battery, emi: emi, pawnIO: pawnIO, start: time.Now(), now: time.Now}
}

// Capture 读取所有数据源并合成一次功率快照；电池查询失败时返回附带错误原因的不可用电池读数。
func (s *Sources) Capture() *power.Snapshot {
	battery, err := s.battery()
	if err != nil {
		battery = power.NewBatteryReading()
		battery.StatusUnavailableReason = err.Error()
		battery.RateUnavailableReason = err.Error()
	}
	return s.read(battery)
}

// read 读取 EMI 与 PawnIO，基于 EMI 交叉校验平台功率的能量单位，并与电池读数共同合成快照。
func (s *Sources) read(battery *power.BatteryReading) *power.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	timestamp := s.now()
	elapsed := timestamp.Sub(s.start).Seconds()
	cpuPackage := s.emi.read()
	platform, msrPackageWatts, ok := s.pawnIO.read()
	if ok {
		platform = power.ValidatePlatform(platform, cpuPackage, msrPackageWatts)
	}
	return power.Compose(timestamp, elapsed, battery, cpuPackage, platform)
}

// CPUPackageStatus 返回 StatusAvailable 或 EMI 无法提供 CPU 包功率的原因。
func (s *Sources) CPUPackageStatus() string { return status(s.emi.reason) }

// PlatformStatus 返回 StatusAvailable 或 PawnIO 无法提供平台功率的原因；
// 返回 power.ReasonElevationRequired 表示以管理员身份重启即可读取。
func (s *Sources) PlatformStatus() string { return status(s.pawnIO.reason) }

func status(reason string) string {
	if reason == "" {
		return StatusAvailable
	}
	return reason
}

// EMIChannels 返回当前所用 EMI 设备的通道列表；若无设备包含封装通道，则返回所有已检查设备的通道。
// 仅暴露 RAPL 通道的机器无法直接上报整机输入功率，诊断报告通过该列表反映这一硬件事实。
func (s *Sources) EMIChannels() []string { return slices.Clone(s.emi.discovered) }

// EMIDiscoveryErrors 返回无法读取的 EMI 设备错误列表，每条格式为 "path: error"。
func (s *Sources) EMIDiscoveryErrors() []string { return slices.Clone(s.emi.errors) }

// Close 释放 PawnIO 句柄；调用后不得再执行 Capture。
func (s *Sources) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pawnIO.close()
}
