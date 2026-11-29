package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// placeholder 是代码库中 mygo.json 的默认占位版本号：本地构建使用 0.0.0，
// 仅在发版构建时写入真实版本号。
var placeholder = []byte(`"version": "0.0.0"`)

// runSetVersion 将发版版本号写入 mygo.json，供 mygo build 写入可执行文件与安装程序。
// 该改动不提交到仓库。
func runSetVersion(args []string) error {
	fs := flag.NewFlagSet("set-version", flag.ContinueOnError)
	version := fs.String("version", "", "release version X.Y.Z")
	if err := parse(fs, args, "version"); err != nil {
		return err
	}
	return setVersion(filepath.Join(repoRoot(), "mygo.json"), *version)
}

func setVersion(path, version string) error {
	if !regexp.MustCompile(versionFormat).MatchString(version) {
		return fmt.Errorf("version %q is not X.Y.Z", version)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if n := bytes.Count(data, placeholder); n != 1 {
		return fmt.Errorf("%s must carry %s exactly once, found %d", path, placeholder, n)
	}
	data = bytes.Replace(data, placeholder, fmt.Appendf(nil, `"version": %q`, version), 1)
	return os.WriteFile(path, data, 0o644)
}
