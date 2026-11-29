package autostart

import (
	"strings"

	"github.com/dzshzx/power-meter/internal/i18n"
)

// state 保存读取到的登录任务及当前用户受保护副本的状态。
// 不属于本程序的同名任务视为不存在。
type state struct {
	exists   bool
	enabled  bool
	thisCopy bool
	// protected 表示任务运行的是当前用户仅管理员可写的受保护副本。
	protected bool
	// executable 是拥有当前自启配置安装的路径（即受保护副本记录的源路径）；
	// target 是任务实际执行的文件路径。
	executable   string
	target       string
	registration string
	repairReason string
	// otherCopy 是当前用户受保护副本中记录的非本安装路径。
	// 启用自启将覆盖该副本，而另一份安装的任务可能仍在运行它。
	otherCopy string
}

// syncResult 表示 --sync-autostart 的检查或同步结果，其枚举值即对应退出码。
type syncResult int

const (
	syncCurrent syncResult = 0
	// syncStaleCopy 表示当前安装的任务正在运行已过时的受保护副本。
	syncStaleCopy syncResult = 3
	// syncOrphanCopy 表示没有任何任务运行当前安装的受保护副本。
	syncOrphanCopy syncResult = 5
)

// removal 表示 --remove-autostart 的结果，其枚举值即对应退出码（1 为失败，2 为参数无效）。
type removal int

const (
	removed removal = 0
	// removalCopyNeedsElevation 表示当前安装的任务已删除，但清理受保护副本需以管理员身份重跑。
	removalCopyNeedsElevation removal = 3
	// removalForeignTaskKept 表示当前安装的自启已移除，但保留了未通过归属校验的同名任务，
	// 留待用户自行删除。
	removalForeignTaskKept removal = 6
)

// facts 保存 manager 在做决策前采集到的全部事实。
type facts struct {
	task    state
	foreign bool
	// runningFromCopy 表示当前进程自身就是受保护副本；其源路径对普通用户可写，
	// 因此绝不从中同步。
	runningFromCopy bool
	// copyOwned 表示副本记录的源路径即当前安装。
	copyOwned bool
	// copyMatches 表示副本内容与当前安装的文件完全一致。
	copyMatches bool
	elevated    bool
}

// plan 表示一条执行计划，manager 按如下顺序执行：删除任务、安装副本、注册任务、
// 重启被终止的实例、移除副本。存在 refusal 时不执行任何操作。
type plan struct {
	sync         syncResult
	removal      removal
	deleteTask   bool
	installCopy  bool
	registerTask bool
	// restartIfStopped 表示重启在安装副本时被终止的登录自启实例。
	restartIfStopped bool
	removeCopy       bool
	refusal          string
}

// Status 描述设置面板和托盘菜单中的自启开关状态：On 控制开关勾选状态；
// Notice 是诊断区域使用的中文原文（经 i18n.Diagnostic 翻译）；
// Tooltip 已转为当前界面语言。
type Status struct {
	On      bool
	Notice  string
	Tooltip string
}

// 拒绝提示与状态通知：经 i18n.Diagnostic 翻译的中文原文。
const (
	ElevationRequired        = "请先点击下方“以管理员身份重新启动”，再勾选开机自启。"
	elevationRequiredForCopy = "写入或删除自启副本需要管理员权限。"
	changedElsewhere         = "自启任务已被另一份程序修改，请重新读取并确认后再试。"
	// foreignTaskNotice 是以 {0} 结尾的翻译键，其后直接拼接任务名原文。
	foreignTaskNotice = "同名自启任务不属于本程序，已保留未改；如不再需要，请在任务计划程序库中手工删除："
	readFailedNotice  = "自启状态读取失败："
	changeFailed      = "自启设置未完成："
)

// synchronize 更新过时的副本，并移除无任务使用的副本。
// 当 apply 为 false 时，仅返回提权运行将会做出的变更结论。
func synchronize(f facts, apply bool) plan {
	var p plan
	if f.runningFromCopy {
		return p
	}
	t := f.task
	runsCopy := t.exists && t.thisCopy && t.protected
	var needed syncResult
	switch {
	case runsCopy && f.copyMatches:
		needed = syncCurrent
	case runsCopy:
		needed = syncStaleCopy
	case f.copyOwned:
		needed = syncOrphanCopy
	default:
		needed = syncCurrent
	}
	p.sync = needed
	if !apply || needed == syncCurrent {
		return p
	}
	if !f.elevated {
		p.refusal = elevationRequiredForCopy
		return p
	}
	p.sync = syncCurrent
	if needed == syncStaleCopy {
		p.installCopy, p.restartIfStopped = true, t.enabled
	} else {
		p.removeCopy = true
	}
	return p
}

// disable 删除当前安装的任务；若处于提权状态则一并删除副本。
// 外部同名任务保持不变并上报；当需要提权清理副本时，removalCopyNeedsElevation
// 优先返回，因为提权重跑后会再次检测到该外部任务。
func disable(f facts) plan {
	p := plan{deleteTask: f.task.exists && f.task.thisCopy, removal: removed}
	if f.foreign {
		p.removal = removalForeignTaskKept
	}
	switch {
	case !f.copyOwned:
	case !f.elevated:
		p.removal = removalCopyNeedsElevation
	default:
		p.removeCopy = true
	}
	return p
}

// enable 注册当前安装的自启。所有受保护任务的执行目标相同，因此副本记录的所有者
// 也是用户确认内容的一部分；未提权时 manager 不会读取现状，传入的 actual 为 nil。
func enable(elevated bool, expected, actual *state) plan {
	switch {
	case !elevated:
		return plan{refusal: ElevationRequired}
	case !unchanged(expected, actual):
		return plan{refusal: changedElsewhere}
	}
	return plan{installCopy: true, registerTask: true, restartIfStopped: true}
}

// unchanged 判断自启状态是否仍与用户确认时一致：任务定义、任务所有者与受保护副本所有者均未变化。
func unchanged(expected, actual *state) bool {
	return expected != nil && actual != nil && expected.exists == actual.exists &&
		expected.registration == actual.registration &&
		strings.EqualFold(expected.executable, actual.executable) &&
		strings.EqualFold(expected.otherCopy, actual.otherCopy)
}

// replaces 返回启用自启时将被替换的另一份安装路径：即另一份安装的同名任务所有者，
// 或当前安装不拥有的受保护副本的源路径。返回 "" 表示启用无需确认。
func replaces(s state) string {
	if s.exists && !s.thisCopy {
		return s.executable
	}
	return s.otherCopy
}

// confirmation 生成启用自启替换另一份安装前窗口弹出确认框所用的标题与问题（当前界面语言）。
func confirmation(other, identity string) (title, question string) {
	return i18n.Get("更换自启程序"), i18n.Format("自启当前指向：\n{0}\n\n更换为：\n{1}？", other, identity)
}

// describe 根据读取到的状态生成开关描述。外部同名任务显示为关闭且不改动，
// 并在提示中说明应在何处手工删除。
func describe(task state, foreign bool, taskName string) Status {
	s := Status{On: task.thisCopy && task.enabled}
	switch {
	case foreign:
		s.Notice = foreignTaskNotice + taskName
	case task.thisCopy && task.repairReason != "":
		s.Notice = task.repairReason
	}
	if other := replaces(task); other != "" {
		s.Tooltip = i18n.Format("当前自启指向：{0}；勾选可确认更换。", other)
	} else {
		s.Tooltip = i18n.Get("当前 Windows 账号登录后自动以管理员权限启动，并常驻托盘（运行仅管理员可写的受保护副本）。移动程序位置后需重新启用。")
	}
	return s
}

// readFailed 生成自启读取失败时的开关状态：显示为关闭并附带原因；
// 切换开关时会先重新读取自启状态。
func readFailed(reason string) Status {
	return Status{Notice: readFailedNotice + reason}
}

// outcome 返回应用内开关完成自启变更后的状态通知。
func outcome(enabled bool, r removal) string {
	switch {
	case enabled:
		return "已启用开机自启：登录后以管理员权限运行受保护副本，在托盘显示。"
	case r == removalCopyNeedsElevation:
		return "已关闭此程序的开机自启；受保护副本将在下次以管理员身份启动时删除。"
	}
	return "已关闭此程序的开机自启。"
}
