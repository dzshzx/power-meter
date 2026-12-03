// Package cli 负责统一解析命令行参数并决定启动时的提权行为。
// 有效的 Route 已将对应命令所需的全部参数转换完毕，分发逻辑无需再次读取原始参数。
package cli

import (
	"errors"
	"strconv"
	"strings"
	"syscall"
)

// 命令列表。默认启动 GUI，其余命令采用选项形式。
const (
	GUI               = "gui"
	RemoveAutostart   = "--remove-autostart"
	SyncAutostart     = "--sync-autostart"
	SelfTest          = "--self-test"
	ThirdPartyNotices = "--third-party-notices"
	Screenshot        = "--screenshot"
	PowerProbe        = "--power-probe"
	TrayPreview       = "--tray-preview"
)

// GUI 启动标记：均用于启动窗口且必须单独传入。
const (
	NoElevate          = "--no-elevate"
	ElevationAttempted = "--elevation-attempted"
	Autostart          = "--autostart"
	Handoff            = "--handoff"
)

// Route 表示解析后的命令行路由。
type Route struct {
	Command string
	Valid   bool
	// SuppressElevation 表示传入了 GUI 启动标记，窗口启动时不再自行请求提权。
	SuppressElevation bool
	// StartHidden 表示由登录自启任务触发，启动后直接隐藏到托盘。
	StartHidden bool
	// Handoff 表示当前进程由提权请求拉起。
	Handoff bool
	// Path 是需要写入文件的 CLI 命令所使用的输出路径。
	Path    string
	Seconds int
	// DPI 是截图使用的 DPI；0 表示使用主显示器 DPI。
	DPI             int
	TrayGlyph       string
	TrayDischarging bool
}

// argument 解析单个命令的位置参数；返回 false 时路由无效。
type argument func(r *Route, values []string) bool

var commands = map[string]argument{
	RemoveAutostart:   none,
	SyncAutostart:     none,
	SelfTest:          output,
	ThirdPartyNotices: output,
	Screenshot:        screenshot,
	PowerProbe:        probe,
	TrayPreview:       trayPreview,
}

// Parse 解析不含程序名的命令行参数。命令名不区分大小写；
// 不支持帮助、版本、响应文件或指令，任何未知参数均视为无效。
func Parse(args []string) Route {
	r := Route{Command: GUI, Seconds: 5}
	if len(args) == 0 {
		r.Valid = true
		return r
	}
	first := strings.ToLower(args[0])
	switch first {
	case NoElevate, ElevationAttempted, Autostart, Handoff:
		r.Valid = len(args) == 1
		r.SuppressElevation = true
		r.StartHidden = first == Autostart
		r.Handoff = first == ElevationAttempted || first == Handoff
		return r
	}
	parse, ok := commands[first]
	if !ok {
		return r
	}
	r.Command = first
	r.Valid = parse(&r, args[1:])
	return r
}

func none(_ *Route, values []string) bool { return len(values) == 0 }

func output(r *Route, values []string) bool {
	return len(values) == 1 && setPath(r, values[0])
}

func setPath(r *Route, path string) bool {
	r.Path = path
	return strings.TrimSpace(path) != ""
}

func probe(r *Route, values []string) bool { return pathAndInteger(r, values, 1, 3600, &r.Seconds) }

func screenshot(r *Route, values []string) bool { return pathAndInteger(r, values, 96, 768, &r.DPI) }

// pathAndInteger 解析输出路径及 [lo, hi] 范围内的可选整数并写入 n。
func pathAndInteger(r *Route, values []string, lo, hi int, n *int) bool {
	if len(values) < 1 || len(values) > 2 || !setPath(r, values[0]) {
		return false
	}
	if len(values) == 1 {
		return true
	}
	v, ok := integer(values[1], lo, hi)
	*n = v
	return ok
}

func trayPreview(r *Route, values []string) bool {
	if len(values) != 3 || !setPath(r, values[0]) || strings.TrimSpace(values[1]) == "" {
		return false
	}
	r.TrayGlyph = values[1]
	switch strings.ToLower(values[2]) {
	case "charging":
	case "discharging":
		r.TrayDischarging = true
	default:
		return false
	}
	return true
}

func integer(text string, lo, hi int) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	return n, err == nil && n >= lo && n <= hi
}

// ElevationResult 表示提权后的新实例是否已接管运行；若未接管，则附带继续普通模式的原因。
type ElevationResult struct {
	Started bool
	Message string
}

// 提权状态提示：以中文为源文案，展示时按界面语言翻译。
const (
	MessageAdmin     = "管理员模式"
	MessageOrdinary  = "普通模式：平台功率可能需要管理员权限。"
	MessageNotStart  = "管理员启动未成功，继续普通模式。"
	MessageCancelled = "已取消管理员授权，继续普通模式。"
	MessageFailed    = "管理员启动失败，继续普通模式："
)

// Decide 在普通权限下直接启动 GUI 时请求一次提权；其余路由或已提权进程均按现状运行。
// launch 是唯一的系统调用入口，便于测试在不弹出 UAC 的情况下验证逻辑。
func Decide(r Route, elevated bool, launch func() ElevationResult) ElevationResult {
	if !r.Valid || r.Command != GUI || elevated || r.SuppressElevation {
		if elevated {
			return ElevationResult{Message: MessageAdmin}
		}
		return ElevationResult{Message: MessageOrdinary}
	}
	return launch()
}

// errCancelled 对应 ERROR_CANCELLED，表示用户取消了 UAC 授权提示。
const errCancelled = syscall.Errno(1223)

// Launch 执行提权请求并将其结果转换为 ElevationResult；取消或失败时保留普通模式窗口并给出原因。
func Launch(start func() (bool, error)) ElevationResult {
	started, err := start()
	switch {
	case errors.Is(err, errCancelled):
		return ElevationResult{Message: MessageCancelled}
	case err != nil:
		return ElevationResult{Message: MessageFailed + err.Error()}
	case !started:
		return ElevationResult{Message: MessageNotStart}
	}
	return ElevationResult{Started: true}
}
