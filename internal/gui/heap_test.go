package gui

import (
	"runtime"
	"runtime/metrics"
	"testing"
)

// TestWindowHeap 以 175% 缩放绘制实际展示的窗口，并检查该帧在 Go 堆中常驻的内存。
// 窗口自绘图形不能沿边长生成掩码（见 shape.go）：进程共享的字形图集若按路径绘制单边
// 会扩张到 2048×2048，若把整个面板当作完整路径绘制更会扩张到 4096×4096，从而在常驻
// 托盘时也一直占用 4 MB 或 16 MB 内存。
func TestWindowHeap(t *testing.T) {
	before := liveHeap()
	r := previewRecorder("settings")
	tt := r.tester(false)
	tt.SetScale(1.75)
	tt.Frame()
	grown := float64(liveHeap()-before) / (1 << 20)
	t.Logf("the window keeps %.1f MB", grown)
	if grown > 4 {
		t.Fatalf("drawing the window keeps %.1f MB of the Go heap", grown)
	}
	runtime.KeepAlive(tt)
}

func liveHeap() uint64 {
	runtime.GC()
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}
