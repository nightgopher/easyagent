package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStewardAttentionStripRendersAndPrefillsSummary(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	s := a.current()
	s.AgentID = desktopStewardID
	s.RemoteID = "steward-1"
	a.Live.Data["steward-attention"] = map[string]any{
		"items": []any{
			map[string]any{
				"id":         "work-1",
				"session_id": "task-1",
				"title":      "修复支付回调超时",
				"state":      "active",
				"attention":  "approval",
			},
			map[string]any{
				"id":         "work-2",
				"session_id": "task-2",
				"title":      "同步周报数据",
				"state":      "active",
				"attention":  "failed",
			},
		},
	}

	tt := ui.NewTester(a.View, 1240, 820)
	for _, want := range []string{"待你拍板（2 项）", "待审批", "修复支付回调超时", "执行失败", "同步周报数据", "让管家汇总", "去处理"} {
		if !tt.HasText(want) {
			t.Fatalf("steward attention strip missing %q", want)
		}
	}
}

func TestAtMentionSupportsExpertsAndSkillsInSteward(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	a.Live.Data["business-agents"] = map[string]any{
		"agents": []any{
			map[string]any{"id": desktopStewardID, "name": "个人管家"},
			map[string]any{"id": "agent-kb", "name": "知识库助手"},
		},
	}
	a.Live.Data["mention-skills"] = map[string]any{
		"skills": []any{
			map[string]any{"name": "x-digest", "description": "刷 X 日报"},
			map[string]any{"name": "disabled-skill", "enabled": false},
		},
	}

	s := a.current()
	s.AgentID = desktopStewardID
	s.Draft = "请用 @知识"
	matches := a.atMentionMatches(s)
	if len(matches) != 1 || matches[0].Kind != "expert" || matches[0].ID != "agent-kb" {
		t.Fatalf("expected expert match, got %+v", matches)
	}
	a.completeExpert(s)
	if !strings.Contains(s.Draft, "@知识库助手（agent_id: agent-kb）") {
		t.Fatalf("expected steward draft to include expert name and agent_id, got %q", s.Draft)
	}

	s.Draft = "再结合 @x-dig"
	s.MentionIndex = 0
	matches = a.atMentionMatches(s)
	if len(matches) != 1 || matches[0].Kind != "skill" || matches[0].Name != "x-digest" {
		t.Fatalf("expected skill match, got %+v", matches)
	}
	a.completeExpert(s)
	if !strings.HasSuffix(s.Draft, "@x-digest ") {
		t.Fatalf("expected skill mention inserted into draft, got %q", s.Draft)
	}

	// Non-steward sessions keep SelectedExpertID routing behavior.
	s.AgentID = ""
	s.SelectedExpertID = ""
	s.Draft = "问一下 @知识"
	s.MentionIndex = 0
	a.completeExpert(s)
	if s.SelectedExpertID != "agent-kb" || s.SelectedExpertName != "知识库助手" {
		t.Fatalf("expected non-steward expert routing preserved, got id=%q name=%q", s.SelectedExpertID, s.SelectedExpertName)
	}
}
