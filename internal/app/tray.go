package app

import (
	"unicode/utf16"

	"github.com/dzshzx/power-meter/internal/gui"
	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/egoist/mygo"
)

// buildTray 构建托盘图标与右键菜单（显示窗口、功率显示口径、开机自启、语言、退出）。
// 菜单项 ID 中保存了翻译键，切换语言时可直接按 ID 更新文案。
func (a *app) buildTray() {
	radio := func(id string, mode meter.Mode) *mygo.MenuItem {
		return &mygo.MenuItem{ID: id, Label: i18n.Get(id), Type: mygo.MenuItemRadio, Checked: a.model.Mode == mode,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.setMode(mode) }}
	}
	var languages []*mygo.MenuItem
	for _, l := range []struct{ value, label string }{
		{i18n.System, "跟随系统"}, {i18n.Chinese, "简体中文"}, {i18n.English, "English"},
	} {
		languages = append(languages, &mygo.MenuItem{ID: "lang:" + l.value, Label: i18n.Get(l.label), Type: mygo.MenuItemRadio,
			Checked: a.model.Language == l.value, Click: func(*mygo.MenuItem, *mygo.Window) { a.setLanguage(l.value) }})
	}
	a.updateLabel = a.updateMenuLabel()
	a.menu = mygo.NewMenu([]*mygo.MenuItem{
		{ID: "显示窗口", Label: i18n.Get("显示窗口"), Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
		radio("整机功率", meter.WholeSystem),
		radio("电池端净功率", meter.Battery),
		{ID: "autostart", Label: i18n.Get("开机自启（登录后）"), Type: mygo.MenuItemCheckbox,
			Checked: a.model.Autostart.Checked, Disabled: !a.model.Autostart.Enabled,
			Click: func(item *mygo.MenuItem, _ *mygo.Window) {
				// 菜单项已被点击自动反选；实际选中状态以开机自启当前状态为准。
				a.setStartup(!a.model.Autostart.Checked)
				item.SetChecked(a.model.Autostart.Checked)
			}},
		{ID: "language", Label: "语言 / Language", Submenu: languages},
		{ID: "update", Label: a.updateLabel, Click: func(*mygo.MenuItem, *mygo.Window) { a.checkUpdate() }},
		mygo.Separator(),
		{ID: "退出", Label: i18n.Get("退出"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "PowerMeter",
		Icon:    gui.AppIcon(64),
		ToolTip: trayTooltip(i18n.AppName() + ": " + i18n.Get("正在读取")),
	})
	if err != nil {
		return
	}
	a.tray = tray
	tray.OnClick(a.show)
	// 仅在右键点击时弹出菜单，使左键点击专注于恢复窗口。
	tray.OnRightClick(func() {
		tray.SetMenu(a.menu)
		tray.PopUpMenu()
		tray.SetMenu(nil)
	})
}

func (a *app) checkMenu() {
	if a.menu == nil {
		return
	}
	a.menu.ItemByID("整机功率").SetChecked(a.model.Mode == meter.WholeSystem)
	a.menu.ItemByID("电池端净功率").SetChecked(a.model.Mode == meter.Battery)
}

func (a *app) translateMenu() {
	if a.menu == nil {
		return
	}
	for _, key := range []string{"显示窗口", "整机功率", "电池端净功率", "退出"} {
		a.menu.ItemByID(key).SetLabel(i18n.Get(key))
	}
	a.menu.ItemByID("autostart").SetLabel(i18n.Get("开机自启（登录后）"))
	a.menu.ItemByID("lang:" + i18n.System).SetLabel(i18n.Get("跟随系统"))
	for _, l := range []string{i18n.System, i18n.Chinese, i18n.English} {
		a.menu.ItemByID("lang:" + l).SetChecked(a.model.Language == l)
	}
	a.syncUpdateMenu()
	a.checkMenu()
}

func (a *app) updateMenuLabel() string {
	if a.model.Update.HasBadge && a.model.Update.LatestVersion != "" {
		return i18n.Format("检查更新（v{0}）", a.model.Update.LatestVersion)
	}
	return i18n.Get("检查更新")
}

func (a *app) syncUpdateMenu() {
	if a.menu == nil {
		return
	}
	label := a.updateMenuLabel()
	if label == a.updateLabel {
		return
	}
	if item := a.menu.ItemByID("update"); item != nil {
		item.SetLabel(label)
		a.updateLabel = label
	}
}

// updateTray 刷新托盘图标与提示文案；仅当图标文字或配色变化时重绘图标。
func (a *app) updateTray() {
	if a.tray == nil {
		return
	}
	v := a.model.View
	if v.TrayGlyph != "" && (v.TrayGlyph != a.glyph || v.Accent != a.accent) {
		_ = a.tray.SetIcon(gui.TrayIcon(v.TrayGlyph, v.Accent), false)
		a.glyph, a.accent = v.TrayGlyph, v.Accent
	}
	a.tray.SetToolTip(trayTooltip(v.TrayTooltip))
}

// trayTooltip 将提示文案截断在通知区域上限（63 个 UTF-16 码元）以内。
func trayTooltip(s string) string {
	if s == "" {
		s = i18n.AppName()
	}
	units := utf16.Encode([]rune(s))
	if len(units) <= 63 {
		return s
	}
	return string(utf16.Decode(units[:63]))
}
