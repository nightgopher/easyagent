package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLargeExpertCatalog(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	c := a.current()
	c.Draft = "@"
	agents := []any{}
	for i := range 300 {
		agents = append(agents, map[string]any{"id": fmt.Sprintf("agent-%d", i), "name": fmt.Sprintf("文案专家 %03d", i)})
	}
	a.Live.Data["business-agents"] = map[string]any{"agents": agents}
	a.Live.Data["business-teams"] = map[string]any{"teams": []any{map[string]any{"id": "team-ops", "name": "活动运营", "leader_id": "agent-1"}}}
	a.Live.Data["mention-skills"] = map[string]any{"skills": []any{}}
	if matches := a.atMentionMatches(c); len(matches) > 5 {
		t.Fatalf("initial list has %d entries", len(matches))
	}
	c.Draft = "@299"
	m := a.atMentionMatches(c)
	if len(m) != 1 || m[0].ID != "agent-299" {
		t.Fatal(m)
	}
	a.toggleFavorite(m[0])
	c.Draft = "@"
	a.Sessions = append(a.Sessions, &session{ID: 50, AgentID: "agent-111", UpdatedAt: "2026-05-01T00:00:00Z"})
	m = a.atMentionMatches(c)
	if len(m) != 2 || m[0].ID != "agent-111" || m[1].ID != "agent-299" {
		t.Fatal(m)
	}
	if _, ok := expertQuery("mail@example.org"); ok {
		t.Fatal("email triggered expert picker")
	}
	c.Draft = "请@活动"
	a.completeExpert(c)
	if c.Draft != "请" || !c.SelectedTeam || c.SelectedExpertID != "team-ops" {
		t.Fatal("wrong target")
	}
}

func TestTeamMentionCreatesTeamConversation(t *testing.T) {
	a, requests := workspacePickerFixture(t)
	c := a.current()
	a.Live.Data["business-teams"] = map[string]any{"teams": []any{map[string]any{"id": "team-ops", "name": "活动运营", "leader_id": "agent-1"}}}
	c.Draft = "规划下周活动 @运营"
	a.completeExpert(c)
	a.submitLive()
	waitNative(t, a, func() bool { return a.current() != c })
	if body := <-requests; len(body) != 1 || str(body["team_id"]) != "team-ops" || a.current().TeamID != "team-ops" || c.Draft != "" {
		t.Fatal(body)
	}
}

func TestComposerExpertPicker(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	c := a.current()
	c.Messages = nil
	c.Draft = "帮我做一份活动计划"
	a.Live.Data["business-agents"] = map[string]any{"agents": []any{map[string]any{"id": "editor", "name": "文案编辑"}, map[string]any{"id": "analyst", "name": "数据分析师"}}}
	a.Live.Data["business-teams"] = map[string]any{"teams": []any{map[string]any{"id": "ops", "name": "活动策划组", "leader_id": "editor"}}}
	a.Live.Data["mention-skills"] = map[string]any{"skills": []any{}}
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "选择专家或专家团")
	tt.Frame()
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "conversation-picker.png"))
	}
	click(t, tt, "专家团 · 活动策划组")
	if c.Draft != "帮我做一份活动计划" || !c.SelectedTeam {
		t.Fatalf("%q %v", c.Draft, c.SelectedTeam)
	}
	click(t, tt, "移除专家")
	if c.SelectedExpertID != "" || c.SelectedTeam {
		t.Fatal("target retained")
	}
}

func TestConversationHubTabs(t *testing.T) {
	a := teamFixture(t)
	a.Live.Client = nil
	a.current().Draft = "保留输入"
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "展开顶部导航")
	click(t, tt, "专家 · 技能 · 连接器")
	if a.Settings.Tab != "agents" {
		t.Fatal(a.Settings.Tab)
	}
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "conversation-hub.png"))
	}
	click(t, tt, "能力页：技能")
	click(t, tt, "能力页：连接器")
	click(t, tt, "MCP 服务")
	if a.Settings.Tab != "mcp" {
		t.Fatal(a.Settings.Tab)
	}
	click(t, tt, "返回工作区")
	click(t, tt, "专家 · 技能 · 连接器")
	if a.Settings.Tab != "mcp" || a.current().Draft != "保留输入" {
		t.Fatal("hub did not restore its page or draft")
	}
}
