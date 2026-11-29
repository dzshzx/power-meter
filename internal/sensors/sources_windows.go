//go:build windows

package sensors

import "golang.org/x/sys/windows"

// New 探测本机数据源：依次初始化 EMI 设备及通道、PawnIO 驱动及模块。
// 探测过程本身不会失败，缺失的数据源会保留各自不可用原因。
func New() *Sources {
	return newSources(readBattery, newEMISensor(nativeEMI{}), newPawnIO())
}

// elevated 返回当前进程令牌是否属于已启用的 Administrators 组（受 UAC 过滤的普通令牌该组未启用）。
func elevated() bool {
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	member, err := windows.Token(0).IsMember(admins)
	return err == nil && member
}
