//go:build !windows

package winapp

// AllowTaskbarCreated 在非 Windows 平台上不执行任何操作。
func AllowTaskbarCreated() error { return nil }
