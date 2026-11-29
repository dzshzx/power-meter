// Package selftest 实现发布版可执行文件的冒烟自检（--self-test）。
// 具体业务规则由各包单元测试覆盖，此处仅核验编译出的程序是否正确包含并串联各模块。
//
// Core 包含不依赖窗口的检查项，其他包可追加自己的检查项：
//
//	report, passed := selftest.Run(append(selftest.Core(), windowCases...))
package selftest

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/dzshzx/power-meter/internal/cli"
	thirdparty "github.com/dzshzx/power-meter/third_party"
)

// Case 表示一项带名称的自检用例。
type Case struct {
	Name string
	Pass func() bool
}

const newline = "\n"

// Run 按顺序执行检查项并返回报告文本及是否全部通过。
// 报告中每项占一行（PASS 或 FAIL）并在末尾附汇总；发生 panic 的用例视为失败。
func Run(cases []Case) (string, bool) {
	var b strings.Builder
	failures := 0
	for _, c := range cases {
		mark := "PASS  "
		if !passes(c) {
			mark = "FAIL  "
			failures++
		}
		b.WriteString(mark + c.Name + newline)
	}
	b.WriteString(newline)
	if failures == 0 {
		b.WriteString("Power self test passed." + newline)
		return b.String(), true
	}
	b.WriteString(strconv.Itoa(failures) + " power self test case(s) failed." + newline)
	return b.String(), false
}

func passes(c Case) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return c.Pass()
}

// Core 返回不依赖窗口的检查项：命令行路由解析，以及内嵌的 IntelMSR 模块和第三方声明与 NOTICE.md 一致。
func Core() []Case {
	return []Case{
		{"command line parser routes and rejects arguments", commandLine},
		{"embedded IntelMSR module matches the third-party notice", embeddedModule},
		{"embedded third-party notices carry the LGPL text", embeddedNotices},
	}
}

func commandLine() bool {
	probe := cli.Parse([]string{"--POWER-PROBE", "out.txt", "12"})
	return probe.Valid && probe.Command == cli.PowerProbe && probe.Seconds == 12 &&
		cli.Parse(nil).Valid && !cli.Parse([]string{"--wat"}).Valid
}

func embeddedModule() bool {
	sum := sha256.Sum256(thirdparty.IntelMSR)
	return len(thirdparty.IntelMSR) > 0 && strings.Contains(thirdparty.Notice(), "`"+hex.EncodeToString(sum[:])+"`")
}

func embeddedNotices() bool {
	return strings.Contains(thirdparty.Notices(), "GNU LESSER GENERAL PUBLIC LICENSE")
}
