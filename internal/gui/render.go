package gui

import (
	"bytes"
	"image/png"

	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
	"github.com/dzshzx/power-meter/internal/selftest"
	"github.com/egoist/mygo/ui"
)

// Render 在不打开实际窗口的情况下按指定缩放与深浅外观渲染 m，供 --screenshot 使用。
func Render(m *Model, scale float32, dark bool) []byte {
	cp := *m
	cp.state = nil
	h := Height(&cp)
	tt := ui.NewTesterWith(func() { Build(&cp) }, Width, float32(h), ui.TesterOptions{Dark: dark})
	defer tt.Close()
	tt.SetScale(scale)
	tt.Frame()
	return encode(tt.Image())
}

// SelfTest 检查发布的可执行文件能否正常绘制窗口与托盘图标。
func SelfTest() []selftest.Case {
	return []selftest.Case{
		{Name: "window renders in both languages", Pass: func() bool {
			previous := i18n.Preference()
			defer func() { _ = i18n.Select(previous) }()
			for _, lang := range []string{i18n.Chinese, i18n.English} {
				if i18n.Select(lang) != nil {
					return false
				}
				m := &Model{View: meter.NewSession(meter.WholeSystem).Render()}
				img, err := png.Decode(bytes.NewReader(Render(m, 1.5, false)))
				if err != nil || img.Bounds().Dx() != Width*3/2 {
					return false
				}
			}
			return true
		}},
		{Name: "tray icon renders", Pass: func() bool {
			img, err := png.Decode(bytes.NewReader(TrayIcon("42", power.AccentCharging)))
			return err == nil && img.Bounds().Dx() == TrayIconSize
		}},
	}
}
