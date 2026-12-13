//go:build windows

package sensors

import (
	"os"
	"testing"

	"github.com/dzshzx/power-meter/internal/power"
)

func TestLiveCapture(t *testing.T) {
	if os.Getenv("POWERMETER_LIVE") != "1" {
		t.Skip("set POWERMETER_LIVE=1 to read this machine's sensors")
	}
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
