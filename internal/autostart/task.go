package autostart

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"github.com/dzshzx/power-meter/internal/winapp"
)

const (
	taskPrefix = "PowerMeter.Logon."
	// taskOwner 标识本程序注册的唯一任务结构。
	taskOwner     = "PowerMeter.Logon.v1"
	taskArguments = "--autostart"
	// taskSecurityPrefix：授予 SYSTEM 与 Administrators 完全控制权；
	// 同一用户的普通令牌仅可读取、运行和删除该任务（以支持每用户卸载），
	// 但无法改写其提权动作。受保护的 DACL 会阻止任务计划程序自动追加主体 ACE。
	// 任务执行的程序本身也位于仅管理员可写的目录中。
	taskSecurityPrefix = "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGXSD;;;"
	taskNamespace      = "http://schemas.microsoft.com/windows/2004/02/mit/task"
)

// TaskName 返回指定 SID 对应的用户登录自启任务名。
func TaskName(sid string) string { return taskPrefix + sid }

func taskSecurity(sid string) string { return taskSecurityPrefix + sid + ")" }

var (
	// errForeignTask：存在同名任务，但其结构并非本程序注册的格式（由用户或其他程序修改）。
	// 本程序绝不修改此类任务；移除自启时将其视为非本程序任务予以保留。
	errForeignTask = errors.New("同名任务不属于本程序，未修改。")
	// errBusy：另一份程序正持有自启锁。
	errBusy = errors.New("另一份程序正在修改自启，请稍后重试。")
)

// taskDefinition 描述本程序读写的任务计划程序 XML 结构。
// 可选元素使用指针字段，缺失时在解析阶段按架构默认值处理。
type taskDefinition struct {
	XMLName          xml.Name         `xml:"Task"`
	Version          string           `xml:"version,attr,omitempty"`
	Namespace        string           `xml:"xmlns,attr,omitempty"`
	RegistrationInfo taskRegistration `xml:"RegistrationInfo"`
	Triggers         taskTriggers     `xml:"Triggers"`
	Principals       taskPrincipals   `xml:"Principals"`
	Settings         taskSettings     `xml:"Settings"`
	Actions          taskActions      `xml:"Actions"`
}

type taskRegistration struct {
	Source string `xml:"Source,omitempty"`
}

type taskTriggers struct {
	Logon []logonTrigger `xml:"LogonTrigger"`
	Other []anyElement   `xml:",any"`
}

type logonTrigger struct {
	Enabled *bool   `xml:"Enabled,omitempty"`
	UserID  *string `xml:"UserId,omitempty"`
}

type taskPrincipals struct {
	Principal []taskPrincipal `xml:"Principal"`
}

type taskPrincipal struct {
	ID        string  `xml:"id,attr,omitempty"`
	UserID    *string `xml:"UserId,omitempty"`
	LogonType *string `xml:"LogonType,omitempty"`
	RunLevel  *string `xml:"RunLevel,omitempty"`
}

type taskSettings struct {
	MultipleInstancesPolicy    *string       `xml:"MultipleInstancesPolicy,omitempty"`
	DisallowStartIfOnBatteries *bool         `xml:"DisallowStartIfOnBatteries,omitempty"`
	StopIfGoingOnBatteries     *bool         `xml:"StopIfGoingOnBatteries,omitempty"`
	AllowHardTerminate         *bool         `xml:"AllowHardTerminate,omitempty"`
	StartWhenAvailable         *bool         `xml:"StartWhenAvailable,omitempty"`
	RunOnlyIfNetworkAvailable  *bool         `xml:"RunOnlyIfNetworkAvailable,omitempty"`
	IdleSettings               *idleSettings `xml:"IdleSettings,omitempty"`
	AllowStartOnDemand         *bool         `xml:"AllowStartOnDemand,omitempty"`
	Enabled                    *bool         `xml:"Enabled,omitempty"`
	Hidden                     *bool         `xml:"Hidden,omitempty"`
	RunOnlyIfIdle              *bool         `xml:"RunOnlyIfIdle,omitempty"`
	WakeToRun                  *bool         `xml:"WakeToRun,omitempty"`
	ExecutionTimeLimit         *string       `xml:"ExecutionTimeLimit,omitempty"`
	Priority                   *int          `xml:"Priority,omitempty"`
}

type idleSettings struct {
	StopOnIdleEnd *bool `xml:"StopOnIdleEnd,omitempty"`
	RestartOnIdle *bool `xml:"RestartOnIdle,omitempty"`
}

type taskActions struct {
	Context string       `xml:"Context,attr,omitempty"`
	Exec    []taskExec   `xml:"Exec"`
	Other   []anyElement `xml:",any"`
}

type taskExec struct {
	Command          string `xml:"Command"`
	Arguments        string `xml:"Arguments,omitempty"`
	WorkingDirectory string `xml:"WorkingDirectory,omitempty"`
}

// anyElement 用于统计本程序从不写入的元素类型。
type anyElement struct {
	XMLName xml.Name
}

func ptr[T any](v T) *T { return &v }

func valueOr[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

// definition 生成本程序注册的唯一任务结构：为指定用户配置登录触发器与提权交互式主体，
// 不受电池、空闲或网络状态限制，无运行时间上限，单实例运行 target。
func definition(target, sid string) taskDefinition {
	dir, _ := winapp.SplitPath(target)
	return taskDefinition{
		Version:          "1.2",
		Namespace:        taskNamespace,
		RegistrationInfo: taskRegistration{Source: taskOwner},
		Triggers:         taskTriggers{Logon: []logonTrigger{{Enabled: ptr(true), UserID: ptr(sid)}}},
		Principals: taskPrincipals{Principal: []taskPrincipal{{
			ID: "User", UserID: ptr(sid), LogonType: ptr("InteractiveToken"), RunLevel: ptr("HighestAvailable"),
		}}},
		Settings: taskSettings{
			MultipleInstancesPolicy:    ptr("IgnoreNew"),
			DisallowStartIfOnBatteries: ptr(false),
			StopIfGoingOnBatteries:     ptr(false),
			AllowHardTerminate:         ptr(true),
			StartWhenAvailable:         ptr(true),
			RunOnlyIfNetworkAvailable:  ptr(false),
			IdleSettings:               &idleSettings{StopOnIdleEnd: ptr(false), RestartOnIdle: ptr(false)},
			AllowStartOnDemand:         ptr(true),
			Enabled:                    ptr(true),
			Hidden:                     ptr(false),
			RunOnlyIfIdle:              ptr(false),
			WakeToRun:                  ptr(false),
			ExecutionTimeLimit:         ptr("PT0S"),
			Priority:                   ptr(7),
		},
		Actions: taskActions{Context: "User", Exec: []taskExec{{Command: target, Arguments: taskArguments, WorkingDirectory: dir}}},
	}
}

func (d taskDefinition) marshal() (string, error) {
	b, err := xml.MarshalIndent(d, "", "  ")
	return string(b), err
}

func parseTask(text string) (taskDefinition, error) {
	var d taskDefinition
	dec := xml.NewDecoder(strings.NewReader(text))
	// 任务计划程序在导出的 XML 中声明编码为 UTF-16，但实际传入的字符串已完成解码。
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	err := dec.Decode(&d)
	return d, err
}

// accountSID 将任务计划程序写入的账号名（如 DOMAIN\user）映射为 SID；无法映射时返回 ""。
type accountSID func(name string) string

func matchesUser(value, sid string, account accountSID) bool {
	if strings.EqualFold(value, sid) {
		return true
	}
	return strings.TrimSpace(value) != "" && account != nil && strings.EqualFold(account(value), sid)
}

// inspectTask 根据安装标识 identity、当前用户受保护副本及其记录的源路径解析已注册任务。
// 若任务结构不属于本程序注册的格式，则返回 errForeignTask。
func inspectTask(text, identity, sid, protectedExe, protectedSource string, account accountSID) (state, error) {
	d, err := parseTask(text)
	if err != nil {
		return state{}, err
	}
	exec, ok := ownShape(d, sid, account)
	if !ok {
		return state{}, errForeignTask
	}
	target := exec.Command
	policy := hasStartupPolicy(d, sid, account)
	settings := hasStartupSettings(d.Settings)
	isProtected := protectedExe != "" && winapp.SamePath(target, protectedExe)
	s := state{
		exists:       true,
		target:       target,
		executable:   target,
		protected:    isProtected,
		registration: text,
		repairReason: repairReason(policy, settings),
	}
	if isProtected {
		s.thisCopy = protectedSource != "" && winapp.SamePath(protectedSource, identity)
		if protectedSource != "" {
			s.executable = protectedSource
		}
	} else {
		s.thisCopy = winapp.SamePath(target, identity)
	}
	// 仅运行受保护副本的任务才视为有效的开机自启：指向用户可写文件的提权任务
	// 只能由本程序之外的其他提权进程注册。
	s.enabled = valueOr(d.Settings.Enabled, true) && policy && settings && isProtected
	return s, nil
}

// withCopy 在受保护副本的所有者不属于当前安装时，记录该其他安装路径。
func withCopy(s state, copySource, identity string) state {
	if copySource != "" && !winapp.SamePath(copySource, identity) {
		s.otherCopy = copySource
	}
	return s
}

func ownShape(d taskDefinition, sid string, account accountSID) (taskExec, bool) {
	if d.RegistrationInfo.Source != taskOwner || len(d.Principals.Principal) == 0 ||
		!matchesUser(valueOr(d.Principals.Principal[0].UserID, ""), sid, account) ||
		len(d.Actions.Exec) != 1 || len(d.Actions.Other) != 0 ||
		d.Actions.Exec[0].Arguments != taskArguments {
		return taskExec{}, false
	}
	return d.Actions.Exec[0], true
}

func hasStartupPolicy(d taskDefinition, sid string, account accountSID) bool {
	p := d.Principals.Principal[0]
	if len(d.Triggers.Logon) == 0 {
		return false
	}
	logon := d.Triggers.Logon[0]
	return valueOr(p.RunLevel, "LeastPrivilege") == "HighestAvailable" &&
		valueOr(p.LogonType, "") == "InteractiveToken" &&
		matchesUser(valueOr(logon.UserID, ""), sid, account) && valueOr(logon.Enabled, true)
}

func hasStartupSettings(s taskSettings) bool {
	return !valueOr(s.DisallowStartIfOnBatteries, true) &&
		!valueOr(s.StopIfGoingOnBatteries, true) &&
		!valueOr(s.RunOnlyIfIdle, false) &&
		!valueOr(s.RunOnlyIfNetworkAvailable, false) &&
		zeroDuration(valueOr(s.ExecutionTimeLimit, "PT72H")) &&
		valueOr(s.MultipleInstancesPolicy, "IgnoreNew") == "IgnoreNew"
}

// zeroDuration 判断诸如 PT0S 的 XML 时长是否为零；在运行时间限制中，零表示无限制。
func zeroDuration(text string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(text), "P")
	digits := false
	for _, r := range rest {
		switch {
		case r == '0':
			digits = true
		case r == '.' || strings.ContainsRune("YMWDHST", r):
		default:
			return false
		}
	}
	return ok && digits
}

func repairReason(policy, settings bool) string {
	if !policy || !settings {
		return "自启任务设置已变化（权限、触发条件或运行限制），请重新勾选以修复。"
	}
	return ""
}
