package gui

import (
	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/egoist/mygo/ui"
)

// UpdatePhase 表示应用内自更新的界面阶段。
type UpdatePhase uint8

const (
	UpdateIdle UpdatePhase = iota
	UpdateChecking
	UpdateUpToDate
	UpdateAvailable
	UpdateDownloading
	UpdateVerifying
	UpdateInstalling
	UpdateError
)

// Update 保存设置浮层与更新弹层展示所需的全部状态。
type Update struct {
	CurrentVersion string
	Phase          UpdatePhase
	// HasBadge 表示存在尚未安装的新版本，用于在设置按钮与检查更新行显示红点提示。
	HasBadge      bool
	DialogOpen    bool
	LatestVersion string
	// PublishedAt 为已按本机时区格式化的发布时间文本；为空时隐藏发布时间行。
	PublishedAt  string
	Changelog    string
	Progress     float32 // [0, 1]；小于 0 表示未知长度
	ProgressText string
	ErrorText    string
}

// Busy 报告当前是否处于下载、校验或安装中，此时应禁止关闭或跳过。
func (u Update) Busy() bool {
	return u.Phase == UpdateDownloading || u.Phase == UpdateVerifying || u.Phase == UpdateInstalling
}

// updateRow 在设置浮层中绘制“检查更新”行，右侧使用固定宽度槽位避免切换状态时跳动。
func updateRow(c *ui.Context, p *palette, m *Model) {
	u := m.Update
	checking := u.Phase == UpdateChecking
	row := ui.ButtonBase(c.Key("check-update")).Height(settingsRow).Padding(0, groupPadding, 0, groupPadding).
		AlignItems(ui.Center).Disabled(checking).DimDisabled(false).FocusRing(false).Label(i18n.Get("检查更新"))
	if u.Phase == UpdateError && u.ErrorText != "" {
		row.Tooltip(u.ErrorText)
	}
	if row.Pressed() {
		row.Background(p.press)
	} else if row.Hovered() {
		row.Background(p.hover)
	}
	row.Children(func() {
		label(c, i18n.Get("检查更新"), bodySize, p.ink)
		if u.HasBadge {
			badgeDot(c, p.danger).Margin(0, 0, 0, 6)
		}
		ui.Spacer(c)
		statusText, statusColor := updateRowStatus(u, p)
		ui.Row(c).MinWidth(72).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if statusText != "" {
				ui.Text(c, statusText).Font(textFont).FontSize(captionSize).TextColor(statusColor).
					FontFeatures(tabular).SingleLine()
			}
		})
	})
	if row.Clicked() && m.Actions.CheckUpdate != nil {
		if u.HasBadge && u.LatestVersion != "" && !checking {
			m.SettingsOpen = false
		}
		m.Actions.CheckUpdate()
	}
}

func updateRowStatus(u Update, p *palette) (string, ui.Color) {
	switch {
	case u.Phase == UpdateChecking:
		return i18n.Get("检查中…"), p.ink2
	case u.HasBadge && u.LatestVersion != "":
		return "v" + u.LatestVersion, p.accentText
	case u.Phase == UpdateUpToDate:
		return i18n.Get("已是最新"), p.ink2
	case u.Phase == UpdateError:
		return i18n.Get("检查失败"), p.danger
	case u.CurrentVersion != "":
		return "v" + u.CurrentVersion, p.ink3
	default:
		return "", p.ink3
	}
}

func badgeDot(c *ui.Context, color ui.Color) ui.Element {
	return ui.Column(c).Size(6, 6).Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(r, color, 3)
	})
}

// updateDialog 按 Miuix SuperDialog 风格在主面板上方叠加居中的大圆角更新卡片：
// 顶部居中标题与版本胶囊，中部滚动区展示更新说明与错误提示，底部固定 Miuix 实心圆角按钮组。
func updateDialog(c *ui.Context, p *palette, m *Model) {
	u := m.Update
	ph := float32(panelHeight(m))
	ui.Overlay(c, func() {
		scrim := argb(0x4D000000)
		if p.dark {
			scrim = argb(0x80000000)
		}
		ui.Column(c).Absolute().Left(shadowSide).Top(shadowTop).Width(panelWidth).Height(ph).
			Justify(ui.Center).AlignItems(ui.Center).Padding(16).
			Draw(shape(scrim, panelRadius)).Font(textFont).TextColor(p.ink).Children(func() {
			updateCard(c, p, m, u)
		})
	})
}

func updateCard(c *ui.Context, p *palette, m *Model, u Update) {
	busy := u.Busy()
	ui.Column(c).Width(panelWidth-32).Padding(20, 20, 18, 20).Gap(12).
		Shadow(0, 12, 32, 0, p.shadow).Radius(dialogRadius).
		Draw(outlined(p.popup, p.border, dialogRadius)).Children(func() {
		// Miuix 对话框顶部居中标题与版本胶囊
		ui.Column(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, i18n.Get("发现新版本")).Font(figureFont).FontSize(17).TextColor(p.ink).SingleLine()
			ver := "v" + u.LatestVersion
			if u.CurrentVersion != "" {
				ver = "v" + u.CurrentVersion + " → v" + u.LatestVersion
			}
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Row(c).Padding(3, 10, 3, 10).Radius(999).Background(p.accentSoft).Children(func() {
					ui.Text(c, ver).Font(mediumFont).FontSize(captionSize).TextColor(p.accentText).FontFeatures(tabular).SingleLine()
				})
			})
			if u.PublishedAt != "" {
				label(c, i18n.Format("发布时间：{0}", u.PublishedAt), captionSize, p.ink2).FontFeatures(tabular)
			}
		})
		// 中部可滚动更新说明块
		notes := u.Changelog
		if notes == "" {
			notes = i18n.Get("暂无更新说明。")
		}
		ui.Column(c).Height(154).Radius(14).Padding(12, 14, 12, 14).Draw(shape(p.insetBlock, 14)).Children(func() {
			ui.Scroll(c.Key("update-notes")).Grow(1).Children(func() {
				ui.Column(c).Gap(8).Children(func() {
					ui.Text(c, notes).Font(textFont).FontSize(13).LineHeight(1.55).TextColor(p.inkSoft)
					if u.ErrorText != "" {
						ui.Text(c, u.ErrorText).Font(textFont).FontSize(captionSize).LineHeight(1.45).TextColor(p.danger)
					}
				})
			})
		})
		// 底部固定操作区：Miuix 实心圆角主按钮 + 灰底圆角次按钮行
		updatePrimaryButton(c, p, m, u)
		updateSecondaryRow(c, p, m, busy)
	})
}

func updatePrimaryButton(c *ui.Context, p *palette, m *Model, u Update) {
	busy := u.Busy()
	text := updatePrimaryText(u)
	btn := ui.ButtonBase(c.Key("update-primary")).Height(42).Radius(buttonRadius).Justify(ui.Center).AlignItems(ui.Center).
		Disabled(busy).DimDisabled(false).FocusRing(false).TextColor(white).Label(text)
	bg := p.accent
	switch {
	case busy:
		bg = p.accentSoft
	case btn.Pressed():
		bg = p.accent.Mix(argb(0xFF000000), 0.14)
	case btn.Hovered():
		bg = p.accent.Mix(white, 0.08)
	}
	btn.Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(r, bg, buttonRadius)
		if u.Phase == UpdateDownloading && u.Progress > 0 {
			w := r.W * min(max(u.Progress, 0), 1)
			if w < buttonRadius*2 {
				w = min(r.W, buttonRadius*2)
			}
			pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, p.accent, buttonRadius)
		} else if u.Phase == UpdateVerifying || u.Phase == UpdateInstalling {
			pt.Fill(r, p.accent, buttonRadius)
		}
	})
	labelColor := white
	if u.Phase == UpdateDownloading && u.Progress < 0.5 {
		labelColor = p.accentText
	}
	btn.Children(func() {
		ui.Text(c, text).Font(mediumFont).FontSize(bodySize).TextColor(labelColor).FontFeatures(tabular).SingleLine()
	})
	if btn.Clicked() && !busy && m.Actions.StartUpdate != nil {
		m.Actions.StartUpdate()
	}
}

func updatePrimaryText(u Update) string {
	switch u.Phase {
	case UpdateDownloading:
		if u.ProgressText != "" {
			return i18n.Format("下载中 {0}", u.ProgressText)
		}
		return i18n.Get("下载中…")
	case UpdateVerifying:
		return i18n.Get("正在校验…")
	case UpdateInstalling:
		return i18n.Get("正在安装…")
	case UpdateError:
		return i18n.Get("重试下载")
	default:
		return i18n.Get("下载并安装")
	}
}

func updateSecondaryRow(c *ui.Context, p *palette, m *Model, busy bool) {
	ui.Row(c).Height(38).Gap(10).Children(func() {
		skip := secondaryAction(c.Key("update-skip"), p, i18n.Get("跳过此版本"), busy)
		if skip.Clicked() && !busy && m.Actions.SkipUpdate != nil {
			m.Actions.SkipUpdate()
		}
		later := secondaryAction(c.Key("update-later"), p, i18n.Get("稍后"), busy)
		if later.Clicked() && !busy && m.Actions.DismissUpdate != nil {
			m.Actions.DismissUpdate()
		}
	})
}

func secondaryAction(c *ui.Context, p *palette, text string, disabled bool) ui.Element {
	color := p.ink
	fill := p.button
	if disabled {
		color = p.ink3
		fill = withAlpha(p.button, 0.55)
	}
	b := ui.ButtonBase(c).Grow(1).Basis(0).Height(38).Radius(buttonRadius).Justify(ui.Center).AlignItems(ui.Center).
		Disabled(disabled).DimDisabled(false).FocusRing(false).TextColor(color).Label(text)
	if !disabled {
		if b.Pressed() {
			fill = p.button.Mix(p.ink, 0.1)
		} else if b.Hovered() {
			fill = p.button.Mix(p.ink, 0.05)
		}
	}
	b.Background(fill)
	b.Children(func() {
		ui.Text(c, text).Font(mediumFont).FontSize(13).SingleLine()
	})
	return b
}
