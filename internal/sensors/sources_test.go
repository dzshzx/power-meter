package sensors

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/power"
)

// clockEMI 在模拟时钟上输出恒定功率的模拟 EMI 封装电表。
type clockEMI struct {
	clock       *fakeClock
	start       time.Time
	pWhPerSec   float64
	unreadables []string
}

func (e *clockEMI) paths() ([]string, error) { return append(e.unreadables, "rapl"), nil }

func (e *clockEMI) channels(path string) ([]string, error) {
	if path != "rapl" {
		return nil, errors.New("IOCTL_EMI_GET_VERSION 失败")
	}
	return []string{"RAPL_Package0_PKG", "RAPL_Package0_DRAM"}, nil
}

func (e *clockEMI) measure(string, int, int) (uint64, uint64, error) {
	d := e.clock.t.Sub(e.start)
	return uint64(d.Seconds() * e.pWhPerSec), uint64(d / 100), nil
}

// fixture 基于模拟时钟构造测试数据源：EMI 恒定上报 36 W 的 CPU 包功率，电池状态在每次采集时重新读取 packs。
func fixture(clock *fakeClock, packs []wmiBattery, pawn *pawnIOSensor) *Sources {
	emi := newEMISensor(&clockEMI{clock: clock, start: clock.now(), pWhPerSec: 1e10})
	s := newSources(func() (*power.BatteryReading, error) { return batteryReading(packs, 57), nil }, emi, pawn)
	s.now, s.start = clock.now, clock.now()
	return s
}

var charging = []wmiBattery{{PowerOnline: true, Charging: true, ChargeRate: 27980, DischargeRate: 0, Voltage: 16500}}

func TestCaptureValidatesPlatform(t *testing.T) {
	clock := newClock()
	src := fixture(clock, charging, pawnSensor(&fakeMSR{pkgStep: 36 * 16384, psysStep: 45 * 16384}, clock))
	src.Capture()
	clock.sleep(time.Second)
	s := src.Capture()
	if !s.Platform.Available || s.Platform.Source != "PawnIO MSR 0x64D" || !near(s.WholeSystem.Watts, 72.98) ||
		s.WholeSystem.Boundary != power.EstimatedSystemInput || !near(s.ElapsedSeconds, 1) || !s.Timestamp.Equal(clock.now()) {
		t.Errorf("agreeing package figures keep Psys: %+v %+v", s.Platform, s.WholeSystem)
	}

	clock = newClock()
	src = fixture(clock, charging, pawnSensor(&fakeMSR{pkgStep: 72 * 16384, psysStep: 45 * 16384}, clock))
	src.Capture()
	clock.sleep(time.Second)
	s = src.Capture()
	if s.Platform.Available || s.Platform.UnavailableReason != "单位换算校验失败（MSR 72.00 W vs EMI 36.00 W）" {
		t.Errorf("a wrong energy unit withholds Psys: %+v", s.Platform)
	}

	clock = newClock()
	src = fixture(clock, charging, pawnSensor(&fakeMSR{pkgStep: 36 * 16384, psysStep: 45 * 16384}, clock))
	src.emi = &emiSensor{reason: "本机没有 EMI 电表设备", packageIndex: -1}
	src.Capture()
	clock.sleep(time.Second)
	if s = src.Capture(); !s.Platform.Available || s.Platform.Source != "PawnIO MSR 0x64D（EMI 未交叉验证）" {
		t.Errorf("Psys without EMI stays available, labelled: %+v", s.Platform)
	}
}

func TestCaptureBatteryError(t *testing.T) {
	src := newSources(func() (*power.BatteryReading, error) { return nil, errors.New("WMI 不可用") },
		&emiSensor{reason: "本机没有 EMI 电表设备", packageIndex: -1}, &pawnIOSensor{reason: "未安装 PawnIO 驱动"})
	s := src.Capture()
	if s.Battery.StatusAvailable() || s.Battery.StatusUnavailableReason != "WMI 不可用" ||
		s.Battery.RateUnavailableReason != "WMI 不可用" || s.Battery.Percentage != -1 ||
		s.WholeSystem.UnavailableReason != "WMI 不可用" {
		t.Errorf("a failed battery query is an unavailable reading with the error: %+v", s.Battery)
	}
	if src.CPUPackageStatus() != "本机没有 EMI 电表设备" || src.PlatformStatus() != "未安装 PawnIO 驱动" {
		t.Error("statuses carry the reasons")
	}
	src.Close()
}

func TestStatuses(t *testing.T) {
	clock := newClock()
	src := fixture(clock, charging, pawnSensor(&fakeMSR{}, clock))
	if src.CPUPackageStatus() != StatusAvailable || src.PlatformStatus() != "可用" {
		t.Error("available sources say so")
	}
	channels := src.EMIChannels()
	channels[0] = "changed"
	if src.EMIChannels()[0] != "RAPL_Package0_PKG" || len(src.EMIDiscoveryErrors()) != 0 {
		t.Error("callers get copies of the lists")
	}
}

func assertReportContains(t *testing.T, report string, fields ...string) {
	t.Helper()
	for _, field := range fields {
		if !strings.Contains(report, field) {
			t.Errorf("missing %q in report:\n%s", field, report)
		}
	}
}

func probeSamples(t *testing.T, report string, count int) []string {
	t.Helper()
	parts := strings.Split(strings.TrimSpace(report), "\ntimestamp=")
	if len(parts) != count+1 {
		t.Fatalf("got %d samples, want %d:\n%s", len(parts)-1, count, report)
	}
	return parts[1:]
}

func assertProbeSample(t *testing.T, sample, elapsed, raw string, columns ...string) {
	t.Helper()
	lines := strings.Split(sample, "\n")
	if len(lines) != 3 || !strings.HasPrefix(strings.TrimSpace(lines[1]), "raw battery:") {
		t.Fatalf("expected one battery and one power row at %s with %q:\n%s", elapsed, raw, sample)
	}
	assertReportContains(t, lines[0], "elapsed="+elapsed+";")
	assertReportContains(t, lines[1], raw)
	row := strings.Join(strings.Fields(lines[2]), " ")
	if !strings.HasPrefix(row, elapsed+" ") {
		t.Fatalf("expected power row at %s: %s", elapsed, row)
	}
	for _, col := range columns {
		_, rest, found := strings.Cut(row, " "+col)
		if !found {
			t.Fatalf("expected power column %q in %s", col, lines[2])
		}
		row = rest
	}
}

func TestProbeReport(t *testing.T) {
	clock := newClock()
	src := fixture(clock, charging, pawnSensor(&fakeMSR{pkgStep: 36 * 16384, psysStep: 45 * 16384}, clock))
	got := probe(src, 2, true, clock.sleep)
	assertReportContains(t, strings.Join(strings.Fields(got), " "),
		"Elevated token: True", "Platform (PawnIO): 可用",
		"Battery_W CpuPkg_W Platform_W WholeSystem_W",
		"EMI channels: RAPL_Package0_PKG, RAPL_Package0_DRAM", "EMI discovery errors: (none)",
	)
	samples := probeSamples(t, got, 2)
	for i, elapsed := range []string{"2.000s", "3.000s"} {
		assertReportContains(t, samples[i],
			fmt.Sprintf("2026-11-19T20:00:%02d.0000000+08:00;", i+2),
			"supply=ExternalPowerCharging", "active_batteries=1;",
			"battery_voltage=16.500 V", "battery_current_estimate=≈ 1.696 A",
		)
		assertProbeSample(t, samples[i], elapsed, "ChargeRate_mW=27980;",
			"27.98 [available=true; window=unknown; source=WMI BatteryStatus",
			"36.00 [available=true; window=1.000s; source=EMI RAPL_Package0_PKG]",
			"45.00 [available=true; window=1.000s; source=PawnIO MSR 0x64D]",
			"≈ 72.98 [available=true; window=1.000s; source=平台功率 + 电池端净功率] (估算整机输入功率)",
		)
	}
}

func TestProbeReportUnavailable(t *testing.T) {
	clock := newClock()
	discharging := []wmiBattery{{Discharging: true, ChargeRate: 0, DischargeRate: 17080, Voltage: 15462}}
	src := fixture(clock, discharging, &pawnIOSensor{reason: power.ReasonElevationRequired})
	src.emi = newEMISensor(&clockEMI{clock: clock, start: clock.now(), pWhPerSec: 1e10, unreadables: []string{`\\?\emi#2`}})
	clock.t = clock.t.Add(100 * time.Millisecond)
	got := probe(src, 1, false, clock.sleep)
	assertReportContains(t, got,
		"Elevated token: False", "Platform (PawnIO): 需要以管理员身份运行才能读取平台功率",
		`EMI discovery errors: \\?\emi#2: IOCTL_EMI_GET_VERSION 失败`,
	)
	sample := probeSamples(t, got, 1)[0]
	assertReportContains(t, sample, "supply=BatteryDischarging", "battery_voltage=15.462 V", "battery_current_estimate=≈ 1.105 A")
	assertProbeSample(t, sample, "2.100s", "DischargeRate_mW=17080;",
		"-17.08 [available=true; window=unknown; source=WMI BatteryStatus",
		"36.00 [available=true; window=1.000s; source=EMI RAPL_Package0_PKG]",
		"n/a (需要以管理员身份运行才能读取平台功率)",
		"17.08 [available=true; window=unknown; source=电池端放电功率] (系统负载功率)",
	)
}

func TestDescribe(t *testing.T) {
	cases := []struct {
		sample *power.Sample
		whole  bool
		want   string
	}{
		{nil, false, "n/a"},
		{nil, true, "n/a"},
		{power.Unsupported(power.Platform, "未安装 PawnIO 驱动"), false, "n/a (未安装 PawnIO 驱动)"},
		{power.Unsupported(power.EstimatedSystemInput, "平台功率不可用"), true, "n/a (平台功率不可用)"},
		{power.FromValue(power.CPUPackage, power.Measured, 0.004, "EMI X", 1500*time.Microsecond), false,
			"0.00 [available=true; window=0.002s; source=EMI X]"},
		{power.FromValue(power.SystemLoad, power.Measured, 17.085, "电池端放电功率", 0), true,
			"17.09 [available=true; window=unknown; source=电池端放电功率] (系统负载功率)"},
	}
	for _, c := range cases {
		got := describe(c.sample)
		if c.whole {
			got = describeWholeSystem(c.sample)
		}
		if got != c.want {
			t.Errorf("describe(%+v) = %q, want %q", c.sample, got, c.want)
		}
	}
}

// 数据源可能返回的每条原因都配有英文译文，确保窗口在中英文界面下都能正确本地化。
func TestReasonsTranslate(t *testing.T) {
	t.Cleanup(func() { _ = i18n.Select(i18n.System) })
	if err := i18n.Select(i18n.English); err != nil {
		t.Fatal(err)
	}
	reasons := []string{
		reasonFlagsConflict, reasonNoActiveBattery, reasonStatusUnavailable, reasonPackStatus, reasonPacksDisagree,
		reasonPackRate, reasonAggregateDirection, reasonChargeRate, reasonDischargeRate, reasonOfflineDirection,
		reasonRateUnavailable, reasonNoEMIDevice, reasonNoPackage, reasonEMIUnreadable + "x", reasonNoChannels,
		reasonEMIInitFailed + "x", reasonEMIOpenFailed, reasonEMIReadFailed + "x", reasonBaseline, reasonEMICounterReset,
		errMetadataVersion.Error(), errChannelTooShort.Error(), errChannelOutOfBounds.Error(),
		reasonNoPawnIO, reasonNoPawnIOLib, reasonPawnIOLibLoad, reasonPawnIOLibMissing, reasonNoModule,
		reasonModuleLoad + hresult(-1), reasonPawnIOInitFailed + "x", describeOpenFailure(-1, false),
		reasonMSRReadFailed + "x", reasonZeroWindow, reasonLongGap, reasonPsysNotEnabled, power.ReasonElevationRequired,
		"此数据源仅在 Windows 上可用",
	}
	for _, r := range reasons {
		if i18n.Diagnostic(r) == r {
			t.Errorf("%q has no English text", r)
		}
	}
}
