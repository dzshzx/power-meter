//go:build windows

package autostart

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/dzshzx/power-meter/internal/winapp"
)

// 提权后的登录任务只能执行普通用户令牌无法替换的文件。启用自启时，
// 会将正在运行的可执行文件及其同目录下的用户自备 IntelMSR.bin
// 复制到 Program Files 下的每用户目录中；该目录采用显式且不继承权限的 DACL，
// 仅授予 SYSTEM 和 Administrators 写入权限。
//
// 不变量：
//   - 仅提权进程可写入该目录，且只复制自身正在运行的映像文件，
//     绝不复制由其他进程指定路径的文件。
//   - 从受保护副本启动的进程绝不从其记录的源路径再次复制，
//     避免登录自启加载已被替换的用户可写文件。
//   - source.txt 记录当前副本所属的安装路径，仅用于归属判断与实例命名，
//     绝不作为执行或复制的目标文件。

const (
	moduleName    = "IntelMSR.bin"
	retiredMarker = ".retired-"
	// folderSecurity：所有者为 Administrators；SYSTEM 与 Administrators 拥有完全控制权，
	// Users 仅拥有读取与执行权限；关闭权限继承，并使子对象继承此 DACL。
	// 对象所有者始终可以重写 DACL，因此无论系统默认所有者策略如何，
	// 此处任何对象都不能由普通用户拥有。
	folderSecurity = "O:BAD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"
)

var (
	errNotElevated  = errors.New(elevationRequiredForCopy)
	errNotOwnImage  = errors.New("只能从正在运行的程序本身创建自启副本。")
	errCopyWrite    = errors.New("自启副本写入后的校验失败。")
	errCopyRemove   = errors.New("自启副本删除后的校验失败。")
	errStageVerify  = errors.New("自启副本写入校验失败。")
	errStageChanged = errors.New("读取自启副本来源时文件被截断。")
)

// DefaultRoot 返回 <Program Files>\Power Meter\autostart。
// Program Files 路径通过已知文件夹 API 获取，而非易受用户控制的 %ProgramFiles%。
func DefaultRoot() (string, error) {
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(programFiles, "Power Meter", "autostart"), nil
}

// ProtectedCopyExe 返回当前用户的受保护自启副本可执行文件路径；无法确定时返回空字符串。
func ProtectedCopyExe() string {
	root, err := DefaultRoot()
	if err != nil {
		return ""
	}
	sid, err := winapp.UserSID()
	if err != nil {
		return ""
	}
	c, err := newProtectedCopy(root, sid)
	if err != nil {
		return ""
	}
	return c.exe
}

// protectedCopy 表示单个用户的受保护副本：<root>\<SID>\PowerMeter.exe。
type protectedCopy struct {
	root string
	dir  string
	exe  string
}

func newProtectedCopy(root, sid string) (protectedCopy, error) {
	full, ok := winapp.FullPath(root)
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return protectedCopy{}, err
	}
	// root 及其父目录都会设置显式 DACL，因此两者必须都是
	// 直接位于 Program Files 下的应用目录。
	parent, _ := winapp.SplitPath(full)
	grandparent, _ := winapp.SplitPath(parent)
	if !ok || !winapp.SamePath(grandparent, programFiles) {
		return protectedCopy{}, errors.New(`protected copy root must be <Program Files>\<folder>\<folder>`)
	}
	dir := full + `\` + sid
	return protectedCopy{root: full, dir: dir, exe: dir + `\` + winapp.ExecutableName}, nil
}

func (c protectedCopy) module() string     { return c.dir + `\` + moduleName }
func (c protectedCopy) sourceFile() string { return c.dir + `\` + winapp.SourceName }

// source 返回该副本记录的源安装路径；未记录时返回 ""。
func (c protectedCopy) source() string { return winapp.CopySource(c.dir) }

func (c protectedCopy) ownedBy(identity string) bool {
	s := c.source()
	return s != "" && winapp.SamePath(s, identity)
}

func (c protectedCopy) isSelf(image string) bool { return winapp.SamePath(image, c.exe) }

// matches 判断受保护副本是否与 image 及同目录下的可选模块文件完全一致。
func (c protectedCopy) matches(image string) bool {
	if !exists(c.exe) || !sameBytes(image, c.exe) {
		return false
	}
	dir, _ := winapp.SplitPath(image)
	sourceModule := dir + `\` + moduleName
	has := exists(sourceModule)
	if has != exists(c.module()) {
		return false
	}
	return !has || sameBytes(sourceModule, c.module())
}

// install 复制 image（必须与安装标识一致），并返回它所终止的
// 正在运行的登录自启实例数量，以便调用方通过任务计划程序重新启动这些实例。
func (c protectedCopy) install(image, identity string) (int, error) {
	if !winapp.IsElevated() {
		return 0, errNotElevated
	}
	if c.isSelf(image) {
		return 0, nil
	}
	if !winapp.SamePath(image, identity) {
		return 0, errNotOwnImage
	}
	parent, _ := winapp.SplitPath(c.root)
	for _, dir := range []string{parent, c.root, c.dir} {
		if err := protectFolder(dir); err != nil {
			return 0, err
		}
	}
	c.removeRetired()
	staged, err := c.stageAll(image, identity)
	defer func() { staged.discard() }()
	if err != nil {
		return 0, err
	}
	stopped := c.stopInstances()
	if err := c.swapIn(&staged); err != nil {
		return stopped, err
	}
	if !c.matches(image) || !c.ownedBy(identity) {
		return stopped, errCopyWrite
	}
	return stopped, nil
}

// staging 保存已校验完毕、等待切换就位的暂存文件路径；
// 切换后仍非空的字段表示待清理的残留文件。
type staging struct{ exe, module, source string }

func (s staging) discard() {
	for _, path := range []string{s.exe, s.module, s.source} {
		if path != "" && exists(path) {
			_ = retire(path)
		}
	}
}

// stageAll 在触碰任何运行中文件之前，先写出并校验全部文件。
func (c protectedCopy) stageAll(image, identity string) (staging, error) {
	var s staging
	var err error
	if s.exe, err = c.stage(image, nil); err != nil {
		return s, err
	}
	dir, _ := winapp.SplitPath(image)
	if sourceModule := dir + `\` + moduleName; exists(sourceModule) {
		if s.module, err = c.stage(sourceModule, nil); err != nil {
			return s, err
		}
	}
	s.source, err = c.stage(c.sourceFile(), []byte(identity))
	return s, err
}

func (c protectedCopy) swapIn(s *staging) error {
	if err := swap(s.exe, c.exe); err != nil {
		return err
	}
	s.exe = ""
	if s.module != "" {
		if err := swap(s.module, c.module()); err != nil {
			return err
		}
		s.module = ""
	} else if exists(c.module()) {
		if err := retire(c.module()); err != nil {
			return err
		}
	}
	if err := swap(s.source, c.sourceFile()); err != nil {
		return err
	}
	s.source = ""
	return nil
}

// stage 在受保护副本旁写出由 Administrators 拥有的新文件（内容来自 source 文件
// 或传入的 data），并校验写入后的文件哈希。
func (c protectedCopy) stage(source string, data []byte) (string, error) {
	if data == nil {
		var err error
		if data, err = readWhole(source); err != nil {
			return "", err
		}
	}
	_, name := winapp.SplitPath(source)
	staged := c.dir + `\` + name + retiredMarker + newID() + ".new"
	if err := writeNew(staged, data); err != nil {
		return "", err
	}
	if err := ownByAdministrators(staged); err != nil {
		_ = retire(staged)
		return "", err
	}
	if sum, err := hashFile(staged); err != nil || sum != sha256.Sum256(data) {
		_ = retire(staged)
		return "", errors.Join(errStageVerify, err)
	}
	return staged, nil
}

// readWhole 读取文件，并确保读取期间文件大小未发生变化。
func readWhole(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != info.Size() {
		return nil, errStageChanged
	}
	return data, nil
}

func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// remove 删除当前用户的受保护副本及其留空的应用目录；
// 其他用户的副本保持不变。
func (c protectedCopy) remove() error {
	if !winapp.IsElevated() {
		return errNotElevated
	}
	if !exists(c.dir) {
		return nil
	}
	c.stopInstances()
	for _, path := range []string{c.exe, c.module(), c.sourceFile()} {
		if exists(path) {
			if err := retire(path); err != nil {
				return err
			}
		}
	}
	c.removeRetired()
	if exists(c.exe) || exists(c.sourceFile()) {
		return errCopyRemove
	}
	parent, _ := winapp.SplitPath(c.root)
	for _, dir := range []string{c.dir, c.root, parent} {
		// os.Remove 只删除空目录；遇到首个仍含内容的目录即停止。
		if os.Remove(dir) != nil {
			break
		}
	}
	return nil
}

// swap 将 staged 切换为 target。若 target 正在运行，先将其重命名移开
// （Windows 允许对运行中的可执行文件重命名）。
func swap(staged, target string) error {
	if exists(target) {
		if err := retire(target); err != nil {
			return err
		}
	}
	return os.Rename(staged, target)
}

// retire 尝试立即删除文件；若文件正被占用无法删除，则将其重命名移开，
// 并标记在下次重启以及后续每次安装或移除时清理。
func retire(path string) error {
	err := os.Remove(path)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	retired := path
	if !strings.Contains(path, retiredMarker) {
		retired = path + retiredMarker + newID()
		if err := os.Rename(path, retired); err != nil {
			return err
		}
	}
	if os.Remove(retired) != nil {
		// 尽力立即删除；否则由下次安装或移除操作清理。
		if p, err := windows.UTF16PtrFromString(retired); err == nil {
			_ = windows.MoveFileEx(p, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
		}
	}
	return nil
}

func (c protectedCopy) removeRetired() {
	matches, _ := filepath.Glob(filepath.Join(c.dir, "*"+retiredMarker+"*"))
	for _, path := range matches {
		_ = os.Remove(path)
	}
}

// stopInstances 终止除当前进程外所有正在运行该副本的进程，并返回终止的进程数。
func (c protectedCopy) stopInstances() int {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snapshot)
	self := windows.GetCurrentProcessId()
	stopped := 0
	entry := windows.ProcessEntry32{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err := windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if entry.ProcessID != self && strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), winapp.ExecutableName) &&
			c.stop(entry.ProcessID) {
			stopped++
		}
	}
	return stopped
}

func (c protectedCopy) stop(pid uint32) bool {
	const access = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_TERMINATE | windows.SYNCHRONIZE
	h, err := windows.OpenProcess(access, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	if !winapp.SamePath(processImage(h), c.exe) || windows.TerminateProcess(h, 1) != nil {
		return false
	}
	_, _ = windows.WaitForSingleObject(h, 10000)
	return true
}

func processImage(h windows.Handle) string {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// protectFolder 使用 folderSecurity 创建目录，或将其安全描述符应用到已有目录。
func protectFolder(path string) error {
	sd, err := windows.SecurityDescriptorFromString(folderSecurity)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	err = windows.CreateDirectory(p, sa)
	if err == nil || !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil)
}

func ownByAdministrators(path string) error {
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, admins, nil, nil, nil)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func hashFile(path string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func sameBytes(a, b string) bool {
	ha, errA := hashFile(a)
	hb, errB := hashFile(b)
	return errA == nil && errB == nil && bytes.Equal(ha[:], hb[:])
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
