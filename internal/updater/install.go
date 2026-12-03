package updater

import (
	"errors"
	"io"
	"os"
)

// InstallMode 区分当前程序是以安装包安装还是免安装便携运行。
type InstallMode uint8

const (
	ModePortable InstallMode = iota
	ModeInstaller
)

// replaceExecutable 在同一目录暂存并校验新文件，随后将 targetExe 改名为 .old 并原子替换就位。
// 若替换失败则尽量恢复原文件。调用方应在成功后启动新版并退出当前进程。
func replaceExecutable(srcFile, targetExe, wantSHA256 string) (oldPath string, err error) {
	staged := targetExe + ".new"
	_ = os.Remove(staged)
	if err := copyAndSync(srcFile, staged); err != nil {
		_ = os.Remove(staged)
		return "", err
	}
	if err := VerifyFile(staged, wantSHA256); err != nil {
		_ = os.Remove(staged)
		return "", err
	}
	oldPath = targetExe + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(targetExe, oldPath); err != nil {
		_ = os.Remove(staged)
		return "", err
	}
	if err := os.Rename(staged, targetExe); err != nil {
		_ = os.Rename(oldPath, targetExe)
		_ = os.Remove(staged)
		return "", err
	}
	return oldPath, nil
}

func copyAndSync(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	var syncErr error
	if copyErr == nil {
		syncErr = out.Sync()
	}
	closeErr := out.Close()
	return errors.Join(copyErr, syncErr, closeErr)
}
