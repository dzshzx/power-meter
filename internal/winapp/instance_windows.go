//go:build windows

package winapp

import (
	"errors"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	instancePrefix = `Local\PowerMeter.`
	restorePrefix  = `Local\PowerMeter.Restore.`
	// handoffWait 是提权后的新进程等待发起提权的原进程释放单实例锁的最长时间。
	handoffWait = 15 * time.Second
	// asfwAny 允许恢复请求所到达的任意进程将自身窗口切到前台。
	asfwAny = ^uintptr(0)
)

// errRestore 表示未能成功创建或初始化窗口恢复事件。
var errRestore = errors.New("无法初始化窗口恢复通知。")

// objectSecurity 为命名内核对象授予当前用户完全访问权限并设为中等完整性级别，
// 使普通权限启动的进程也能打开提权实例创建的对象，从而等待其释放锁或请求恢复窗口。
func objectSecurity(sid string) (*windows.SecurityAttributes, error) {
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + sid + ")S:(ML;;NW;;;ME)")
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return sa, nil
}

// Instance 表示当前安装实例的单实例互斥锁。Windows 互斥量归属于获取它的线程，
// 因此由专用 OS 线程一直持有直到调用 Close。
type Instance struct {
	key     string
	sid     string
	release chan struct{}
	done    chan struct{}
	closed  sync.Once

	mu       sync.Mutex
	stop     windows.Handle
	listened chan struct{}
}

// Acquire 尝试为当前用户获取指定安装标识的单实例锁。当已有其他实例持有该锁时
// ok 返回 false：普通启动随后会调用 RestoreExisting 并退出，而自启启动
// （--autostart）则直接静默退出。由 TryElevate 启动的提权副本传入 handoff=true，
// 最多等待 15 秒以待原进程退出并释放锁。
func Acquire(identity string, handoff bool) (inst *Instance, ok bool, err error) {
	sid, err := UserSID()
	if err != nil {
		return nil, false, err
	}
	inst = &Instance{key: instanceKey(sid, identity), sid: sid, release: make(chan struct{}), done: make(chan struct{})}
	type taken struct {
		owned bool
		err   error
	}
	result := make(chan taken, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(inst.done)
		h, owned, err := lockMutex(instancePrefix+inst.key, sid, handoff)
		result <- taken{owned, err}
		if h == 0 {
			return
		}
		if owned {
			<-inst.release
			_ = windows.ReleaseMutex(h)
		}
		_ = windows.CloseHandle(h)
	}()
	r := <-result
	if r.err != nil || !r.owned {
		<-inst.done
		return nil, false, r.err
	}
	return inst, true, nil
}

// lockMutex 创建或打开命名互斥量并在当前调用线程上等待获取所有权。
func lockMutex(name, sid string, handoff bool) (windows.Handle, bool, error) {
	sa, err := objectSecurity(sid)
	if err != nil {
		return 0, false, err
	}
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, false, err
	}
	h, err := windows.CreateMutex(sa, false, n)
	if h == 0 {
		// 若已有高完整性级别进程持有该互斥量，普通进程可能因拒绝访问而拿不到句柄，
		// 但这仍说明已存在运行中实例，可直接视为未抢到锁。
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) && !handoff {
			return 0, false, nil
		}
		return 0, false, err
	}
	var wait time.Duration
	if handoff {
		wait = handoffWait
	}
	event, err := windows.WaitForSingleObject(h, uint32(wait.Milliseconds()))
	switch event {
	case windows.WAIT_OBJECT_0, windows.WAIT_ABANDONED:
		return h, true, nil
	case uint32(windows.WAIT_TIMEOUT):
		return h, false, nil
	}
	return h, false, err
}

// Listen 在独立 goroutine 中监听来自同一安装实例的窗口恢复请求（RestoreExisting），
// 每次收到请求时调用 onRestore（回调内需切回 UI 线程）。仅暴露此无参数信号跨越
// 完整性边界，使普通权限启动能够唤醒已提权的实例，不对外暴露其他控制渠道。
func (i *Instance) Listen(onRestore func()) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.listened != nil {
		return nil
	}
	sa, err := objectSecurity(i.sid)
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(restorePrefix + i.key)
	if err != nil {
		return err
	}
	request, err := windows.CreateEvent(sa, 0, 0, name)
	if request == 0 {
		return errors.Join(errRestore, err)
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(request)
		return errors.Join(errRestore, err)
	}
	i.stop, i.listened = stop, make(chan struct{})
	go func() {
		defer close(i.listened)
		defer windows.CloseHandle(request)
		for {
			event, err := windows.WaitForMultipleObjects([]windows.Handle{stop, request}, false, windows.INFINITE)
			if err != nil || event != windows.WAIT_OBJECT_0+1 {
				return
			}
			onRestore()
		}
	}()
	return nil
}

// Close 停止监听恢复事件并释放单实例锁。进程退出时系统也会自动释放该锁。
func (i *Instance) Close() {
	i.closed.Do(func() {
		i.mu.Lock()
		if i.listened != nil {
			_ = windows.SetEvent(i.stop)
			<-i.listened
			_ = windows.CloseHandle(i.stop)
		}
		i.mu.Unlock()
		close(i.release)
		<-i.done
	})
}

// RestoreExisting 请求正在运行的同安装实例显示其窗口；若对方仍在启动中，最多等待 2 秒。
// 返回是否成功发出恢复通知。
func RestoreExisting(identity string) bool {
	sid, err := UserSID()
	if err != nil {
		return false
	}
	name, err := windows.UTF16PtrFromString(restorePrefix + instanceKey(sid, identity))
	if err != nil {
		return false
	}
	for range 20 {
		if request, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name); err == nil {
			// 当前进程刚由用户主动启动，具备前台权限，可将其转交给随后显示窗口的实例。
			_, _, _ = procAllowSetFg.Call(asfwAny)
			err = windows.SetEvent(request)
			_ = windows.CloseHandle(request)
			if err == nil {
				return true
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// WithLock 在持有当前用户命名互斥量 Local\<name> 期间执行 fn，最多等待 wait 时长。
// 若超时未获取到锁，held 返回 false 且不执行 fn。调用期间当前 goroutine 会绑定到
// 同一 OS 线程，以满足 Windows 互斥量的线程归属要求。
func WithLock(name string, wait time.Duration, fn func() error) (held bool, err error) {
	sid, err := UserSID()
	if err != nil {
		return false, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sa, err := objectSecurity(sid)
	if err != nil {
		return false, err
	}
	n, err := windows.UTF16PtrFromString(`Local\` + name)
	if err != nil {
		return false, err
	}
	h, err := windows.CreateMutex(sa, false, n)
	if h == 0 {
		return false, err
	}
	defer windows.CloseHandle(h)
	event, err := windows.WaitForSingleObject(h, uint32(wait.Milliseconds()))
	switch event {
	case windows.WAIT_OBJECT_0, windows.WAIT_ABANDONED:
	case uint32(windows.WAIT_TIMEOUT):
		return false, nil
	default:
		return false, err
	}
	defer windows.ReleaseMutex(h)
	return true, fn()
}
