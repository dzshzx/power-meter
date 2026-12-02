//go:build windows

package gui

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"testing"
	"unsafe"

	"github.com/dzshzx/power-meter/internal/power"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

// TestTrayIconKeepsMemory 模拟读取 Psys 时连续触发的托盘图标重绘，验证进程私有提交内存
// 不会随重绘次数持续增长。测试环境通常未嵌入 MiSans，这里注册系统自带的 Arial 以确保
// 同步覆盖应用字体注册路径，防止未来改动或上游回归导致原生内存泄漏。
func TestTrayIconKeepsMemory(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(os.Getenv("WINDIR"), "Fonts", "arial.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ui.RegisterFont(data, "TrayIconMemoryTest"); err != nil {
		t.Fatal(err)
	}
	TrayIcon("10", power.AccentCharging)
	before := privateBytes(t)
	const images = 40
	for i := range images {
		TrayIcon(strconv.Itoa(11+i), power.AccentDischarging)
	}
	if grown := float64(privateBytes(t)-before) / (1 << 20); grown > 10 {
		t.Fatalf("%d tray images grew private memory by %.0f MB (%.2f MB each)", images, grown, grown/images)
	}
}

var getProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// privateBytes 在 Go 堆尽量向系统归还空闲内存后读取进程私有提交字节数，
// 从而仅统计未释放的原生内存占用。
func privateBytes(t *testing.T) int64 {
	debug.FreeOSMemory()
	var c struct {
		cb, pageFaults                                       uint32
		peakWorkingSet, workingSet                           uintptr
		quotaPeakPaged, quotaPaged, quotaPeakNonPaged, quota uintptr
		pagefile, peakPagefile, private                      uintptr
	}
	c.cb = uint32(unsafe.Sizeof(c))
	if r, _, err := getProcessMemoryInfo.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&c)), uintptr(c.cb)); r == 0 {
		t.Fatal(err)
	}
	return int64(c.private)
}
