package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Without a host the session must not claim to be ready, and the empty state
// explains why sending is unavailable (#264).
func TestDisconnectedSessionSaysSo(t *testing.T) {
	a := alignmentPreview(t)
	tt := ui.NewTester(a.View, 1240, 820)
	if tt.HasText("就绪") || !tt.HasText("未连接") {
		t.Fatalf("status should follow the connection: %v", tt.Texts())
	}
	a.current().Messages = nil
	touch()
	tt.Frame()
	if _, ok := tt.Find("未连接提示"); !ok {
		t.Fatal("empty state does not explain the missing connection")
	}
	if tt.HasText("整理会议记录") {
		t.Fatal("suggestions offered although nothing can be sent")
	}
	click(t, tt, "管理运行主机")
	if !a.Settings.Open {
		t.Fatal("hint does not lead to host settings")
	}

	a = alignmentPreview(t)
	a.Live.Connected = true
	tt = ui.NewTester(a.View, 1240, 820)
	if !tt.HasText("就绪") {
		t.Fatal("connected idle session should be ready")
	}
}

// Context usage appears only when reported, warns near the limit, and the
// slash entry says what it does (#266).
func TestComposerToolbarLabels(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	tt := ui.NewTester(a.View, 1240, 820)
	if _, ok := tt.Find("上下文占用"); ok {
		t.Fatal("unknown context usage should not render a dead control")
	}
	if tt.HasText("/ 命令") || tt.HasText("网页调研") {
		t.Fatal("secondary tools should be in the add menu")
	}
	click(t, tt, "添加与工具")
	if !tt.HasText("/ 命令") || !tt.HasText("添加附件") || !tt.HasText("先记下来") || !tt.HasText("网页调研") {
		t.Fatalf("incomplete tools menu: %v", tt.Texts())
	}
	click(t, tt, "斜杠命令")
	if _, ok := tt.Find("命令菜单"); !ok {
		t.Fatal("slash menu did not open")
	}
	a.SlashMenu = false
	a.current().Usage = map[string]any{"context_window": float64(200000), "estimated_tokens": float64(170000)}
	touch()
	tt.Frame()
	if _, ok := tt.Find("上下文占用"); !ok || !tt.HasText("85%") {
		t.Fatalf("usage not shown: %v", tt.Texts())
	}
	a.current().Usage["estimated_tokens"] = float64(100000)
	touch()
	tt.Frame()
	if !tt.HasText("50%") {
		t.Fatalf("usage did not update: %v", tt.Texts())
	}
}
