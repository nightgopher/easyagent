package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPrettyJSONMessage(t *testing.T) {
	formatted, summary, ok := prettyJSONMessage(`{"overview":"EasyAgent","modules":["a","b"]}`)
	if !ok {
		t.Fatal("expected valid JSON object to be detected")
	}
	if !strings.Contains(formatted, "\n  \"overview\": \"EasyAgent\"") {
		t.Fatalf("expected indented JSON, got:\n%s", formatted)
	}
	if summary != "JSON 对象 · 2 个字段" {
		t.Fatalf("unexpected summary: %q", summary)
	}

	formatted, summary, ok = prettyJSONMessage(`[1,2,3]`)
	if !ok || summary != "JSON 数组 · 3 项" || !strings.Contains(formatted, "\n  1,") {
		t.Fatalf("unexpected array result: ok=%v summary=%q formatted=%q", ok, summary, formatted)
	}

	for _, nonJSON := range []string{"", "hello world", "# Markdown\n\n- item", "{not json}", "123"} {
		if _, _, ok := prettyJSONMessage(nonJSON); ok {
			t.Fatalf("expected non-JSON %q to be rejected", nonJSON)
		}
	}
}

func TestWorkflowCardOpensWorkspaceSidePane(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	s.RemoteID = "layout"
	s.Running = false
	s.Messages = []*message{
		{User: true, Text: "帮我分析"},
		{Kind: "tool", Tool: "create_workflow", Status: "完成", Details: map[string]any{"workflow_run_id": "dw-0123456789abcdef01234567"}},
	}
	runData := workflowFixtureData(t)
	runData["result"] = "# 分析结论\n\n一切正常。"
	a.Live.Data["workflow-card/dw-0123456789abcdef01234567"] = runData
	a.Live.Data["workflows"] = map[string]any{"available": true, "runs": []any{runData}}
	a.Live.Data["workflow-detail"] = runData

	tt := ui.NewTester(a.View, 1280, 840)
	if !tt.HasText("侧栏详情") {
		t.Fatal("missing side pane trigger on workflow card")
	}
	click(t, tt, "侧栏详情")
	if !a.Workbench || a.Live.Workbench.Tab != "workflow" || a.Settings.Open {
		t.Fatalf("expected workspace workflow side pane open, got workbench=%v tab=%q settings=%v", a.Workbench, a.Live.Workbench.Tab, a.Settings.Open)
	}
	tt.Frame()
	for _, want := range []string{"阶段时间线", "产物与最终结果", "分析结论"} {
		if !tt.HasText(want) {
			t.Fatalf("workflow side pane missing %q", want)
		}
	}
}

func TestWorkflowActorSessionsCollapsedInSidebarAndBadgedInToolbar(t *testing.T) {
	a := alignmentPreview(t)
	mainSess := a.current()
	mainSess.RemoteID = "sess_main"
	mainSess.Title = "主对话"
	mainSess.Workspace = "/tmp/demo"

	actorSess := &session{
		ID:              a.NextID + 1,
		RemoteID:        "sess_111",
		Title:           "角色子会话",
		Workspace:       "/tmp/demo",
		Project:         "demo",
		ParentSessionID: "sess_main",
	}
	a.Sessions = append(a.Sessions, actorSess)
	a.Live.Data["workflows"] = map[string]any{
		"available": true,
		"runs": []any{
			map[string]any{
				"id":                "dw-0123456789abcdef01234567",
				"name":              "代码体检",
				"parent_session_id": "sess_main",
				"status":            "completed",
				"sessions":          map[string]any{"actor#1@0": "sess_111"},
			},
		},
	}

	tt := ui.NewTester(a.View, 1240, 820)
	if tt.HasText("角色子会话") {
		t.Fatal("workflow actor child session should be collapsed in sidebar by default")
	}
	if !tt.HasText("已折叠 1 个工作流角色会话") {
		t.Fatal("expected collapsed workflow sessions notice in sidebar")
	}

	// Switch to actor session and verify toolbar workflow pill appears.
	a.Active = actorSess.ID
	tt.Frame()
	if !tt.HasText("工作流：代码体检") {
		t.Fatal("expected workflow pill in toolbar when viewing actor session")
	}
}

func TestStructuredJSONAssistantMessageRendersFormattedCard(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	s.Running = false
	s.Messages = []*message{
		{User: true, Text: "返回 JSON"},
		{Text: `{"overview":"EasyAgent","count":42}`},
	}
	tt := ui.NewTester(a.View, 1200, 800)
	for _, want := range []string{"结构化 JSON 输出", "JSON 对象 · 2 个字段", "复制 JSON"} {
		if !tt.HasText(want) {
			t.Fatalf("missing structured JSON UI element %q", want)
		}
	}
}
