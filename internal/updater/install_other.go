//go:build !windows

package updater

import (
	"context"
	"errors"
	"os"
)

// CleanupOld 在非 Windows 平台上不执行操作。
func CleanupOld() {}

// DetectMode 在非 Windows 平台上始终返回便携模式。
func DetectMode() InstallMode { return ModePortable }

// Apply 先校验文件完整性；非 Windows 平台不支持实际安装切换。
func Apply(_ context.Context, filePath, wantSHA256 string, _ InstallMode) error {
	if err := VerifyFile(filePath, wantSHA256); err != nil {
		_ = os.Remove(filePath)
		return err
	}
	return errors.New("仅支持在 Windows 上安装更新")
}
