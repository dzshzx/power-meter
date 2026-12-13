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
	elevateHover = colors.accentSoft.Mix(colors.ink, 0.04)
	elevatePress = colors.accentSoft.Mix(colors.ink, 0.08)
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
func settings(ms *modelState, anchor ui.Element) {
	ui.PopoverBase(anchor, ms.settingsOpen, func(panel ui.Element) {
		panel.Style(
			s.Width(settingsWidth),
			s.Padding(4, 0, 4, 0),
			s.Radius(groupRadius),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: colors.shadow}),
			s.Font(textFont),
			s.TextColor(colors.ink),
		).Draw(outlined(colors.popup, colors.border, groupRadius))
		autostartRow(ms)
		settingsDivider()
		languageRow(ms)
		settingsDivider()
		updateRow(ms)
		settingsDivider()
		ui.Row().Style(
			s.Height(settingsRow),
			s.Padding(0, groupPadding, 0, groupPadding),
			s.Align(s.Center),
		).Children(func() {
			label(ms.tr("当前权限"), bodySize, colors.ink)
			ui.Spacer()
			label(func() string {
				ms.language.Get()
				if ms.elevated.Get() {
					return i18n.Get("管理员模式")
				}
				return i18n.Get("普通模式")
			}, bodySize, colors.ink2)
		})
		ui.Show(func() bool { return !ms.elevated.Get() }, func() {
			ui.ButtonBase().Style(
				s.Height(38),
				s.Margin(6, groupPadding, 4, groupPadding),
				s.Radius(buttonRadius),
				s.Justify(s.Center),
				s.Align(s.Center),
				s.Background(colors.accentSoft),
				s.TextColor(colors.accentText),
				s.Hover(s.Background(elevateHover)),
				s.Pressed(s.Background(elevatePress)),
			).FocusRing(false).OnClick(func() {
				if fn := ms.m.Actions.Elevate; fn != nil {
					ms.settingsOpen.Set(false)
					fn()
				}
			}).Children(func() {
				ui.Icon(icon(iconShield, 1.75)).Style(s.Size(15, 15), s.Margin(0, 6, 0, 0))
				ui.Text(ms.tr("以管理员身份重新启动")).Style(
					s.Font(mediumFont),
					s.FontSize(bodySize),
					s.SingleLine(true),
				)
			})
		})
		label(func() string {
			ms.language.Get()
			credit := i18n.Get("界面字体：MiSans")
			if v := ms.update.Get().CurrentVersion; v != "" {
				credit = "v" + v + " · " + credit
			}
			return credit
		}, captionSize, colors.ink3).Style(s.Margin(6, groupPadding, 8, groupPadding))
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8})
}

func settingsDivider() {
	ui.Column().Style(s.Padding(0, groupPadding, 0, groupPadding)).Children(func() { hairline() })
}

func autostartRow(ms *modelState) {
	on := ui.NewSignal(ms.autostart.Peek().Checked)
	ui.Watch(ms.autostart.Get, func(a, _ Autostart) {
		on.Set(a.Checked)
	})
	ui.Watch(on.Get, func(next, _ bool) {
		cur := ms.autostart.Peek()
		if cur.Enabled && next != cur.Checked && ms.m.Actions.SetAutostart != nil {
			ms.m.Actions.SetAutostart(next)
		}
	})
	ui.SwitchBase(on).Style(
		s.Height(settingsRow),
		s.Padding(0, groupPadding, 0, groupPadding),
		s.Align(s.Center),
	).Disabled(func() bool { return !ms.autostart.Get().Enabled }).DimDisabled(false).
		FocusRing(false).
		Tooltip(func() string { return ms.autostart.Get().Tooltip }).
		Label(ms.tr("开机自启")).
		Children(func() {
			label(ms.tr("开机自启"), bodySize, func() s.Color {
				if !ms.autostart.Get().Enabled {
					return colors.ink3
				}
				return colors.ink
			})
			ui.Spacer()
			switchTrack(ms)
		})
}

// switchTrack 绘制 Miuix 风格的开关轨道（46×26 DIP）与白色滑块（20 DIP）。
func switchTrack(ms *modelState) {
	var trackEl ui.Element
	ui.Column().Ref(&trackEl).Style(
		s.Size(46, 26),
		s.Opacity(func() float32 {
			if ms.autostart.Get().Enabled {
				return 1
			}
			return 0.4
		}),
	).Draw(func(pt *ui.Painter, r ui.Rect) {
		on := ms.autostart.Peek().Checked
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
		ms.autostart.Get()
		trackEl.Repaint()
	})
}

func languageRow(ms *modelState) {
	chosen := ui.NewSignal(ms.language.Peek())
	ui.Watch(ms.language.Get, func(lang, _ string) {
		chosen.Set(lang)
	})
	ui.Watch(chosen.Get, func(lang, _ string) {
		if lang != ms.language.Peek() && ms.m.Actions.SetLanguage != nil {
			ms.m.Actions.SetLanguage(lang)
		}
	})
	sel := ui.SelectBase(chosen)
	sel.Trigger.Style(
		s.Height(settingsRow),
		s.Padding(0, 10, 0, groupPadding),
		s.Align(s.Center),
		s.Hover(s.Background(colors.hover)),
	).FocusRing(false).Label(func() string {
		ms.language.Get()
		return i18n.Get("语言") + " / Language"
	}).Children(func() {
		label(ms.tr("语言"), bodySize, colors.ink)
		ui.Spacer()
		label(func() string { return languageName(ms.language.Get()) }, bodySize, colors.ink2)
		ui.Icon(icon(iconChevronDown, 1.75)).Style(s.Size(16, 16), s.TextColor(colors.ink3), s.Margin(0, 0, 0, 4))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(
			s.Width(160),
			s.Padding(4),
			s.Radius(16),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: colors.shadow}),
			s.Font(textFont),
			s.TextColor(colors.ink),
		).Draw(outlined(colors.popup, colors.border, 16))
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
				ui.Text(ms.tr(itemKey)).Style(
					s.Font(func() string {
						if ms.language.Get() == itemVal {
							return mediumFont
						}
						return textFont
					}),
					s.FontSize(bodySize),
					s.TextColor(func() s.Color {
						if ms.language.Get() == itemVal {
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
