//go:build windows

package winapp

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	advapi32                  = windows.NewLazySystemDLL("advapi32.dll")
	procCreateRestrictedToken = advapi32.NewProc("CreateRestrictedToken")
	procRegisterClassExW      = user32.NewProc("RegisterClassExW")
	procCreateWindowExW       = user32.NewProc("CreateWindowExW")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procDefWindowProcW        = user32.NewProc("DefWindowProcW")
	procGetMessageW           = user32.NewProc("GetMessageW")
	procDispatchMessageW      = user32.NewProc("DispatchMessageW")
	procPostMessageW          = user32.NewProc("PostMessageW")
	procPostQuitMessage       = user32.NewProc("PostQuitMessage")
	procGetModuleHandleW      = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
)

const (
	msgfltRemove               = 2
	wmApp                      = 0x8000
	wmTestStop                 = wmApp + 1
	wsOverlapped               = 0x00000000
	seGroupIntegrity           = 0x00000020
	disableMaxPriv             = 0x1
	securityMandatoryMediumRID = 0x2000
	probeExitDelivered         = 0
	probeExitDenied            = 2
)

// probePostTaskbarCreated 以较低完整性级别运行：向指定句柄发送 TaskbarCreated。
// 投递成功返回 0，被 UIPI 拒绝（ERROR_ACCESS_DENIED）返回 2，其他错误返回 1。
func probePostTaskbarCreated(hwndHex string) int {
	hwndVal, err := strconv.ParseUint(hwndHex, 16, 64)
	if err != nil {
		fmt.Println("parse hwnd:", err)
		return 1
	}
	msg, err := registerWindowMessage(taskbarCreatedMessage)
	if err != nil {
		fmt.Println("register message:", err)
		return 1
	}
	ok, _, callErr := procPostMessageW.Call(uintptr(hwndVal), uintptr(msg), 0, 0)
	if ok != 0 {
		return probeExitDelivered
	}
	if errno, isErrno := callErr.(syscall.Errno); isErrno && errno == windows.ERROR_ACCESS_DENIED {
		return probeExitDenied
	}
	fmt.Println("PostMessageW:", callErr)
	return 1
}

type wndClassExW struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

// TestAllowTaskbarCreated 验证 AllowTaskbarCreated 在 Windows 上可成功放行
// TaskbarCreated；当测试进程处于高于中等完整性级别且系统开启 UAC（UIPI 生效）时，
// 进一步用中等完整性子进程实测：放行前投递会被 UIPI 拒绝，调用 AllowTaskbarCreated
// 后新建的隐藏顶层窗口能够收到该消息。
func TestAllowTaskbarCreated(t *testing.T) {
	msg, err := registerWindowMessage(taskbarCreatedMessage)
	if err != nil {
		t.Fatal(err)
	}
	if msg < 0xC000 || msg > 0xFFFF {
		t.Fatalf("unexpected registered message id: 0x%x", msg)
	}
	t.Cleanup(func() {
		_, _, _ = procChangeWindowMsgFilter.Call(uintptr(msg), msgfltRemove)
	})

	rid, ridErr := currentIntegrityRID()
	if ridErr != nil {
		t.Fatal(ridErr)
	}
	if rid <= securityMandatoryMediumRID || !uacEnabled() {
		if err := AllowTaskbarCreated(); err != nil {
			t.Fatalf("AllowTaskbarCreated: %v", err)
		}
		t.Skipf("cross-integrity UIPI check requires elevation and UAC (integrityRID=0x%x)", rid)
		return
	}

	// 每次迭代先移除进程级放行项，确保 -count=N 重复运行时仍验证未放行态。
	_, _, _ = procChangeWindowMsgFilter.Call(uintptr(msg), msgfltRemove)

	t.Run("blocked before allow", func(t *testing.T) {
		received := probeTaskbarWindow(t, msg, probeExitDenied)
		select {
		case <-received:
			t.Fatalf("message should not be delivered before AllowTaskbarCreated")
		default:
		}
	})

	if err := AllowTaskbarCreated(); err != nil {
		t.Fatalf("AllowTaskbarCreated: %v", err)
	}

	// 在调用 AllowTaskbarCreated 之后才创建窗口，与 mygo 在 App.Run 内创建隐藏消息窗口的时序一致。
	t.Run("delivered after allow", func(t *testing.T) {
		received := probeTaskbarWindow(t, msg, probeExitDelivered)
		select {
		case <-received:
		case <-time.After(3 * time.Second):
			t.Fatalf("window created after AllowTaskbarCreated did not receive TaskbarCreated")
		}
	})
}

func currentIntegrityRID() (uint32, error) {
	var needed uint32
	tok := windows.GetCurrentProcessToken()
	err := windows.GetTokenInformation(tok, windows.TokenIntegrityLevel, nil, 0, &needed)
	if err != nil && err != windows.ERROR_INSUFFICIENT_BUFFER {
		return 0, err
	}
	buf := make([]byte, needed)
	if err := windows.GetTokenInformation(tok, windows.TokenIntegrityLevel, &buf[0], needed, &needed); err != nil {
		return 0, err
	}
	tml := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0]))
	n := tml.Label.Sid.SubAuthorityCount()
	if n == 0 {
		return 0, fmt.Errorf("empty integrity SID")
	}
	return tml.Label.Sid.SubAuthority(uint32(n - 1)), nil
}

func uacEnabled() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("EnableLUA")
	if err != nil {
		return true
	}
	return v != 0
}

func probeTaskbarWindow(t *testing.T, msg, wantCode uint32) <-chan struct{} {
	t.Helper()
	hwnd, received := startMessageWindow(t, msg)
	code, err := runMediumIntegrityProbe(hwnd)
	if err != nil {
		t.Fatalf("run medium integrity probe: %v", err)
	}
	if code != wantCode {
		t.Fatalf("expected probe exit %d, got %d", wantCode, code)
	}
	return received
}

var (
	testTargetMsg atomic.Uint32
	testReceived  atomic.Pointer[chan struct{}]
	testWndProc   = syscall.NewCallback(func(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
		if msg == testTargetMsg.Load() && msg != 0 {
			if ch := testReceived.Load(); ch != nil {
				select {
				case *ch <- struct{}{}:
				default:
				}
			}
			return 0
		}
		if msg == wmTestStop {
			_, _, _ = procDestroyWindow.Call(hwnd)
			_, _, _ = procPostQuitMessage.Call(0)
			return 0
		}
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	})
)

var testClassOnce atomic.Bool

func startMessageWindow(t *testing.T, targetMsg uint32) (uintptr, <-chan struct{}) {
	t.Helper()
	ch := make(chan struct{}, 1)
	testTargetMsg.Store(targetMsg)
	testReceived.Store(&ch)
	ready := make(chan uintptr, 1)
	errCh := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		inst, _, _ := procGetModuleHandleW.Call(0)
		clsName, err := windows.UTF16PtrFromString("PowerMeterTaskbarTestWindow")
		if err != nil {
			errCh <- err
			return
		}
		if testClassOnce.CompareAndSwap(false, true) {
			wc := wndClassExW{
				size:      uint32(unsafe.Sizeof(wndClassExW{})),
				wndProc:   testWndProc,
				instance:  inst,
				className: clsName,
			}
			if atom, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
				errCh <- fmt.Errorf("RegisterClassExW: %w", callErr)
				return
			}
		}
		hwnd, _, callErr := procCreateWindowExW.Call(
			0, uintptr(unsafe.Pointer(clsName)), 0, wsOverlapped,
			0, 0, 0, 0, 0, 0, inst, 0,
		)
		if hwnd == 0 {
			errCh <- fmt.Errorf("CreateWindowExW: %w", callErr)
			return
		}
		ready <- hwnd

		var m winMsg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()

	select {
	case err := <-errCh:
		t.Fatal(err)
	case hwnd := <-ready:
		t.Cleanup(func() {
			_, _, _ = procPostMessageW.Call(hwnd, wmTestStop, 0, 0)
			<-done
			testReceived.Store(nil)
		})
		return hwnd, ch
	}
	return 0, nil
}

// runMediumIntegrityProbe 使用基于当前令牌降级的中等完整性受限令牌启动当前测试二进制，
// 向 hwnd 投递 TaskbarCreated 并返回子进程退出码。
func runMediumIntegrityProbe(hwnd uintptr) (uint32, error) {
	var current windows.Token
	if err := windows.OpenProcessToken(
		windows.CurrentProcess(),
		windows.TOKEN_DUPLICATE|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_QUERY|windows.TOKEN_ADJUST_DEFAULT,
		&current,
	); err != nil {
		return 0, fmt.Errorf("OpenProcessToken: %w", err)
	}
	defer current.Close()

	var restricted windows.Token
	ok, _, callErr := procCreateRestrictedToken.Call(
		uintptr(current),
		disableMaxPriv,
		0, 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&restricted)),
	)
	if ok == 0 {
		return 0, fmt.Errorf("CreateRestrictedToken: %w", callErr)
	}
	defer restricted.Close()

	mediumSID, err := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if err != nil {
		return 0, fmt.Errorf("CreateWellKnownSid(Medium): %w", err)
	}
	tml := windows.Tokenmandatorylabel{
		Label: windows.SIDAndAttributes{
			Sid:        mediumSID,
			Attributes: seGroupIntegrity,
		},
	}
	if err := windows.SetTokenInformation(
		restricted,
		windows.TokenIntegrityLevel,
		(*byte)(unsafe.Pointer(&tml)),
		tml.Size(),
	); err != nil {
		return 0, fmt.Errorf("SetTokenInformation(TokenIntegrityLevel): %w", err)
	}

	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	cmdLine, err := windows.UTF16PtrFromString(fmt.Sprintf(`"%s" --post-taskbar-created %x`, exe, hwnd))
	if err != nil {
		return 0, err
	}
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcessAsUser(
		restricted, nil, cmdLine, nil, nil, false, windows.CREATE_NO_WINDOW, nil, nil, &si, &pi,
	); err != nil {
		return 0, fmt.Errorf("CreateProcessAsUser: %w", err)
	}
	defer windows.CloseHandle(pi.Process)
	defer windows.CloseHandle(pi.Thread)

	if ev, err := windows.WaitForSingleObject(pi.Process, 10_000); err != nil || ev != windows.WAIT_OBJECT_0 {
		return 0, fmt.Errorf("WaitForSingleObject: ev=%d err=%v", ev, err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(pi.Process, &code); err != nil {
		return 0, fmt.Errorf("GetExitCodeProcess: %w", err)
	}
	return code, nil
}
