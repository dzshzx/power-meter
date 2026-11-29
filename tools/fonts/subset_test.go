package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 裁剪字符集包含非测试代码中的字符串/字符字面量、语言目录文本以及固定保留区间。
func TestCharacters(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		if err := writeFile(filepath.Join(root, name), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/gui/a.go", "package gui\n\n// 注释不算\nvar a, b, c = \"功率\", `计·`, '≈'\n")
	write("cmd/app/main.go", "package main\n\nfunc main() { println(\"\\u7535\") }\n")
	write("internal/gui/a_test.go", "package gui\n\nvar d = \"测\"\n")
	write("locales/zh.json", `{"键": "值", "list": ["池"]}`)
	text, err := characters(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range "功率计·≈电键值池Az0，" {
		if !strings.ContainsRune(text, c) {
			t.Errorf("%q is left out", c)
		}
	}
	for _, c := range "注释不算测\n" {
		if strings.ContainsRune(text, c) {
			t.Errorf("%q is kept", c)
		}
	}
}

// 当前检出版本嵌入的字体是按当前代码文本裁剪的；若新增了界面文本但尚未运行
// go run ./tools/fonts，新字符将回退到系统字体。
func TestFacesCutForTheCode(t *testing.T) {
	root := filepath.Join("..", "..")
	cut, err := os.ReadFile(filepath.Join(root, "internal", "fonts", charactersFile))
	if os.IsNotExist(err) {
		t.Skip("the faces have not been fetched")
	}
	if err != nil {
		t.Fatal(err)
	}
	text, err := characters(root)
	if err != nil {
		t.Fatal(err)
	}
	if string(cut) != text {
		t.Fatalf("the faces were cut for other text (missing %q, extra %q): run go run ./tools/fonts",
			apart(text, string(cut)), apart(string(cut), text))
	}
}

// apart 返回 a 中存在但 b 中缺失的字符。
func apart(a, b string) string {
	var out []rune
	for _, c := range a {
		if !strings.ContainsRune(b, c) {
			out = append(out, c)
		}
	}
	return string(out)
}
