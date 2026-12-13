// Command release 负责 Power Meter Windows 发布文件的打包、冒烟测试、发布与校验。
// 直接运行程序文件的子命令在 Windows 上执行；next-version 与 publish 在 GitHub Actions 中执行。
//
//	release next-version -bump patch|minor|major -branch <default branch> [-dry-run]
//	release package -version X.Y.Z -build dist/windows-amd64 -out <empty dir>
//	release publish -version X.Y.Z -assets <package output> [-dry-run]
//	release manifest -version X.Y.Z -assets <package output> [-branch update-manifest] [-dry-run]
//	release smoke -exe <PowerMeter.exe> -work <empty dir>
//	release install-test -version X.Y.Z -build dist/windows-amd64
//	release verify -version X.Y.Z -out <empty dir>
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	args := os.Args[2:]
	switch os.Args[1] {
	case "next-version":
		err = runNextVersion(args)
	case "package":
		err = runPackage(args)
	case "publish":
		err = runPublish(args)
	case "manifest":
		err = runManifest(args)
	case "smoke":
		err = runSmoke(args)
	case "install-test":
		err = runInstallTest(args)
	case "verify":
		err = runVerify(args)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: release next-version|package|publish|manifest|smoke|install-test|verify [flags]")
	os.Exit(2)
}

// parse 解析子命令参数并校验必填项是否已提供。
func parse(fs *flag.FlagSet, args []string, required ...string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	for _, name := range required {
		if f := fs.Lookup(name); f == nil || f.Value.String() == "" {
			return errors.New("missing -" + name)
		}
	}
	return nil
}
