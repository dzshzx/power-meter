package winapp

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
)

// 受保护的自启副本位于 <root>\<SID>\PowerMeter.exe，同目录下通过 source.txt 记录来源安装路径。
const (
	ExecutableName = "PowerMeter.exe"
	SourceName     = "source.txt"
)

// IdentityFor 返回 image 路径所代表的安装标识：普通情况下返回规范化后的自身路径；
// 若属于受保护的自启副本，则返回其 source.txt 记录的来源安装路径，以便后续启动原安装
// 程序时唤醒已运行的自启实例而非重复启动。该函数仅用于实例标识匹配；当实际路径与
// 标识不一致时，调用方仍会拒绝将其作为来源进行复制。
func IdentityFor(image, sid string) string {
	return identityFor(image, sid, os.ReadFile)
}

func identityFor(image, sid string, read func(string) ([]byte, error)) string {
	full, ok := FullPath(image)
	if !ok {
		return image
	}
	folder, name := SplitPath(full)
	_, folderName := SplitPath(folder)
	if !strings.EqualFold(name, ExecutableName) || !strings.EqualFold(folderName, sid) {
		return full
	}
	if source := readSource(folder, read); source != "" {
		return source
	}
	return full
}

// CopySource 读取受保护副本目录中 source.txt 记录的来源安装路径；若文件缺失、
// 不可读或内容不是完整路径，则返回空字符串。仅用于判断归属关系与实例命名，绝不作为
// 可运行或可复制的文件路径。
func CopySource(folder string) string {
	return readSource(folder, os.ReadFile)
}

func readSource(folder string, read func(string) ([]byte, error)) string {
	data, err := read(folder + `\` + SourceName)
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF"))
	full, ok := FullPath(text)
	if !ok {
		return ""
	}
	return full
}

// instanceKey 为指定用户的某一安装实例生成单实例对象名：由用户 SID 与安装路径哈希组成，
// 既保持名称简短，又不区分路径大小写。
func instanceKey(sid, identity string) string {
	full, ok := FullPath(identity)
	if !ok {
		full = identity
	}
	sum := sha256.Sum256([]byte(strings.ToUpper(full)))
	return sid + "." + strings.ToUpper(hex.EncodeToString(sum[:]))
}
