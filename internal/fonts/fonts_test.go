package fonts

import (
	"os"
	"testing"
)

// TestRegister 验证无论是否存在字体文件（未拉取字体的工作区也能通过），Register 都能成功且保持首次结果。
func TestRegister(t *testing.T) {
	if err := Register(); err != nil {
		t.Fatal(err)
	}
	if err := Register(); err != nil {
		t.Fatal("registering twice keeps the first result:", err)
	}
}

// TestEmbedded 验证 Embedded 的返回值与编译时 misans/ 目录中是否齐全三种字体一致。
func TestEmbedded(t *testing.T) {
	all := true
	for _, f := range faces {
		if _, err := os.Stat(f.file); err != nil {
			all = false
		}
	}
	if Embedded() != all {
		t.Fatalf("Embedded() = %v, but the faces on disk say %v", Embedded(), all)
	}
}
