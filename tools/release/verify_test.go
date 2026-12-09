package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckAsInvoker 覆盖清单检查的三种结果：按启动令牌运行的清单通过，请求提权的清单与没有清单都失败。
func TestCheckAsInvoker(t *testing.T) {
	const head = `<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">`
	cases := []struct {
		name, body, wantErr string
	}{
		{"default level", "MZ" + head + "</assembly>", ""},
		{"explicit asInvoker", "MZ" + head + `<requestedExecutionLevel level="asInvoker"/></assembly>`, ""},
		{"requireAdministrator", "MZ" + head + `<requestedExecutionLevel level="requireAdministrator"/></assembly>`, "requireAdministrator"},
		{"highestAvailable", "MZ" + head + `<requestedExecutionLevel level="highestAvailable"/></assembly>`, "highestAvailable"},
		{"no manifest", "MZ", "no application manifest"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			exe := filepath.Join(t.TempDir(), "PowerMeter.exe")
			if err := os.WriteFile(exe, []byte(c.body), 0o644); err != nil {
				t.Fatal(err)
			}
			err := checkAsInvoker(exe)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("checkAsInvoker: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("checkAsInvoker error = %v, want it to mention %q", err, c.wantErr)
			}
		})
	}
}
