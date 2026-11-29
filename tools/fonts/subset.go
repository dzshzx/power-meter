package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// 字体裁剪仅保留应用可能显示的字符：包括 Go 代码字符串和语言目录中的全部自有文本，
// 以及 Windows 和硬件信息中常见的 ASCII、Latin-1 与标点符号。超出此范围的字符
// （例如 Windows 错误信息中的生僻字符）会回退到系统字体。裁剪过程保留全部排版特性、
// 字形提示（hinting）及所有名称记录（含版权与许可声明），由 HarfBuzz 的 hb-subset 完成。

// charactersFile 位于 internal/fonts，记录字体裁剪所依据的字符集，不随字体一起嵌入。
const charactersFile = "characters.txt"

// kept 为无论代码是否引用都始终保留的字符区间。
var kept = [][2]rune{
	{0x20, 0x7e},     // ASCII
	{0xa0, 0xff},     // Latin-1
	{0x2010, 0x205e}, // 常用标点
	{0x3000, 0x303f}, // 中日韩符号与标点
	{0xff01, 0xff5e}, // 全角字符
}

// characters 返回用于字体裁剪的字符集，去重并排序，包含 kept 区间、
// root 下 internal 和 cmd 目录（不含测试）中 Go 代码的字符串与字符字面量，
// 以及 root/locales 目录下语言目录的全部字符。
func characters(root string) (string, error) {
	set := map[rune]bool{}
	for _, r := range kept {
		for c := r[0]; c <= r[1]; c++ {
			set[c] = true
		}
	}
	add := func(s string) {
		for _, c := range s {
			if c >= 0x20 && c != 0x7f && c != 0xfffd {
				set[c] = true
			}
		}
	}
	for _, dir := range []string{"internal", "cmd"} {
		if err := literals(filepath.Join(root, dir), add); err != nil {
			return "", err
		}
	}
	if err := catalogs(filepath.Join(root, "locales"), add); err != nil {
		return "", err
	}
	runes := make([]rune, 0, len(set))
	for c := range set {
		runes = append(runes, c)
	}
	slices.Sort(runes)
	return string(runes), nil
}

// literals 遍历 dir 下非测试 Go 文件中的所有字符串与字符字面量，并传入 add。
func literals(dir string, add func(string)) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fset := token.NewFileSet()
		var s scanner.Scanner
		s.Init(fset.AddFile(path, -1, len(src)), src, nil, 0)
		for {
			_, tok, lit := s.Scan()
			if tok == token.EOF {
				return nil
			}
			if tok == token.STRING || tok == token.CHAR {
				if v, err := strconv.Unquote(lit); err == nil {
					add(v)
				}
			}
		}
	})
}

// catalogs 遍历 dir 下所有 JSON 语言目录的键和文本，并传入 add。
func catalogs(dir string, add func(string)) error {
	names, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return err
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		walkJSON(v, add)
	}
	return nil
}

func walkJSON(v any, add func(string)) {
	switch v := v.(type) {
	case string:
		add(v)
	case map[string]any:
		for k, x := range v {
			add(k)
			walkJSON(x, add)
		}
	case []any:
		for _, x := range v {
			walkJSON(x, add)
		}
	}
}

// subset 将 font 字体文件按 text 文件中的字符集裁剪后输出到 dest。
func subset(font, text, dest string) error {
	tmp := dest + ".tmp"
	cmd := exec.Command("hb-subset", "--font-file="+font, "--text-file="+text, "--output-file="+tmp,
		"--layout-features=*", "--layout-scripts=*", "--name-IDs=*", "--name-languages=*", "--notdef-outline")
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmp)
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("hb-subset is not installed: it comes with HarfBuzz (libharfbuzz-bin on Ubuntu)")
		}
		return fmt.Errorf("hb-subset: %w", err)
	}
	return os.Rename(tmp, dest)
}
