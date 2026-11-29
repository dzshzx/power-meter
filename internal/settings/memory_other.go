//go:build !windows

package settings

import "sync"

// 非 Windows 平台将设置保存在内存中，供测试与界面预览使用。
var (
	mu     sync.Mutex
	values = map[string]string{}
)

func read(name string) string {
	mu.Lock()
	defer mu.Unlock()
	return values[name]
}

func write(name, value string) error {
	mu.Lock()
	defer mu.Unlock()
	values[name] = value
	return nil
}
