package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAgentEditorMemoryTabAndShortcut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/agents/agent-kb/memories":
			fmt.Fprint(w, `{"memories":[{"id":"mem-1","agent_id":"agent-kb","key":"kb-source-personal-vault-index","content":"已绑定知识来源 personal-vault","scope":"workspace","source_kind":"agent","version":1}],"has_more":false}`)
		case r.Method == http.MethodGet && r.URL.Path == "/skills":
			fmt.Fprint(w, `{"skills":[]}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()

	a := alignmentPreview(t)
	client, err := newBackendClient(srv.URL, "")
	if err != nil {
		t.Fatalf("newBackendClient: %v", err)
	}
	a.Live.Client = client
	a.Live.Connected = true
	a.Settings.Open = true
	a.Settings.Tab = "agents"
	a.Live.Data["business-agents"] = map[string]any{
		"agents": []any{
			map[string]any{
				"id":             "agent-kb",
				"name":           "知识库助手",
				"instructions":   "检索已绑定的知识来源并沉淀独立记忆。",
				"memory_enabled": true,
				"disabled":       false,
				"tools":          []any{"read", "write"},
			},
		},
	}
	a.Live.Data["knowledge-sources"] = map[string]any{
		"sources": []any{
			map[string]any{
				"id":          "src-1",
				"name":        "personal-vault",
				"path":        "/tmp/personal-vault",
				"directories": []any{"."},
				"writable":    false,
				"disabled":    false,
				"available":   true,
			},
		},
	}

	// 1. Agent card should expose a direct "记忆" shortcut button.
	tt := ui.NewTester(a.View, 1240, 820)
	if !tt.HasText("记忆") {
		t.Fatal("expected 记忆 shortcut button on agent card")
	}

	// 2. Opening memory directly from the agent card enters AgentEditor on the "memory" tab.
	agents := a.businessAgents()
	if len(agents) != 1 {
		t.Fatalf("expected 1 business agent, got %d", len(agents))
	}
	a.editBusinessAgentMemory(agents[0])
	waitNative(t, a, func() bool { return !a.Live.Loading["agent-memories"] && a.Live.Data["agent-memories"] != nil })

	s := &a.Settings.Business
	if !s.AgentEditor || s.AgentEditorTab != "memory" || s.MemoryAgentID != "agent-kb" {
		t.Fatalf("unexpected editor state: AgentEditor=%v Tab=%q MemoryAgentID=%q", s.AgentEditor, s.AgentEditorTab, s.MemoryAgentID)
	}

	tt = ui.NewTester(a.View, 1240, 820)
	for _, want := range []string{"基本配置", "独立记忆", "添加记忆", "kb-source-personal-vault-index", "修正", "整理为知识", "删除", "返回专家列表"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in agent editor memory tab", want)
		}
	}

	// 3. Opening and cancelling the memory sub-editor keeps the user inside AgentEditor's memory tab.
	a.editAgentMemory(nativeAgentMemory{})
	if !s.AgentEditor || s.AgentEditorTab != "memory" || !s.MemoryEditor {
		t.Fatalf("expected MemoryEditor open inside AgentEditor memory tab, got AgentEditor=%v Tab=%q MemoryEditor=%v", s.AgentEditor, s.AgentEditorTab, s.MemoryEditor)
	}
	a.cancelBusinessEditor()
	if !s.AgentEditor || s.AgentEditorTab != "memory" || s.MemoryEditor {
		t.Fatalf("expected cancel to return to AgentEditor memory tab, got AgentEditor=%v Tab=%q MemoryEditor=%v", s.AgentEditor, s.AgentEditorTab, s.MemoryEditor)
	}

	// 4. Switching to "basic" tab shows the basic config and writable knowledge hint.
	a.switchAgentEditorTab("basic")
	if !s.AgentEditor || s.AgentEditorTab != "basic" {
		t.Fatalf("expected AgentEditorTab=basic, got AgentEditor=%v Tab=%q", s.AgentEditor, s.AgentEditorTab)
	}
	tt = ui.NewTester(a.View, 1240, 820)
	click(t, tt, "模型、目录与资料")
	if !tt.HasText("默认只读检索。如需人工发布，请先在「记忆与资料」中为该来源开启「允许人工发布知识文档」。") {
		t.Fatal("expected knowledge source writability hint in basic config tab")
	}
}
