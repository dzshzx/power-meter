//go:build windows

package winapp

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const devVersion = "0.0.0"

var appVersion = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return devVersion
	}
	v, err := FileVersionQuad(exe)
	if err != nil {
		return devVersion
	}
	if i := strings.LastIndexByte(v, '.'); i > 0 {
		return v[:i]
	}
	return devVersion
})

// AppVersion 从当前可执行文件的 VS_FIXEDFILEINFO 读取三段版本号（"X.Y.Z"），
// 与 mygo build -version 写入的值一致；读取失败时返回 "0.0.0"。
func AppVersion() string { return appVersion() }

// FileVersionQuad 从可执行文件的 VS_FIXEDFILEINFO 读取四段版本号（"X.Y.Z.W"）。
func FileVersionQuad(path string) (string, error) {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil {
		return "", fmt.Errorf("GetFileVersionInfoSize: %w", err)
	}
	if size == 0 {
		return "", windows.ERROR_RESOURCE_DATA_NOT_FOUND
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return "", err
	}
	var info *windows.VS_FIXEDFILEINFO
	var n uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&info), &n); err != nil {
		return "", err
	}
	if info == nil || n < uint32(unsafe.Sizeof(*info)) {
		runtime.KeepAlive(buf)
		return "", windows.ERROR_RESOURCE_DATA_NOT_FOUND
	}
	ver := fmt.Sprintf("%d.%d.%d.%d", info.FileVersionMS>>16, info.FileVersionMS&0xffff,
		info.FileVersionLS>>16, info.FileVersionLS&0xffff)
	runtime.KeepAlive(buf)
	return ver, nil
}
