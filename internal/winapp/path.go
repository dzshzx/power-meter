package winapp

import "strings"

// FullPath 按应用路径比较规则规范化 Windows 完整路径：正斜杠转为反斜杠、
// 合并重复分隔符，并解析 "." 与 ".." 段。该操作仅做词法处理，不访问文件系统，
// 因此在所有平台上行为一致。若输入不是完整路径（带盘符与根目录分隔符，或 UNC
// 共享路径），包括各类相对路径，ok 均返回 false。
func FullPath(p string) (string, bool) {
	p = strings.ReplaceAll(p, "/", `\`)
	if rest, ok := strings.CutPrefix(p, `\\?\UNC\`); ok {
		p = `\\` + rest
	} else if rest, ok := strings.CutPrefix(p, `\\?\`); ok {
		p = rest
	}
	prefix, rest, ok := splitRoot(p)
	if !ok {
		return "", false
	}
	var segments []string
	for _, s := range strings.Split(rest, `\`) {
		switch s {
		case "", ".":
		case "..":
			if len(segments) > 0 {
				segments = segments[:len(segments)-1]
			}
		default:
			segments = append(segments, s)
		}
	}
	if len(segments) == 0 {
		return prefix + `\`, true
	}
	return prefix + `\` + strings.Join(segments, `\`), true
}

// splitRoot 从路径中拆分出 "C:" 或 `\\server\share` 前缀与剩余部分。
func splitRoot(p string) (prefix, rest string, ok bool) {
	if len(p) >= 3 && isLetter(p[0]) && p[1] == ':' && p[2] == '\\' {
		return p[:2], p[3:], true
	}
	unc, found := strings.CutPrefix(p, `\\`)
	if !found || strings.HasPrefix(unc, `.\`) || strings.HasPrefix(unc, `?\`) {
		return "", "", false
	}
	parts := strings.SplitN(unc, `\`, 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	if len(parts) == 3 {
		rest = parts[2]
	}
	return `\\` + parts[0] + `\` + parts[1], rest, true
}

func isLetter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

// SamePath 按 Windows 规则（忽略大小写）判断两个完整路径是否指向同一文件。
// 非完整路径永远返回 false。
func SamePath(a, b string) bool {
	fa, okA := FullPath(a)
	fb, okB := FullPath(b)
	return okA && okB && strings.EqualFold(fa, fb)
}

// SplitPath 将 FullPath 返回的路径拆分为所在目录与末级名称；
// 根目录下的顶层条目，其目录为根目录自身（如 `C:\`）。
func SplitPath(full string) (dir, name string) {
	i := strings.LastIndexByte(full, '\\')
	if i < 0 {
		return "", full
	}
	dir, name = full[:i], full[i+1:]
	if strings.HasSuffix(dir, ":") {
		dir += `\`
	}
	return dir, name
}
