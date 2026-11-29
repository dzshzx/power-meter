// Package fonts 负责嵌入窗口与托盘图标使用的 MiSans 字体并注册到 mygo，
// 每种字重使用独立字体族名：MiSans 的字重声明不规范，需按字体族名而非字重选取。
//
// 字体文件本身不入库（MiSans 许可协议禁止单独分发）；运行
// `go generate ./internal/fonts` 或 `go run ./tools/fonts` 会从小米官方包获取
// 字体、校验固定 SHA-256 摘要，并按应用实际用到的字符裁剪后写入 misans/。
// 即使没有字体文件本包仍可编译，确保常规检查与代码扫描无需联网下载：
// 此时构建出的程序会回退到系统字体，但 --self-test 会失败，防止正式发布遗漏字体。
package fonts

//go:generate go run ../../tools/fonts

import (
	"embed"
	"errors"
	"io/fs"
	"sync"

	"github.com/egoist/mygo/ui"
)

// 三种字重分别对应独立的 MiSans 字体族名。
const (
	Regular  = "MiSans"
	Medium   = "MiSans Medium"
	Semibold = "MiSans Semibold"
)

// 仓库中的 misans/ 始终包含一个 README，确保目录可被嵌入；拉取字体后会一并放入其中。
//
//go:embed misans
var files embed.FS

var faces = []struct{ file, family string }{
	{"misans/MiSans-Regular.ttf", Regular},
	{"misans/MiSans-Medium.ttf", Medium},
	{"misans/MiSans-Semibold.ttf", Semibold},
}

var (
	once sync.Once
	err  error
)

// Register 将当前构建嵌入的字体注册到 mygo（仅执行一次），之后文本即可按
// 字体族名匹配。若未嵌入字体则返回 nil，窗口会回退使用系统字体；返回错误表示
// 已嵌入的字体文件读取或注册失败。
func Register() error {
	once.Do(func() {
		for _, f := range faces {
			data, readErr := files.ReadFile(f.file)
			if errors.Is(readErr, fs.ErrNotExist) {
				continue
			}
			if readErr != nil {
				err = readErr
				return
			}
			if err = ui.RegisterFont(data, f.family); err != nil {
				return
			}
		}
	})
	return err
}

// Embedded 检查当前构建是否完整包含全部三种字体；正式发布必须包含，
// 并由 --self-test 校验。
func Embedded() bool {
	for _, f := range faces {
		if _, err := fs.Stat(files, f.file); err != nil {
			return false
		}
	}
	return true
}
