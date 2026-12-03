package gui

import (
	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/egoist/mygo/ui"
)

const (
	settingsRow   = 44
	settingsWidth = 288
)

// languages 列出可选语言：跟随系统，以及各自母语名称的语言选项。
var languages = []struct{ value, key string }{
	{i18n.System, "跟随系统"},
	{i18n.Chinese, "简体中文"},
	{i18n.English, "English"},
}

func languageName(value string) string {
	for _, l := range languages {
		if l.value == value {
			return i18n.Get(l.key)
		}
	}
	return i18n.Get("跟随系统")
}

// settings 在设置按钮上方弹出浮层，包含各项偏好设置行与 MiSans 许可要求的声明。
func settings(c *ui.Context, p *palette, m *Model, anchor ui.Element) {
	ui.PopoverBase(c.Key("settings"), anchor, &m.SettingsOpen, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopRight, ui.AnchorBottomRight).Margin(0, 0, 8, 0).Width(settingsWidth).
			Padding(4, 0, 4, 0).Shadow(0, 8, 24, 0, p.shadow).Radius(groupRadius).Draw(outlined(p.popup, p.border, groupRadius)).
			Font(textFont).TextColor(p.ink)
		autostartRow(c, p, m)
		settingsDivider(c, p)
		languageRow(c, p, m)
		settingsDivider(c, p)
		updateRow(c, p, m)
		settingsDivider(c, p)
		ui.Row(c).Height(settingsRow).Padding(0, groupPadding, 0, groupPadding).AlignItems(ui.Center).Children(func() {
			label(c, i18n.Get("当前权限"), bodySize, p.ink)
			ui.Spacer(c)
			mode := "普通模式"
			if m.Elevated {
				mode = "管理员模式"
			}
			label(c, i18n.Get(mode), bodySize, p.ink2)
		})
		if !m.Elevated {
			restart := ui.ButtonBase(c).Height(38).Margin(6, groupPadding, 4, groupPadding).Radius(buttonRadius).Justify(ui.Center).
				AlignItems(ui.Center).Background(p.accentSoft).TextColor(p.accentText).FocusRing(false)
			if restart.Pressed() {
				restart.Background(p.accentSoft.Mix(p.ink, 0.08))
			} else if restart.Hovered() {
				restart.Background(p.accentSoft.Mix(p.ink, 0.04))
			}
			restart.Children(func() {
				ui.Icon(c, icon(iconShield, 1.75)).Size(15, 15).Margin(0, 6, 0, 0)
				ui.Text(c, i18n.Get("以管理员身份重新启动")).Font(mediumFont).FontSize(bodySize).SingleLine()
			})
			if restart.Clicked() && m.Actions.Elevate != nil {
				m.SettingsOpen = false
				m.Actions.Elevate()
			}
		}
		credit := i18n.Get("界面字体：MiSans")
		if m.Update.CurrentVersion != "" {
			credit = "v" + m.Update.CurrentVersion + " · " + credit
		}
		label(c, credit, captionSize, p.ink3).Margin(6, groupPadding, 8, groupPadding)
	})
}

func settingsDivider(c *ui.Context, p *palette) {
	ui.Column(c).Padding(0, groupPadding, 0, groupPadding).Children(func() { hairline(c, p) })
}

func autostartRow(c *ui.Context, p *palette, m *Model) {
	on := m.Autostart.Checked
	row := ui.SwitchBase(c.Key("autostart"), &on).Height(settingsRow).Padding(0, groupPadding, 0, groupPadding).
		AlignItems(ui.Center).Disabled(!m.Autostart.Enabled).DimDisabled(false).FocusRing(false).Tooltip(m.Autostart.Tooltip).
		Label(i18n.Get("开机自启"))
	row.Children(func() {
		color := p.ink
		if !m.Autostart.Enabled {
			color = p.ink3
		}
		label(c, i18n.Get("开机自启"), bodySize, color)
		ui.Spacer(c)
		switchTrack(c, p, m.Autostart.Checked, m.Autostart.Enabled)
	})
	if on != m.Autostart.Checked && m.Actions.SetAutostart != nil {
		m.Actions.SetAutostart(on)
	}
}

// switchTrack 绘制 Miuix 风格的开关轨道（46×26 DIP）与白色滑块（20 DIP）。
func switchTrack(c *ui.Context, p *palette, on, enabled bool) {
	track := p.switchOff
	if on {
		track = p.accent
	}
	opacity := float32(1)
	if !enabled {
		opacity = 0.4
	}
	ui.Column(c).Size(46, 26).Opacity(opacity).Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(r, track, r.H/2)
		x := r.X + 3
		if on {
			x = r.X + r.W - 23
		}
		thumb := ui.Rect{X: x, Y: r.Y + 3, W: 20, H: 20}
		pt.Shadow(thumb, 10, 0, 1, 2, 0, argb(0x28000000))
		pt.Fill(thumb, white, 10)
	})
}

func languageRow(c *ui.Context, p *palette, m *Model) {
	chosen := m.Language
	sel := ui.SelectBase(c.Key("language"), &chosen)
	sel.Trigger.Height(settingsRow).Padding(0, 10, 0, groupPadding).AlignItems(ui.Center).FocusRing(false).
		Label(i18n.Get("语言") + " / Language")
	if sel.Trigger.Hovered() {
		sel.Trigger.Background(p.hover)
	}
	sel.Trigger.Children(func() {
		label(c, i18n.Get("语言"), bodySize, p.ink)
		ui.Spacer(c)
		label(c, languageName(m.Language), bodySize, p.ink2)
		ui.Icon(c, icon(iconChevronDown, 1.75)).Size(16, 16).TextColor(p.ink3).Margin(0, 0, 0, 4)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(4).Shadow(0, 8, 24, 0, p.shadow).Radius(16).Draw(outlined(p.popup, p.border, 16)).
			Width(160).Font(textFont).TextColor(p.ink)
		for _, l := range languages {
			item := sel.Item(l.value).Height(40).Padding(0, 12, 0, 12).AlignItems(ui.Center).FocusRing(false)
			if item.Highlighted() {
				item.Draw(shape(p.hover, 12))
			}
			item.Children(func() {
				font, color := textFont, p.ink
				if l.value == m.Language {
					font, color = mediumFont, p.accent
				}
				ui.Text(c, i18n.Get(l.key)).Font(font).FontSize(bodySize).TextColor(color).SingleLine().Grow(1)
			})
		}
	})
	if chosen != m.Language && m.Actions.SetLanguage != nil {
		m.Actions.SetLanguage(chosen)
	}
}
