package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMemoryPublicationPreviewUpdates(t *testing.T) {
	a := businessFixture(t)
	a.Settings.Open = true
	a.Settings.Tab = "memory-knowledge"
	s := &a.Settings.Business
	s.Tab, s.MemoryAgentID = "memories", "agent-support"
	m := businessDecode[[]nativeAgentMemory](object(a.Live.Data["agent-memories"])["memories"])[0]
	a.prepareMemoryPublication(m)
	tester := ui.NewTester(a.View, 1240, 820)
	tester.Frame()
	s.PublishContent = "更新后的预览正文"
	touch()
	tester.Frame()
	if !tester.HasText("更新后的预览正文") {
		t.Fatal("publication preview did not update")
	}
}

func TestEmbeddingSettingsRespondToLoadingAndKey(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Loading["embedding-load"] = true
	tester := ui.NewTester(a.embeddingSettings, 1000, 800)
	tester.Frame()
	if !tester.HasText("正在读取配置…") {
		t.Fatal("loading state missing")
	}
	a.Live.Loading["embedding-load"] = false
	a.Settings.Business.setEmbedding(nativeEmbeddingSettings{Enabled: true, HasKey: true, Model: "example"})
	touch()
	tester.Frame()
	if _, ok := tester.Find("保存向量模型"); !ok {
		t.Fatal("loaded settings form missing")
	}
	if _, ok := tester.Find("停用并清除密钥"); !ok {
		t.Fatal("saved key action missing")
	}
	a.Settings.Business.Embedding.HasKey = false
	touch()
	tester.Frame()
	if _, ok := tester.Find("停用并清除密钥"); ok {
		t.Fatal("cleared key action remains visible")
	}
}

func TestBusinessAgentSearchReactive(t *testing.T) {
	a := businessFixture(t)
	tester := ui.NewTester(a.businessAgentList, 1000, 800)
	if err := tester.Focus("搜索业务 Agent"); err != nil {
		t.Fatal(err)
	}
	tester.Type("复盘")
	tester.Frame()
	if _, ok := tester.Find("业务 Agent：运营复盘助手"); !ok {
		t.Fatalf("matching agent missing: %v", tester.Texts())
	}
	if _, ok := tester.Find("业务 Agent：客户反馈助手"); ok {
		t.Fatal("nonmatching agent remains visible")
	}
	tester.Type("不存在")
	tester.Frame()
	if _, ok := tester.Find("没有匹配的 Agent。"); !ok {
		t.Fatalf("empty search message missing: %v", tester.Texts())
	}
	a.Settings.Business.AgentQuery = ""
	touch()
	tester.Frame()
	if _, ok := tester.Find("业务 Agent：客户反馈助手"); !ok {
		t.Fatal("agent missing after clearing search")
	}
	a.Live.Data["business-agents"] = map[string]any{"agents": []any{}}
	touch()
	tester.Frame()
	if _, ok := tester.Find("为长期工作创建一个 Agent"); !ok {
		t.Fatalf("empty list message missing: %v", tester.Texts())
	}
}

func TestTeamSearchReactive(t *testing.T) {
	a := businessFixture(t)
	a.Live.Data["business-teams"] = map[string]any{"teams": []any{map[string]any{"id": "one", "name": "Alpha", "description": "research"}, map[string]any{"id": "two", "name": "Beta", "description": "writing"}}}
	tester := ui.NewTester(a.teamSettings, 1000, 800)
	if err := tester.Focus("搜索团队"); err != nil {
		t.Fatal(err)
	}
	tester.Type("RESEARCH")
	tester.Frame()
	if _, ok := tester.Find("团队：Alpha"); !ok {
		t.Fatalf("matching team missing: %v", tester.Texts())
	}
	if _, ok := tester.Find("团队：Beta"); ok {
		t.Fatal("nonmatching team remains visible")
	}
	a.Settings.Teams.TeamQuery = "missing"
	touch()
	tester.Frame()
	if _, ok := tester.Find("没有匹配的团队。"); !ok {
		t.Fatalf("empty search message missing: %v", tester.Texts())
	}
	a.Settings.Teams.TeamQuery = ""
	touch()
	tester.Frame()
	if _, ok := tester.Find("团队：Beta"); !ok {
		t.Fatal("team missing after clearing search")
	}
	a.Live.Data["business-teams"] = map[string]any{"teams": []any{}}
	touch()
	tester.Frame()
	if _, ok := tester.Find("组建一个专家团"); !ok {
		t.Fatalf("empty list message missing: %v", tester.Texts())
	}
}

func TestBusinessKnowledgeDocumentReactive(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/agents/agent-support/knowledge/source/document" || r.URL.Query().Get("path") != "doc.md" {
			http.Error(w, "unexpected document request", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"content":"First document content."}`)
	}))
	defer server.Close()
	a := businessFixture(t)
	a.current().AgentID = "agent-support"
	a.Live.Client, _ = newBackendClient(server.URL, "")
	a.Live.Data["business-context-knowledge"] = map[string]any{"entries": []any{}}
	tester := ui.NewTester(a.businessKnowledgeWorkbench, 1000, 800)
	if _, ok := tester.Find("没有匹配知识。请检查角色绑定或更换关键词。"); !ok {
		t.Fatal("empty knowledge message missing")
	}
	a.Live.Data["business-context-knowledge"] = map[string]any{"entries": []any{map[string]any{"source_id": "source", "path": "doc.md", "title": "Result title"}}}
	touch()
	tester.Frame()
	if _, ok := tester.Find("Result title"); !ok {
		t.Fatalf("updated knowledge results missing: %v", tester.Texts())
	}
	if err := tester.Click("阅读原文"); err != nil {
		t.Fatal(err)
	}
	waitNative(t, a, func() bool { return a.Live.Data["business-context-document"] != nil })
	tester.Frame()
	if _, ok := tester.Find("First document content."); !ok {
		t.Fatalf("loaded document missing: %v", tester.Texts())
	}
	a.Live.Data["business-context-document"] = map[string]any{"content": "Second document content."}
	touch()
	tester.Frame()
	if _, ok := tester.Find("Second document content."); !ok {
		t.Fatalf("replacement document missing: %v", tester.Texts())
	}
	if err := tester.Click("关闭原文"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, ok := tester.Find("Second document content."); ok {
		t.Fatal("closed document remains visible")
	}
}
