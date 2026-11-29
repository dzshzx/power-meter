package meter

import (
	"math"
	"strconv"
	"time"

	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/power"
)

// Tone 表示文本的配色语义；窗口将其映射为具体颜色，ToneAccent 使用当前供电状态的主色调。
type Tone int

const (
	ToneInk Tone = iota
	// ToneMuted 用于弱化显示的文本，如说明标题和估算辅助数值。
	ToneMuted
	// ToneNumericMuted 用于估算主读数：较主文字稍浅，在大字号下仍清晰易读。
	ToneNumericMuted
	ToneAccent
	// ToneUnavailable 用于无有效数值时的占位文本（如 N/A 和 "--"）。
	ToneUnavailable
)

// SupplyIcon 表示供电状态对应的图标类型。
type SupplyIcon int

const (
	IconNone SupplyIcon = iota
	IconExternalPower
	IconCharging
	IconBattery
	IconAlert
)

// Readout 表示带配色语义和悬停提示的单条文本读数。
type Readout struct {
	Text    string
	Tone    Tone
	Tooltip string
}

// TrendView 表示所选功率边界的 30 分钟走势视图及已本地化的标签；图表组件只需按像素列分桶并绘制。
type TrendView struct {
	Series *TrendSeries
	// AxisLabels 依次对应左端、三分之一处、三分之二处和右端的坐标轴标签。
	AxisLabels [4]string
	// Recorded 在窗口尚未填满时显示已记录时长，填满后为空字符串。
	Recorded string
	// PeakLabel 显示绝对值最大的峰值读数，无数据时为空。
	PeakLabel string
	Empty     string
	Tooltip   string
}

// 辅助读数行的固定顺序索引。
const (
	BatteryRow = iota
	CPUPackageRow
	PlatformRow
	WholeSystemRow
)

// View 包含窗口与托盘在某一时刻展示的全部已本地化内容，不含具体颜色或控件实例。
type View struct {
	Accent         power.Accent
	Title          Readout
	Headline       Readout
	Supply         Readout
	SupplyIcon     SupplyIcon
	VoltageCaption string
	Voltage        string
	CurrentCaption string
	Current        string
	Percentage     string
	// BatteryLevel 为电池电量百分比，未知时为 -1。
	BatteryLevel   int
	BatteryTone    Tone
	AverageCaption string
	AverageValue   string
	AverageTone    Tone
	AverageTooltip string
	PeakCaption    string
	PeakValue      string
	PeakTone       Tone
	PeakTooltip    string
	// Rows 依次为：电池端净功率、CPU 包功率、平台功率、整机功率。
	Rows                [4]Readout
	WholeCaption        string
	WholeCaptionTooltip string
	// Diagnostics 仅包含传感器测量不可用原因；提权与启动提示由窗口层负责。
	Diagnostics []string
	// ElevationHelps 表示以管理员身份重启可使当前缺失的读数变为可用。
	ElevationHelps bool
	Trend          TrendView
	// TrayGlyph 在首次取得读数前为空，此时托盘保持显示应用图标。
	TrayGlyph   string
	TrayTooltip string
	Updated     string
}

const wholeSystemFormula = "外电：平台功率 + 带符号的电池端净功率，未含转换损耗。\n电池供电：电池端放电功率。CPU 包已包含在平台功率内。"

// Session 维护功率监测的展示状态：当前模式、最新快照、统计历史和传感器异常信息。
// 每次操作均返回完整的 View，确保主读数、明细行、统计值与托盘出自同一次采集。
type Session struct {
	history       History
	trend         Trend
	mode          Mode
	latest        *power.Snapshot
	failed        bool
	failure       string
	timestamp     time.Time
	hasTimestamp  bool
	wholeBoundary power.Boundary
}

// NewSession 创建以 mode 为初始展示模式的会话。
func NewSession(mode Mode) *Session {
	return &Session{mode: mode, wholeBoundary: power.EstimatedSystemInput}
}

// Mode 返回当前选中的展示模式。
func (s *Session) Mode() Mode { return s.mode }

// Observe 记录一次功率快照并更新统计和走势数据。
func (s *Session) Observe(snapshot *power.Snapshot) *View {
	s.latest = snapshot
	s.failed, s.failure = false, ""
	s.timestamp, s.hasTimestamp = snapshot.Timestamp, true
	if snapshot.WholeSystem != nil {
		s.wholeBoundary = snapshot.WholeSystem.Boundary
	}
	s.trend.Add(snapshot.ElapsedSeconds, snapshot.WholeSystem, snapshot.BatteryTerminal)
	s.appendLatest()
	return s.Render()
}

// Fail 在采集失败时清除最新读数和统计窗口，直至下次采集成功；走势保留历史数据并在此处断开折线。
func (s *Session) Fail(reason string) *View {
	s.latest = nil
	s.failed, s.failure = true, reason
	s.history.Clear()
	s.trend.Break()
	return s.Render()
}

// SetMode 切换到新模式并重置统计窗口（若已有最新读数则立即写入首条）；两种边界的走势始终同步记录，因此走势图直接保留。
func (s *Session) SetMode(next Mode) *View {
	if s.mode != next {
		s.mode = next
		s.history.Clear()
	}
	if s.latest != nil && s.history.Len() == 0 {
		s.appendLatest()
	}
	return s.Render()
}

// Render 根据当前状态重新生成视图，不记录新的采样数据。
func (s *Session) Render() *View {
	switch {
	case s.latest != nil:
		return s.readingView(s.latest)
	case s.failed:
		return s.failureView()
	default:
		return s.initialView()
	}
}

func (s *Session) appendLatest() {
	reading := s.latest.Battery
	if reading == nil {
		reading = power.NewBatteryReading()
	}
	s.history.Add(s.latest.ElapsedSeconds, s.mode, reading.SupplyState, s.selected(s.latest))
}

func (s *Session) selected(snapshot *power.Snapshot) *power.Sample {
	if s.mode == Battery {
		return snapshot.BatteryTerminal
	}
	return snapshot.WholeSystem
}

func (s *Session) selectedBoundary(selected *power.Sample) power.Boundary {
	if selected == nil {
		return s.wholeBoundary
	}
	return selected.Boundary
}

func (s *Session) readingView(snapshot *power.Snapshot) *View {
	reading := snapshot.Battery
	if reading == nil {
		reading = power.NewBatteryReading()
	}
	profile := reading.Profile()
	selected := s.selected(snapshot)
	headline := watts(selected)
	v := &View{Accent: profile.Accent}
	v.Supply = Readout{Text: i18n.Get(supplyCaptionKey(reading.SupplyState)), Tone: ToneAccent}
	v.SupplyIcon = supplyIconFor(reading.SupplyState)
	v.Headline = Readout{Text: headline, Tone: headlineTone(selected, profile.Accent)}
	if selected != nil {
		if selected.Available {
			v.Headline.Tooltip = i18n.Diagnostic(selected.Source)
		} else {
			v.Headline.Tooltip = i18n.Diagnostic(selected.UnavailableReason)
		}
	}
	voltage, current := "--.-- V", "≈ --.-- A"
	if reading.VoltageAvailable {
		voltage = Number(reading.VoltageVolts, 2) + " V"
	}
	if reading.CurrentAvailable {
		current = "≈ " + Number(reading.CurrentAmps, 2) + " A"
	}
	electrical(v, voltage, current)
	v.Percentage = "--%"
	if reading.Percentage >= 0 {
		v.Percentage = strconv.Itoa(reading.Percentage) + "%"
	}
	v.BatteryLevel = reading.Percentage
	v.BatteryTone = ToneAccent
	if profile.Accent == power.AccentIdle {
		v.BatteryTone = ToneMuted
	}
	v.Rows = [4]Readout{row(snapshot.BatteryTerminal), row(snapshot.CPUPackage), row(snapshot.Platform), row(snapshot.WholeSystem)}
	boundary := s.selectedBoundary(selected)
	v.Title = Readout{Text: i18n.Get(boundary.Label()), Tone: ToneMuted, Tooltip: s.titleTooltip(v.Rows)}
	s.wholeSystemCaption(v)
	v.Diagnostics = diagnostics(snapshot, selected)
	v.ElevationHelps = elevationHelps(snapshot)
	v.TrayGlyph = "--"
	if w, ok := selected.Value(); ok {
		v.TrayGlyph = trayGlyph(w)
	}
	v.TrayTooltip = i18n.Get(boundary.Label()) + ": " + headline
	v.Updated = s.updatedText()
	s.statistics(v, selected != nil && selected.Kind == power.Estimated)
	estimated := s.mode == WholeSystem && s.wholeBoundary == power.EstimatedSystemInput
	if selected != nil {
		estimated = selected.Kind == power.Estimated
	}
	s.trendView(v, estimated)
	return v
}

func (s *Session) failureView() *View {
	reason := i18n.Diagnostic(s.failure)
	v := &View{Accent: power.AccentError}
	v.Supply = Readout{Text: i18n.Get("传感器异常"), Tone: ToneAccent}
	v.SupplyIcon = IconAlert
	v.Headline = Readout{Text: "N/A", Tone: ToneUnavailable, Tooltip: reason}
	electrical(v, "-- V", "≈ -- A")
	v.Percentage = "--%"
	v.BatteryLevel = -1
	v.BatteryTone = ToneAccent
	for i := range v.Rows {
		v.Rows[i] = Readout{Text: "N/A", Tone: ToneUnavailable, Tooltip: reason}
	}
	v.Title = Readout{Text: i18n.Get(s.idleBoundary().Label()), Tone: ToneMuted, Tooltip: s.titleTooltip(v.Rows)}
	s.wholeSystemCaption(v)
	v.Diagnostics = []string{reason}
	v.TrayGlyph = "--"
	modeKey := "整机功率"
	if s.mode == Battery {
		modeKey = "电池端净功率"
	}
	v.TrayTooltip = i18n.Get(modeKey) + ": N/A"
	v.Updated = s.updatedText()
	s.statistics(v, false)
	s.trendView(v, s.mode == WholeSystem && s.wholeBoundary == power.EstimatedSystemInput)
	return v
}

// initialView 仅在首次采集完成前展示。
func (s *Session) initialView() *View {
	v := &View{Accent: power.AccentCharging}
	v.Supply = Readout{Text: i18n.Get("正在读取"), Tone: ToneMuted}
	v.SupplyIcon = IconNone
	v.Headline = Readout{Text: "--.-- W", Tone: ToneAccent}
	electrical(v, "--.-- V", "≈ --.-- A")
	v.Percentage = "--%"
	v.BatteryLevel = -1
	v.BatteryTone = ToneAccent
	for i := range v.Rows {
		v.Rows[i] = Readout{Text: "--", Tone: ToneInk}
	}
	v.Title = Readout{Text: i18n.Get(s.idleBoundary().Label()), Tone: ToneMuted, Tooltip: s.titleTooltip(v.Rows)}
	s.wholeSystemCaption(v)
	v.Diagnostics = []string{}
	v.TrayTooltip = i18n.AppName() + ": " + i18n.Get("正在读取")
	v.Updated = s.updatedText()
	s.statistics(v, false)
	s.trendView(v, false)
	return v
}

func (s *Session) idleBoundary() power.Boundary {
	if s.mode == Battery {
		return power.BatteryTerminal
	}
	return s.wholeBoundary
}

// titleTooltip 按对应明细行的方式说明主读数的计算口径。
func (s *Session) titleTooltip(rows [4]Readout) string {
	if s.mode == WholeSystem {
		return i18n.Get(wholeSystemFormula)
	}
	return rows[BatteryRow].Tooltip
}

// wholeSystemCaption 跟随最近一次整机功率读数的边界，因为该行的口径随供电状态变化。
func (s *Session) wholeSystemCaption(v *View) {
	v.WholeCaption = i18n.Get(s.wholeBoundary.Label())
	v.WholeCaptionTooltip = i18n.Get(wholeSystemFormula)
}

func (s *Session) updatedText() string {
	if !s.hasTimestamp {
		return "--:--:--"
	}
	return s.timestamp.Format("15:04:05")
}

func diagnostics(snapshot *power.Snapshot, selected *power.Sample) []string {
	lines := []string{}
	for _, sample := range []*power.Sample{snapshot.BatteryTerminal, snapshot.CPUPackage, snapshot.Platform} {
		if sample != nil && !sample.Available {
			lines = append(lines, i18n.Get(sample.Boundary.Label())+": "+i18n.Diagnostic(sample.UnavailableReason))
		}
	}
	// 若整机功率不可用仅由平台功率不可用导致，则平台行已给出原因，无需重复展示。
	platform := snapshot.Platform
	explained := platform != nil && !platform.Available && selected != nil &&
		selected.UnavailableReason == platform.UnavailableReason
	if selected != nil && !selected.Available && selected.Boundary != power.BatteryTerminal && !explained {
		lines = append(lines, i18n.Get(selected.Boundary.Label())+": "+i18n.Diagnostic(selected.UnavailableReason))
	}
	return lines
}

func (s *Session) statistics(v *View, estimated bool) {
	average, hasAverage, coverage := s.history.Average()
	peak, hasPeak := s.history.Peak()
	prefix := ""
	if estimated {
		prefix = "≈ "
	}
	duration := s.history.Duration(PeakWindow)
	v.AverageTooltip = i18n.Format("10 分钟均值 · 有效 {0}", elapsed(coverage))
	v.PeakTooltip = i18n.Format("5 分钟峰值 · 最近 {0}", elapsed(duration))
	// 窗口尚未填满时显示当前已覆盖时长，数值仍按已有读数计算。
	if coverage >= AverageWindow-0.000001 {
		v.AverageCaption = i18n.Get("10 分钟均值")
	} else {
		v.AverageCaption = i18n.Format("均值 · {0}/10分", secondsOrMinutes(coverage, "{0}秒", "{0}分"))
	}
	if duration >= PeakWindow-0.000001 {
		v.PeakCaption = i18n.Get("5 分钟峰值")
	} else {
		v.PeakCaption = i18n.Format("峰值 · {0}/5分", secondsOrMinutes(duration, "{0}秒", "{0}分"))
	}
	v.AverageValue, v.AverageTone = "-- W", ToneUnavailable
	if hasAverage {
		v.AverageValue, v.AverageTone = prefix+Number(average, 2)+" W", ToneInk
	}
	v.PeakValue, v.PeakTone = "-- W", ToneUnavailable
	if hasPeak {
		v.PeakValue, v.PeakTone = prefix+Number(peak, 2)+" W", ToneInk
	}
}

// secondsOrMinutes 在不足一分钟时取整秒显示，满一分钟后取整分显示。
func secondsOrMinutes(seconds float64, secondsKey, minutesKey string) string {
	if seconds < 60 {
		return i18n.Format(secondsKey, strconv.Itoa(int(math.Floor(seconds))))
	}
	return i18n.Format(minutesKey, strconv.Itoa(int(math.Floor(seconds/60))))
}

func elapsed(seconds float64) string {
	total := int(math.Floor(seconds))
	return i18n.Format("{0} 分 {1} 秒", total/60, total%60)
}

func electrical(v *View, voltage, current string) {
	v.VoltageCaption = i18n.Get("电池端电压")
	v.Voltage = voltage
	v.CurrentCaption = i18n.Get("电流")
	v.Current = current
}

// elevationHelps 仅当需要提权的平台功率计数器未取得权限时返回 true。
func elevationHelps(snapshot *power.Snapshot) bool {
	p := snapshot.Platform
	return p != nil && !p.Available && p.UnavailableReason == power.ReasonElevationRequired
}

func (s *Session) trendView(v *View, estimated bool) {
	series := s.trend.Series(s.mode)
	t := TrendView{Series: series}
	if series.Full() || series.Count() == 0 {
		t.AxisLabels = [4]string{i18n.Get("−30 分"), Number(-20, 0), Number(-10, 0), i18n.Get("现在")}
	} else {
		t.AxisLabels = [4]string{"0", "10", "20", i18n.Get("30 分")}
	}
	if series.Count() > 0 && !series.Full() {
		t.Recorded = secondsOrMinutes(series.Recorded, "已记录 {0} 秒", "已记录 {0} 分钟")
	}
	if _, w, ok := series.Peak(); ok {
		prefix := ""
		if estimated {
			prefix = "≈ "
		}
		t.PeakLabel = i18n.Format("峰值 {0}", prefix+Number(w, 2)+" W")
	}
	switch {
	case series.Count() == 0 && s.latest == nil && !s.failed:
		t.Empty = i18n.Get("等待第一次读数")
	case s.mode == Battery:
		t.Empty = i18n.Get("电池端功率不可用，暂无走势")
	default:
		t.Empty = i18n.Get("整机功率不可用，暂无走势")
	}
	t.Tooltip = i18n.Get("最近 30 分钟，每秒一个读数；峰值是绝对值最大的读数，与 5 分钟峰值规则相同。")
	v.Trend = t
}

// row 将不可用的数据源展示为 N/A 并在悬停提示中附带原因；绝不用相邻边界的数值顶替。
func row(sample *power.Sample) Readout {
	if sample == nil {
		return Readout{Text: "N/A", Tone: ToneUnavailable, Tooltip: i18n.Get("无数据")}
	}
	if !sample.Available {
		return Readout{Text: "N/A", Tone: ToneUnavailable, Tooltip: i18n.Diagnostic(sample.UnavailableReason)}
	}
	tone := ToneInk
	if sample.Kind == power.Estimated {
		tone = ToneMuted
	}
	return Readout{Text: watts(sample), Tone: tone, Tooltip: i18n.Diagnostic(sample.Source)}
}

// headlineTone 让外接电源未充放电时的实测主读数保持主文字色：灰色的空闲状态色调会让有效读数看起来像不可用。
func headlineTone(selected *power.Sample, accent power.Accent) Tone {
	switch {
	case !selected.IsAvailable():
		return ToneUnavailable
	case selected.Kind == power.Estimated:
		return ToneNumericMuted
	case accent == power.AccentIdle:
		return ToneInk
	default:
		return ToneAccent
	}
}

// watts 格式化功率读数；估算值始终带有 ≈ 前缀。
func watts(sample *power.Sample) string {
	if !sample.IsAvailable() {
		return "N/A"
	}
	prefix := ""
	if sample.Kind == power.Estimated {
		prefix = "≈ "
	}
	return prefix + Number(sample.Watts, 2) + " W"
}

// trayGlyph 返回托盘图标上显示的整瓦数文本。
func trayGlyph(w float64) string {
	w = math.Abs(w)
	if w >= 99.5 {
		return "99+"
	}
	return strconv.Itoa(int(math.Round(w)))
}

func supplyCaptionKey(state power.SupplyState) string {
	switch state {
	case power.ExternalPowerIdle:
		return "已接电源 · 未充电"
	case power.ExternalPowerCharging:
		return "已接电源 · 充电中"
	case power.ExternalPowerSupplemented:
		return "已接电源 · 电池补充"
	case power.ExternalPowerDirectionUnknown:
		return "已接电源 · 状态未知"
	case power.BatteryDischarging:
		return "电池供电 · 放电中"
	case power.BatteryDirectionUnknown:
		return "电池供电 · 速率未知"
	case power.SupplyInconsistent:
		return "电池状态异常"
	default:
		return "电池不可用"
	}
}

func supplyIconFor(state power.SupplyState) SupplyIcon {
	switch state {
	case power.ExternalPowerIdle, power.ExternalPowerSupplemented, power.ExternalPowerDirectionUnknown:
		return IconExternalPower
	case power.ExternalPowerCharging:
		return IconCharging
	case power.BatteryDischarging, power.BatteryDirectionUnknown:
		return IconBattery
	default:
		return IconAlert
	}
}
