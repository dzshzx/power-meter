package gui

import (
	"github.com/dzshzx/power-meter/internal/i18n"
	s "github.com/egoist/mygo/style"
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

var (
	scrimColor          = s.LightDark(argb(0x4D000000), argb(0x80000000))
	primaryHover        = colors.accent.Mix(white, 0.08)
	primaryPress        = colors.accent.Mix(argb(0xFF000000), 0.14)
	secondaryHover      = colors.button.Mix(colors.ink, 0.05)
	secondaryPress      = colors.button.Mix(colors.ink, 0.1)
	secondaryDisabledBg = colors.button.Alpha(0.55)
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
func updateRow(ms *modelState) {
	ui.ButtonBase().Style(
		s.Height(settingsRow),
		s.Padding(0, groupPadding, 0, groupPadding),
		s.Align(s.Center),
		s.Hover(s.Background(colors.hover)),
		s.Pressed(s.Background(colors.press)),
	).Disabled(func() bool { return ms.update.Get().Phase == UpdateChecking }).
		DimDisabled(false).
		FocusRing(false).
		Label(ms.tr("检查更新")).
		Tooltip(func() string {
			u := ms.update.Get()
			if u.Phase == UpdateError {
				return u.ErrorText
			}
			return ""
		}).
		OnClick(func() {
			if fn := ms.m.Actions.CheckUpdate; fn != nil {
				fn()
			}
		}).
		Children(func() {
			label(ms.tr("检查更新"), bodySize, colors.ink)
			ui.Show(func() bool { return ms.update.Get().HasBadge }, func() {
				badgeDot(colors.danger).Style(s.Margin(0, 0, 0, 6))
			})
			ui.Spacer()
			ui.Row().Style(s.MinWidth(72), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					ms.language.Get()
					text, _ := updateRowStatus(ms.update.Get())
					return text
				}).Style(
					s.Font(textFont),
					s.FontSize(captionSize),
					s.TextColor(func() s.Color {
						_, color := updateRowStatus(ms.update.Get())
						return color
					}),
					s.FontFeatures(tabular),
					s.SingleLine(true),
				)
			})
		})
}

func updateRowStatus(u Update) (string, s.Color) {
	switch {
	case u.Phase == UpdateChecking:
		return i18n.Get("检查中…"), colors.ink2
	case u.Phase == UpdateError:
		return i18n.Get("检查失败"), colors.danger
	case u.HasBadge && u.LatestVersion != "":
		return "v" + u.LatestVersion, colors.accentText
	case u.Phase == UpdateUpToDate:
		return i18n.Get("已是最新"), colors.ink2
	case u.CurrentVersion != "":
		return "v" + u.CurrentVersion, colors.ink3
	default:
		return "", colors.ink3
	}
}

func badgeDot(color s.Color) ui.Element {
	return ui.Column().Style(s.Size(6, 6)).Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(r, color, 3)
	})
}

// updateDialog 按 Miuix SuperDialog 风格在主面板上方叠加居中的大圆角更新卡片：
// 顶部居中标题与版本胶囊，中部滚动区展示更新说明与错误提示，底部固定 Miuix 实心圆角按钮组。
func updateDialog(ms *modelState) {
	ui.Overlay(func() {
		ui.Column().Style(
			s.Position(s.Absolute),
			s.Left(shadowSide),
			s.Top(shadowTop),
			s.Right(shadowSide),
			s.Bottom(shadowBottom),
			s.Justify(s.Center),
			s.Align(s.Center),
			s.Padding(16),
			s.Font(textFont),
			s.TextColor(colors.ink),
		).Draw(shape(scrimColor, panelRadius)).Children(func() {
			updateCard(ms)
		})
	})
}

func updateCard(ms *modelState) {
	ui.Column().Style(
		s.Width(panelWidth-32),
		s.Padding(20, 20, 18, 20),
		s.Gap(12),
		s.Radius(dialogRadius),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: colors.shadow}),
	).Draw(outlined(colors.popup, colors.border, dialogRadius)).Children(func() {
		// Miuix 对话框顶部居中标题与版本胶囊
		ui.Column().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(ms.tr("发现新版本")).Style(s.Font(figureFont), s.FontSize(17), s.TextColor(colors.ink), s.SingleLine(true))
			ui.Row().Style(
				s.Padding(3, 10, 3, 10),
				s.Radius(999),
				s.Background(colors.accentSoft),
			).Children(func() {
				ui.Text(func() string {
					u := ms.update.Get()
					if u.CurrentVersion != "" {
						return "v" + u.CurrentVersion + " → v" + u.LatestVersion
					}
					return "v" + u.LatestVersion
				}).Style(
					s.Font(mediumFont),
					s.FontSize(captionSize),
					s.TextColor(colors.accentText),
					s.FontFeatures(tabular),
					s.SingleLine(true),
				)
			})
			ui.Show(func() bool { return ms.update.Get().PublishedAt != "" }, func() {
				label(func() string {
					ms.language.Get()
					return i18n.Format("发布时间：{0}", ms.update.Get().PublishedAt)
				}, captionSize, colors.ink2).Style(s.FontFeatures(tabular))
			})
		})
		// 中部可滚动更新说明块
		ui.Column().Style(
			s.Height(154),
			s.Radius(14),
			s.Padding(12, 14, 12, 14),
		).Draw(shape(colors.insetBlock, 14)).Children(func() {
			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				ui.Column().Style(s.Gap(8)).Children(func() {
					ui.Text(func() string {
						ms.language.Get()
						if notes := ms.update.Get().Changelog; notes != "" {
							return notes
						}
						return i18n.Get("暂无更新说明。")
					}).Style(s.Font(textFont), s.FontSize(13), s.LineHeight(1.55), s.TextColor(colors.inkSoft))
					ui.Show(func() bool { return ms.update.Get().ErrorText != "" }, func() {
						ui.Text(func() string { return ms.update.Get().ErrorText }).Style(
							s.Font(textFont),
							s.FontSize(captionSize),
							s.LineHeight(1.45),
							s.TextColor(colors.danger),
						)
					})
				})
			})
		})
		// 底部固定操作区：Miuix 实心圆角主按钮 + 灰底圆角次按钮行
		updatePrimaryButton(ms)
		updateSecondaryRow(ms)
	})
}

func updatePrimaryButton(ms *modelState) {
	text := func() string {
		ms.language.Get()
		return updatePrimaryText(ms.update.Get())
	}
	busy := func() bool { return ms.update.Get().Busy() }
	var btn ui.Element
	ui.ButtonBase().Ref(&btn).Style(
		s.Height(42),
		s.Radius(buttonRadius),
		s.Justify(s.Center),
		s.Align(s.Center),
		s.Background(colors.accent),
		s.TextColor(white),
		s.Hover(s.Background(primaryHover)),
		s.Pressed(s.Background(primaryPress)),
		s.Disabled(s.Background(colors.accentSoft)),
	).Disabled(busy).DimDisabled(false).FocusRing(false).Label(text).OnClick(func() {
		if !ms.update.Peek().Busy() && ms.m.Actions.StartUpdate != nil {
			ms.m.Actions.StartUpdate()
		}
	}).Draw(func(pt *ui.Painter, r ui.Rect) {
		u := ms.update.Peek()
		if u.Phase == UpdateDownloading && u.Progress > 0 {
			w := r.W * min(max(u.Progress, 0), 1)
			if w < buttonRadius*2 {
				w = min(r.W, buttonRadius*2)
			}
			pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, colors.accent, buttonRadius)
		} else if u.Phase == UpdateVerifying || u.Phase == UpdateInstalling {
			pt.Fill(r, colors.accent, buttonRadius)
		}
	}).Children(func() {
		ui.Text(text).Style(
			s.Font(mediumFont),
			s.FontSize(bodySize),
			s.TextColor(func() s.Color {
				u := ms.update.Get()
				if u.Phase == UpdateDownloading && u.Progress < 0.5 {
					return colors.accentText
				}
				return white
			}),
			s.FontFeatures(tabular),
			s.SingleLine(true),
		)
	})
	ui.Effect(func() {
		ms.update.Get()
		btn.Repaint()
	})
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

func updateSecondaryRow(ms *modelState) {
	busy := func() bool { return ms.update.Get().Busy() }
	ui.Row().Style(s.Height(38), s.Gap(10)).Children(func() {
		secondaryAction(ms.tr("跳过此版本"), busy, func() {
			if fn := ms.m.Actions.SkipUpdate; fn != nil {
				fn()
			}
		})
		secondaryAction(ms.tr("稍后"), busy, func() {
			if fn := ms.m.Actions.DismissUpdate; fn != nil {
				fn()
			}
		})
	})
}

func secondaryAction(text func() string, disabled func() bool, onClick func()) {
	ui.ButtonBase().Style(
		s.Grow(1),
		s.Basis(0),
		s.Height(38),
		s.Radius(buttonRadius),
		s.Justify(s.Center),
		s.Align(s.Center),
		s.Background(colors.button),
		s.TextColor(colors.ink),
		s.Hover(s.Background(secondaryHover)),
		s.Pressed(s.Background(secondaryPress)),
		s.Disabled(s.Background(secondaryDisabledBg), s.TextColor(colors.ink3)),
	).Disabled(disabled).DimDisabled(false).FocusRing(false).Label(text).OnClick(func() {
		if !disabled() && onClick != nil {
			onClick()
		}
	}).Children(func() {
		ui.Text(text).Style(s.Font(mediumFont), s.FontSize(13), s.SingleLine(true))
	})
}
