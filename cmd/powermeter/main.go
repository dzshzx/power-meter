// Command powermeter 实现 Power Meter 主程序：以小窗口和托盘图标监测笔记本功率，并提供命令行诊断功能。
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/dzshzx/power-meter/internal/app"
	"github.com/dzshzx/power-meter/internal/autostart"
	"github.com/dzshzx/power-meter/internal/cli"
	"github.com/dzshzx/power-meter/internal/fonts"
	"github.com/dzshzx/power-meter/internal/gui"
	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
	"github.com/dzshzx/power-meter/internal/selftest"
	"github.com/dzshzx/power-meter/internal/sensors"
	"github.com/dzshzx/power-meter/internal/settings"
	"github.com/dzshzx/power-meter/internal/updater"
	"github.com/dzshzx/power-meter/internal/winapp"
	thirdparty "github.com/dzshzx/power-meter/third_party"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

// run 分发已解析的命令路由并返回退出码；命令行无效时返回 2。
func run(args []string) int {
	route := cli.Parse(args)
	if !route.Valid {
		return 2
	}
	i18n.SetSystemCulture(systemCulture())
	i18n.Load(settings.Language())
	switch route.Command {
	case cli.GUI:
		return runGUI(route)
	case cli.RemoveAutostart:
		return autostart.RunRemove()
	case cli.SyncAutostart:
		return autostart.RunSync()
	}
	if err := runCommand(route); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// runGUI 启动主窗口，或唤醒当前安装实例已运行的窗口。
// 普通权限下直接启动时请求一次管理员提权；提权后的新进程会等待当前进程释放实例锁。
func runGUI(route cli.Route) int {
	identity := winapp.Identity()
	instance, ok, err := winapp.Acquire(identity, route.Handoff)
	if err != nil || !ok {
		if err == nil && !route.StartHidden {
			winapp.RestoreExisting(identity)
		}
		return 0
	}
	defer instance.Close()
	elevation := cli.Decide(route, winapp.IsElevated(), winapp.TryElevate)
	if elevation.Started {
		return 0
	}
	updater.CleanupOld()
	elevated := winapp.IsElevated()
	notice := elevation.Message
	if elevated {
		autostart.SyncOnStart()
		notice = ""
	}
	return app.Run(app.Options{
		StartHidden:     route.StartHidden,
		Elevated:        elevated,
		ElevationNotice: notice,
		Elevate:         winapp.TryElevate,
		Listen:          instance.Listen,
	})
}

// selfTestFailed 表示自检未通过；失败报告已写入输出文件。
type selfTestFailed struct{}

func (selfTestFailed) Error() string { return "self-test failed" }

// runCommand 执行预览、诊断和许可声明输出等命令行任务。
func runCommand(route cli.Route) error {
	switch route.Command {
	case cli.SelfTest:
		cases := append(selftest.Core(), gui.SelfTest()...)
		// 仅发布构建会嵌入字体文件；常规校验在无嵌入字体时也能编译通过，因此由该项确保发布包内包含字体。
		cases = append(cases, selftest.Case{Name: "MiSans faces are embedded and register", Pass: func() bool {
			return fonts.Embedded() && fonts.Register() == nil
		}})
		report, passed := selftest.Run(cases)
		if err := os.WriteFile(route.Path, []byte(report), 0o644); err != nil {
			return err
		}
		if !passed {
			return selfTestFailed{}
		}
	case cli.ThirdPartyNotices:
		return thirdparty.WriteNotices(route.Path)
	case cli.PowerProbe:
		return os.WriteFile(route.Path, []byte(sensors.Probe(route.Seconds)), 0o644)
	case cli.Screenshot:
		dpi := route.DPI
		if dpi == 0 {
			dpi = systemDPI()
		}
		return screenshot(route.Path, dpi)
	case cli.TrayPreview:
		accent := power.AccentCharging
		if route.TrayDischarging {
			accent = power.AccentDischarging
		}
		return os.WriteFile(route.Path, gui.TrayIcon(route.TrayGlyph, accent), 0o644)
	}
	return nil
}

// screenshot 按指定 dpi 用实测读数渲染窗口并输出到 path，同时将窗口尺寸写入 path.txt。
// 间隔一秒采集第二次读数，使能量计数器类数据源产出首个有效数值。
func screenshot(path string, dpi int) error {
	sources := sensors.New()
	defer sources.Close()
	session := meter.NewSession(settings.Mode())
	session.Observe(sources.Capture())
	time.Sleep(time.Second)
	m := gui.NewModel(gui.ModelInit{
		View:     session.Observe(sources.Capture()),
		Mode:     session.Mode(),
		Pinned:   true,
		Elevated: winapp.IsElevated(),
		Language: i18n.Preference(),
	})
	if err := os.WriteFile(path, gui.Render(m, float32(dpi)/96, darkAppearance()), 0o644); err != nil {
		return err
	}
	meta := "Dpi=" + strconv.Itoa(dpi) + "; Content=" + strconv.Itoa(gui.Width) + "x" + strconv.Itoa(gui.Height(m))
	return os.WriteFile(path+".txt", []byte(meta), 0o644)
}
