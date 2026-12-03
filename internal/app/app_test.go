package app

import (
	"testing"

	"github.com/dzshzx/power-meter/internal/gui"
	"github.com/dzshzx/power-meter/internal/i18n"
	"github.com/dzshzx/power-meter/internal/updater"
)

func TestFitTop(t *testing.T) {
	cases := []struct{ y, wh, top, height, want int }{
		{100, 536, 0, 552, 16},  // 超出工作区底边：上移
		{-54, 536, 0, 552, 0},   // 起始位置高于顶边（窗口较高居中时）：下移
		{10, 536, 0, 552, 10},   // 完全在工作区内：保持原位
		{300, 700, 40, 552, 40}, // 窗口高于工作区：保持标题栏可见
	}
	for _, c := range cases {
		if got := fitTop(c.y, c.wh, c.top, c.height); got != c.want {
			t.Errorf("fitTop(%d, %d, %d, %d) = %d, want %d", c.y, c.wh, c.top, c.height, got, c.want)
		}
	}
}

func TestFitHeight(t *testing.T) {
	cases := []struct{ content, work, want int }{
		{585, 980, 585}, // 笔记本 175% 缩放：内容可完整显示
		{585, 552, 536}, // 300% 缩放：取工作区高度减去边距，由内部滚动显示
		{585, 601, 585}, // 刚好够留出边距
		{585, 602, 585},
		{585, 0, 585}, // 未知工作区高度：沿用内容高度
	}
	for _, c := range cases {
		if got := fitHeight(c.content, c.work); got != c.want {
			t.Errorf("fitHeight(%d, %d) = %d, want %d", c.content, c.work, got, c.want)
		}
	}
}

func TestUpdateMenuLabelAndMapping(t *testing.T) {
	_ = i18n.Select(i18n.Chinese)
	a := &app{}
	if got := a.updateMenuLabel(); got != "检查更新" {
		t.Fatalf("got %q, want 检查更新", got)
	}
	a.model.Update = toGUIUpdate(updater.State{
		CurrentVersion: "1.6.7",
		Phase:          updater.PhaseAvailable,
		HasBadge:       true,
		LatestVersion:  "1.6.8",
	})
	if a.model.Update.Phase != gui.UpdateAvailable {
		t.Fatalf("unexpected mapped phase: %v", a.model.Update.Phase)
	}
	if got := a.updateMenuLabel(); got != "检查更新（v1.6.8）" {
		t.Fatalf("got %q, want 检查更新（v1.6.8）", got)
	}
}
