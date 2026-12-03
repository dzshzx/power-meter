// Package updater 实现应用内自更新的版本解析、清单获取与校验、多源下载、状态管理及安装切换。
package updater

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Semver 表示三段语义化版本号（Major.Minor.Patch）。
type Semver struct {
	Major int
	Minor int
	Patch int
}

// ParseVersion 解析 "X.Y.Z" 或 "vX.Y.Z" 形式的三段版本号。
func ParseVersion(raw string) (Semver, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Semver{}, errors.New("版本号为空")
	}
	s = strings.TrimPrefix(s, "v")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Semver{}, fmt.Errorf("无效版本号 %q", raw)
	}
	var nums [3]int
	for i, part := range parts {
		n, err := parseUintPart(part)
		if err != nil {
			return Semver{}, fmt.Errorf("无效版本号 %q", raw)
		}
		nums[i] = n
	}
	return Semver{Major: nums[0], Minor: nums[1], Patch: nums[2]}, nil
}

func parseUintPart(s string) (int, error) {
	if s == "" {
		return 0, errors.New("empty segment")
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("non-digit")
		}
	}
	return strconv.Atoi(s)
}

// String 返回不含 "v" 前缀的 "X.Y.Z" 文本。
func (v Semver) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Compare 比较当前版本与 other：小于返回 -1，相等返回 0，大于返回 1。
func (v Semver) Compare(other Semver) int {
	for _, pair := range [3][2]int{
		{v.Major, other.Major},
		{v.Minor, other.Minor},
		{v.Patch, other.Patch},
	} {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	return 0
}

// IsDev 判断是否为本地开发占位版本 0.0.0。
func (v Semver) IsDev() bool {
	return v.Major == 0 && v.Minor == 0 && v.Patch == 0
}
