//go:build !windows

package sensors

import (
	"errors"

	"github.com/dzshzx/power-meter/internal/power"
)

// reasonWindowsOnly 是非 Windows 平台上所有数据源的不可用原因。
const reasonWindowsOnly = "此数据源仅在 Windows 上可用"

// New 返回所有读数均不可用的数据源实例：电池、EMI 和 PawnIO 接口仅存在于 Windows 平台。
func New() *Sources {
	battery := func() (*power.BatteryReading, error) { return nil, errors.New(reasonWindowsOnly) }
	return newSources(battery, &emiSensor{reason: reasonWindowsOnly, packageIndex: -1},
		&pawnIOSensor{reason: reasonWindowsOnly})
}

func elevated() bool { return false }
