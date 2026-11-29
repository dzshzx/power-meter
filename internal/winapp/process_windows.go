//go:build windows

package winapp

import (
	"os"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/dzshzx/power-meter/internal/cli"
)

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	user32            = windows.NewLazySystemDLL("user32.dll")
	procShellExecuteW = shell32.NewProc("ShellExecuteExW")
	procAllowSetFg    = user32.NewProc("AllowSetForegroundWindow")
)

// IsElevated 判断当前进程令牌是否已启用 Administrators 组权限：
// 经 UAC 提权后返回 true，普通启动时的受限令牌返回 false。
func IsElevated() bool {
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	member, err := windows.Token(0).IsMember(admins)
	return err == nil && member
}

// UserSID 返回当前进程所属用户的 SID（例如 "S-1-5-21-…-1001"）。
// 若使用另一位管理员凭据提权，则返回该管理员用户的 SID。
func UserSID() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

var identity = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	sid, err := UserSID()
	if err != nil {
		return exe
	}
	return IdentityFor(exe, sid)
})

// Identity 返回当前进程代表的安装标识：其自身可执行文件路径，或对受保护自启副本
// 而言是其来源安装路径（见 IdentityFor）。单实例锁与窗口恢复请求均以此为依据，
// 使手动启动安装程序能唤醒已运行的登录自启实例。
func Identity() string { return identity() }

// TryElevate 通过 UAC 提示以管理员权限重新启动当前可执行文件，并附带
// --elevation-attempted 标记，使提权后的副本等待当前进程释放单实例锁而不再重复弹窗。
// 若用户取消 UAC 或启动失败，则继续保留普通权限窗口并展示原因。
func TryElevate() cli.ElevationResult {
	return cli.Launch(func() (bool, error) {
		exe, err := os.Executable()
		if err != nil {
			return false, err
		}
		return runas(exe, cli.ElevationAttempted)
	})
}

// shellExecuteInfo 对应 Win32 SHELLEXECUTEINFOW 结构。
type shellExecuteInfo struct {
	size          uint32
	mask          uint32
	window        windows.HWND
	verb          *uint16
	file          *uint16
	parameters    *uint16
	directory     *uint16
	show          int32
	instApp       windows.Handle
	idList        uintptr
	class         *uint16
	keyClass      windows.Handle
	hotKey        uint32
	iconOrMonitor windows.Handle
	process       windows.Handle
}

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskFlagDDEWait    = 0x00000100
	seeMaskFlagNoUI       = 0x00000400
)

// runas 以提权方式启动 exe。用户拒绝 UAC 时返回 ERROR_CANCELLED（1223）。
func runas(exe, parameters string) (bool, error) {
	dir, _ := SplitPath(exe)
	var info shellExecuteInfo
	var err error
	for _, field := range []struct {
		dst  **uint16
		text string
	}{{&info.verb, "runas"}, {&info.file, exe}, {&info.parameters, parameters}, {&info.directory, dir}} {
		if *field.dst, err = windows.UTF16PtrFromString(field.text); err != nil {
			return false, err
		}
	}
	info.mask = seeMaskNoCloseProcess | seeMaskFlagDDEWait | seeMaskFlagNoUI
	info.show = windows.SW_SHOWNORMAL
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, callErr := procShellExecuteW.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		if errno, isErrno := callErr.(syscall.Errno); isErrno && errno != 0 {
			return false, errno
		}
		return false, nil
	}
	if info.process == 0 {
		return false, nil
	}
	_ = windows.CloseHandle(info.process)
	return true, nil
}
