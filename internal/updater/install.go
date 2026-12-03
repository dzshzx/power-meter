package updater

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
)

// InstallMode 区分当前程序是以安装包安装还是免安装便携运行。
type InstallMode uint8

const (
	ModePortable InstallMode = iota
	ModeInstaller
)

// replaceExecutable 在同一目录暂存并边写边校验新文件，随后将 targetExe 改名为 .old 并原子替换就位。
// 若替换失败则尽量恢复原文件。调用方应在成功后启动新版并退出当前进程。
func replaceExecutable(srcFile, targetExe, wantSHA256 string) (oldPath string, err error) {
	if !IsValidSHA256(wantSHA256) {
		return "", errors.New("预期 SHA-256 格式无效")
	}
	staged := targetExe + ".new"
	_ = os.Remove(staged)
	defer func() { _ = os.Remove(staged) }()
	gotHash, err := copyAndHash(srcFile, staged)
	if err != nil {
		return "", err
	}
	if subtle.ConstantTimeCompare([]byte(gotHash), []byte(wantSHA256)) != 1 {
		return "", fmt.Errorf("SHA-256 不匹配：实际 %s，预期 %s", gotHash, wantSHA256)
	}
	oldPath = targetExe + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(targetExe, oldPath); err != nil {
		return "", err
	}
	if err := os.Rename(staged, targetExe); err != nil {
		_ = os.Rename(oldPath, targetExe)
		return "", err
	}
	return oldPath, nil
}

func copyAndHash(src, dst string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, h), in)
	var syncErr error
	if copyErr == nil {
		syncErr = out.Sync()
	}
	closeErr := out.Close()
	if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
