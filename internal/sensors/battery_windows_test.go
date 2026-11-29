//go:build windows

package sensors

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

// TestBatteryQueryKeepsHandles 模拟主线程持有单线程套间时托盘每秒读取电池的场景，验证不会每次建拆 MTA 而泄漏事件句柄。
// WMI 在前几次查询时会自行打开并缓存少量句柄，因此先预热后再统计句柄增量。
func TestBatteryQueryKeepsHandles(t *testing.T) {
	release := holdSTA(t)
	defer release()
	// 无电池的机器（如 CI 环境）查询可能失败，但套间初始化路径仍会执行。
	if _, err := queryBatteryStatus(); err != nil {
		t.Log("battery query:", err)
	}
	for range 30 {
		_, _ = queryBatteryStatus()
	}
	before := handleCount(t)
	const reads = 60
	for range reads {
		_, _ = queryBatteryStatus()
	}
	if grown := handleCount(t) - before; grown > reads/4 {
		t.Fatalf("%d battery reads left %d handles open", reads, grown)
	}
}

var getProcessHandleCount = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount")

func handleCount(t *testing.T) int {
	var n uint32
	if r, _, err := getProcessHandleCount.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n))); r == 0 {
		t.Fatal(err)
	}
	return int(n)
}

// holdSTA 在独立线程上持续持有单线程套间直至调用 release，模拟应用主线程环境。
func holdSTA(t *testing.T) (release func()) {
	ready, done := make(chan error), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
			ready <- err
			return
		}
		defer ole.CoUninitialize()
		ready <- nil
		<-done
	}()
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	return func() { close(done) }
}
