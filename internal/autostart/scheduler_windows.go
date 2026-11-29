//go:build windows

package autostart

import (
	"errors"
	"runtime"
	"strings"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

// Task Scheduler 2.0 常量。
const (
	// TASK_CREATE_OR_UPDATE | TASK_DONT_ADD_PRINCIPAL_ACE |
	// TASK_IGNORE_REGISTRATION_TRIGGERS。若缺少第二个标志，任务计划程序会
	// 自动为主体追加一条 ACE 并破坏 DACL 的继承保护。
	taskRegisterFlags = 0x6 | 0x10 | 0x20
	// taskLogonInteractiveToken：在当前用户会话中运行，无需存储密码。
	taskLogonInteractiveToken = 3
	// rpcChangedMode：当前线程已按另一种套间模型初始化 COM，任务计划程序同样支持该模式。
	rpcChangedMode = 0x80010106
)

// scheduler 通过脚本化 COM 接口连接到任务计划程序根目录，无需额外服务、密码或外部可执行文件。
type scheduler struct {
	folder *ole.IDispatch
}

// withScheduler 在独立线程上初始化 COM 并建立任务计划程序连接后执行 fn。
// 该线程不会归还给调度器：随 goroutine 结束而退出，COM 状态亦随之释放。
// fn 可在此线程上持有命名互斥体。
func withScheduler(fn func(*scheduler) error) error {
	result := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		result <- connect(fn)
	}()
	return <-result
}

func connect(fn func(*scheduler) error) error {
	switch err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); {
	case err == nil, hresult(err) == 1: // S_FALSE：当前线程已初始化 COM
		defer ole.CoUninitialize()
	case hresult(err) != rpcChangedMode:
		return err
	}
	unknown, err := oleutil.CreateObject("Schedule.Service")
	if err != nil {
		return comError(err)
	}
	defer unknown.Release()
	service, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return comError(err)
	}
	defer service.Release()
	if _, err := call(service, "Connect"); err != nil {
		return err
	}
	root, err := call(service, "GetFolder", `\`)
	if err != nil {
		return err
	}
	defer root.Clear()
	return fn(&scheduler{folder: root.ToIDispatch()})
}

// call 调用 COM 对象方法并返回结果，由调用方负责释放该 VARIANT。
func call(object *ole.IDispatch, method string, args ...any) (*ole.VARIANT, error) {
	v, err := oleutil.CallMethod(object, method, args...)
	return v, comError(err)
}

func callAndClear(object *ole.IDispatch, method string, args ...any) error {
	v, err := call(object, method, args...)
	if err == nil {
		_ = v.Clear()
	}
	return err
}

// task 打开已注册的计划任务；若不存在同名任务，found 返回 false。
func (s *scheduler) task(name string) (task *ole.VARIANT, found bool, err error) {
	v, err := call(s.folder, "GetTask", name)
	switch {
	case err == nil:
		return v, true, nil
	case notFound(err):
		return nil, false, nil
	}
	return nil, false, err
}

// taskXML 读取已注册任务的 XML；若不存在同名任务，found 返回 false。
func (s *scheduler) taskXML(name string) (text string, found bool, err error) {
	task, found, err := s.task(name)
	if !found {
		return "", false, err
	}
	defer task.Clear()
	v, err := oleutil.GetProperty(task.ToIDispatch(), "Xml")
	if err != nil {
		return "", true, comError(err)
	}
	defer v.Clear()
	return v.ToString(), true, nil
}

// register 为指定 SID 的用户创建或更新计划任务，并应用给定的安全描述符。
func (s *scheduler) register(name, text, sid, sddl string) error {
	return callAndClear(s.folder, "RegisterTask", name, text, int32(taskRegisterFlags), sid, nil,
		int32(taskLogonInteractiveToken), sddl)
}

func (s *scheduler) delete(name string) error {
	err := callAndClear(s.folder, "DeleteTask", name, int32(0))
	if notFound(err) {
		return nil
	}
	return err
}

// run 立即按需启动计划任务（效果等同于登录触发）。
func (s *scheduler) run(name string) error {
	task, found, err := s.task(name)
	if !found {
		return err
	}
	defer task.Clear()
	return callAndClear(task.ToIDispatch(), "Run", nil)
}

// security 以 SDDL 字符串形式返回计划任务的安全描述符（所有者、主组与 DACL）。
func (s *scheduler) security(name string) (string, error) {
	task, found, err := s.task(name)
	if !found {
		return "", errors.Join(err, errors.New("no task "+name))
	}
	defer task.Clear()
	const ownerGroupDACL = windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION
	v, err := call(task.ToIDispatch(), "GetSecurityDescriptor", int32(ownerGroupDACL))
	if err != nil {
		return "", err
	}
	defer v.Clear()
	return v.ToString(), nil
}

// comFailure 封装 COM 调用错误及其底层的 HRESULT 与任务计划程序返回的描述文本。
type comFailure struct {
	code uint32
	text string
}

func (e *comFailure) Error() string { return e.text }

// comError 提取任务计划程序在调度异常中返回的错误码，并优先使用其描述文本，
// 否则回退为系统针对该错误码的描述。
func comError(err error) error {
	var oe *ole.OleError
	if !errors.As(err, &oe) {
		return err
	}
	code, text := uint32(oe.Code()), oe.String()
	if info, ok := oe.SubError().(ole.EXCEPINFO); ok && info.SCODE() != 0 {
		code, text = info.SCODE(), ole.NewError(uintptr(info.SCODE())).String()
		if d := strings.TrimSpace(oe.Description()); d != "" && d != "<nil>" {
			text = d
		}
	}
	return &comFailure{code: code, text: text}
}

func hresult(err error) uint32 {
	var failure *comFailure
	if errors.As(err, &failure) {
		return failure.code
	}
	var oe *ole.OleError
	if errors.As(err, &oe) {
		return uint32(oe.Code())
	}
	return 0
}

// notFound 判断是否为 ERROR_FILE_NOT_FOUND 或 ERROR_PATH_NOT_FOUND 对应的 HRESULT_FROM_WIN32。
func notFound(err error) bool {
	code := hresult(err)
	return code == 0x80070002 || code == 0x80070003
}
