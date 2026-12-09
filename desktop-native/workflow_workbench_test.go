package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWorkflowWorkbenchUpdatesAfterMount(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Client = nil
	tt := ui.NewTester(a.workflowWorkbench, 700, 800)
	if !tt.HasText("暂无动态工作流运行") {
		t.Fatal("missing empty state")
	}
	a.Live.ResourceErrors["workflows"] = "列表加载失败"
	touch()
	tt.Frame()
	if !tt.HasText("列表加载失败") {
		t.Fatal("list error not shown")
	}
	delete(a.Live.ResourceErrors, "workflows")
	run := workflowFixtureData(t)
	a.Live.Data["workflows"] = map[string]any{"runs": []any{run}}
	a.Live.WorkflowSelected = str(run["id"])
	a.Live.ResourceErrors["workflow-detail"] = "详情加载失败"
	touch()
	tt.Frame()
	if tt.HasText("暂无动态工作流运行") || !tt.HasText("详情加载失败") || !tt.HasText("正在加载工作流详情…") {
		t.Fatal("list or detail error did not update")
	}
	delete(a.Live.ResourceErrors, "workflow-detail")
	a.Live.Data["workflow-detail"] = run
	touch()
	tt.Frame()
	if !tt.HasText("阶段时间线") || !tt.HasText("取消运行") {
		t.Fatal("loaded detail not displayed")
	}
	run["status"] = "interrupted"
	run["error"] = "执行被中断"
	run["result"] = "最终结果"
	touch()
	tt.Frame()
	if !tt.HasText("恢复运行") || tt.HasText("取消运行") || !tt.HasText("执行被中断") || !tt.HasText("最终结果") {
		t.Fatal("in-place detail changes not displayed")
	}
}

func TestWorkflowWorkbenchAutoSelectsArrivingRun(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Client = nil
	tt := ui.NewTester(a.workflowWorkbench, 700, 800)
	run := workflowFixtureData(t)
	a.Live.Data["workflows"] = map[string]any{"runs": []any{run}}
	a.Live.Data["workflow-card/"+str(run["id"])] = run
	touch()
	tt.Frame()
	tt.Frame()
	if a.Live.WorkflowSelected != str(run["id"]) || !tt.HasText("阶段时间线") {
		t.Fatal("arriving run was not selected and displayed")
	}
}

func TestWorkflowWorkbenchSwitchesSelectedRun(t *testing.T) {
	a := alignmentPreview(t)
	first := workflowFixtureData(t)
	second := workflowFixtureData(t)
	second["id"], second["name"], second["status"] = "second-run", "第二次运行", "interrupted"
	a.Live.WorkflowSelected = str(first["id"])
	a.Live.Data["workflows"] = map[string]any{"runs": []any{first, second}}
	a.Live.Data["workflow-detail"] = first
	a.Live.Data["workflow-card/second-run"] = second
	tt := ui.NewTester(a.workflowWorkbench, 700, 800)
	click(t, tt, "第二次运行 · 已中断")
	tt.Frame()
	if a.Live.WorkflowSelected != "second-run" || !tt.HasText("恢复运行") || tt.HasText("取消运行") {
		t.Fatal("selection did not switch the detail and actions")
	}
	a.Live.ResourceErrors["workflow-action"] = "操作失败"
	touch()
	tt.Frame()
	if !tt.HasText("操作失败") {
		t.Fatal("action error not shown")
	}
}

func TestWorkflowWorkbenchConfirmationKeepsClickedRun(t *testing.T) {
	requests := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			requests <- r.URL.Path
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	a := alignmentPreview(t)
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	run := workflowFixtureData(t)
	id := str(run["id"])
	a.Live.WorkflowSelected = id
	a.Live.Data["workflows"] = map[string]any{"runs": []any{run}}
	a.Live.Data["workflow-detail"] = run
	tt := ui.NewTester(a.workflowWorkbench, 700, 800)
	click(t, tt, "取消运行")
	if a.Live.Confirm == nil {
		t.Fatal("missing confirmation")
	}
	confirm := a.Live.Confirm
	a.Live.WorkflowSelected = "another-run"
	touch()
	tt.Frame()
	confirm.Action()
	waitNative(t, a, func() bool { return len(requests) > 0 })
	if path := <-requests; path != "/dynamic-workflows/"+id+"/cancel" {
		t.Fatalf("wrong action target: %s", path)
	}
}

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
	touch()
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
