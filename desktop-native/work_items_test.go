package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestWorkInboxLayoutsAndReturnPreserveDraft(t *testing.T) {
	for _, width := range []int{900, 1240} {
		for _, theme := range []string{"dark", "light"} {
			t.Run(fmt.Sprintf("%d-%s", width, theme), func(t *testing.T) {
				a := alignmentPreview(t)
				a.Live.Connected = true
				a.Settings.Preferences.Theme = theme
				a.current().Draft = "尚未发送的补充需求"
				a.Live.Work = nativeWorkState{Open: true, View: "attention", Expanded: "one", NextPoll: time.Now().Add(time.Hour)}
				a.Live.Data["work"] = nativeWorkPage{Items: []nativeWorkItem{
					{ID: "one", SessionID: "layout", Title: "准备团队演示材料", State: "waiting_review", Attention: "waiting_review", Summary: "演示文稿已生成，讲解顺序和示例已核对。请查看最终版本。", Workspace: "/demo/easyagent", Artifacts: []nativeWorkArtifact{{Title: "演示文稿", Kind: "file", Value: "output/团队演示.pdf"}}, Version: 1},
					{ID: "two", Title: "整理客户反馈", State: "waiting_answer", Attention: "waiting_answer", Question: "本周报告需要覆盖全部客户，还是仅试点客户？", Workspace: "/demo/reports", Version: 2},
				}}
				tt := ui.NewTester(a.View, float32(width), 820)
				for _, label := range []string{"搜索任务", "回到会话：准备团队演示材料", "标记完成：准备团队演示材料", "复制成果：演示文稿"} {
					box, ok := tt.Find(label)
					if !ok || box.W > 190 || box.X+box.W > float32(width) {
						t.Fatalf("action missing or overflowing %s: %+v", label, box)
					}
				}
				if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
					saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("work-%d-%s.png", width, theme)))
				}
				click(t, tt, "返回对话")
				if a.Live.Work.Open || a.current().Draft != "尚未发送的补充需求" {
					t.Fatal("return lost the conversation draft")
				}
			})
		}
	}
}

func TestWorkPageUpdatesAfterBackgroundRefresh(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	a.Live.Work = nativeWorkState{Open: true, View: "all", NextPoll: time.Now().Add(time.Hour)}
	a.Live.Data["work"] = nativeWorkPage{Items: []nativeWorkItem{{ID: "one", Title: "旧任务", State: "active"}}}
	tt := ui.NewTester(a.View, 1240, 820)
	tt.Frame()
	if !tt.HasText("旧任务") {
		t.Fatal("initial work item not shown")
	}
	a.Live.Data["work"] = nativeWorkPage{Items: []nativeWorkItem{{ID: "one", Title: "更新后的任务", State: "completed"}}, HasMore: true}
	touch()
	tt.Frame()
	if tt.HasText("旧任务") || !tt.HasText("更新后的任务") {
		t.Fatal("background refresh did not replace the displayed task")
	}
	if _, ok := tt.Find("重新跟进：更新后的任务"); !ok {
		t.Fatal("updated task action not shown")
	}
	if _, ok := tt.Find("下一页任务"); !ok {
		t.Fatal("updated pagination not shown")
	}
}

func TestStewardAndTaskCenterAgreeOnOutcome(t *testing.T) {
	page := nativeWorkPage{Items: []nativeWorkItem{
		{ID: "one", Title: "整理周会清单", State: "completed", RunState: "completed"},
		{ID: "two", Title: "预订会议室", State: "cancelled", RunState: "completed"},
		{ID: "three", Title: "收集反馈", State: "active", RunState: "completed"},
	}}
	for _, screen := range []string{"steward", "work"} {
		t.Run(screen, func(t *testing.T) {
			a := alignmentPreview(t)
			a.Live.Connected = true
			a.current().AgentID = desktopStewardID
			a.current().Messages = nil
			a.Live.Data["steward-attention"] = nativeWorkPage{}
			a.Live.Data[overviewKey], a.Live.Data["work"] = page, page
			a.Live.Work = nativeWorkState{Open: screen == "work", View: "all", NextPoll: time.Now().Add(time.Hour)}
			tt := ui.NewTester(a.View, 994, 786)
			tt.Frame()
			for _, status := range []string{"已完成", "已结束跟进", "本轮结束"} {
				if !tt.HasText(status) {
					t.Errorf("missing %q", status)
				}
			}
			if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
				saveSnapshot(t, tt, filepath.Join(dir, "status-"+screen+".png"))
			}
		})
	}
}

func TestTrackedFileUsesOriginalSessionAndRequiresRegistration(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.current().RemoteID, a.current().Draft = "other", "保留这份草稿"
	a.Live.Connected, a.Live.epoch = true, 1
	a.Live.Work = nativeWorkState{Open: true, View: "all", NextPoll: time.Now().Add(time.Hour)}
	a.Live.Data["work"] = map[string]any{"items": []any{map[string]any{
		"id": "work-one", "session_id": "owner", "title": "整理周会清单", "workspace": "/demo/周会资料",
		"state": "active", "run_state": "completed", "version": 7, "recent_files": []string{"行动清单.md"},
	}}}
	updates := make(chan map[string]any, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/workspace/download":
			q := r.URL.Query()
			if q.Get("session_id") != "owner" || q.Get("work_id") != "work-one" || q.Get("path") != "行动清单.md" {
				t.Error("wrong source", q)
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, "周五确认场地")
		case "/work/work-one":
			var update map[string]any
			_ = json.NewDecoder(r.Body).Decode(&update)
			updates <- update
			fmt.Fprint(w, "{}")
		default:
			fmt.Fprint(w, "{}")
		}
	}))
	defer srv.Close()
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	tt := ui.NewTester(a.View, 994, 786)
	click(t, tt, "预览文件：行动清单.md")
	waitNative(t, a, func() bool { return !a.Live.Loading["delivery-preview"] })
	tt.Frame()
	if !tt.HasText("周五确认场地") || len(updates) != 0 || a.current().RemoteID != "other" || a.current().Draft != "保留这份草稿" {
		t.Fatalf("preview must not change the work or active draft: %s", a.Live.Error)
	}
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "work-file.png"))
	}
	click(t, tt, "登记成果：行动清单.md")
	waitNative(t, a, func() bool { return !a.Live.Loading["work-save"] })
	select {
	case u := <-updates:
		artifacts := businessDecode[[]nativeWorkArtifact](u["artifacts"])
		if u["version"] != float64(7) || u["state"] != "active" || len(artifacts) != 1 || artifacts[0].Value != "行动清单.md" {
			t.Fatal(u)
		}
	default:
		t.Fatal("no registration")
	}
}

func TestTaskPreviewDoesNotReopenAfterLeaving(t *testing.T) {
	a := alignmentPreview(t)
	l := a.Live
	l.Connected, l.Work.Open = true, true
	l.Work.NextPoll = time.Now().Add(time.Hour)
	reply := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-reply
		w.Header().Set("Content-Type", "application/octet-stream")
		fmt.Fprint(w, "已关闭的预览")
	}))
	defer srv.Close()
	l.Client, _ = newBackendClient(srv.URL, "")
	item := nativeWorkItem{ID: "work", SessionID: "owner", RecentFiles: []string{"行动清单.md"}}
	tt := ui.NewTester(func() {
		ui.Show(live(func() bool { return l.Work.Open }), func() { a.workFiles(item) })
	}, 620, 340)
	click(t, tt, "预览文件：行动清单.md")
	if !l.Loading["delivery-preview"] {
		close(reply)
		t.Fatal("preview did not start")
	}
	a.closeWork()
	touch()
	tt.Frame()
	l.Work.Open = true
	touch()
	tt.Frame()
	close(reply)
	waitNative(t, a, func() bool { return !l.Loading["delivery-preview"] })
	tt.Frame()
	if l.Error != "" || tt.HasText("已关闭的预览") || l.Work.PreviewKey != "" {
		t.Fatal("previous view finished into the reopened task")
	}
}

func TestTaskNoticeKeepsNavigationAccessible(t *testing.T) {
	a := alignmentPreview(t)
	l := a.Live
	l.Connected = true
	l.Work = nativeWorkState{Open: true, View: "all"}
	l.Data["work"] = nativeWorkPage{}
	l.Error = "文件已移动，请检查原工作区。"
	tt := ui.NewTester(a.View, 900, 680)
	banner, ok := tt.Find("关闭提示")
	if !ok {
		t.Fatal("the failure must remain visible")
	}
	for _, label := range []string{"新建对话", "返回对话"} {
		b, ok := tt.Find(label)
		if !ok || b.Y < banner.Y+banner.H {
			t.Fatalf("notice covered %s: %+v / %+v", label, b, banner)
		}
	}
	click(t, tt, "返回对话")
	if l.Work.Open {
		t.Fatal("could not return to the chat")
	}
}

func TestWorkTrackingAndConflictKeepOriginalConversation(t *testing.T) {
	var mu sync.Mutex
	item := nativeWorkItem{ID: "work-one", SessionID: "owner", Title: "交付报告", State: "active", Version: 1}
	conflict := false
	requests := make(chan map[string]any, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/work" && r.Method == "POST":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			requests <- body
			_ = json.NewEncoder(w).Encode(item)
		case r.URL.Path == "/work" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode(nativeWorkPage{Items: []nativeWorkItem{item}})
		case r.Method == "PUT":
			if conflict {
				w.WriteHeader(409)
				fmt.Fprint(w, `{"error":"configuration changed; reload before saving"}`)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			requests <- body
			item.State = body["state"].(string)
			item.Version++
			_ = json.NewEncoder(w).Encode(item)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	a.current().RemoteID, a.current().Title, a.current().Draft = "owner", "交付报告", "保留草稿"
	a.trackSession(a.current())
	waitNative(t, a, func() bool { return a.Live.Work.Open && a.Live.Data["work"] != nil })
	body := <-requests
	if len(body) != 2 || body["session_id"] != "owner" || body["title"] != "交付报告" {
		t.Fatalf("wrong tracking payload: %#v", body)
	}
	page := businessDecode[nativeWorkPage](a.Live.Data["work"])
	a.updateWorkState(page.Items[0], "completed")
	waitNative(t, a, func() bool {
		return !a.Live.Loading["work-save"] && a.Live.Data["work"] != nil && businessDecode[nativeWorkPage](a.Live.Data["work"]).Items[0].State == "completed"
	})
	body = <-requests
	if body["version"] != float64(1) || body["session_id"] != nil {
		t.Fatalf("wrong update payload: %#v", body)
	}
	mu.Lock()
	conflict = true
	mu.Unlock()
	page = businessDecode[nativeWorkPage](a.Live.Data["work"])
	a.updateWorkState(page.Items[0], "active")
	waitNative(t, a, func() bool { return a.Live.ResourceErrors["work-save"] != "" })
	if a.current().Draft != "保留草稿" || businessDecode[nativeWorkPage](a.Live.Data["work"]).Items[0].State != "completed" {
		t.Fatal("conflicting write changed visible task or draft")
	}
}

func TestWorkReadsCancelWhenPageCloses(t *testing.T) {
	started, cancelled := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/work" {
			fmt.Fprint(w, `{}`)
			return
		}
		close(started)
		<-r.Context().Done()
		close(cancelled)
	}))
	defer srv.Close()
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	a.openWork()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no work request")
	}
	a.closeWork()
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("work request was not cancelled")
	}
	if a.liveTick() {
		touch()
	}
	if a.Live.ResourceErrors["work"] != "" {
		t.Fatal("intentional cancellation surfaced as error")
	}
}

func TestNativeCoreWorkTrackingLifecycle(t *testing.T) {
	a, _, _, _ := nativeCoreFixture(t)
	a.createLiveSession("")
	waitNative(t, a, func() bool { return a.current().RemoteID != "" && !a.Live.Loading["create-session"] })
	a.current().Draft = "未发送内容"
	a.trackSession(a.current())
	waitNative(t, a, func() bool {
		return a.Live.Work.Open && a.Live.Data["work"] != nil && len(businessDecode[nativeWorkPage](a.Live.Data["work"]).Items) == 1
	})
	item := businessDecode[nativeWorkPage](a.Live.Data["work"]).Items[0]
	if item.SessionID != a.current().RemoteID {
		t.Fatal("tracked the wrong session")
	}
	a.Live.Work.View = "all"
	a.updateWorkState(item, "completed")
	waitNative(t, a, func() bool {
		return a.Live.Data["work"] != nil && businessDecode[nativeWorkPage](a.Live.Data["work"]).Items[0].State == "completed"
	})
	a.closeWork()
	a.openWork()
	waitNative(t, a, func() bool { return a.Live.Data["work"] != nil })
	if a.current().Draft != "未发送内容" || businessDecode[nativeWorkPage](a.Live.Data["work"]).Items[0].State != "completed" {
		t.Fatal("tracked work or draft was not preserved")
	}
}

// Follow a real desktop request through the core, the host CLI adapter, durable
// receipts and the task card. The executable writes only in the test workspace.
func TestNativeCoreExternalFileSurvivesRestartAndReview(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
set -eu
case "$1" in
  --version) echo fixture; exit ;;
  --output-format) [ "$2" = json ] && [ "$#" -eq 3 ] || exit 2 ;;
  *) exit 2 ;;
esac
case "$3" in
  --print=把周会记录整理成行动清单*摄影还没人接。) ;;
  *) exit 2 ;;
esac
printf '%s\n' '小林 · 周五确认场地' '摄影负责人 · 待确认' > 行动清单.md
printf '%s\n' '{"session_id":"demo-weekly","result":"已整理两项行动，摄影负责人待确认。"}'
`
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	a, _, root, calls := nativeCoreFixture(t)
	workspace := filepath.Join(root, "周会资料")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	l := a.Live
	a.createLiveSessionIn("", workspace, "coding")
	waitNative(t, a, func() bool { return a.current().RemoteID != "" && !l.Loading["create-session"] })
	s := a.current()
	s.Draft = "把周会记录整理成行动清单\n小林周五确认场地，摄影还没人接。"
	a.switchLiveModel("ext:agy")
	a.submitLive()
	waitNative(t, a, func() bool { return s.Run != nil && !s.Running && !s.Sending && !s.Pending })
	if s.Run.State != "completed" || s.ExternalAgent != "agy" || calls.Load() != 0 {
		t.Fatalf("external request reached wrong destination or failed: %s %s %s", s.ExternalAgent, s.Run.State, l.Error)
	}
	a.trackSession(s)
	waitNative(t, a, func() bool { return l.Work.Open && l.Data["work"] != nil })
	a.closeWork()
	l.Core.stop()
	a.connectLive()
	waitNative(t, a, func() bool { return l.Connected && !l.Connecting })
	l.Work.View, l.Work.Query, l.Work.AppliedQuery = "all", "行动清单.md", "行动清单.md"
	a.openWork()
	read := func() nativeWorkItem {
		t.Helper()
		waitNative(t, a, func() bool { return !l.Loading["work"] && !l.Loading["work-save"] && l.Data["work"] != nil })
		items := businessDecode[nativeWorkPage](l.Data["work"]).Items
		if len(items) != 1 || items[0].SessionID != s.RemoteID {
			t.Fatalf("expected just the tracked conversation, got %+v", items)
		}
		return items[0]
	}
	item := read()
	if item.Title != "把周会记录整理成行动清单" || len(item.RecentFiles) != 1 || len(item.Artifacts) != 0 || workLabel(item) != "本轮结束" {
		t.Fatalf("unexpected result after restart: %+v", item)
	}
	tt := ui.NewTester(a.View, 994, 786)
	click(t, tt, "预览文件：行动清单.md")
	waitNative(t, a, func() bool { return !l.Loading["delivery-preview"] })
	tt.Frame()
	if strings.TrimSpace(l.Work.PreviewText) != "小林 · 周五确认场地\n摄影负责人 · 待确认" || !tt.HasText(l.Work.PreviewText) {
		t.Fatal("expected preview from original workspace", l.Error, l.Work.PreviewText)
	}
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "review-after-restart.png"))
	}
	click(t, tt, "登记成果：行动清单.md")
	registered := read()
	if registered.State != "active" || len(registered.Artifacts) != 1 || len(registered.RecentFiles) != 0 {
		t.Fatalf("registration changed task state: %+v", registered)
	}
	tt.Frame()
	a.refreshOverview()
	waitNative(t, a, func() bool { return !l.Loading[overviewKey] })
	if overview := businessDecode[nativeWorkPage](l.Data[overviewKey]).Items; len(overview) != 1 || workLabel(overview[0]) != "本轮结束" {
		t.Fatal("steward must still show this task as open", overview)
	}
	click(t, tt, "标记完成："+registered.Title)
	if reviewed := read(); workLabel(reviewed) != "已完成" || len(reviewed.Artifacts) != 1 {
		t.Fatalf("review should keep the registered file: %+v", reviewed)
	}
	waitNative(t, a, func() bool { return !l.Loading[overviewKey] })
	if overview := businessDecode[nativeWorkPage](l.Data[overviewKey]).Items; len(overview) != 1 || overview[0].ID != item.ID || workLabel(overview[0]) != "已完成" {
		t.Fatal("steward did not refresh after review", overview)
	}
	tt.Frame()
	if !tt.HasText("已完成") || !tt.HasText("成果 · 行动清单.md") {
		t.Fatal("expected the registered document after review")
	}
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "review-completed.png"))
	}
}

func TestWorkRunActionsTargetConfirmedRun(t *testing.T) {
	for _, tc := range []struct{ state, label, action string }{{"running", "取消执行", "cancel"}, {"interrupted", "继续执行", "continue"}} {
		t.Run(tc.action, func(t *testing.T) {
			requests := make(chan map[string]string, 2)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					if r.URL.Path != "/sessions/owner/run/"+tc.action {
						t.Errorf("wrong path %s", r.URL.Path)
					}
					var body map[string]string
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					requests <- body
				}
				fmt.Fprint(w, "{}")
			}))
			defer srv.Close()
			a := newConnectedPreview(t.TempDir())
			defer a.closeLive()
			a.Live.Client, _ = newBackendClient(srv.URL, "")
			a.Live.Connected = true
			a.Live.Work.Open = true
			item := nativeWorkItem{ID: "item", SessionID: "owner", Title: "整理反馈", RunID: "run-2", State: "active", RunState: tc.state, CanContinue: true}
			tt := ui.NewTester(func() { a.workRunAction(item) }, 400, 100)
			click(t, tt, tc.label+"："+item.Title)
			if a.Live.Confirm == nil || a.Live.Loading["work-save"] {
				t.Fatal("missing confirmation")
			}
			confirm := a.Live.Confirm.Action
			confirm()
			confirm()
			select {
			case body := <-requests:
				if body["run_id"] != item.RunID || (body["request_id"] != "") != (tc.action == "continue") {
					t.Fatalf("unexpected request %#v", body)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no action")
			}
			waitNative(t, a, func() bool { return !a.Live.Loading["work-save"] })
			if len(requests) != 0 {
				t.Fatal("duplicate action")
			}
		})
	}
}
