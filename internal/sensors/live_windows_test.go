//go:build windows

package sensors

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/power-meter/internal/power"
)

// 实机测试直接读取本机传感器，仅在设置 POWERMETER_LIVE=1 时运行，避免构建与 CI 依赖特定硬件。
func live(t *testing.T) {
	t.Helper()
	if os.Getenv("POWERMETER_LIVE") != "1" {
		t.Skip("set POWERMETER_LIVE=1 to read this machine's sensors")
	}
}

// TestLiveProbe 按 POWERMETER_PROBE_SECONDS（默认 10 秒）执行 --power-probe，
// 并在设置 POWERMETER_PROBE_OUT 时写出报告。
func TestLiveProbe(t *testing.T) {
	live(t)
	seconds := 10
	if text := os.Getenv("POWERMETER_PROBE_SECONDS"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil {
			t.Fatal(err)
		}
		seconds = n
	}
	report := Probe(seconds)
	if out := os.Getenv("POWERMETER_PROBE_OUT"); out != "" {
		if err := os.WriteFile(out, []byte(report), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if rows := strings.Count(report, "\ntimestamp="); rows != seconds {
		t.Errorf("%d rows for %d seconds:\n%s", rows, seconds, report)
	}
	t.Log("\n" + report)
}

// TestLiveCapture 验证在建立基准后，每个数据源都能返回有效读数或明确的不可用原因。
func TestLiveCapture(t *testing.T) {
	live(t)
	src := New()
	defer src.Close()
	t.Logf("EMI: %s; PawnIO: %s; elevated: %v", src.CPUPackageStatus(), src.PlatformStatus(), elevated())
	src.Capture()
	s := src.Capture()
	for name, sample := range map[string]*power.Sample{
		"battery": s.BatteryTerminal, "cpu": s.CPUPackage, "platform": s.Platform, "whole": s.WholeSystem,
	} {
		if !sample.Available && sample.UnavailableReason == "" {
			t.Errorf("%s has neither a figure nor a reason", name)
		}
		t.Logf("%s: %s", name, describe(sample))
	}
}
