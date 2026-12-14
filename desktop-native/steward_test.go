package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStewardAttentionUpdatesAfterRefresh(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	a.Live.Data["steward-attention"] = nativeWorkPage{}
	tt := ui.NewTester(a.stewardAttentionStrip, 800, 400)
	tt.Frame()
	if tt.HasText("待你拍板（1 项）") {
		t.Fatal("empty attention list was shown")
	}
	a.Live.Data["steward-attention"] = nativeWorkPage{Items: []nativeWorkItem{{ID: "one", Title: "需要审批", Attention: "approval"}}}
	touch()
	tt.Frame()
	if !tt.HasText("待你拍板（1 项）") || !tt.HasText("需要审批") {
		t.Fatal("loaded attention item was not shown")
	}
	a.Live.Data["steward-attention"] = nativeWorkPage{Items: []nativeWorkItem{{ID: "two", Title: "需要验收", Attention: "waiting_review"}}}
	touch()
	tt.Frame()
	if tt.HasText("需要审批") || !tt.HasText("需要验收") {
		t.Fatal("refreshed attention item was not replaced")
	}
}

func TestStewardNewSessionShowsNoticeWithoutRequestOrDraftLoss(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); http.Error(w, "unexpected", 500) }))
	defer srv.Close()
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	s := a.current()
	s.AgentID, s.Application, s.Workspace, s.RemoteID, s.Draft = desktopStewardID, "business", "/steward", "steward-1", "未发送的草稿"
	for _, action := range []func(){func() { a.createLiveSession("") }, func() { a.createLiveSessionIn("", s.Workspace, "business") }} {
		action()
		if requests.Load() != 0 || a.current() != s || s.Draft != "未发送的草稿" || a.Live.Error != "" || !strings.Contains(a.Live.Notice, "管家使用同一个会话") {
			t.Fatalf("unexpected state: requests=%d notice=%q error=%q", requests.Load(), a.Live.Notice, a.Live.Error)
		}
	}
}

func TestStewardCanCreateExplicitCodingSession(t *testing.T) {
	bodies := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/sessions" && r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies <- body
			fmt.Fprint(w, `{"id":"coding-new"}`)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	s := a.current()
	s.AgentID, s.Application, s.RemoteID, s.Draft = desktopStewardID, "business", "steward-1", "管家草稿"
	a.createLiveSessionIn("", "/project", "")
	waitNative(t, a, func() bool { return a.current().RemoteID == "coding-new" })
	body := <-bodies
	if body["agent_id"] != nil || body["cwd"] != "/project" || s.Draft != "管家草稿" {
		t.Fatalf("unexpected request or draft: %#v %q", body, s.Draft)
	}
}

func TestStewardReusesConversationAndPreservesUnsentDraft(t *testing.T) {
	var creates atomic.Int32
	bodies := make(chan map[string]any, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/agents/steward/session" && r.Method == "POST":
			fmt.Fprint(w, `{"session_id":"steward-1","created":false}`)
		case r.URL.Path == "/sessions" && r.Method == "POST":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies <- body
			n := creates.Add(1)
			fmt.Fprintf(w, `{"id":"new-%d"}`, n)
		case strings.HasSuffix(r.URL.Path, "/info"):
			if strings.Contains(r.URL.Path, "steward-1") {
				fmt.Fprint(w, `{"workspace":"/steward","agent_id":"agent-steward"}`)
			} else {
				fmt.Fprint(w, `{"workspace":"/workspace"}`)
			}
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	a.current().Draft = "给编程 Agent 的未发送需求"
	a.openSteward()
	waitNative(t, a, func() bool {
		return a.current().RemoteID == "steward-1" && !a.Live.Loading["steward"] && !a.Live.Loading["create-session"]
	})
	// 原对话的草稿先落为一个真实会话，不会被带给管家。
	first := <-bodies
	if first["agent_id"] != nil {
		t.Fatalf("wrong identity: %#v", first)
	}
	var original *session
	for _, s := range a.Sessions {
		if s.RemoteID == "new-1" {
			original = s
		}
	}
	if original == nil || original.Draft != "给编程 Agent 的未发送需求" || a.current().Draft != "" {
		t.Fatal("draft lost or carried into steward")
	}
	// Populate the server-owned identity as the real /info endpoint does.
	a.current().AgentID = "agent-steward"
	a.current().Draft = "管家自己的草稿"
	a.selectSession(original.ID)
	a.openSteward()
	waitNative(t, a, func() bool { return a.current().RemoteID == "steward-1" && !a.Live.Loading["steward"] })
	if creates.Load() != 1 || a.current().Draft != "管家自己的草稿" || original.Draft == "" {
		t.Fatal("reopening did not reuse the steward conversation")
	}
	a.selectSession(original.ID)
	a.openStewardDraft("调研摘录")
	waitNative(t, a, func() bool { return a.current().RemoteID == "steward-1" && !a.Live.Loading["steward"] })
	if a.current().Draft != "管家自己的草稿\n\n调研摘录" || a.current().Sending || original.Draft != "给编程 Agent 的未发送需求" {
		t.Fatal("research handoff changed the original draft or sent a message")
	}
}

func TestStewardLinksNavigateToArchivedSessionAndRejectInvalidURLs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/sessions" {
			fmt.Fprint(w, `[{"id":"original","title":"原报告","workspace":"/reports","archived":true,"agent_id":"agent-reports"}]`)
		} else {
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	origin := a.current()
	origin.RemoteID, origin.Draft = "steward-conversation", "保留问题"
	for _, href := range []string{"easyagent://session/../other", "easyagent://session/%2Fetc", "easyagent://session/original?prompt=execute", "easyagent://session/original?entry=a&entry=b", "easyagent://session/original?q=%00", "easyagent://remote-host/original", "easyagent://user@session/original", "easyagent://agent/name?tools=bash"} {
		if !a.openAgentLink(href) || a.Live.Error == "" || a.Live.Loading["navigate-session"] {
			t.Fatalf("accepted invalid navigation: %s", href)
		}
		a.Live.Error = ""
	}
	if a.openAgentLink("https://example.com") {
		t.Fatal("handled an external link as internal")
	}
	a.openAgentLink("easyagent://session/original?entry=old-message&q=report")
	waitNative(t, a, func() bool { return a.current().RemoteID == "original" })
	if !a.Archived || origin.Draft != "保留问题" || a.Live.SessionSearch.TargetQuery != "report" {
		t.Fatal("navigation lost archive, query or draft")
	}
	current := a.current()
	a.openAgentLink("easyagent://session/deleted")
	waitNative(t, a, func() bool { return !a.Live.Loading["navigate-session"] && a.Live.Error != "" })
	if a.current() != current {
		t.Fatal("missing session created a new conversation")
	}
	// Actual Markdown renderer routes the task link internally, without opening
	// an external URL or scheduling a model request.
	var document markdownDocument
	tt := ui.NewTester(func() {
		a.renderSessionMarkdown(&document, "[查看任务](easyagent://work)", a.current(), "", false)
	}, 600, 200)
	if document.options.OnLink == nil {
		t.Fatal("missing session link handler")
	}
	document.options.OnLink("easyagent://work")
	if !a.Live.Work.Open || len(tt.OpenedURLs()) != 0 {
		t.Fatal("internal link did not open the native inbox")
	}
}

func TestNativeCoreStewardEntryAndRevocation(t *testing.T) {
	a, _, _, calls := nativeCoreFixture(t)
	defer func() {
		if !t.Failed() {
			return
		}
		t.Logf("resource errors: %#v; active=%s agent=%s", a.Live.ResourceErrors, a.current().RemoteID, a.current().AgentID)
	}()
	a.current().Draft = "保留原编程草稿"
	a.openSteward()
	waitNative(t, a, func() bool {
		return a.current().AgentID == "agent-steward" && a.current().RemoteID != "" && a.current().Workspace != ""
	})
	id := a.current().RemoteID
	a.current().Draft = "管家草稿"
	a.openSteward()
	waitNative(t, a, func() bool {
		return !a.Live.Loading["steward"] && !a.Live.Loading["create-session"]
	})
	if a.current().RemoteID != id || a.current().Draft != "管家草稿" || calls.Load() != 0 {
		t.Fatal("entry did not reuse state or sent a prompt")
	}
	var original *session
	for _, s := range a.Sessions {
		if s.Draft == "保留原编程草稿" {
			original = s
		}
	}
	if original == nil {
		t.Fatal("original draft disappeared")
	}
	if err := a.Live.Client.request(a.Live.hostCtx, "POST", "/work", map[string]any{"session_id": original.RemoteID, "title": "演示材料"}, nil); err != nil {
		t.Fatal(err)
	}
	a.current().Draft = "fixture_host_work"
	a.submitLive()
	waitNative(t, a, func() bool { return a.current().Run != nil && !a.current().Running && !a.current().Sending })
	found := false
	for _, m := range a.current().Messages {
		if m.Tool == "host_work_search" && strings.Contains(m.Result, "演示材料") && strings.Contains(m.Result, "easyagent://session/"+original.RemoteID) {
			found = true
		}
	}
	if !found {
		t.Fatal("steward did not read the host work catalog through the model tool loop")
	}
	var definition nativeBusinessAgent
	if err := a.Live.Client.request(a.Live.hostCtx, "GET", "/agents/agent-steward", nil, &definition); err != nil {
		t.Fatal(err)
	}
	definition.Disabled = true
	if err := a.Live.Client.request(a.Live.hostCtx, "PUT", "/agents/agent-steward", definition, nil); err != nil {
		t.Fatal(err)
	}
	a.openSteward()
	waitNative(t, a, func() bool { return !a.Live.Loading["steward"] && a.Live.ResourceErrors["steward"] != "" })
	var reopened nativeBusinessAgent
	if err := a.Live.Client.request(a.Live.hostCtx, "GET", "/agents/agent-steward", nil, &reopened); err != nil {
		t.Fatal(err)
	}
	if !reopened.Disabled || reopened.Version != definition.Version+1 {
		t.Fatal("opening reset the disabled agent")
	}
}

func TestPhoneStewardGuardsUnsavedSettingsAndOffline(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Settings.Open = true
	a.Settings.Tab = "hooks"
	a.editHook(-1)
	a.Settings.HookCommand = "/test/check"
	a.Live.Connected = true
	a.openPhoneSteward()
	if a.Live.Confirm == nil || !a.Settings.Open || !a.Settings.HookFormOpen {
		t.Fatal("unsaved settings should remain open until confirmed")
	}
	a.Live.Confirm = nil
	a.Live.Connected = false
	a.openPhoneSteward()
	if !a.Settings.Open || a.Live.Error == "" {
		t.Fatal("offline entry must preserve settings and explain the connection")
	}
}

func TestNativeCoreStewardTaskCardRevision(t *testing.T) {
	a, _, _, _ := nativeCoreFixture(t)
	var expert nativeBusinessAgent
	if err := a.Live.Client.request(a.Live.hostCtx, "POST", "/agents", map[string]any{"name": "文档专家", "instructions": "负责改稿"}, &expert); err != nil {
		t.Fatal(err)
	}
	a.openSteward()
	waitNative(t, a, func() bool { return a.current().AgentID == desktopStewardID && a.current().RemoteID != "" })
	parent := a.current()
	t.Setenv("EASYAGENT_FIXTURE_DOC_EXPERT", expert.ID)
	parent.Draft = "请文档专家帮我改一下活动稿的开头。"
	a.submitLive()
	var id string
	waitNative(t, a, func() bool {
		for _, m := range parent.Messages {
			if id = stewardTaskID(m); id != "" {
				return true
			}
		}
		return false
	})
	key := "steward-task/" + id
	waitNative(t, a, func() bool { return strings.Contains(str(object(a.Live.Data[key])["reply"]), "已核对首段") })
	waitNative(t, a, func() bool { return strings.Contains(a.reviewText(parent), "收到 1/1 份文字回复") })
	parent.Draft = "改完后帮我整理成一段群公告。"
	tt := ui.NewTester(a.View, 1240, 820)
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "steward-chat.png"))
	}
	click(t, tt, "补充要求")
	parent.TaskRevisions[id].Draft = "缩短第二段"
	touch()
	tt.Frame()
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "steward-chat-edit.png"))
	}
	click(t, tt, "发送到原会话")
	waitNative(t, a, func() bool { return !parent.TaskRevisions[id].Open })
	var snapshot envelope
	waitNative(t, a, func() bool {
		err := a.Live.Client.request(a.Live.hostCtx, "GET", sessionPath(id)+"/run", nil, &snapshot)
		return err == nil && snapshot.Run != nil && snapshot.Run.Prompt == "缩短第二段" && snapshot.Run.State == "completed"
	})
	waitNative(t, a, func() bool { return strings.Contains(str(object(a.Live.Data[key])["reply"]), "第二段已精简") })
	var sessions []struct {
		ID     string
		Parent string `json:"parent_session_id"`
	}
	if err := a.Live.Client.request(a.Live.hostCtx, "GET", "/sessions", nil, &sessions); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, child := range sessions {
		if child.ID == id && child.Parent == parent.RemoteID {
			found = true
		}
	}
	if !found {
		t.Fatal("expert session lost its steward parent")
	}
	if a.current() != parent || parent.Draft != "改完后帮我整理成一段群公告。" {
		t.Fatal("revision changed steward session or draft")
	}
	parent.Draft = "让刚才的专家补上报名日期。"
	a.submitLive()
	waitNative(t, a, func() bool {
		for _, m := range parent.Messages {
			if m.Tool == "host_session_send" && m.Status == "完成" && str(m.Details["session_id"]) == id {
				return true
			}
		}
		return false
	})
	waitNative(t, a, func() bool {
		var run envelope
		err := a.Live.Client.request(a.Live.hostCtx, "GET", sessionPath(id)+"/run", nil, &run)
		return err == nil && run.Run != nil && run.Run.Prompt == "补上报名日期" && run.Run.State == "completed"
	})
}

func TestStewardDelegationTreeAndNotifications(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	parent := a.current()
	parent.RemoteID, parent.AgentID, parent.Workspace = "home", desktopStewardID, "/parent"
	child := &session{ID: 99, RemoteID: "docs", ParentSessionID: "home", Title: "校对文案", Workspace: "/docs"}
	a.Sessions = []*session{child, parent}
	tree := a.sidebarProjects()
	if len(tree.groups) != 1 || len(tree.children["home"]) != 1 {
		t.Fatal("expected a single tree across workspaces")
	}
	a.observeTaskRun(child, "old", "completed")
	if child.Unread != 0 {
		t.Fatal("notified historical result")
	}
	a.Live.TaskIndexReady = true
	a.observeTaskRun(child, "new", "running")
	a.observeTaskRun(child, "new", "completed")
	a.observeTaskRun(child, "new", "completed")
	if child.Unread != 1 || !strings.Contains(a.Live.Notice, "校对文案") {
		t.Fatal("missing or duplicate completion notice")
	}
	child.Pinned = true
	tree = a.sidebarProjects()
	if len(tree.groups) != 2 || len(tree.children["home"]) != 0 {
		t.Fatal("pinned task hidden or duplicated")
	}
}

func TestStewardSummaryAndNextStep(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Connected = true
	s := a.current()
	s.AgentID = desktopStewardID
	task := func(id string) *message {
		return &message{Kind: "tool", Tool: "host_session_create", Status: "完成", Args: map[string]any{"title": id}, Details: map[string]any{"session_id": id}}
	}
	s.Messages = []*message{task("older"), {User: true, Text: "安排两位专家核对"}, task("one"), task("two"), {Text: "已经派单。\n下一步：检查排期｜整理成稿"}}
	a.Live.Data["steward-task/one"] = map[string]any{"state": "completed", "reply": "周五发布"}
	a.Live.Data["steward-task/two"] = map[string]any{"state": "running"}
	tt := ui.NewTester(func() { a.stewardNextSteps(s) }, 760, 240)
	tt.Frame()
	if tt.HasText("汇总专家回复") {
		t.Fatal("offered incomplete report")
	}
	a.Live.Data["steward-task/two"] = map[string]any{"state": "completed", "reply": "周六发布"}
	touch()
	tt.Frame()
	click(t, tt, "汇总专家回复")
	if !strings.Contains(s.Draft, "周五发布") || !strings.Contains(s.Draft, "周六发布") || strings.Contains(s.Draft, "older") {
		t.Fatalf("wrong batch: %s", s.Draft)
	}
	s.Draft = ""
	touch()
	tt.Frame()
	click(t, tt, "检查排期")
	if s.Draft != "检查排期" || s.Sending {
		t.Fatal("suggestion should populate an editable draft")
	}
	if suggestedReplies("正文\n下一步：/clear") != nil {
		t.Fatal("slash command suggested")
	}
}

func TestStewardOverviewAndDraft(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	c := a.current()
	c.AgentID = desktopStewardID
	c.Messages = nil
	a.Live.Data["steward-attention"] = nativeWorkPage{}
	a.Live.Data[overviewKey] = nativeWorkPage{Items: []nativeWorkItem{{ID: "one", Title: "检查活动排期", RunState: "running", Progress: "正在分析任务"}}}
	tt := ui.NewTester(a.View, 1240, 820)
	tt.Frame()
	if !tt.HasText("检查活动排期") || !tt.HasText("执行中") {
		t.Fatal("missing work overview")
	}
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "steward-home.png"))
	}
	click(t, tt, "分给专家")
	if !strings.Contains(c.Draft, "专家特长") {
		t.Fatal(c.Draft)
	}
}
