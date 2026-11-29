//go:build !windows

package winapp

// BlendPixels 在非 Windows 平台上不执行任何操作。
func BlendPixels(uintptr) error { return nil }
