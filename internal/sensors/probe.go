package sensors

import (
	"fmt"
	"strings"
	"time"

	"github.com/dzshzx/power-meter/internal/num"
	"github.com/dzshzx/power-meter/internal/power"
)

// Probe 探测本机数据源，先采集一次基准读数，随后每秒采集一次并持续 seconds 秒（至少 1 秒），
// 返回 --power-probe 诊断报告。数据源可用性取决于单机硬件与固件事实，
// 直接展示探测结果可避免用户和排障人员仅凭灰显标签猜测原因；不可用原因保持中文源文案。
func Probe(seconds int) string {
	src := New()
	defer src.Close()
	return probe(src, max(seconds, 1), elevated(), time.Sleep)
}

func probe(src *Sources, seconds int, elevated bool, sleep func(time.Duration)) string {
	var b strings.Builder
	line := func(text string) { b.WriteString(text + "\n") }
	line("Power source discovery")
	line("  Elevated token: " + boolText(elevated))
	line("  Timestamp is application observation time, not a BMS timestamp.")
	line("  Battery firmware window / BMS internal timestamp: unknown.")
	line("  CPU EMI cross-check validates energy units, not Psys rail coverage or total accuracy.")
	line("  CPU package (EMI): " + src.CPUPackageStatus())
	line("  Platform (PawnIO): " + src.PlatformStatus())
	line("  EMI channels: " + describeList(src.EMIChannels()))
	line("  EMI discovery errors: " + describeList(src.EMIDiscoveryErrors()))
	line("")

	// 能量计数器为累计值，须先采样一次建立基准后才能算出功率；
	// 基准采样置于统计窗口之外，确保输出行数恰好等于 seconds。
	sleep(time.Second)
	src.Capture()

	line(columns("t", "Battery_W", "CpuPkg_W", "Platform_W", "WholeSystem_W"))
	for range seconds {
		sleep(time.Second)
		s := src.Capture()
		line(describeBattery(s))
		for _, raw := range s.Battery.RawReadings {
			line("  raw battery: " + raw)
		}
		line(columns(num.Fixed(s.ElapsedSeconds, 3)+"s", describe(s.BatteryTerminal), describe(s.CPUPackage),
			describe(s.Platform), describeWholeSystem(s.WholeSystem)))
	}
	return b.String()
}

func columns(t, battery, cpu, platform, whole string) string {
	return fmt.Sprintf("%-7s %-14s %-14s %-14s %s", t, battery, cpu, platform, whole)
}

// probeTimeLayout 是包含本地时区偏移的精确时间戳格式。
const probeTimeLayout = "2006-01-02T15:04:05.0000000-07:00"

func describeBattery(s *power.Snapshot) string {
	b := s.Battery
	voltage, current := "n/a", "n/a"
	if b.VoltageAvailable {
		voltage = num.Fixed(b.VoltageVolts, 3) + " V"
	}
	if b.CurrentAvailable {
		current = "≈ " + num.Fixed(b.CurrentAmps, 3) + " A"
	}
	return fmt.Sprintf("timestamp=%s; elapsed=%ss; supply=%s; active_batteries=%d; battery_voltage=%s; battery_current_estimate=%s",
		s.Timestamp.Format(probeTimeLayout), num.Fixed(s.ElapsedSeconds, 3), b.SupplyState, b.ActiveBatteryCount, voltage, current)
}

func describeList(items []string) string {
	if len(items) == 0 {
		return "(none)"
	}
	return strings.Join(items, ", ")
}

// describeWholeSystem 在整机功率数值旁标注实际电气边界，
// 因为该边界随供电状态变化，固定列标题会造成误导。
func describeWholeSystem(s *power.Sample) string {
	value := describe(s)
	if !s.IsAvailable() {
		return value
	}
	return value + " (" + s.Boundary.Label() + ")"
}

func describe(s *power.Sample) string {
	switch {
	case s == nil:
		return "n/a"
	case !s.Available:
		return "n/a (" + s.UnavailableReason + ")"
	}
	prefix := ""
	if s.Kind == power.Estimated {
		prefix = "≈ "
	}
	window := "unknown"
	if s.Window > 0 {
		window = num.Fixed(s.Window.Seconds(), 3) + "s"
	}
	return prefix + num.Fixed(s.Watts, 2) + " [available=true; window=" + window + "; source=" + s.Source + "]"
}
