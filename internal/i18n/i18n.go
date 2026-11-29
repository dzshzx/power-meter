// Package i18n 管理应用的中英文界面文本，以中文源字符串作为查找键。
// 硬件诊断信息在展示前保持原始文本，以便在切换语言后无需重新打开驱动
// 即可重新翻译已缓存的失败原因与数据源描述。
package i18n

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// 用户可选的语言项；"system" 跟随 Windows 系统显示语言。
const (
	System  = "system"
	Chinese = "zh-CN"
	English = "en"
)

type entry struct{ key, english string }

var (
	english = func() map[string]string {
		m := make(map[string]string, len(table))
		for _, e := range table {
			m[e.key] = e.english
		}
		return m
	}()

	mu            sync.RWMutex
	preference    = System
	systemCulture = ""
)

// Resolve 根据已保存的语言偏好与系统界面区域名称确定实际显示语言：
// 若已保存有效语言选项则优先采用，否则中文区域显示中文，其余显示英文。
func Resolve(saved, culture string) string {
	if saved == Chinese || saved == English {
		return saved
	}
	if strings.HasPrefix(strings.ToLower(culture), "zh") {
		return Chinese
	}
	return English
}

// SetSystemCulture 记录系统界面区域名称（如 "zh-CN"）。
func SetSystemCulture(name string) {
	mu.Lock()
	systemCulture = name
	mu.Unlock()
}

// Preference 返回当前选定的语言设置：System、Chinese 或 English。
func Preference() string {
	mu.RLock()
	defer mu.RUnlock()
	return preference
}

// ErrUnsupported 表示传入了 System、Chinese、English 之外的语言选项。
var ErrUnsupported = errors.New("unsupported language")

// Select 在当前进程生命周期内切换语言设置；持久化保存由调用方负责。
func Select(language string) error {
	if language != System && language != Chinese && language != English {
		return ErrUnsupported
	}
	mu.Lock()
	preference = language
	mu.Unlock()
	return nil
}

// Load 加载已保存的语言偏好；若缺失或格式无效则回退到 System。
func Load(saved string) {
	if Select(saved) != nil {
		_ = Select(System)
	}
}

// IsChinese 判断当前界面文本是否以中文显示。
func IsChinese() bool {
	mu.RLock()
	defer mu.RUnlock()
	return Resolve(preference, systemCulture) == Chinese
}

// AppName 返回当前语言下的应用名称。
func AppName() string { return Get("功率计") }

// Get 翻译源字符串；未收录的键直接原样返回。
func Get(key string) string {
	if !IsChinese() {
		if v, ok := english[key]; ok {
			return v
		}
	}
	return key
}

// Format 翻译 key 并依次填充其中的 {0}、{1}… 占位符。
func Format(key string, args ...any) string {
	return fill(Get(key), args...)
}

func fill(text string, args ...any) string {
	for i, a := range args {
		text = strings.ReplaceAll(text, "{"+strconv.Itoa(i)+"}", fmt.Sprint(a))
	}
	return text
}

// Diagnostic 翻译错误原因或数据源描述。仅翻译应用内定义的前缀，
// 操作系统错误信息、标识符与用户路径逐字节原样保留。
func Diagnostic(text string) string {
	if text == "" || IsChinese() {
		return text
	}
	if v, ok := english[text]; ok {
		return v
	}
	for _, e := range table {
		if prefix, ok := strings.CutSuffix(e.key, "{0}"); ok && strings.HasPrefix(text, prefix) {
			return strings.ReplaceAll(e.english, "{0}", Diagnostic(text[len(prefix):]))
		}
		if (strings.HasSuffix(e.key, ": ") || strings.HasSuffix(e.key, "：") || strings.HasSuffix(e.key, ": 0x")) &&
			strings.HasPrefix(text, e.key) {
			return e.english + text[len(e.key):]
		}
	}
	const checkPrefix = "单位换算校验失败（"
	if rest, ok := strings.CutPrefix(text, checkPrefix); ok && strings.HasSuffix(rest, "）") {
		return "Energy-unit validation failed (" + strings.TrimSuffix(rest, "）") + ")"
	}
	if rest, ok := strings.CutSuffix(text, "（EMI 未交叉验证）"); ok {
		return rest + " (not cross-validated with EMI)"
	}
	if before, after, ok := strings.Cut(text, " 读取失败: 0x"); ok {
		return before + " read failed: 0x" + after
	}
	return text
}
