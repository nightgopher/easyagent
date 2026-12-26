package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLiveSidebarFooterNeverClippedWithManySessions(t *testing.T) {
	a := alignmentPreview(t)
	a.Sessions = nil
	for i := 0; i < 30; i++ {
		ws := fmt.Sprintf("/tmp/project-%d", i%3)
		a.Sessions = append(a.Sessions, &session{
			ID:        i + 1,
			RemoteID:  fmt.Sprintf("sess-%d", i+1),
			Title:     fmt.Sprintf("会话 %d", i+1),
			Workspace: ws,
			Project:   ws,
		})
	}
	a.Active = 1
	tt := ui.NewTester(a.View, 1240, 820)
	if !tt.HasText("管家") || !tt.HasText("任务中心") || !tt.HasText("更多") || tt.HasText("专家 · 技能 · 连接器") {
		t.Fatal("the default sidebar must keep the steward and task center visible")
	}
	r, ok := tt.Find("设置")
	if !ok {
		t.Fatal("sidebar settings footer button missing")
	}
	if r.Y+r.H > 820 || r.H < 20 {
		t.Fatalf("sidebar settings footer clipped or squeezed: %+v", r)
	}
	click(t, tt, "展开顶部导航")
	if !tt.HasText("专家 · 技能 · 连接器") || !tt.HasText("知识库") {
		t.Fatal("sidebar top nav did not expand")
	}
	click(t, tt, "收起顶部导航")
	if !tt.HasText("任务中心") || tt.HasText("专家 · 技能 · 连接器") {
		t.Fatal("only the secondary navigation should collapse")
	}
}

func TestLiveExternalAgentsSettingsRendersCards(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Data["external-agents"] = map[string]any{
		"agents": []nativeExternalAgentStatus{
			{
				ID:          "claude",
				Name:        "Claude Code",
				Binary:      "claude",
				Description: "Anthropic 的编程 Agent 命令行（claude）",
				LoginHint:   "第一次用之前，先在终端运行 claude /login 登录。",
				Installed:   true,
				Version:     "2.1.311",
				Enabled:     true,
				AuthStatus:  "configured",
				AuthDetail:  "已检测到本机 Claude 配置",
			},
			{
				ID:          "codex",
				Name:        "Codex",
				Binary:      "codex",
				Description: "OpenAI 的编程 Agent 命令行（codex）",
				LoginHint:   "第一次用之前，先在终端运行 codex login 登录。",
				Installed:   true,
				Version:     "0.177.3",
				Enabled:     true,
				AuthStatus:  "configured",
			},
			{
				ID:          "agy",
				Name:        "Antigravity",
				Binary:      "agy",
				Description: "Google Antigravity 的命令行（agy）",
				Installed:   true,
				Version:     "1.6.1",
				Enabled:     true,
				AuthStatus:  "configured",
			},
		},
	}
	a.openSettings("external-agents")
	tt := ui.NewTester(a.View, 1240, 820)
	for _, want := range []string{"Claude Code", "Codex", "Antigravity", "已安装", "检查登录状态", "开始对话"} {
		if !tt.HasText(want) {
			t.Fatalf("live external-agents page missing %q", want)
		}
	}
	a.Live.Loading["external-agents"] = true
	touch()
	tt.Frame()
	if !tt.HasText("正在检测助手…") {
		t.Fatal("refresh should show its pending state")
	}
}

func TestDirectExternalAgentSelectionAndComposerBadge(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Data["external-agents"] = map[string]any{
		"agents": demoExternalAgents,
	}
	a.current().Messages = nil
	a.current().RemoteID = ""
	a.startExternalAgentChat("agy")
	cur := a.current()
	if cur.ExternalAgent != "agy" {
		t.Fatalf("expected ExternalAgent=agy, got %q", cur.ExternalAgent)
	}
	if cur.Draft != "" {
		t.Fatalf("startExternalAgentChat must not inject prompt text, got %q", cur.Draft)
	}
	tt := ui.NewTester(a.View, 1240, 820)
	if !tt.HasText("Antigravity") {
		t.Fatal("composer model selector did not display Antigravity")
	}
	// Switching back to a normal model clears ExternalAgent.
	a.switchLiveModel("glm-5.3")
	if cur.ExternalAgent != "" {
		t.Fatalf("expected ExternalAgent cleared, got %q", cur.ExternalAgent)
	}
}

func TestWindowZoomShortcutsAndPersistence(t *testing.T) {
	a := newPreview()
	a.Settings.Path = t.TempDir() + "/preferences.json"
	tt := ui.NewTester(a.View, 1240, 820)
	tt.Key(ui.Cmd, ui.KeyEqual)
	if got := normalizeZoom(a.Settings.Preferences.Zoom); got != 1.1 {
		t.Fatalf("expected zoom 1.1 after Cmd+=, got %v", got)
	}
	reloaded := newSettings()
	reloaded.loadPreferences(a.Settings.Path)
	if reloaded.Preferences.Zoom != 1.1 {
		t.Fatalf("expected persisted zoom 1.1, got %v", reloaded.Preferences.Zoom)
	}
	tt.Key(ui.Cmd, ui.Key0)
	if got := normalizeZoom(a.Settings.Preferences.Zoom); got != 1.0 {
		t.Fatalf("expected zoom 1.0 after Cmd+0, got %v", got)
	}
}
