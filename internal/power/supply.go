package power

// SupplyState 是电池驱动对当前电力来源的判定，由外接电源在线、充电和放电标志唯一归类为八种供电状态之一（见 GLOSSARY.md）。
// 计算公式与展示文案均由供电状态决定，而不直接依据原始标志位。
type SupplyState int

const (
	SupplyUnavailable SupplyState = iota
	ExternalPowerIdle
	ExternalPowerCharging
	ExternalPowerSupplemented
	ExternalPowerDirectionUnknown
	BatteryDischarging
	BatteryDirectionUnknown
	SupplyInconsistent
)

var supplyNames = [...]string{
	"Unavailable", "ExternalPowerIdle", "ExternalPowerCharging", "ExternalPowerSupplemented",
	"ExternalPowerDirectionUnknown", "BatteryDischarging", "BatteryDirectionUnknown", "Inconsistent",
}

// String 返回诊断报告中使用的供电状态名称。
func (s SupplyState) String() string {
	if s >= 0 && int(s) < len(supplyNames) {
		return supplyNames[s]
	}
	return supplyNames[0]
}

// Accent 表示供电状态对应的主色调分类；界面颜色仅用于表达供电状态。
type Accent int

const (
	AccentError Accent = iota
	AccentIdle
	AccentCharging
	AccentDischarging
)

// SupplyProfile 汇总单个供电状态的完整含义，供上游直接读取，避免自行解析 WMI 标志组合。
type SupplyProfile struct {
	StatusAvailable bool
	PowerOnline     bool
	Charging        bool
	Discharging     bool
	StateText       string
	TrayMode        string
	Accent          Accent
}

var profiles = map[SupplyState]SupplyProfile{
	SupplyUnavailable:             {false, false, false, false, "BATTERY UNAVAILABLE", "Battery unavailable", AccentError},
	ExternalPowerIdle:             {true, true, false, false, "AC / IDLE", "AC / idle", AccentIdle},
	ExternalPowerCharging:         {true, true, true, false, "CHARGING", "Charging", AccentCharging},
	ExternalPowerSupplemented:     {true, true, false, true, "DISCHARGING", "Discharging", AccentDischarging},
	ExternalPowerDirectionUnknown: {true, true, false, false, "AC / UNKNOWN", "AC / battery direction unknown", AccentError},
	BatteryDischarging:            {true, false, false, true, "DISCHARGING", "Discharging", AccentDischarging},
	BatteryDirectionUnknown:       {true, false, false, false, "ON BATTERY", "On battery", AccentDischarging},
	SupplyInconsistent:            {false, false, false, false, "BATTERY STATE INVALID", "Battery state invalid", AccentError},
}

// SupplyFromFlags 将驱动标志位归类为供电状态；标志位自相矛盾时归为 SupplyInconsistent，不做猜测。
func SupplyFromFlags(powerOnline, charging, discharging bool) SupplyState {
	switch {
	case charging && discharging, charging && !powerOnline:
		return SupplyInconsistent
	case charging:
		return ExternalPowerCharging
	case discharging && powerOnline:
		return ExternalPowerSupplemented
	case discharging:
		return BatteryDischarging
	case powerOnline:
		return ExternalPowerIdle
	default:
		return BatteryDirectionUnknown
	}
}

// Profile 返回供电状态对应的属性描述；未知枚举值回退为 SupplyUnavailable。
func (s SupplyState) Profile() SupplyProfile {
	if p, ok := profiles[s]; ok {
		return p
	}
	return profiles[SupplyUnavailable]
}

// BatteryReading 表示本机所有在用电池聚合后的状态与电气读数。
type BatteryReading struct {
	SupplyState             SupplyState
	StatusUnavailableReason string
	ActiveBatteryCount      int
	RateAvailable           bool
	RateUnavailableReason   string
	// PowerWatts 为带符号的电池端净功率（正值表示充电，负值表示放电）。
	PowerWatts       float64
	VoltageAvailable bool
	CurrentAvailable bool
	VoltageVolts     float64
	CurrentAmps      float64
	// Percentage 为系统电量百分比，未知时为 -1。
	Percentage  int
	RawReadings []string
}

// NewBatteryReading 构造一个初始未知的电池读数。
func NewBatteryReading() *BatteryReading {
	return &BatteryReading{SupplyState: SupplyUnavailable, Percentage: -1}
}

func (r *BatteryReading) Profile() SupplyProfile { return r.SupplyState.Profile() }
func (r *BatteryReading) StatusAvailable() bool  { return r.Profile().StatusAvailable }
func (r *BatteryReading) PowerOnline() bool      { return r.Profile().PowerOnline }
func (r *BatteryReading) Charging() bool         { return r.Profile().Charging }
func (r *BatteryReading) Discharging() bool      { return r.Profile().Discharging }
