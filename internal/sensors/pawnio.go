package sensors

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
)

// 通过 PawnIO IntelMSR 模块读取的 Intel RAPL 寄存器。
// 能量计数器位宽为 32 位；MSR_RAPL_POWER_UNIT 的第 12:8 位存储以 0.5 为底的能量单位指数。
const (
	msrRaplPowerUnit        = 0x606
	msrPkgEnergyStatus      = 0x611
	msrPlatformEnergyStatus = 0x64D
	raplCounterMask         = 0xFFFFFFFF
	raplEnergyUnitShift     = 8
	raplEnergyUnitFieldMask = 0x1F
)

// hresultAccessDenied 对应 E_ACCESSDENIED（0x80070005）。
const hresultAccessDenied = -2147024891

// platformSource 标识平台功率读数的数据来源。
const platformSource = "PawnIO MSR 0x64D"

// PawnIO 不可用原因：以中文为源文案，展示时按界面语言翻译。
const (
	reasonNoPawnIO         = "未安装 PawnIO 驱动"
	reasonNoPawnIOLib      = "PawnIO 安装目录缺少 PawnIOLib.dll"
	reasonPawnIOLibLoad    = "无法加载 PawnIOLib.dll"
	reasonPawnIOLibMissing = "PawnIOLib.dll 不可用"
	reasonNoModule         = "缺少 IntelMSR.bin 模块"
	reasonModuleLoad       = "加载 IntelMSR 模块失败: "
	reasonPawnIOInitFailed = "PawnIO 初始化失败: "
	reasonPawnIOOpenFailed = "pawnio_open 失败: "
	reasonMSRReadFailed    = "MSR 读取失败: "
	reasonZeroWindow       = "采样窗口为零"
	reasonLongGap          = "采样间隔过长，正在重新建立基准"
	reasonPsysNotEnabled   = "本机未启用 Psys 平台计数器"
)

// msrReader 通过已加载 IntelMSR 模块的 PawnIO 句柄读取单个 MSR 寄存器。
type msrReader interface {
	readMSR(msr uint32) (uint64, error)
	close()
}

// pawnIOSensor 通过 PawnIO 驱动读取 Intel RAPL 能量计数器。
//
// 这是读取 MSR_PLATFORM_ENERGY_STATUS（Psys）以推算估算整机输入功率的唯一途径。
// 该驱动为独立的官方签名安装包，需由用户自行安装；本程序绝不静默安装，未安装时将平台功率标注为不可用。
//
// 许可说明：PawnIO 采用 GPL-2.0 并附带独立模块例外条款，允许仅通过设备 IO 控制接口通信（即 PawnIOLib 的调用方式）。
// PawnIOLib 与 IntelMSR 模块均按 LGPL-2.1-or-later 原样使用：PawnIOLib 从驱动安装目录加载，
// 可执行文件旁的 IntelMSR.bin 会替换内嵌模块。
type pawnIOSensor struct {
	reason     string
	msr        msrReader
	unitJoules float64
	// now 与 start 基于单调时钟测量 RAPL 采样窗口。
	now     func() time.Time
	start   time.Time
	tracker raplTracker
}

func (s *pawnIOSensor) available() bool { return s.reason == "" }

// read 在同一采样窗口内读取平台功率与 CPU 包功率计数器。
// 返回的 CPU 包功率用于与独立的 EMI 读数交叉校验能量单位。
// RAPL 寄存器本身不带时间戳，因此由本方法测量窗口时长；当平台功率不可用时 ok 为 false。
func (s *pawnIOSensor) read() (platform *power.Sample, packageWatts float64, ok bool) {
	if !s.available() || s.msr == nil {
		return power.Unsupported(power.Platform, s.reason), 0, false
	}
	pkg, err := s.msr.readMSR(msrPkgEnergyStatus)
	if err != nil {
		return power.Unsupported(power.Platform, reasonMSRReadFailed+err.Error()), 0, false
	}
	psys, err := s.msr.readMSR(msrPlatformEnergyStatus)
	if err != nil {
		return power.Unsupported(power.Platform, reasonMSRReadFailed+err.Error()), 0, false
	}
	return s.tracker.advance(pkg, psys, s.now().Sub(s.start), s.unitJoules)
}

func (s *pawnIOSensor) close() {
	if s.msr != nil {
		s.msr.close()
		s.msr = nil
	}
}

// energyUnitJoules 解析 MSR_RAPL_POWER_UNIT 中的能量状态单位（单位：焦耳）。
func energyUnitJoules(raw uint64) float64 {
	return math.Pow(0.5, float64((raw>>raplEnergyUnitShift)&raplEnergyUnitFieldMask))
}

// describeOpenFailure 解释 pawnio_open 失败原因。PawnIO 设备默认仅允许 SYSTEM 与 Administrators 访问
// （D:P(A;;GA;;;SY)(A;;GA;;;BA)），因此未提权时返回拒绝访问说明需要以管理员身份运行，而非驱动故障。
// 仅在打开失败后才检查提权状态，以便管理员放宽设备权限后无需特殊分支即可使用。
func describeOpenFailure(hr int32, elevated bool) string {
	if hr == hresultAccessDenied && !elevated {
		return power.ReasonElevationRequired
	}
	return reasonPawnIOOpenFailed + hresult(hr)
}

// hresult 将 HRESULT 格式化为诊断报告统一的 0x 加 8 位大写十六进制形式。
func hresult(hr int32) string {
	return fmt.Sprintf("0x%08X", uint32(hr))
}

// loadModule 优先从 dir 读取同名文件 IntelMSR.bin，不存在时回退为内嵌副本（均无时返回 nil）。
// 优先加载程序旁的文件既满足 LGPL 模块可替换要求，也方便用户无需重新编译即可测试新版模块。
func loadModule(dir, name string, embedded []byte) ([]byte, error) {
	beside := filepath.Join(dir, name)
	if info, err := os.Stat(beside); err == nil && info.Mode().IsRegular() {
		return os.ReadFile(beside)
	}
	if len(embedded) == 0 {
		return nil, nil
	}
	return embedded, nil
}

// raplTracker 根据前后两次 RAPL 计数器读数计算功率。计数器位宽为 32 位并会回绕，采样窗口由调用方的单调时钟确定。
type raplTracker struct {
	elapsed   time.Duration
	pkg, psys uint64
	ok        bool
}

// advance 接收在 elapsed（传感器启动以来的单调耗时）时刻读取的计数器值。
// 每次都会将新读数保存为基准，从而在休眠恢复等长间隔后的下一次正常采样即可立即出数。
func (t *raplTracker) advance(pkg, psys uint64, elapsed time.Duration, unitJoules float64) (*power.Sample, float64, bool) {
	if !t.ok {
		t.save(pkg, psys, elapsed)
		return power.Unsupported(power.Platform, reasonBaseline), 0, false
	}
	window := elapsed - t.elapsed
	seconds := window.Seconds()
	pkgDelta := (pkg - t.pkg) & raplCounterMask
	psysDelta := (psys - t.psys) & raplCounterMask
	t.save(pkg, psys, elapsed)

	switch {
	case seconds <= 0:
		return power.Unsupported(power.Platform, reasonZeroWindow), 0, false
	case seconds > meter.MaximumGap:
		return power.Unsupported(power.Platform, reasonLongGap), 0, false
	}
	packageWatts := float64(pkgDelta) * unitJoules / seconds
	if psysDelta == 0 {
		// 计数器完全不递增说明主板未接入 Psys 平台信号，属于硬件未启用该能力，而非平台功率为零瓦。
		return power.Unsupported(power.Platform, reasonPsysNotEnabled), 0, false
	}
	platformWatts := float64(psysDelta) * unitJoules / seconds
	return power.FromValue(power.Platform, power.Measured, platformWatts, platformSource, window), packageWatts, true
}

func (t *raplTracker) save(pkg, psys uint64, elapsed time.Duration) {
	t.pkg, t.psys, t.elapsed, t.ok = pkg, psys, elapsed, true
}
