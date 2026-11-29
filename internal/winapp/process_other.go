//go:build !windows

package winapp

import (
	"errors"
	"os"
	"time"

	"github.com/dzshzx/power-meter/internal/cli"
)

// 本应用仅面向 Windows 发布。在非 Windows 平台上进程永不视为已提权，
// 且各实例独立运行，以保证开发环境下仍可正常编译和执行。

var errUnsupported = errors.New("only supported on Windows")

// IsElevated 在非 Windows 平台上始终返回 false。
func IsElevated() bool { return false }

// UserSID 在非 Windows 平台上无意义。
func UserSID() (string, error) { return "", errUnsupported }

// Identity 在非 Windows 平台上直接返回当前可执行文件路径。
func Identity() string {
	exe, _ := os.Executable()
	return exe
}

// TryElevate 在非 Windows 平台上不会启动任何提权进程。
func TryElevate() cli.ElevationResult {
	return cli.Launch(func() (bool, error) { return false, errUnsupported })
}

// Instance 在非 Windows 平台上表示永不冲突的空单实例锁。
type Instance struct{}

// Acquire 在非 Windows 平台上总是立即成功。
func Acquire(string, bool) (*Instance, bool, error) { return &Instance{}, true, nil }

// Listen 在非 Windows 平台上不会触发任何回调。
func (*Instance) Listen(func()) error { return nil }

// Close 在非 Windows 平台上不执行任何操作。
func (*Instance) Close() {}

// RestoreExisting 在非 Windows 平台上找不到其他运行中实例。
func RestoreExisting(string) bool { return false }

// WithLock 在非 Windows 平台上不加锁直接运行 fn。
func WithLock(_ string, _ time.Duration, fn func() error) (bool, error) { return true, fn() }
