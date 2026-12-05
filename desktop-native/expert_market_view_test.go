package main

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestBundledExpertMarketLayouts(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Settings.Business.ExpertTab = "market"
	a.openSettings("agents")
	tt := ui.NewTester(a.View, 1240, 820)
	for _, want := range []string{"编程助手", "知识库助手", "搜索专家市场"} {
		if !tt.HasText(want) {
			t.Fatalf("expert market missing %q", want)
		}
	}
	a.Settings.Business.ExpertQuery = "reviewer"
	tt.Frame()
	if !tt.HasText("代码审查助手") || expertMatchesQuery(bundledExpertTemplates()[0], "reviewer") {
		t.Fatal("search did not filter bundled catalog")
	}
}

func TestInstalledExpertMarketCardReplacesInstallWithViewAction(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Settings.Business.ExpertTab = "market"
	a.Live.Data["expert-market"] = map[string]any{
		"installed": []any{
			map[string]any{"template_id": "knowledge-assistant"},
		},
	}
	a.openSettings("agents")
	tt := ui.NewTester(a.View, 1240, 820)
	if _, ok := tt.Find("安装模板：知识库助手"); ok {
		t.Fatal("installed expert template card should not show primary 安装 button")
	}
	if _, ok := tt.Find("查看已安装模板：知识库助手"); !ok {
		t.Fatal("installed expert template card should show 去查看 button")
	}
	// Detail view should offer secondary 再装一份 instead of primary 安装.
	a.Settings.Business.ExpertDetail = "knowledge-assistant"
	tt.Frame()
	if _, ok := tt.Find("安装模板：知识库助手"); ok {
		t.Fatal("installed expert detail view should not show primary 安装 button")
	}
	if _, ok := tt.Find("再次安装模板：知识库助手"); !ok {
		t.Fatal("installed expert detail view should show 再装一份 button")
	}
}

func TestBusinessAgentSessionShowsIdentityInToolbarAndReplies(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Data["business-agents"] = map[string]any{
		"agents": []any{
			map[string]any{"id": "agent-kb-1", "name": "知识库助手", "instructions": "检索知识库"},
		},
	}
	s := a.current()
	s.AgentID = "agent-kb-1"
	s.Project = "agent-52a9b3b3-ca87"
	s.Workspace = "/tmp/agent-52a9b3b3-ca87"
	s.Messages = []*message{
		{User: true, Text: "我的知识库有什么内容？"},
		{Text: "已为你检索知识库。"},
	}
	a.Sidebar = false

	tt := ui.NewTester(a.View, 1240, 820)
	if _, ok := tt.Find("当前专家：知识库助手"); !ok {
		t.Fatal("toolbar should display active business agent identity pill")
	}
	if tt.HasText("agent-52a9b3b3-ca87") {
		t.Fatal("toolbar should hide internal agent-<uuid> project folder name")
	}
	if got := a.sessionSpeakerName(s); got != "知识库助手" {
		t.Fatalf("expected speaker name 知识库助手, got %q", got)
	}
}
