package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func businessFixture(t *testing.T) *preview {
	t.Helper()
	a := alignmentPreview(t)
	a.Live.Connected = true
	a.Live.Data["business-agents"] = map[string]any{"agents": []any{map[string]any{"id": "agent-support", "name": "客户反馈助手", "instructions": "整理客户反馈，区分已核实的事实与推测，给出有出处的建议。", "tools": businessDefaultTools, "skills": []string{}, "memory_enabled": true, "version": 1, "knowledge": []nativeKnowledgeBinding{{"team", "write"}}}, map[string]any{"id": "agent-review", "name": "运营复盘助手", "instructions": "汇总周期内的工作成果、问题与改进措施。", "disabled": true, "tools": []string{"read"}}}}
	a.Live.Data["knowledge-sources"] = map[string]any{"sources": []any{map[string]any{"id": "team", "name": "团队操作手册", "path": "/srv/knowledge/team", "directories": []string{"docs", "knowledge"}, "writable": true, "available": true, "version": 1}, map[string]any{"id": "legacy-agent-lessons", "name": "agent-lessons", "path": "/srv/knowledge/agent-lessons", "directories": []string{"knowledge", "docs", "issues"}, "available": true, "version": 1}}}
	a.Live.Data["agent-memories"] = map[string]any{"memories": []nativeAgentMemory{{ID: "memory-one", AgentID: "agent-support", Key: "交付偏好", Content: "每周五发送 PDF 版本的客户反馈总结，注明信息来源。", Scope: "agent", SourceKind: "user", Version: 1, UpdatedAt: "2026-10-31T07:20:00Z"}, {ID: "memory-two", Key: "项目联系窗口", Content: "项目试点期间优先通过邮件联系。", Scope: "workspace", Workspace: "/srv/projects/pilot", Expired: true, ExpiresAt: "2026-10-01T00:00:00Z", Version: 2}}}
	return a
}
func TestBusinessManagementLayouts(t *testing.T) {
	for _, width := range []int{900, 1240} {
		for _, theme := range []string{"dark", "light"} {
			for _, screen := range []string{"agents", "agent-editor", "sources", "source-editor", "embeddings", "memories", "memory-editor", "publication"} {
				t.Run(fmt.Sprintf("%d-%s-%s", width, theme, screen), func(t *testing.T) {
					a := businessFixture(t)
					a.Settings.Open = true
					a.Settings.Preferences.Theme = theme
					a.Settings.Tab = "agents"
					s := &a.Settings.Business
					switch screen {
					case "agent-editor":
						a.editBusinessAgent(a.businessAgents()[0])
					case "sources":
						a.Settings.Tab = "memory-knowledge"
					case "source-editor":
						a.Settings.Tab = "memory-knowledge"
						a.editKnowledgeSource(a.knowledgeSources()[0])
					case "embeddings":
						a.Settings.Tab = "memory-knowledge"
						s.Tab = "embedding"
						s.EmbeddingLoaded = true
						s.setEmbedding(nativeEmbeddingSettings{Endpoint: "https://api.siliconflow.cn/v1/embeddings", Model: "BAAI/bge-m3"})
					case "memories", "memory-editor", "publication":
						a.Settings.Tab = "memory-knowledge"
						s.Tab = "memories"
						s.MemoryAgentID = "agent-support"
						m := businessDecode[[]nativeAgentMemory](object(a.Live.Data["agent-memories"])["memories"])[0]
						if screen == "memory-editor" {
							a.editAgentMemory(m)
						}
						if screen == "publication" {
							a.prepareMemoryPublication(m)
						}
					}
					tt := ui.NewTester(a.View, float32(width), 820)
					for _, label := range []string{"创建专家", "添加来源", "保存来源", "保存专家", "保存记忆", "确认发布", "保存向量模型", "测试已保存的模型"} {
						if box, ok := tt.Find(label); ok && box.W > 190 {
							t.Fatalf("stretched action %s: %+v", label, box)
						}
					}
					if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
						saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("business-%d-%s-%s.png", width, theme, screen)))
					}
				})
			}
		}
	}
}
func TestBusinessDraftGuardAndBoundSessionPayload(t *testing.T) {
	request := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" && r.URL.Path == "/sessions" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			request <- body
			fmt.Fprint(w, `{"id":"created"}`)
		} else if strings.HasSuffix(r.URL.Path, "/info") {
			fmt.Fprint(w, `{"agent_id":"agent-support","workspace":"/role-workspace","model":"role-model"}`)
		} else {
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	a.current().Workspace = "/unrelated"
	a.current().Model = "unrelated-model"
	a.current().ModelChosen = true
	a.Settings.Open = true
	a.Settings.Tab = "agents"
	a.editBusinessAgent(nativeBusinessAgent{})
	a.Settings.Business.Agent.Name = "Unsaved"
	a.closeSettings()
	if a.Live.Confirm == nil || !a.Settings.Open {
		t.Fatal("dirty draft closed without confirmation")
	}
	a.Live.Confirm.Action()
	a.Live.Confirm = nil
	a.startBusinessSession("agent-support")
	waitNative(t, a, func() bool { return a.current().RemoteID == "created" && !a.Live.Loading["create-session"] })
	body := <-request
	if len(body) != 1 || body["agent_id"] != "agent-support" {
		t.Fatalf("role session inherited unrelated workspace or model: %#v", body)
	}
	waitNative(t, a, func() bool { return a.current().Workspace == "/role-workspace" })
	if a.current().AgentID != "agent-support" {
		t.Fatal("identity lost")
	}
}
func TestNativeCoreBusinessAgentLifecycle(t *testing.T) {
	a, _, _, _ := nativeCoreFixture(t)
	a.openSettings("agents")
	waitNative(t, a, func() bool { return !a.Live.Loading["business-agents"] && !a.Live.Loading["knowledge-sources"] })
	a.editKnowledgeSource(nativeKnowledgeSource{Name: "团队手册", Path: t.TempDir(), Writable: true})
	a.saveKnowledgeSource()
	waitNative(t, a, func() bool { return !a.Settings.Business.SourceEditor && !a.Live.Loading["knowledge-sources"] })
	var src nativeKnowledgeSource
	for _, v := range a.knowledgeSources() {
		if v.Name == "团队手册" {
			src = v
		}
	}
	if src.ID == "" {
		t.Fatal("source not saved")
	}
	a.editBusinessAgent(nativeBusinessAgent{})
	a.Settings.Business.Agent.Name = "反馈助手"
	a.Settings.Business.Agent.Instructions = "处理客户反馈。按用户要求保存事实。"
	a.Settings.Business.Agent.Knowledge = []nativeKnowledgeBinding{{src.ID, "write"}}
	a.saveBusinessAgent()
	waitNative(t, a, func() bool { return !a.Settings.Business.AgentEditor && len(a.businessAgents()) == 1 })
	role := a.businessAgents()[0]
	a.startBusinessSession(role.ID)
	waitNative(t, a, func() bool { return a.current().RemoteID != "" && a.current().Workspace != "" })
	first := a.current().RemoteID
	a.current().Draft = "fixture_memory_save 请记住交付偏好"
	a.submitLive()
	waitNative(t, a, func() bool { return a.current().Run != nil && !a.current().Running && !a.current().Sending })
	tt := ui.NewTester(a.View, 994, 786)
	tt.Frame()
	click(t, tt, "修改或忘记")
	waitNative(t, a, func() bool { return !a.Live.Loading["agent-memories"] && !a.Live.Loading["business-agents"] })
	tt.Frame()
	if a.Settings.Business.MemoryAgentID != role.ID || a.Settings.Business.AppliedMemoryQuery != "交付偏好" || !tt.HasText("交付偏好") {
		t.Fatal("the original conversation should open the memory it saved")
	}
	a.closeSettings()
	a.startBusinessSession(role.ID)
	waitNative(t, a, func() bool {
		return a.current().RemoteID != "" && a.current().RemoteID != first && a.current().Workspace != ""
	})
	a.current().Draft = "fixture_memory_search 查询交付偏好"
	a.submitLive()
	waitNative(t, a, func() bool { return a.current().Run != nil && !a.current().Running && !a.current().Sending })
	if !strings.Contains(copyNativeConversation(a.current()), "PDF") {
		t.Fatal("memory was not recalled in a new conversation")
	}
	a.openSettings("memory-knowledge")
	a.Settings.Business.Tab = "memories"
	a.selectMemoryAgent(role.ID)
	waitNative(t, a, func() bool { return !a.Live.Loading["agent-memories"] })
	memories := businessDecode[[]nativeAgentMemory](object(a.Live.Data["agent-memories"])["memories"])
	if len(memories) != 1 || memories[0].SourceSession != first {
		t.Fatalf("missing memory provenance: %+v", memories)
	}
	a.editAgentMemory(memories[0])
	a.Settings.Business.Memory.Content = "改为 Markdown 交付"
	a.saveAgentMemory()
	waitNative(t, a, func() bool { return !a.Settings.Business.MemoryEditor && !a.Live.Loading["agent-memories"] })
	m := businessDecode[[]nativeAgentMemory](object(a.Live.Data["agent-memories"])["memories"])[0]
	if m.Content != "改为 Markdown 交付" {
		t.Fatal("correction missing")
	}
	a.prepareMemoryPublication(m)
	a.publishAgentMemory()
	waitNative(t, a, func() bool { return !a.Settings.Business.Publishing })
	matches, err := filepath.Glob(filepath.Join(src.Path, "*.md"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("publication: %v %v", matches, err)
	}
	var search map[string]any
	err = a.Live.Client.request(context.Background(), "GET", "/agents/"+role.ID+"/knowledge?q=Markdown", nil, &search)
	if err != nil || len(list(search["entries"])) != 1 {
		t.Fatalf("published knowledge not searchable: %v %#v", err, search)
	}
	a.deleteAgentMemory(m)
	a.Live.Confirm.Action()
	a.Live.Confirm = nil
	waitNative(t, a, func() bool { return !a.Live.Loading["business-save"] && !a.Live.Loading["agent-memories"] })
	if len(list(object(a.Live.Data["agent-memories"])["memories"])) != 0 {
		t.Fatal("delete not reflected")
	}
}

func TestBusinessKnowledgeBindingUsesReadableChoices(t *testing.T) {
	a := businessFixture(t)
	a.Settings.Open = true
	a.Settings.Tab = "agents"
	a.editBusinessAgent(a.businessAgents()[0])
	tt := ui.NewTester(a.View, 1240, 1000)
	click(t, tt, "模型、目录与资料")
	click(t, tt, "知识权限：团队操作手册")
	click(t, tt, "只读检索")
	bindings := a.Settings.Business.Agent.Knowledge
	if len(bindings) != 1 || bindings[0].Access != "read" {
		t.Fatalf("permission selection not applied: %+v", bindings)
	}
	click(t, tt, "工具与技能")
	if !tt.HasText("读取工作区文件") {
		t.Fatal("tool selection not revealed")
	}
	click(t, tt, "读取工作区文件")
	for _, name := range a.Settings.Business.Agent.Tools {
		if name == "read" {
			t.Fatal("tool selection not applied")
		}
	}
}

func TestEmbeddingUnsavedSecretGuard(t *testing.T) {
	a := businessFixture(t)
	a.Settings.Open = true
	a.Settings.Tab = "memory-knowledge"
	a.Settings.Business.Tab = "embedding"
	a.Settings.Business.Embedding.APIKey = "unsaved-secret"
	a.closeSettings()
	if a.Live.Confirm == nil || !a.Settings.Open {
		t.Fatal("closing did not protect the unsaved key")
	}
	a.Live.Confirm.Action()
	if a.Settings.Open || a.Settings.Business.Embedding.APIKey != "" {
		t.Fatal("discard did not clear the secret")
	}
}

func TestNewExpertKeepsSaveAndMemoryInView(t *testing.T) {
	for _, width := range []int{900, 994} {
		a := businessFixture(t)
		a.openSettings("agents")
		a.editBusinessAgent(nativeBusinessAgent{})
		tt := ui.NewTester(a.View, float32(width), 680)
		if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
			saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("expert-new-%d.png", width)))
		}
		button, ok := tt.Find("保存专家")
		if !ok || button.Y+button.H > 680 || !tt.HasText("启用独立记忆") || tt.HasText("停用此专家") || tt.HasText("工作目录（可选）") {
			t.Errorf("new expert form at %d: save=%+v", width, button)
		}
		form := &a.Settings.Business.Agent
		form.Name, form.Instructions = "会议助手", "只整理用户提供的会议记录。"
		touch()
		tt.Frame()
		click(t, tt, "模型、目录与资料")
		if !tt.HasText("工作目录（可选）") {
			t.Fatal("advanced fields inaccessible")
		}
		form.Workspace = "/demo/周会"
		click(t, tt, "模型、目录与资料")
		if form.Name != "会议助手" || form.Workspace != "/demo/周会" || !a.settingsFormDirty() {
			t.Fatal("collapsing the form lost unsaved fields")
		}
	}
}

func TestMemoryEntryFromOriginalConversation(t *testing.T) {
	a := businessFixture(t)
	c := a.current()
	c.AgentID, c.Application, c.Draft = desktopStewardID, "business", "还有一件事"
	c.Messages = []*message{
		{User: true, Text: "以后开发用 Codex"},
		{Kind: "tool", Tool: "memory_save", Status: "完成", Result: `{"id":"m1","agent_id":"agent-steward","scope":"agent","key":"委派偏好","version":2}`},
		{Text: "好的，已保存。"},
	}
	tt := ui.NewTester(a.View, 994, 786)
	if !tt.HasText("管家已记住 · 委派偏好") {
		t.Fatalf("memory change buried in execution steps: %v", tt.Texts())
	}
	click(t, tt, "修改或忘记")
	b := &a.Settings.Business
	if a.Settings.Tab != "memory-knowledge" || b.Tab != "memories" || b.MemoryAgentID != desktopStewardID || b.AppliedMemoryQuery != "委派偏好" || c.Draft != "还有一件事" {
		t.Fatal("wrong memory owner or lost draft")
	}
}

func TestMemoryNoticeChecksSuccessfulSaveAndOwner(t *testing.T) {
	a := businessFixture(t)
	c := a.current()
	c.AgentID = "agent-support"
	c.Messages = []*message{
		{User: true, Text: "修改记忆"},
		{Kind: "tool", Tool: "memory_save", Status: "失败", Result: `{"id":"1","agent_id":"agent-support","key":"失败记录"}`},
		{Kind: "tool", Tool: "memory_save", Status: "完成", Result: `{"id":"2","agent_id":"agent-review","key":"其他专家"}`},
		{Text: "收到。"},
	}
	tt := ui.NewTester(a.View, 994, 786)
	if tt.HasText("修改或忘记") {
		t.Fatal("failed or foreign records must not be actionable")
	}
}

func TestMemoryProfileCorrectionUsesOriginalRevision(t *testing.T) {
	a := businessFixture(t)
	body := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/profile" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPut {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			body <- payload
			fmt.Fprintln(w, `{"status":"ok"}`)
			return
		}
		fmt.Fprintln(w, `{"total_facts":1,"categories":[{"name":"general","label":"通用","facts":[{"key":"语言","value":"保留术语","updated":"2026-01-01T00:00:01Z"}]}]}`)
	}))
	defer server.Close()
	l := a.Live
	l.Client, _ = newBackendClient(server.URL, "")
	a.Settings.Open, a.Settings.Tab, a.Settings.Business.Tab = true, "memory-knowledge", "profile"
	l.Data["profile"] = map[string]any{"total_facts": 1, "categories": []any{map[string]any{"name": "general", "label": "通用", "facts": []any{map[string]any{"key": "语言", "value": "中文", "updated": "2026-01-01T00:00:00Z"}}}}}
	tt := ui.NewTester(a.View, 994, 786)
	click(t, tt, "修正记忆：语言")
	click(t, tt, "修正内容")
	tt.Type("保留术语")
	tt.Frame()
	click(t, tt, "保存修正")
	waitNative(t, a, func() bool { return !l.Loading["profile-edit"] && !l.Loading["profile"] })
	select {
	case v := <-body:
		if v["key"] != "语言" || v["updated"] != "2026-01-01T00:00:00Z" || v["category"] != "general" || !strings.Contains(str(v["value"]), "保留术语") {
			t.Fatal("wrong revision", v)
		}
	default:
		t.Fatal("no correction submitted", l.Error)
	}
	tt.Frame()
	if !tt.HasText("保留术语") || tt.HasText("修正内容") {
		t.Fatalf("stale profile view: %v", tt.Texts())
	}
}

func TestMemoryListRefreshesCorrectionsAndDeletion(t *testing.T) {
	a := businessFixture(t)
	s := &a.Settings.Business
	a.Settings.Open, a.Settings.Tab, s.Tab, s.MemoryAgentID = true, "memory-knowledge", "memories", "agent-support"
	tt := ui.NewTester(a.View, 994, 786)
	if !tt.HasText("交付偏好") {
		t.Fatal("missing initial memory")
	}
	l := a.Live
	refresh := func(rows []nativeAgentMemory) {
		l.Versions["agent-memories"]++
		l.Data["agent-memories"] = map[string]any{"memories": rows}
		touch()
		tt.Frame()
	}
	refresh([]nativeAgentMemory{{ID: "memory-one", Key: "交付偏好", Content: "改为 Markdown 交付", Version: 2}})
	if !tt.HasText("改为 Markdown 交付") || tt.HasText("项目联系窗口") {
		t.Fatal("same-owner refresh left stale records visible")
	}
	refresh(nil)
	if tt.HasText("交付偏好") || !tt.HasText("还没有匹配的记忆") {
		t.Fatal("deleted memory still shown")
	}
}

func TestMemoryOwnerSwitchDoesNotShowPreviousOwner(t *testing.T) {
	a := businessFixture(t)
	s := &a.Settings.Business
	l := a.Live
	l.Data["business-agents"] = map[string]any{"agents": []nativeBusinessAgent{{ID: "agent-support", Name: "客户反馈助手", MemoryEnabled: true}, {ID: desktopStewardID, Name: "个人管家", MemoryEnabled: true}}}
	a.Settings.Open, a.Settings.Tab, s.Tab, s.MemoryAgentID = true, "memory-knowledge", "memories", "agent-support"
	s.MemoryQuery, s.AppliedMemoryQuery = "偏好", "偏好"
	tt := ui.NewTester(a.View, 994, 786)
	if !tt.HasText("交付偏好") {
		t.Fatal("no fixture memory")
	}
	click(t, tt, "个人管家记忆")
	if tt.HasText("交付偏好") || s.MemoryAgentID != desktopStewardID || s.AppliedMemoryQuery != "" || s.MemoryQuery != "" {
		t.Fatal("previous owner persisted after switching")
	}
	click(t, tt, "专家记忆")
	if s.MemoryAgentID != "agent-support" || tt.HasText("管理委派偏好") {
		t.Fatal("steward must not be the default custom expert")
	}
}
