package sensors

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/dzshzx/power-meter/internal/power"
)

// unknownRate 是固件在无法获取充放电速率或电压时通过 WMI BatteryStatus 上报的未知标记值。
const unknownRate = math.MaxUint32

// 电池不可用原因：以中文为源文案，展示时按界面语言翻译。
const (
	reasonFlagsConflict      = "电池供电标志互相矛盾"
	reasonNoActiveBattery    = "本机未检测到可用电池"
	reasonStatusUnavailable  = "电池状态不可用"
	reasonPackStatus         = "至少一块电池状态不可用"
	reasonPacksDisagree      = "多块电池报告的供电状态不一致"
	reasonPackRate           = "至少一块电池速率不可用"
	reasonAggregateDirection = "聚合后的电池功率方向与供电状态不一致"
	reasonChargeRate         = "电池充电速率不可用"
	reasonDischargeRate      = "电池放电速率不可用"
	reasonOfflineDirection   = "未插电时无法判断电池充放电方向"
	reasonRateUnavailable    = "电池速率不可用"
)

// wmiBattery 表示 WMI 上报的单个在用 BatteryStatus 实例。
// 速率单位为毫瓦，电压单位为毫伏，unknownRate 表示未知。
type wmiBattery struct {
	PowerOnline, Charging, Discharging bool
	ChargeRate, DischargeRate, Voltage uint32
}

// batteryReading 聚合所有在用电池包，并写入操作系统汇总的电量百分比（未知时为 -1）。
func batteryReading(packs []wmiBattery, percentage int) *power.BatteryReading {
	readings := make([]*power.BatteryReading, len(packs))
	for i, p := range packs {
		readings[i] = packReading(p)
	}
	combined := combineReadings(readings)
	assignSystemPercentage(combined, percentage)
	return combined
}

// packReading 解析单个电池包的标志位、充放电速率和电压。
func packReading(b wmiBattery) *power.BatteryReading {
	r := power.NewBatteryReading()
	r.SupplyState = power.SupplyFromFlags(b.PowerOnline, b.Charging, b.Discharging)
	r.ActiveBatteryCount = 1
	if !r.StatusAvailable() {
		r.StatusUnavailableReason = reasonFlagsConflict
	}
	r.RawReadings = append(r.RawReadings, fmt.Sprintf(
		"ChargeRate_mW=%d; DischargeRate_mW=%d; Voltage_mV=%d; PowerOnline=%s; Charging=%s; Discharging=%s (4294967295=unknown)",
		b.ChargeRate, b.DischargeRate, b.Voltage, boolText(b.PowerOnline), boolText(b.Charging), boolText(b.Discharging)))
	resolveRate(r, b.ChargeRate, b.DischargeRate)
	resolveElectricalDetails(r, b.Voltage)
	return r
}

// boolText 按诊断报告统一格式输出布尔值：True 或 False。
func boolText(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// combineReadings 将多个在用电池包合并为一个读数。仅当所有电池包对外接电源状态一致时才累加功率；
// 多块电池无法用单一电压或电流描述，因此聚合结果不提供电压与电流。
func combineReadings(readings []*power.BatteryReading) *power.BatteryReading {
	switch {
	case len(readings) == 0:
		r := power.NewBatteryReading()
		r.StatusUnavailableReason = reasonNoActiveBattery
		r.RateUnavailableReason = reasonStatusUnavailable
		return r
	case len(readings) == 1 && readings[0] == nil:
		r := power.NewBatteryReading()
		r.StatusUnavailableReason = reasonStatusUnavailable
		r.RateUnavailableReason = reasonStatusUnavailable
		return r
	case len(readings) == 1:
		readings[0].ActiveBatteryCount = 1
		return readings[0]
	}

	combined := power.NewBatteryReading()
	combined.ActiveBatteryCount = len(readings)
	combined.RateAvailable = true
	var agg aggregate
	for _, r := range readings {
		agg.add(combined, r)
	}
	agg.resolve(combined)
	combined.VoltageAvailable = false
	combined.CurrentAvailable = false
	return combined
}

// aggregate 汇总多块电池上报的供电状态与充放电方向信息。
type aggregate struct {
	onlineKnown, online                    bool
	charging, discharging, idle, conflicts bool
}

func (a *aggregate) add(combined, r *power.BatteryReading) {
	if r != nil {
		combined.RawReadings = append(combined.RawReadings, r.RawReadings...)
	}
	if r == nil || !r.StatusAvailable() {
		a.conflict(combined, reasonPackStatus)
		return
	}
	if !a.onlineKnown {
		a.onlineKnown, a.online = true, r.PowerOnline()
	} else if r.PowerOnline() != a.online {
		a.conflict(combined, reasonPacksDisagree)
	}
	a.charging = a.charging || r.Charging()
	a.discharging = a.discharging || r.Discharging()
	a.idle = a.idle || (!r.Charging() && !r.Discharging())
	if !r.RateAvailable {
		combined.RateAvailable = false
		if combined.RateUnavailableReason == "" {
			combined.RateUnavailableReason = r.RateUnavailableReason
			if combined.RateUnavailableReason == "" {
				combined.RateUnavailableReason = reasonPackRate
			}
		}
	}
	combined.PowerWatts += r.PowerWatts
}

func (a *aggregate) conflict(combined *power.BatteryReading, reason string) {
	a.conflicts = true
	combined.RateAvailable = false
	combined.StatusUnavailableReason = reason
}

// resolve 确定聚合后的供电状态：当所有电池包都有有效速率时根据总功率判定，否则取各电池包共同一致的方向。
func (a *aggregate) resolve(combined *power.BatteryReading) {
	switch {
	case a.conflicts || !a.onlineKnown:
		combined.SupplyState = power.SupplyInconsistent
	case combined.RateAvailable:
		combined.SupplyState = power.SupplyFromFlags(a.online, combined.PowerWatts > 0, combined.PowerWatts < 0)
		if !combined.StatusAvailable() {
			combined.RateAvailable = false
			combined.StatusUnavailableReason = reasonAggregateDirection
		}
	default:
		combined.SupplyState = a.sharedDirection()
	}
}

func (a *aggregate) sharedDirection() power.SupplyState {
	directions := 0
	for _, d := range []bool{a.charging, a.discharging, a.idle} {
		if d {
			directions++
		}
	}
	switch {
	case directions == 1:
		return power.SupplyFromFlags(a.online, a.charging, a.discharging)
	case a.online:
		return power.ExternalPowerDirectionUnknown
	default:
		return power.BatteryDirectionUnknown
	}
}

// resolveRate 根据当前供电状态对应的充放电方向读取速率并设置带符号的电池端净功率；
// 另一方向的速率不作为当前方向的实测值。
func resolveRate(r *power.BatteryReading, chargeRate, dischargeRate uint32) {
	r.RateAvailable, r.PowerWatts, r.RateUnavailableReason = false, 0, ""
	switch r.SupplyState {
	case power.ExternalPowerCharging:
		if chargeRate == unknownRate {
			r.RateUnavailableReason = reasonChargeRate
			return
		}
		r.RateAvailable, r.PowerWatts = true, float64(chargeRate)/1000
	case power.ExternalPowerSupplemented, power.BatteryDischarging:
		if dischargeRate == unknownRate {
			r.RateUnavailableReason = reasonDischargeRate
			return
		}
		r.RateAvailable, r.PowerWatts = true, -(float64(dischargeRate) / 1000)
	case power.ExternalPowerIdle:
		// 接外电且既未充电也未放电时，电池端净功率为真实的零。
		r.RateAvailable = true
	case power.BatteryDirectionUnknown:
		// 固件未说明当前由何处供电；在此置零会凭空捏造系统负载功率。
		r.RateUnavailableReason = reasonOfflineDirection
	case power.SupplyInconsistent:
		r.RateUnavailableReason = reasonFlagsConflict
	default:
		r.RateUnavailableReason = reasonRateUnavailable
	}
}

// resolveElectricalDetails 设置端电压；在功率已知时同步计算估算电流。
func resolveElectricalDetails(r *power.BatteryReading, voltageMillivolts uint32) {
	r.VoltageAvailable, r.CurrentAvailable, r.VoltageVolts, r.CurrentAmps = false, false, 0, 0
	if voltageMillivolts == unknownRate || voltageMillivolts == 0 {
		return
	}
	r.VoltageAvailable, r.VoltageVolts = true, float64(voltageMillivolts)/1000
	if r.RateAvailable {
		r.CurrentAvailable, r.CurrentAmps = true, math.Abs(r.PowerWatts)/r.VoltageVolts
	}
}

// assignSystemPercentage 仅在电池状态有效时保留操作系统上报的电量百分比。
func assignSystemPercentage(r *power.BatteryReading, percentage int) {
	if r == nil {
		return
	}
	r.Percentage = -1
	if r.StatusAvailable() && percentage >= 0 && percentage <= 100 {
		r.Percentage = percentage
	}
}

// wmiBool 读取 WMI 布尔标志；缺失或无法解析时返回 false。
func wmiBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(strings.TrimSpace(x), "true")
	}
	n, ok := wmiInteger(v)
	return ok && n != 0
}

// wmiUint32 读取 WMI 无符号 32 位整数；缺失或越界时返回 unknownRate。
// Scripting WMI 会将 CIM uint32 作为有符号 32 位 VARIANT 传入，因此负 int32 需按原位模式转为无符号值。
func wmiUint32(v any) uint32 {
	switch x := v.(type) {
	case int32:
		return uint32(x)
	case string:
		n, err := strconv.ParseUint(strings.TrimSpace(x), 10, 32)
		if err != nil {
			return unknownRate
		}
		return uint32(n)
	}
	n, ok := wmiInteger(v)
	if !ok || n < 0 || n > math.MaxUint32 {
		return unknownRate
	}
	return uint32(n)
}

func wmiInteger(v any) (int64, bool) {
	switch x := v.(type) {
	case int8:
		return int64(x), true
	case int16:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case int:
		return int64(x), true
	case uint8:
		return int64(x), true
	case uint16:
		return int64(x), true
	case uint32:
		return int64(x), true
	case uint64:
		if x > math.MaxInt64 {
			return 0, false
		}
		return int64(x), true
	case uint:
		if uint64(x) > math.MaxInt64 {
			return 0, false
		}
		return int64(x), true
	}
	return 0, false
}
