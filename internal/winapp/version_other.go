//go:build !windows

package winapp

// AppVersion 在非 Windows 平台上固定返回开发占位版本 "0.0.0"。
func AppVersion() string { return "0.0.0" }
