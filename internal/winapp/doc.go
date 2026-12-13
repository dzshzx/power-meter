// Package winapp 封装应用启动所需的进程信息：令牌是否已提权、当前用户 SID、
// 进程代表的安装实例（Identity）、单次提权启动（TryElevate）、托盘重建消息放行
// （AllowTaskbarCreated），以及单实例互斥锁与窗口恢复通知。路径规范化与比较
// （FullPath、SamePath）在所有平台上均按 Windows 规则实现，因此基于它们的业务规则
// 也可直接在 Linux 上测试。
//
// GUI 入口的启动流程如下；计划任务启动（--autostart）从不主动恢复窗口，
// 而提权后的副本（--elevation-attempted）会等待发起提权的原进程释放单实例锁：
//
//	identity := winapp.Identity()
//	inst, ok, err := winapp.Acquire(identity, route.Handoff)
//	if err != nil || !ok {
//		if err == nil && !route.StartHidden {
//			winapp.RestoreExisting(identity)
//		}
//		return
//	}
//	defer inst.Close()
//	elevation := cli.Decide(route, winapp.IsElevated(), winapp.TryElevate)
//	if elevation.Started {
//		return // 提权后的新进程将在当前进程退出后接管单实例锁
//	}
//	// 创建窗口后开始监听恢复请求：
//	inst.Listen(func() { /* 在 UI 线程中执行：显示、还原并聚焦窗口 */ })
//
// 窗口上的“以管理员身份重新启动”按钮同样调用 TryElevate，并在 Started 为 true 时
// 退出当前进程，让提权后的副本顺利接管锁。
//
// 受保护的登录自启副本（<Program Files>\Power Meter\autostart\<SID>\PowerMeter.exe）
// 沿用其来源安装路径的 Identity，因此用户手动启动原安装路径下的程序时能够跨完整性级别
// 唤醒正在运行的自启实例：互斥锁与恢复事件均为中等完整性级别的当前用户私有对象，
// 且恢复事件不携带任何数据。
package winapp
