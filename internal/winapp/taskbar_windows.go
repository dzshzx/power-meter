//go:build windows

package winapp

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procRegisterWindowMsg     = user32.NewProc("RegisterWindowMessageW")
	procChangeWindowMsgFilter = user32.NewProc("ChangeWindowMessageFilter")
)

const (
	taskbarCreatedMessage = "TaskbarCreated"
	msgfltAdd             = 1
)

// AllowTaskbarCreated 允许低完整性级别进程（如普通权限 explorer.exe）发出的
// TaskbarCreated 广播消息穿过用户界面特权隔离（UIPI）。提权实例早于任务栏启动
// 或任务栏重启时，底层窗口框架依赖该消息重新注册托盘图标。
func AllowTaskbarCreated() error {
	msg, err := registerWindowMessage(taskbarCreatedMessage)
	if err != nil {
		return err
	}
	if ok, _, callErr := procChangeWindowMsgFilter.Call(uintptr(msg), msgfltAdd); ok == 0 {
		return win32CallError("ChangeWindowMessageFilter", taskbarCreatedMessage, callErr)
	}
	return nil
}

func registerWindowMessage(name string) (uint32, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	msg, _, callErr := procRegisterWindowMsg.Call(uintptr(unsafe.Pointer(p)))
	if msg == 0 {
		return 0, win32CallError("RegisterWindowMessageW", name, callErr)
	}
	return uint32(msg), nil
}

func win32CallError(op, arg string, callErr error) error {
	if errno, isErrno := callErr.(syscall.Errno); isErrno && errno != 0 {
		return fmt.Errorf("%s(%s): %w", op, arg, errno)
	}
	return fmt.Errorf("%s(%s) failed", op, arg)
}
