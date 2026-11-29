// Package num 提供界面展示和诊断报告使用的数值格式化函数。
package num

import (
	"strconv"
	"strings"
)

// Fixed 将 v 格式化为固定 decimals 位小数并四舍五入；舍入后为零的结果不带负号。
func Fixed(v float64, decimals int) string {
	text := strconv.FormatFloat(v, 'f', decimals, 64)
	if rest, ok := strings.CutPrefix(text, "-"); ok && strings.Trim(rest, "0.") == "" {
		return rest
	}
	return text
}
