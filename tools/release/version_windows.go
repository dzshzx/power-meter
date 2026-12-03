package main

import (
	"fmt"

	"github.com/dzshzx/power-meter/internal/winapp"
)

// checkFileVersion 校验可执行文件中的 VS_FIXEDFILEINFO 文件版本（由 mygo build 写入）
// 是否等于 X.Y.Z.0。
func checkFileVersion(path, version string) error {
	got, err := winapp.FileVersionQuad(path)
	if err != nil {
		return err
	}
	if got != version+".0" {
		return fmt.Errorf("%s has file version %s, want %s.0", path, got, version)
	}
	return nil
}
