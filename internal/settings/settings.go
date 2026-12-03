// Package settings 将用户的显示模式与界面语言保存在 HKCU\Software\PowerMeter 下。
// 读取操作从不报错：键值缺失或不可读时返回默认值，与全新安装一致。
package settings

import (
	"strings"

	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/meter"
)

// Path 是 HKEY_CURRENT_USER 下的设置注册表项路径。
const Path = `Software\PowerMeter`

// 注册表值名称。
const (
	displayMode    = "DisplayMode"
	language       = "Language"
	skippedVersion = "SkippedVersion"
)

// Mode 返回已保存的显示模式，默认为整机模式。
func Mode() meter.Mode {
	return meter.ParseMode(read(displayMode))
}

// SaveMode 保存显示模式。
func SaveMode(m meter.Mode) error {
	return write(displayMode, m.String())
}

// Language 返回已保存的语言偏好：i18n.System、Chinese 或 English。
func Language() string {
	switch v := read(language); v {
	case i18n.Chinese, i18n.English:
		return v
	}
	return i18n.System
}

// SaveLanguage 保存语言偏好。
func SaveLanguage(lang string) error {
	return write(language, lang)
}

// SkippedVersion 返回用户选择跳过的版本号（"X.Y.Z"），未设置时返回空串。
func SkippedVersion() string {
	return strings.TrimSpace(read(skippedVersion))
}

// SaveSkippedVersion 保存用户跳过的版本号（"X.Y.Z" 或空串）。
func SaveSkippedVersion(version string) error {
	return write(skippedVersion, strings.TrimSpace(version))
}
