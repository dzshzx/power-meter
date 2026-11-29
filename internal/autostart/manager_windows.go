//go:build windows

package autostart

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"

	"github.com/dzshzx/power-meter/internal/winapp"
)

var (
	errRegisterVerify = errors.New("自启任务写入后的读取校验失败。")
	errDeleteVerify   = errors.New("自启任务删除后的读取校验失败。")
)

// manager 采集单个安装位置的自启状态信息，并执行 policy 基于这些信息生成的计划。
type manager struct {
	// image 是当前运行的程序文件；identity 是其代表的安装路径。
	// 仅当从受保护副本运行时两者才不同。
	image    string
	identity string
	sid      string
	taskName string
	copy     protectedCopy
	elevated bool
}

func newManager(image, sid, taskName, root string, elevated bool) (*manager, error) {
	full, ok := winapp.FullPath(image)
	if !ok {
		return nil, errors.New("not a fully qualified path: " + image)
	}
	c, err := newProtectedCopy(root, sid)
	if err != nil {
		return nil, err
	}
	return &manager{
		image:    full,
		identity: winapp.IdentityFor(full, sid),
		sid:      sid,
		taskName: taskName,
		copy:     c,
		elevated: elevated,
	}, nil
}

func forCurrentProcess() (*manager, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	sid, err := winapp.UserSID()
	if err != nil {
		return nil, err
	}
	root, err := DefaultRoot()
	if err != nil {
		return nil, err
	}
	return newManager(exe, sid, TaskName(sid), root, winapp.IsElevated())
}

// lookupAccount 将任务计划程序可能写入登录触发器的 DOMAIN\user 格式账号名映射为 SID。
func lookupAccount(name string) string {
	sid, _, _, err := windows.LookupSID("", name)
	if err != nil {
		return ""
	}
	return sid.String()
}

// read 返回当前安装视角下的任务状态；遇到外部任务时返回 errForeignTask。
func (m *manager) read(s *scheduler) (state, error) {
	source := m.copy.source()
	text, found, err := s.taskXML(m.taskName)
	if err != nil {
		return state{}, err
	}
	var st state
	if found {
		if st, err = inspectTask(text, m.identity, m.sid, m.copy.exe, source, lookupAccount); err != nil {
			return state{}, err
		}
	}
	return withCopy(st, source, m.identity), nil
}

// readOwn 与 read 类似，但将外部任务视为不存在：它不属于本程序的自启任务，
// 在清理逻辑中也视为未运行当前安装的副本，且绝不改动它。副本位于 Program Files 下，
// 删除它不会让普通进程在该外部任务指向的位置植入文件。
func (m *manager) readOwn(s *scheduler) (st state, foreign bool, err error) {
	st, err = m.read(s)
	if errors.Is(err, errForeignTask) {
		return withCopy(state{}, m.copy.source(), m.identity), true, nil
	}
	return st, false, err
}

func (m *manager) gather(s *scheduler, forSync bool) (facts, error) {
	f := facts{elevated: m.elevated, runningFromCopy: !winapp.SamePath(m.image, m.identity)}
	// 受保护副本从不执行同步，因此无需读取。
	if forSync && f.runningFromCopy {
		return f, nil
	}
	var err error
	if f.task, f.foreign, err = m.readOwn(s); err != nil {
		return f, err
	}
	f.copyOwned = m.copy.ownedBy(m.identity)
	// 仅同步逻辑需要比对文件内容。移除操作绝不能依赖读取用户可写目录中的文件，
	// 以保证卸载器与应用内开关始终能顺利退出自启。
	f.copyMatches = forSync && f.task.exists && f.task.thisCopy && f.task.protected && m.copy.matches(m.image)
	return f, nil
}

func (m *manager) execute(s *scheduler, p plan) error {
	if p.refusal != "" {
		return errors.New(p.refusal)
	}
	if p.deleteTask {
		if err := m.deleteTask(s); err != nil {
			return err
		}
	}
	stopped := 0
	if p.installCopy {
		var err error
		if stopped, err = m.copy.install(m.image, m.identity); err != nil {
			return err
		}
	}
	if p.registerTask {
		if err := m.register(s); err != nil {
			return err
		}
	}
	if p.restartIfStopped && stopped > 0 {
		// 尽力拉起；若失败则由下次登录时启动。
		_ = s.run(m.taskName)
	}
	if p.removeCopy {
		return m.copy.remove()
	}
	return nil
}

// deleteTask 删除当前安装对应的计划任务并重新校验。
func (m *manager) deleteTask(s *scheduler) error {
	if err := s.delete(m.taskName); err != nil {
		return err
	}
	after, _, err := m.readOwn(s)
	if err != nil {
		return err
	}
	if after.thisCopy {
		return errDeleteVerify
	}
	return nil
}

// register 为受保护副本注册计划任务（副本目录须已持有当前安装的文件），并重新校验。
func (m *manager) register(s *scheduler) error {
	text, err := definition(m.copy.exe, m.sid).marshal()
	if err != nil {
		return err
	}
	if err := s.register(m.taskName, text, m.sid, taskSecurity(m.sid)); err != nil {
		return err
	}
	after, err := m.read(s)
	if err != nil {
		return err
	}
	if !after.thisCopy || !after.enabled || !after.protected {
		return errRegisterVerify
	}
	return nil
}

// mutate 在每用户自启锁的保护下执行变更，防止两份程序同时修改自启配置。
func (m *manager) mutate(change func(*scheduler) error) error {
	return withScheduler(func(s *scheduler) error {
		held, err := winapp.WithLock("PowerMeter.Autostart."+m.taskName, 5*time.Second, func() error { return change(s) })
		if err == nil && !held {
			return errBusy
		}
		return err
	})
}

// Read 返回当前安装视角下的任务状态。
func (m *manager) Read() (st state, err error) {
	err = withScheduler(func(s *scheduler) error {
		st, err = m.read(s)
		return err
	})
	return st, err
}

// Enable 在状态仍与用户确认时（expected，来自 Read）一致的前提下，注册当前安装的自启任务。
func (m *manager) Enable(expected state) error {
	return m.mutate(func(s *scheduler) error {
		// 与界面行为一致，未提权时在读取前直接拒绝。
		var actual *state
		if m.elevated {
			st, err := m.read(s)
			if err != nil {
				return err
			}
			actual = &st
		}
		return m.execute(s, enable(m.elevated, &expected, actual))
	})
}

// Disable 删除当前安装的计划任务；若处于提权状态则一并删除受保护副本。
// 外部同名任务保留不变并上报。
func (m *manager) Disable() (r removal, err error) {
	err = m.mutate(func(s *scheduler) error {
		f, err := m.gather(s, false)
		if err != nil {
			return err
		}
		p := disable(f)
		r = p.removal
		return m.execute(s, p)
	})
	return r, err
}

// Synchronize 使受保护副本与当前安装保持一致。受保护副本自身从不执行同步，
// 因为其源目录对普通用户可写。
func (m *manager) Synchronize(apply bool) (r syncResult, err error) {
	err = m.mutate(func(s *scheduler) error {
		f, err := m.gather(s, true)
		if err != nil {
			return err
		}
		p := synchronize(f, apply)
		r = p.sync
		return m.execute(s, p)
	})
	return r, err
}

// Describe 返回开关状态。由于窗口每次激活都会刷新该状态，此处仅读取任务与副本记录的所有者。
func (m *manager) Describe() (Status, error) {
	var status Status
	err := withScheduler(func(s *scheduler) error {
		st, foreign, err := m.readOwn(s)
		status = describe(st, foreign, m.taskName)
		return err
	})
	return status, err
}

// RunSync 对应 --sync-autostart。提权状态下执行同步并返回 0；
// 普通令牌下仅报告提权运行将会做出的变更：3 表示副本过时，5 表示副本未被任务引用，
// 1 表示失败。从不弹出 UAC。
func RunSync() int {
	m, err := forCurrentProcess()
	if err != nil {
		return 1
	}
	r, err := m.Synchronize(m.elevated)
	if err != nil {
		return 1
	}
	return int(r)
}

// RunRemove 对应 --remove-autostart，供卸载器调用：0 表示已移除或本不存在；
// 3 表示任务已删但删除受保护副本需管理员权限重跑；6 表示已移除但保留了
// 不属于本程序的同名任务；1 表示失败。从不弹出 UAC。
func RunRemove() int {
	m, err := forCurrentProcess()
	if err != nil {
		return 1
	}
	r, err := m.Disable()
	if err != nil {
		return 1
	}
	return int(r)
}

// SyncOnStart 供提权启动的 GUI 调用：刷新当前安装的受保护副本，并清理未使用的副本。
// 失败时不阻断启动，留待设置面板展示状态。
func SyncOnStart() {
	if m, err := forCurrentProcess(); err == nil && m.elevated {
		_, _ = m.Synchronize(true)
	}
}

// ReadStatus 为设置面板和托盘菜单提供开关状态。该方法从不失败：
// 读取失败时显示为关闭，并将原因写入 Notice。
func ReadStatus() Status {
	m, err := forCurrentProcess()
	if err == nil {
		var s Status
		if s, err = m.Describe(); err == nil {
			return s
		}
	}
	return readFailed(err.Error())
}

// Change 开启或关闭当前安装的开机自启，并返回用于诊断区域展示的提示文案
// （经 i18n.Diagnostic 翻译的中文原文），若用户取消替换则返回 ""。
// done 为 true 表示自启已按要求完成设置，此时提示用于确认变更结果而非报错。
//
// 开启自启需要提权进程；否则返回引导点击“以管理员身份重新启动”按钮的提示。
// 当开启操作会替换另一份安装的自启（其任务或已记录的受保护副本）时，
// Change 会先以本地化后的标题和问题调用 confirm，仅在返回 true 时继续。
// confirm 在调用方的 goroutine 上执行；confirm 为 nil 时视为取消。
func Change(enable bool, confirm func(title, question string) bool) (notice string, done bool) {
	m, err := forCurrentProcess()
	if err != nil {
		return changeFailed + err.Error(), false
	}
	if !enable {
		r, err := m.Disable()
		if err != nil {
			return changeFailed + err.Error(), false
		}
		return outcome(false, r), true
	}
	return m.change(confirm)
}

func (m *manager) change(confirm func(title, question string) bool) (string, bool) {
	// 在询问是否替换前先校验权限并拒绝未提权操作。
	if !m.elevated {
		return changeFailed + ElevationRequired, false
	}
	st, err := m.Read()
	if err != nil {
		return changeFailed + err.Error(), false
	}
	if other := replaces(st); other != "" && (confirm == nil || !confirm(confirmation(other, m.identity))) {
		return "", false
	}
	if err := m.Enable(st); err != nil {
		return changeFailed + err.Error(), false
	}
	return outcome(true, removed), true
}
