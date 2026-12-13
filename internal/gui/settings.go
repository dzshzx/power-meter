package gui

import (
	"github.com/dzshzx/power-meter/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	settingsRow   = 44
	settingsWidth = 288
)

var (
	elevateHover    = colors.accentSoft.Mix(colors.ink, 0.04)
	elevatePress    = colors.accentSoft.Mix(colors.ink, 0.08)
	popupPanelStyle = s.Of(
		s.Radius(groupRadius),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: colors.shadow}),
		s.Font(textFont),
		s.TextColor(colors.ink),
	)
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
func settings(m *Model, anchor ui.Element) {
	ui.PopoverBase(anchor, m.SettingsOpen, func(panel ui.Element) {
		panel.Style(
			s.Width(settingsWidth),
			s.Padding(4, 0, 4, 0),
			popupPanelStyle,
		).Draw(outlined(colors.popup, colors.border, groupRadius))
		autostartRow(m)
		settingsDivider()
		languageRow(m)
		settingsDivider()
		updateRow(m)
		settingsDivider()
		ui.Row().Style(
			s.Height(settingsRow),
			s.Padding(0, groupPadding, 0, groupPadding),
			s.Align(s.Center),
		).Children(func() {
			label(m.tr("当前权限"), bodySize, colors.ink)
			ui.Spacer()
			label(func() string {
				m.Language.Get()
				if m.Elevated {
					return i18n.Get("管理员模式")
				}
				return i18n.Get("普通模式")
			}, bodySize, colors.ink2)
		})
		if !m.Elevated {
			ui.ButtonBase().Style(
				s.Height(38),
				s.Margin(6, groupPadding, 4, groupPadding),
				s.Radius(buttonRadius),
				s.Background(colors.accentSoft),
				s.TextColor(colors.accentText),
				s.Hover(s.Background(elevateHover)),
				s.Pressed(s.Background(elevatePress)),
			).FocusRing(false).OnClick(func() {
				if fn := m.Actions.Elevate; fn != nil {
					m.SettingsOpen.Set(false)
					fn()
				}
			}).Children(func() {
				ui.Icon(icon(iconShield, 1.75)).Style(s.Size(15, 15), s.Margin(0, 6, 0, 0))
				ui.Text(m.tr("以管理员身份重新启动")).Style(
					s.Font(mediumFont),
					s.FontSize(bodySize),
					s.SingleLine(true),
				)
			})
		}
		label(func() string {
			m.Language.Get()
			credit := i18n.Get("界面字体：MiSans")
			if v := m.Update.Get().CurrentVersion; v != "" {
				credit = "v" + v + " · " + credit
			}
			return credit
		}, captionSize, colors.ink3).Style(s.Margin(6, groupPadding, 8, groupPadding))
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8})
}

func settingsDivider() {
	ui.Column().Style(s.Padding(0, groupPadding, 0, groupPadding)).Children(func() { hairline() })
}

func autostartRow(m *Model) {
	on := ui.NewSignal(m.Autostart.Peek().Checked)
	ui.Watch(m.Autostart.Get, func(a, _ Autostart) {
		on.Set(a.Checked)
	})
	ui.SwitchBase(on).Style(
		s.Height(settingsRow),
		s.Padding(0, groupPadding, 0, groupPadding),
		s.Align(s.Center),
	).Disabled(func() bool { return !m.Autostart.Get().Enabled }).DimDisabled(false).
		FocusRing(false).
		Tooltip(func() string { return m.Autostart.Get().Tooltip }).
		Label(m.tr("开机自启")).
		OnChange(func() {
			next := on.Peek()
			on.Set(m.Autostart.Peek().Checked)
			if fn := m.Actions.SetAutostart; fn != nil {
				fn(next)
			}
		}).
		Children(func() {
			label(m.tr("开机自启"), bodySize, func() s.Color {
				if !m.Autostart.Get().Enabled {
					return colors.ink3
				}
				return colors.ink
			})
			ui.Spacer()
			switchTrack(m)
		})
}

// switchTrack 绘制 Miuix 风格的开关轨道（46×26 DIP）与白色滑块（20 DIP）。
func switchTrack(m *Model) {
	var trackEl ui.Element
	ui.Column().Ref(&trackEl).Style(
		s.Size(46, 26),
		s.Opacity(func() float32 {
			if m.Autostart.Get().Enabled {
				return 1
			}
			return 0.4
		}),
	).Draw(func(pt *ui.Painter, r ui.Rect) {
		on := m.Autostart.Peek().Checked
		c := colors.switchOff
		if on {
			c = colors.accent
		}
		pt.Fill(r, c, r.H/2)
		x := r.X + 3
		if on {
			x = r.X + r.W - 23
		}
		thumb := ui.Rect{X: x, Y: r.Y + 3, W: 20, H: 20}
		pt.Shadow(thumb, 10, 0, 1, 2, 0, argb(0x28000000))
		pt.Fill(thumb, white, 10)
	})
	ui.Effect(func() {
		m.Autostart.Get()
		trackEl.Repaint()
	})
}

func languageRow(m *Model) {
	chosen := ui.NewSignal(m.Language.Peek())
	ui.Watch(m.Language.Get, func(lang, _ string) {
		chosen.Set(lang)
	})
	sel := ui.SelectBase(chosen)
	sel.Trigger.Style(
		s.Height(settingsRow),
		s.Padding(0, 10, 0, groupPadding),
		s.Align(s.Center),
		s.Hover(s.Background(colors.hover)),
	).FocusRing(false).Label(func() string {
		m.Language.Get()
		return i18n.Get("语言") + " / Language"
	}).OnChange(func() {
		next := chosen.Peek()
		chosen.Set(m.Language.Peek())
		if fn := m.Actions.SetLanguage; fn != nil {
			fn(next)
		}
	}).Children(func() {
		label(m.tr("语言"), bodySize, colors.ink)
		ui.Spacer()
		label(func() string { return languageName(m.Language.Get()) }, bodySize, colors.ink2)
		ui.Icon(icon(iconChevronDown, 1.75)).Style(s.Size(16, 16), s.TextColor(colors.ink3), s.Margin(0, 0, 0, 4))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(
			s.MinWidth(0),
			s.Width(160),
			s.Padding(4),
			popupPanelStyle,
		).Draw(outlined(colors.popup, colors.border, groupRadius))
		for _, l := range languages {
			itemVal := l.value
			itemKey := l.key
			sel.Item(itemVal).Style(
				s.Height(40),
				s.Padding(0, 12, 0, 12),
				s.Align(s.Center),
				s.Radius(12),
				s.Hover(s.Background(colors.hover)),
				s.Focused(s.Background(colors.hover)),
			).FocusRing(false).Children(func() {
				ui.Text(m.tr(itemKey)).Style(
					s.Font(func() string {
						if m.Language.Get() == itemVal {
							return mediumFont
						}
						return textFont
					}),
					s.FontSize(bodySize),
					s.TextColor(func() s.Color {
						if m.Language.Get() == itemVal {
							return colors.accent
						}
						return colors.ink
					}),
					s.SingleLine(true),
					s.Grow(1),
				)
			})
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
}
