//go:build !windows

package autostart

// 登录自启仅支持 Windows。在其他平台上各命令直接失败，开关状态表现为读取失败，
// 以便开发阶段正常跨平台编译。

const unsupported = "only supported on Windows"

// RunSync 在非 Windows 平台上返回失败。
func RunSync() int { return 1 }

// RunRemove 在非 Windows 平台上返回失败。
func RunRemove() int { return 1 }

// SyncOnStart 在非 Windows 平台上不执行任何操作。
func SyncOnStart() {}

// ReadStatus 在非 Windows 平台上返回读取失败状态。
func ReadStatus() Status { return readFailed(unsupported) }

// Change 在非 Windows 平台上返回失败。
func Change(bool, func(title, question string) bool) (string, bool) {
	return changeFailed + unsupported, false
}
