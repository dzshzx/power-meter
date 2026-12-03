//go:build windows

package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/dzshzx/power-meter/internal/autostart"
	"github.com/dzshzx/power-meter/internal/cli"
	"github.com/dzshzx/power-meter/internal/winapp"
)

const (
	uninstallKey   = `Software\Microsoft\Windows\CurrentVersion\Uninstall\io.github.dzshzx.powermeter`
	uninstallerExe = "Uninstall.exe"
)

// CleanupOld 在应用启动时清理当前程序目录（及受保护副本来源目录，如有）下遗留的 PowerMeter.exe.old。
func CleanupOld() {
	var dirs []string
	if exe, err := os.Executable(); err == nil && exe != "" {
		dirs = append(dirs, filepath.Dir(exe))
	}
	if id := winapp.Identity(); id != "" {
		dir, _ := winapp.SplitPath(id)
		if dir != "" && (len(dirs) == 0 || !winapp.SamePath(dirs[0], dir)) {
			dirs = append(dirs, dir)
		}
	}
	for _, dir := range dirs {
		_ = os.Remove(filepath.Join(dir, winapp.ExecutableName+".old"))
	}
}

// DetectMode 基于 winapp.Identity 判断当前实例属于安装包部署还是便携运行。
func DetectMode() InstallMode {
	dir := sourceInstallDir()
	if dir == "" {
		return ModePortable
	}
	if _, err := os.Stat(filepath.Join(dir, uninstallerExe)); err == nil {
		return ModeInstaller
	}
	if loc := readInstallLocation(); loc != "" && winapp.SamePath(dir, loc) {
		return ModeInstaller
	}
	return ModePortable
}

func sourceInstallDir() string {
	id := winapp.Identity()
	if id == "" {
		exe, err := os.Executable()
		if err != nil {
			return ""
		}
		id = exe
	}
	dir, _ := winapp.SplitPath(id)
	return dir
}

func readInstallLocation() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("InstallLocation")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}

// Apply 在安装前重新校验下载文件的 SHA-256，并按安装模式静默升级并拉起新版。
func Apply(ctx context.Context, filePath, wantSHA256 string, mode InstallMode) error {
	if err := VerifyFile(filePath, wantSHA256); err != nil {
		_ = os.Remove(filePath)
		return err
	}
	if mode == ModeInstaller {
		return applyInstaller(ctx, filePath)
	}
	return applyPortable(filePath, wantSHA256)
}

func applyInstaller(ctx context.Context, setupPath string) error {
	installDir := sourceInstallDir()
	if installDir == "" {
		installDir = readInstallLocation()
	}
	if installDir == "" {
		return errors.New("无法确定安装目录")
	}
	targetExe := filepath.Join(installDir, winapp.ExecutableName)
	oldExe := targetExe + ".old"
	curExe, _ := os.Executable()
	// 当前从受保护自启副本运行时，安装包内的 --sync-autostart 会终止受保护副本并经计划任务重启新版；
	// 异步脱离启动安装器并立即正常退出，避免当前进程在同步等待期间被子进程强杀。
	if curExe != "" && winapp.SamePath(curExe, autostart.ProtectedCopyExe()) {
		cmd := exec.Command(setupPath, "/S")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
		}
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("启动静默安装程序失败：%w", err)
		}
		return nil
	}
	renamed := false
	if curExe != "" && winapp.SamePath(curExe, targetExe) {
		_ = os.Remove(oldExe)
		if err := os.Rename(targetExe, oldExe); err != nil {
			return fmt.Errorf("重命名旧程序失败：%w", err)
		}
		renamed = true
	}
	cmd := exec.CommandContext(ctx, setupPath, "/S")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		if renamed {
			_ = os.Rename(oldExe, targetExe)
		}
		return fmt.Errorf("静默安装失败：%w", err)
	}
	if !otherInstanceRunning(targetExe) {
		if err := startHandoff(targetExe, installDir); err != nil {
			return fmt.Errorf("启动新版本失败：%w", err)
		}
	}
	return nil
}

func applyPortable(newFile, wantSHA256 string) error {
	targetExe := winapp.Identity()
	if targetExe == "" {
		var err error
		targetExe, err = os.Executable()
		if err != nil {
			return err
		}
	}
	targetDir, _ := winapp.SplitPath(targetExe)
	oldPath, err := replaceExecutable(newFile, targetExe, wantSHA256)
	if err != nil {
		return err
	}
	if err := startHandoff(targetExe, targetDir); err != nil {
		_ = os.Remove(targetExe)
		_ = os.Rename(oldPath, targetExe)
		return fmt.Errorf("启动新版本失败：%w", err)
	}
	return nil
}

func startHandoff(exe, dir string) error {
	cmd := exec.Command(exe, cli.Handoff)
	cmd.Dir = dir
	return cmd.Start()
}

// otherInstanceRunning 检查除当前进程外，是否已有受保护自启副本或新版主程序在运行。
func otherInstanceRunning(targetExe string) bool {
	candidates := []string{targetExe}
	if copyExe := autostart.ProtectedCopyExe(); copyExe != "" {
		candidates = append(candidates, copyExe)
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)

	self := windows.GetCurrentProcessId()
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err := windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if entry.ProcessID == self {
			continue
		}
		if !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), winapp.ExecutableName) {
			continue
		}
		if processMatchesAny(entry.ProcessID, candidates) {
			return true
		}
	}
	return false
}

func processMatchesAny(pid uint32, candidates []string) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
		return false
	}
	img := windows.UTF16ToString(buf[:size])
	for _, c := range candidates {
		if winapp.SamePath(img, c) {
			return true
		}
	}
	return false
}
