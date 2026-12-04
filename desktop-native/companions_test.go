package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCompanionsQuietImportAndBuiltinPresetUI(t *testing.T) {
	imported := make(chan map[string]any, 1)
	installed := make(chan map[string]any, 1)
	bound := make(chan nativeBusinessAgent, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "POST" && r.URL.Path == "/knowledge/sources":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			imported <- body
			fmt.Fprint(w, `{"id":"src-1","name":"notes","path":"/Users/test/Notes","directories":["."],"version":1}`)
		case r.Method == "POST" && r.URL.Path == "/agents/presets/agent-builtin-knowledge/install":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			installed <- body
			fmt.Fprint(w, `{"id":"agent-builtin-knowledge","name":"知识库助手","version":1}`)
		case r.Method == "PUT" && r.URL.Path == "/agents/agent-builtin-knowledge":
			var body nativeBusinessAgent
			_ = json.NewDecoder(r.Body).Decode(&body)
			bound <- body
			_ = json.NewEncoder(w).Encode(body)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()

	a := businessFixture(t)
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	a.Live.Data["companions"] = map[string]any{
		"companions": []nativeCompanionStatus{
			{ID: "quiet-md", Name: "Quiet.md", Role: "本地知识库与多维表", Description: "本地知识库", Status: "ready", Version: "quiet 0.2.1"},
			{ID: "ego-browser", Name: "ego-lite", Role: "人机协同浏览器", Description: "人机浏览器", Status: "not_installed", InstallHint: "安装 ego-lite"},
		},
		"quiet_folders": []nativeQuietFolder{
			{Name: "Quiet.md", Path: "/Users/test/Notes", Default: true, Available: true, AlreadyAdded: false},
			{Name: "agent-lessons", Path: "/srv/knowledge/agent-lessons", Available: true, AlreadyAdded: true},
		},
	}
	a.Live.Data["builtin-presets"] = map[string]any{
		"presets": []nativeBuiltinPreset{
			{ID: "agent-builtin-knowledge", Name: "知识库助手", Description: "整理笔记与知识来源", RecommendedCompanions: []string{"quiet-md"}, Installed: false},
			{ID: "agent-builtin-reviewer", Name: "代码审查专家", Description: "只读代码审查", Installed: true},
		},
	}

	// 1. Knowledge sources tab renders Quiet.md import & companion strip.
	a.Settings.Open = true
	a.Settings.Tab = "memory-knowledge"
	tt := ui.NewTester(a.View, 1100, 900)
	for _, want := range []string{"从 Quiet.md 导入知识来源", "推荐本地搭档", "导入 Quiet.md 目录：Quiet.md"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q in knowledge sources view", want)
		}
	}
	a.importQuietFolder(a.quietFoldersList()[0])
	select {
	case got := <-imported:
		if got["name"] != "Quiet.md" || got["path"] != "/Users/test/Notes" {
			t.Fatalf("unexpected import payload: %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Quiet.md folder import request")
	}

	// 2. Agents tab renders builtin presets and installs knowledge assistant with active source IDs.
	a.Settings.Tab = "agents"
	tt = ui.NewTester(a.View, 1100, 900)
	for _, want := range []string{"内置专家", "启用内置专家：知识库助手"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q in agents view", want)
		}
	}
	a.installBuiltinPreset(a.builtinPresetsList()[0], a.activeKnowledgeSourceIDs())
	select {
	case got := <-installed:
		ids, _ := got["knowledge_source_ids"].([]any)
		if len(ids) != 2 {
			t.Fatalf("expected 2 knowledge_source_ids on install, got: %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for builtin preset install request")
	}

	// 3. When knowledge assistant is installed without binding an added Quiet.md source, bind button works.
	a.Live.Data["business-agents"] = map[string]any{
		"agents": []nativeBusinessAgent{
			{ID: "agent-builtin-knowledge", Name: "知识库助手", Instructions: "检索知识", Tools: businessDefaultTools, MemoryEnabled: true, Version: 1},
		},
	}
	a.Settings.Tab = "memory-knowledge"
	tt = ui.NewTester(a.View, 1100, 900)
	if _, ok := tt.Find("绑定 Quiet.md 来源：agent-lessons"); !ok {
		t.Fatal("expected explicit bind button for added Quiet.md source")
	}
	src, ok := a.knowledgeSourceByPath("/srv/knowledge/agent-lessons")
	if !ok {
		t.Fatal("expected knowledge source by path")
	}
	a.bindSourceToKnowledgeAgent(src)
	select {
	case got := <-bound:
		if len(got.Knowledge) != 1 || got.Knowledge[0].SourceID != src.ID {
			t.Fatalf("expected bound source %s, got: %+v", src.ID, got.Knowledge)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for bind request")
	}
}
