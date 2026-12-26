package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/gorilla/websocket"
)

func externalPreview(t *testing.T) (*preview, <-chan map[string]any) {
	t.Helper()
	a := alignmentPreview(t)
	sent := make(chan map[string]any, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sessions" && r.Method == "POST" {
			_, _ = w.Write([]byte(`{"id":"created"}`))
			return
		}
		if r.Method == "GET" && r.URL.Path != "/ws" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if r.URL.Path != "/ws" {
			http.Error(w, "unexpected synchronous run", 400)
			return
		}
		var up websocket.Upgrader
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for {
			var msg map[string]any
			if ws.ReadJSON(&msg) != nil {
				return
			}
			sent <- msg
		}
	}))
	t.Cleanup(srv.Close)
	b, _ := newBackendClient(srv.URL, "")
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	b.ws = ws
	t.Cleanup(b.closeSocket)
	a.Live.Client = b
	a.Live.Connected = true
	return a, sent
}

func TestExternalPromptUsesRunProtocol(t *testing.T) {
	a, sent := externalPreview(t)
	s := a.current()
	s.ExternalAgent = "codex"
	s.Draft = "hello"
	s.Messages = nil
	var request string
	for i := 0; i < 2; i++ {
		a.submitLive()
		if s.Draft != "hello" || s.Running || !s.Sending || s.PendingRequest == "" {
			t.Fatal("must preserve draft and wait for server acceptance")
		}
		select {
		case msg := <-sent:
			if msg["type"] != "external_prompt" || msg["external_agent"] != "codex" || msg["session_id"] != s.RemoteID || msg["request_id"] != s.PendingRequest || msg["prompt"] != "hello" {
				t.Fatalf("wrong frame: %v", msg)
			}
			if i > 0 && request != s.PendingRequest {
				t.Fatal("lost request identity on retry")
			}
			request = s.PendingRequest
		case <-time.After(2 * time.Second):
			t.Fatal("missing external_prompt")
		}
		s.Sending = false // Simulate an acknowledgement timeout.
	}
	a.receive(envelope{Type: "accepted", RequestID: request, SessionID: s.RemoteID, RunID: "run", State: "running", Prompt: "hello"})
	if s.Draft != "" || !s.Running || s.runID() != "run" {
		t.Fatal("missing cancellable run")
	}
	s.Draft = "second"
	a.submitLive()
	if s.Draft != "second" || s.Sending || s.PendingRequest != "" {
		t.Fatal("overlapping invocation")
	}
}

func TestExternalRunSnapshotRestoresAgent(t *testing.T) {
	s := &session{}
	s.reduce(envelope{Type: "snapshot", Run: &runInfo{ID: "run", State: "running", Inputs: map[string]any{"external_agent": "codex"}}})
	if !s.Running || s.ExternalAgent != "codex" {
		t.Fatal("lost external agent on reconnect")
	}
}

func TestExternalUnsupportedInputsStayInDraft(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	s := a.current()
	s.ExternalAgent = "codex"
	s.Draft = "check"
	s.FileReferences = []fileReference{{Path: "demo.txt"}}
	a.submitLive()
	if s.Draft != "check" || s.Sending || a.Live.Error == "" {
		t.Fatal("file reference silently dropped")
	}
}

func TestExternalCreatesDurableSessionBeforeFirstSend(t *testing.T) {
	a, sent := externalPreview(t)
	origin := a.current()
	origin.Draft = "hello"
	origin.RemoteID = ""
	origin.Messages = nil
	a.startExternalAgentChat("codex")
	a.submitLive()
	timeout := time.After(4 * time.Second)
	for {
		select {
		case r := <-a.Live.results:
			if r.epoch == a.Live.epoch {
				r.apply()
			}
		case frame := <-sent:
			if frame["type"] == "subscribe" {
				continue
			}
			if frame["type"] != "external_prompt" || frame["external_agent"] != "codex" || frame["session_id"] != "created" || a.current().ExternalAgent != "codex" {
				t.Fatalf("first send used wrong session or executor: %v", frame)
			}
			return
		case <-timeout:
			t.Fatalf("missing first send: %s", a.Live.Error)
		}
	}
}

func TestExternalSelectionDoesNotChangePreviousSession(t *testing.T) {
	a, _ := externalPreview(t)
	old := a.current()
	a.startExternalAgentChat("claude")
	timeout := time.After(4 * time.Second)
	for a.current() == old {
		select {
		case r := <-a.Live.results:
			if r.epoch == a.Live.epoch {
				r.apply()
			}
		case <-timeout:
			t.Fatalf("no new session: %s", a.Live.Error)
		}
	}
	if old.ExternalAgent != "" || a.current().ExternalAgent != "claude" || a.current().RemoteID != "created" {
		t.Fatal("agent selection applied to wrong session")
	}
}

func TestExternalReplayAcknowledgesOnlySameDraft(t *testing.T) {
	for _, draft := range []string{"hello", "edited"} {
		a := alignmentPreview(t)
		s := a.current()
		s.SentDraft, s.Draft, s.PendingRequest = "hello", draft, "req"
		s.Sending = true
		a.receive(envelope{Type: "replay", SessionID: s.RemoteID, Run: &runInfo{ID: "run", RequestID: "req", State: "running", Inputs: map[string]any{"external_agent": "codex"}}})
		if s.PendingRequest != "" || s.Sending || s.ExternalAgent != "codex" || draft == "hello" && s.Draft != "" || draft == "edited" && s.Draft != draft {
			t.Fatalf("failed to reconcile %v on replay", draft)
		}
	}
}

func TestExternalProgressRendersOnceAfterReconnect(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	start := json.RawMessage(`{"type":"tool_start","tool_name":"Claude Code","tool_call_id":"ext-1","tool_args":{"description":"读取文件 · 简报.md"}}`)
	snapshot := envelope{Type: "snapshot", SessionID: s.RemoteID, Seq: 3, Run: &runInfo{ID: "run", State: "running", Prompt: "阅读简报", Inputs: map[string]any{"external_agent": "claude"}}, Events: []json.RawMessage{start}}
	a.receive(snapshot)
	a.receive(snapshot)
	if len(s.Messages) != 2 || s.Messages[1].Status != "执行中" {
		t.Fatal("snapshot lost or duplicated step")
	}
	view := ui.NewTester(a.View, 1240, 820)
	if !view.HasText("读取文件 · 简报.md") {
		t.Fatal("live external step not visible in conversation")
	}
	snapshot.Run.State = "completed"
	snapshot.Seq = 6
	snapshot.Events = append(snapshot.Events,
		json.RawMessage(`{"type":"tool_end","tool_name":"Claude Code","tool_call_id":"ext-1","tool_result":"已完成"}`),
		json.RawMessage(`{"type":"text_delta","text_delta":"简报整理完成"}`),
		json.RawMessage(`{"type":"done","final_message":{"text":"简报整理完成"}}`))
	a.receive(snapshot)
	if s.Running || len(s.Messages) != 3 || s.Messages[1].Status != "完成" || s.Messages[2].Text != "简报整理完成" {
		t.Fatal("missing or duplicated final answer")
	}
}

func TestExternalPermissionShowsWhoControlsWrites(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	s.ExternalAgent = "codex"
	s.AccessMode = "full"
	tt := ui.NewTester(a.View, 1240, 820)
	if !tt.HasText("外部权限") || tt.HasText("完全权限") {
		t.Fatal("ordinary tool permissions shown for external CLI")
	}
	click(t, tt, "外部权限")
	if !tt.HasText("外部 Agent 权限") || tt.HasText("每次询问") {
		t.Fatal("external permission explanation missing")
	}
	s.ExternalAgent = ""
	if a.livePermission() != "完全权限" {
		t.Fatal("ordinary permission mode was lost")
	}
}

func TestExternalDeliveriesAndFinalReconciliation(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	snap := envelope{SessionID: s.RemoteID, Type: "snapshot", Run: &runInfo{ID: "r", State: "completed", Prompt: "写报告", Inputs: map[string]any{"external_agent": "codex"}, Deliveries: []map[string]any{{"path": "报告.md", "kind": "created", "size": float64(15)}}}, Events: []json.RawMessage{
		json.RawMessage(`{"type":"text_delta","text_delta":"草稿"}`),
		json.RawMessage(`{"type":"done","final_message":{"text":"请查看报告"}}`),
	}}
	a.receive(snap)
	a.receive(snap)
	if len(s.Messages) != 3 || s.Messages[1].Kind != "file" || s.Messages[2].Text != "请查看报告" {
		t.Fatalf("wrong final order or duplicated reply: %+v", s.Messages)
	}
	tt := ui.NewTester(a.View, 1240, 820)
	for _, label := range []string{"报告.md", "预览文本", "打开文件", "另存到本机…"} {
		if !tt.HasText(label) {
			t.Errorf("missing delivery action %s", label)
		}
	}
}

func TestStewardToolbarOpensPreferencesWithoutLosingDraft(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	s.AgentID, s.Title, s.Draft = desktopStewardID, "个人管家", "尚未发送"
	tt := ui.NewTester(a.View, 900, 680)
	tt.Frame()
	click(t, tt, "个人管家设置")
	if !a.Settings.Open || a.Settings.Tab != "steward" || s.Draft != "尚未发送" {
		t.Fatal("the steward badge should open the user's delegation preferences and keep the draft")
	}
}

func TestExternalApprovalKeepsUnfamiliarDetailsVisible(t *testing.T) {
	details := map[string]any{"cwd": "/demo", "command": "preview", "extra": map[string]any{"target": "other-folder"}}
	text := externalApprovalText(details)
	for _, want := range []string{"/demo", "preview", "other-folder"} {
		if !strings.Contains(text, want) {
			t.Errorf("approval omitted %q from %q", want, text)
		}
	}
}

func TestStewardHandoffShowsDestinationAndEntireTask(t *testing.T) {
	for _, tool := range []string{"host_session_create", "host_session_send"} {
		t.Run(tool, func(t *testing.T) {
			a := alignmentPreview(t)
			a.Live.Connected = true
			s := a.current()
			s.Title, s.AgentID, s.Project, s.Workspace, s.Model = "个人管家", desktopStewardID, "周会资料", "/demo/周会资料", "GPT-5"
			s.Messages = nil
			prompt := "把周会记录整理成行动清单，列出负责人和日期。\n小林周五确认场地，摄影还没人接。"
			if tool == "host_session_send" {
				prompt = strings.Repeat("请核对负责人和日期。\n", 60) + "最后一项单列。"
			}
			c := confirmation{ID: "one", ToolCallID: "delegate_1", ToolName: tool, Description: "将本次任务交给 Codex？", Args: map[string]any{"任务": prompt, "工作目录": s.Workspace}}
			snap := envelope{SessionID: s.RemoteID, Type: "snapshot", Run: &runInfo{ID: "parent", State: "waiting_confirmation", Prompt: "这次用 Codex，把周会记录整理成行动清单。"}, Confirmations: []confirmation{c}}
			a.receive(snap)
			tt := ui.NewTester(a.View, 900, 680)
			tt.Frame()
			if !tt.HasText("等待审批") || tt.HasText("正在生成") || tt.HasText("正在工作") {
				t.Error("a pending decision must not look like ongoing generation")
			}
			if !tt.HasText(c.Description) || !tt.HasText(s.Workspace) || !tt.HasText(prompt) || tt.HasText(tool) || tt.HasText("拒绝原因") {
				t.Error("expected a readable one-time handoff with full text")
			}
			for _, label := range []string{"工作目录", "允许一次", "拒绝"} {
				b, ok := tt.Find(label)
				if !ok || b.Y < 0 || b.Y+b.H > 680 || b.X+b.W > 900 {
					t.Errorf("%s offscreen: %+v", label, b)
				}
			}
			if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" && tool == "host_session_create" {
				saveSnapshot(t, tt, filepath.Join(dir, "steward-confirm.png"))
			}
			a.receive(envelope{SessionID: s.RemoteID, Type: "confirmed", RunID: "parent", ConfirmationID: "one"})
			touch()
			tt.Frame()
			if tt.HasText("等待审批") || tt.HasText(c.Description) || !tt.HasText("正在生成") {
				t.Error("generation should resume after the last approval")
			}
			snap.Events = []json.RawMessage{json.RawMessage(`{"type":"text_delta","text_delta":"已整理请求。"}`)}
			a.receive(snap)
			touch()
			tt.Frame()
			if tt.HasText("正在工作") || !tt.HasText("已整理请求。") {
				t.Error("preserve real progress while waiting for approval")
			}
		})
	}
}

func TestExternalNativeCardsAndRules(t *testing.T) {
	for _, scene := range []string{"approval", "delivery", "preference"} {
		t.Run(scene, func(t *testing.T) {
			a := alignmentPreview(t)
			a.Live.Connected = true
			s := a.current()
			s.Title = "周会行动清单"
			s.Messages = nil
			s.Project = "周会资料"
			s.Workspace = "/demo/周会资料"
			run := &runInfo{ID: "r1", State: "waiting_confirmation", Prompt: "把会议记录整理成行动清单，标明负责人和截止时间。", Inputs: map[string]any{"external_agent": "claude"}}
			snap := envelope{SessionID: s.RemoteID, Type: "snapshot", Run: run, Events: []json.RawMessage{json.RawMessage(`{"type":"tool_start","tool_call_id":"r","tool_name":"Claude Code","tool_args":{"description":"读取文件 · 周会记录.md"}}`), json.RawMessage(`{"type":"tool_end","tool_call_id":"r","tool_name":"Claude Code","tool_result":"已完成"}`)}}
			expected := "工具需要你的批准"
			switch scene {
			case "approval":
				snap.Confirmations = []confirmation{{ID: "c", ToolName: "external_claude", Description: "Claude Code 请求写入文件", Args: map[string]any{"file_path": "行动清单.md", "cwd": s.Workspace}}}
				a.receive(snap)
			case "delivery":
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					report := "周会行动清单\n\n1. 周四 · 小林确认场地\n2. 周五 · 小周发出邀请函\n3. 周五 · 小陈发布报名表"
					switch r.URL.Path {
					case "/workspace/download", "/workspace/read-file":
						if r.URL.Query().Get("session_id") != s.RemoteID || r.URL.Query().Get("path") != "行动清单.md" {
							w.WriteHeader(400)
							return
						}
						if r.URL.Path == "/workspace/download" {
							w.Header().Set("Content-Type", "application/octet-stream")
							_, _ = w.Write([]byte(report))
						} else {
							_ = json.NewEncoder(w).Encode(map[string]any{"content": report})
						}
					default:
						_, _ = w.Write([]byte("{}"))
					}
				}))
				t.Cleanup(srv.Close)
				a.Live.Client, _ = newBackendClient(srv.URL, "")
				a.Live.epoch = 1
				run.State = "completed"
				run.Deliveries = []map[string]any{{"path": "行动清单.md", "kind": "created", "size": float64(226)}}
				snap.Events = append(snap.Events, json.RawMessage(`{"type":"text_delta","text_delta":"已整理出 3 项行动。周四前需要确认场地，周五前完成邀请函和报名表。"}`))
				a.receive(snap)
				expected = "行动清单.md"
			case "preference":
				a.Settings.Open = true
				a.Settings.Tab = "steward"
				a.Live.Data["steward-policy"] = map[string]any{}
				a.Live.Data["business-delegation"] = map[string]any{"enabled": true, "memory": map[string]any{"id": "mem-demo", "version": 1, "content": "开发任务交给 Codex，写文档用 Antigravity。\n其他事情你自己看着办。"}}
				expected = "保存偏好"
			}
			tt := ui.NewTester(a.View, 1240, 900)
			tt.Frame()
			if !tt.HasText(expected) {
				t.Errorf("missing %s", expected)
			}
			if scene == "delivery" {
				click(t, tt, "预览文本")
				waitNative(t, a, func() bool { return !a.Live.Loading["delivery-preview"] })
				if !s.Messages[2].Expanded || !strings.Contains(s.Messages[2].Text, "小林") {
					t.Fatalf("preview failed: %s", a.Live.Error)
				}
				tt.Frame()
			}
			if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
				saveSnapshot(t, tt, filepath.Join(dir, "external-"+scene+".png"))
			}
			if scene == "delivery" {
				click(t, tt, "打开文件")
				w := &a.Live.Workbench
				waitNative(t, a, func() bool { f := w.Files[w.ActiveFile]; return f != nil && !f.Loading })
				if f := w.Files[w.ActiveFile]; !strings.Contains(f.Original, "小林") || !f.Preview {
					t.Fatalf("file not opened: %s", f.Error)
				}
			}
		})
	}
}

func TestExternalModelChangeCommitsOnlyAfterHostAccepts(t *testing.T) {
	a := alignmentPreview(t)
	l, s := a.Live, a.current()
	l.Connected = true
	s.Draft = "这次请切回普通对话"
	a.switchLiveModel("ext:agy")
	const op = "model/layout"
	responses := make(chan int, 2)
	responses <- http.StatusBadRequest
	responses <- http.StatusOK
	close(responses)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/sessions/layout/model" {
			t.Errorf("unexpected dispatch: %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if <-responses != http.StatusOK {
			http.Error(w, "无法切换", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"model":"glm-5.3-flash"}`))
	}))
	defer host.Close()
	l.Client, _ = newBackendClient(host.URL, "")
	a.switchLiveModel("glm-5.3-flash")
	if !l.Loading[op] || s.ExternalAgent != "agy" {
		t.Fatal("changed recipient before confirmation")
	}
	a.submitLive()
	if s.Sending || s.Draft == "" {
		t.Fatal("sent draft while choosing a recipient")
	}
	waitNative(t, a, func() bool { return !l.Loading[op] })
	if s.ExternalAgent != "agy" || s.Draft == "" || l.Error == "" {
		t.Fatal("host rejection should keep the active assistant and draft")
	}
	a.switchLiveModel("glm-5.3-flash")
	waitNative(t, a, func() bool { return !l.Loading[op] })
	if s.ExternalAgent != "" || s.Model != "glm-5.3-flash" || s.Draft == "" {
		t.Fatal("accepted model did not take effect", l.Error)
	}
}

func TestNativeCoreStewardDelegation(t *testing.T) {
	a, _, _, _ := nativeCoreFixture(t)
	a.openSettings("steward")
	waitNative(t, a, func() bool { return a.Live.Data["steward-policy"] != nil })
	tt := ui.NewTester(a.View, 1240, 900)
	tt.Frame()
	if tt.HasText("外部 Agent 选择规则") || tt.HasText("代码审查") {
		t.Fatal("fixed routes should not be present")
	}
	click(t, tt, "查看和编辑偏好")
	waitNative(t, a, func() bool { return a.Live.Data["business-delegation"] != nil })
	tt.Frame()
	click(t, tt, "委派偏好内容")
	tt.Type("设计讲义用 Antigravity")
	tt.Frame()
	click(t, tt, "保存偏好")
	waitNative(t, a, func() bool { return str(object(object(a.Live.Data["business-delegation"])["memory"])["id"]) != "" })
	m := object(object(a.Live.Data["business-delegation"])["memory"])
	if str(m["content"]) != "设计讲义用 Antigravity" || str(m["key"]) != "委派偏好" {
		t.Fatalf("wrong preference: %v", m)
	}
	tt.Frame()
	click(t, tt, "忘记偏好")
	if a.Live.Confirm == nil || str(m["id"]) == "" {
		t.Fatal("forget should require confirmation")
	}
	confirm := a.Live.Confirm
	a.Live.Confirm = nil
	confirm.Action()
	waitNative(t, a, func() bool { return !a.Live.Loading["business-delegation"] })
	tt.Frame()
	click(t, tt, "重新读取偏好")
	waitNative(t, a, func() bool { return !a.Live.Loading["business-delegation"] })
	tt.Frame()
	if a.Live.Error != "" || str(object(object(a.Live.Data["business-delegation"])["memory"])["id"]) != "" || tt.HasText("忘记偏好") {
		t.Fatal("preference persisted after forgetting", a.Live.Error)
	}
}
