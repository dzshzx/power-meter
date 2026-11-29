//go:build windows

package winapp

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dwmapi                        = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmEnableBlurBehindWindow = dwmapi.NewProc("DwmEnableBlurBehindWindow")
	gdi32                         = windows.NewLazySystemDLL("gdi32.dll")
	procCreateRectRgn             = gdi32.NewProc("CreateRectRgn")
	procDeleteObject              = gdi32.NewProc("DeleteObject")
)

// BlendPixels 让 DWM 按照 GDI 写入重定向位图的逐像素 alpha 将窗口混合到下层画面之上，
// 实现与透明窗口相同的效果，且无需引入 DirectComposition 或 Direct3D。自 Windows 8 起，
// 对空区域启用 blur-behind 即可达到该效果且不会模糊背景；若改用向客户区扩展边框，
// Windows 11 会在窗口下方绘制边框底色而无法保持纯透明。同时禁用 Windows 11 的系统圆角，
// 由窗口自行绘制连续圆角。
func BlendPixels(hwnd uintptr) error {
	region, _, _ := procCreateRectRgn.Call(0, 0, ^uintptr(0), ^uintptr(0)) // (0, 0, -1, -1) 表示空区域
	if region != 0 {
		defer procDeleteObject.Call(region)
	}
	const enable, blurRegion = 0x1, 0x2
	bb := struct {
		flags      uint32
		enable     int32
		region     uintptr
		transition int32
	}{flags: enable | blurRegion, enable: 1, region: region}
	if r, _, _ := procDwmEnableBlurBehindWindow.Call(hwnd, uintptr(unsafe.Pointer(&bb))); r != 0 {
		return windows.Errno(r)
	}
	v := uint32(1) // DWMWCP_DONOTROUND：禁用系统自动圆角
	return windows.DwmSetWindowAttribute(windows.HWND(hwnd), windows.DWMWA_WINDOW_CORNER_PREFERENCE, unsafe.Pointer(&v), uint32(unsafe.Sizeof(v)))
}
