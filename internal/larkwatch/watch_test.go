package larkwatch

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeLark rejects bot identity and any send, even if the caller ignores errors.
type fakeLark struct {
	handler  func(args []string) (string, error)
	download func(context.Context, string, []string) ([]byte, error)
}

func (f *fakeLark) Output(_ context.Context, args ...string) ([]byte, error) {
	if indexOf(args, "+messages-send") >= 0 || indexOf(args, "bot") >= 0 || args[0] == "auth" {
		panic("watch must only read as user")
	}
	if f.handler == nil {
		return nil, fmt.Errorf("no handler")
	}
	out, err := f.handler(args)
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}

func (f *fakeLark) OutputInDir(ctx context.Context, dir string, args ...string) ([]byte, error) {
	if f.download == nil {
		panic("unexpected download")
	}
	return f.download(ctx, dir, args)
}

const (
	testSelfID   = "ou_owner"
	testBotID    = "ou_bot"
	testBotChat  = "oc_botchat"
	testPeerChat = "oc_peer"
	testSession  = "sess_butler"
)

func msgJSON(id string, pos int, timeStr, senderID, senderName, content string) string {
	return fmt.Sprintf(`{"message_id":%q,"message_position":"%d","create_time":%q,"msg_type":"text","content":%q,"deleted":false,"sender":{"id":%q,"name":%q}}`,
		id, pos, timeStr, content, senderID, senderName)
}

func chatsJSON(extra ...string) string {
	chats := []string{
		fmt.Sprintf(`{"chat_id":%q,"name":"管家","p2p_target_id":%q,"p2p_target_type":"bot"}`, testBotChat, testBotID),
		fmt.Sprintf(`{"chat_id":%q,"name":"王伟","p2p_target_id":"ou_peer","p2p_target_type":"user"}`, testPeerChat),
	}
	chats = append(chats, extra...)
	return fmt.Sprintf(`{"chats":[%s],"has_more":false}`, strings.Join(chats, ","))
}

func messagesJSON(items ...string) string {
	return fmt.Sprintf(`{"messages":[%s]}`, strings.Join(items, ","))
}

func indexOf(args []string, flag string) int {
	for i, a := range args {
		if a == flag {
			return i
		}
	}
	return -1
}

// serverRecorder 记录看门狗打到核心服务的请求。
type serverRecorder struct {
	mu    sync.Mutex
	posts []posted
}

type posted struct {
	path string
	body map[string]string
}

func (r *serverRecorder) record(path string, body map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.posts = append(r.posts, posted{path: path, body: body})
}

func (r *serverRecorder) byPath(path string) []posted {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []posted
	for _, p := range r.posts {
		if p.path == path {
			out = append(out, p)
		}
	}
	return out
}

func newTestWatch(t *testing.T, lark *fakeLark) (*Watch, *serverRecorder) {
	t.Helper()
	return newTestWatchWithRelay(t, lark, nil, func(map[string]string) (int, string) { return http.StatusOK, `{"status":"accepted"}` })
}

// newTestWatchWithRelay 额外挂上 /feishu/relay；relay 返回状态码与响应体。
func newTestWatchWithRelay(t *testing.T, lark *fakeLark, _ func(path string, body map[string]string) (int, string), relay func(body map[string]string) (int, string)) (*Watch, *serverRecorder) {
	t.Helper()
	rec := &serverRecorder{}
	mux := http.NewServeMux()
	if relay != nil {
		mux.HandleFunc("POST /feishu/relay", func(w http.ResponseWriter, r *http.Request) {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			rec.record("relay", body)
			code, resp := relay(body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			fmt.Fprint(w, resp)
		})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected non-relay request %s", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	injector := &Injector{BaseURL: server.URL, APIKey: "test-key"}
	watch, err := New(
		Config{CoreURL: server.URL, APIKey: "test-key", SessionID: testSession, Interval: time.Second},
		lark, injector, "", slog.New(slog.NewTextHandler(&strings.Builder{}, nil)),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return watch, rec
}

// standardLark 返回一个常规假 lark-cli：主人+王伟单聊，王伟有一条 latestPosition 位的新消息。
func standardLark(latestPeerMessage string, latestPosition int) *fakeLark {
	lark := &fakeLark{}
	lark.handler = func(args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(joined, "contact +get-user"):
			return `{"ok":true,"data":{"user":{"open_id":"` + testSelfID + `"}}}`, nil
		case strings.HasPrefix(joined, "im +chat-list"):
			return `{"ok":true,"data":` + chatsJSON() + `}`, nil
		case strings.HasPrefix(joined, "im +chat-messages-list") && strings.Contains(joined, testPeerChat):
			return `{"ok":true,"data":` + messagesJSON(latestPeerMessage) + `}`, nil
		case strings.HasPrefix(joined, "im +chat-messages-list"):
			return `{"ok":true,"data":` + messagesJSON() + `}`, nil
		}
		return "", fmt.Errorf("unexpected lark args: %s", joined)
	}
	return lark
}

// rewind 把会话位点回拨，模拟「上一轮已处理到 position」。
func rewind(watch *Watch, chatID string, position int64) {
	watch.state.Chats[chatID] = ChatState{LastPosition: position}
}

func TestFirstRunBaselinesWithoutTriggering(t *testing.T) {
	lark := standardLark(msgJSON("om_old", 10, "2026-11-11 10:00", "ou_peer", "王伟", "早"), 10)
	watch, rec := newTestWatch(t, lark)
	ctx := context.Background()
	if err := watch.init(ctx); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := watch.Poll(ctx); err != nil {
		t.Fatalf("poll: %v", err)
	}
	if got := len(rec.byPath("relay")); got != 0 {
		t.Fatalf("baseline should not wake session, got %d posts", got)
	}
	if got := watch.state.Position(testPeerChat); got != 10 {
		t.Fatalf("baseline position = %d, want 10", got)
	}
}

func TestPollSkipsSelfMessages(t *testing.T) {
	lark := standardLark(msgJSON("om_self", 12, "2026-11-12 09:35", testSelfID, "我", "刚发出去的"), 12)
	watch, rec := newTestWatch(t, lark)
	ctx := context.Background()
	if err := watch.init(ctx); err != nil {
		t.Fatalf("init: %v", err)
	}
	rewind(watch, testPeerChat, 10)
	if err := watch.Poll(ctx); err != nil {
		t.Fatalf("poll: %v", err)
	}
	if got := len(rec.byPath("relay")); got != 0 {
		t.Fatalf("self message should not wake, got %d wakes", got)
	}
	if got := watch.state.Position(testPeerChat); got != 12 {
		t.Errorf("position = %d, want 12（自消息也要推进位点）", got)
	}
}

func TestPollExcludesBotAndExplicitChats(t *testing.T) {
	extra := `{"chat_id":"oc_muted","name":"已忽略","p2p_target_id":"ou_x","p2p_target_type":"user"}`
	lark := &fakeLark{}
	lark.handler = func(args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(joined, "contact +get-user"):
			return `{"ok":true,"data":{"user":{"open_id":"` + testSelfID + `"}}}`, nil
		case strings.HasPrefix(joined, "im +chat-list"):
			return `{"ok":true,"data":` + chatsJSON(extra) + `}`, nil
		case strings.HasPrefix(joined, "im +chat-messages-list") && strings.Contains(joined, "oc_muted"):
			return `{"ok":true,"data":` + messagesJSON(msgJSON("om_m", 5, "2026-11-12 09:00", "ou_x", "某人", "打扰了")) + `}`, nil
		case strings.HasPrefix(joined, "im +chat-messages-list"):
			return `{"ok":true,"data":` + messagesJSON() + `}`, nil
		}
		return "", fmt.Errorf("unexpected lark args: %s", joined)
	}
	watch, rec := newTestWatch(t, lark)
	watch.cfg.ExcludeChats = map[string]bool{"oc_muted": true}
	ctx := context.Background()
	if err := watch.init(ctx); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := watch.Poll(ctx); err != nil {
		t.Fatalf("poll: %v", err)
	}
	if got := len(rec.byPath("relay")); got != 0 {
		t.Fatalf("excluded chats should not wake, got %d", got)
	}
	if _, watched := watch.state.Chats["oc_muted"]; watched {
		t.Errorf("excluded chat should not enter state")
	}
}

func TestRequestIDStableAcrossPolls(t *testing.T) {
	items := []sighting{{
		chat: P2PChat{ChatID: testPeerChat},
		msgs: []Message{{ID: "om_1", Position: 11, Time: "2026-11-12 09:30"}},
	}}
	first := requestID(items)
	if again := requestID(items); first != again {
		t.Fatalf("request id not stable: %q vs %q", first, again)
	}
	items[0].msgs[0].Position = 12
	if requestID(items) == first {
		t.Fatal("different messages should produce different request id")
	}
}

func TestBuildPrompt(t *testing.T) {
	items := []sighting{{
		chat: P2PChat{ChatID: testPeerChat, Name: "王伟"},
		msgs: []Message{
			{ID: "om_1", Position: 11, Time: "2026-11-12 09:30", SenderID: "ou_peer", Sender: "王伟", IsText: true, Content: "在吗"},
			{ID: "om_2", Position: 12, Time: "2026-11-12 09:31", SenderID: "ou_peer", Sender: "王伟", IsText: false},
		},
	}}
	got := buildPrompt(items, 2)
	for _, want := range []string{"发现 2 条新消息", "王伟（2026-11-12 09:30，来自会话「王伟」）：在吗", "butler-rules", "[unknown 消息，无文字内容]"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt missing %q:\n%s", want, got)
		}
	}
}

func TestTruncateRunes(t *testing.T) {
	long := strings.Repeat("汉", maxPreviewRunes+10)
	got := truncateRunes(long, maxPreviewRunes)
	if got == long {
		t.Fatal("expected truncation")
	}
	if !strings.HasSuffix(got, "…（截断）") {
		t.Errorf("truncated text should carry marker")
	}
	if short := truncateRunes("短消息", 10); short != "短消息" {
		t.Errorf("short text should stay as is, got %q", short)
	}
}

func TestCapSightingsKeepsNewest(t *testing.T) {
	sightings := []sighting{
		{chat: P2PChat{ChatID: "oc_a", Name: "甲"}, msgs: []Message{
			{ID: "a1", Time: "2026-11-12 08:00", Sender: "甲", IsText: true, Content: "older"},
			{ID: "a2", Time: "2026-11-12 10:00", Sender: "甲", IsText: true, Content: "newer"},
		}},
		{chat: P2PChat{ChatID: "oc_b", Name: "乙"}, msgs: []Message{
			{ID: "b1", Time: "2026-11-12 12:00", Sender: "乙", IsText: true, Content: "newest"},
		}},
	}
	got, shown := capSightings(sightings, 2)
	if shown != 2 {
		t.Fatalf("shown = %d, want 2", shown)
	}
	if len(got) != 2 {
		t.Fatalf("groups = %d, want 2", len(got))
	}
	var contents []string
	for _, s := range got {
		for _, m := range s.msgs {
			contents = append(contents, m.Content)
		}
	}
	// 组间按最新消息时间新→旧（乙 12:00 在前），组内按时间正序。
	if len(contents) != 2 || contents[0] != "newest" || contents[1] != "newer" {
		t.Errorf("kept = %v, want [newest newer]（组间新→旧、组内旧→新）", contents)
	}
}

func TestConfigValidate(t *testing.T) {
	cfg := Config{}
	if err := cfg.Validate(); err == nil {
		t.Fatal("empty config should fail validation")
	}
	cfg = Config{SessionID: "s", CoreURL: "http://x", Interval: time.Second, MaxPerWake: -1}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid config failed: %v", err)
	}
	if cfg.Interval != MinInterval {
		t.Errorf("interval = %v, want clamped to %v", cfg.Interval, MinInterval)
	}
	if cfg.MaxPerWake != DefaultMaxPerWake {
		t.Errorf("maxPerWake = %d, want default", cfg.MaxPerWake)
	}
}

func TestBuildPromptCarriesRichTextContentAndChatName(t *testing.T) {
	items := []sighting{{
		chat: P2PChat{ChatID: "oc_x", Name: "韦贺文"},
		msgs: []Message{
			{Sender: "韦贺文", Time: "01:05", IsText: false, MsgType: "post", Content: "赛豆额度治理 PRD 推进建议"},
			{Sender: "韦贺文", Time: "01:06", IsText: false, MsgType: "image", Content: ""},
		},
	}}
	out := buildPrompt(items, 2)
	if !strings.Contains(out, "赛豆额度治理 PRD 推进建议") {
		t.Fatalf("rich text content lost:\n%s", out)
	}
	if strings.Contains(out, "[非文本消息]") {
		t.Fatalf("legacy placeholder leaked:\n%s", out)
	}
	if !strings.Contains(out, "[图片 1]") {
		t.Fatalf("type label missing:\n%s", out)
	}
	if !strings.Contains(out, "来自会话「韦贺文」") {
		t.Fatalf("chat name missing:\n%s", out)
	}
}

// TestPollRelaysThroughFeishuBridge：核心进程内有飞书桥接时，任务托付给桥接
// 以卡片呈现，不再走 /chat，也不用 lark-cli 发纯文本。
func TestPollRelaysThroughFeishuBridge(t *testing.T) {
	lark := standardLark(msgJSON("om_new", 11, "2026-11-12 09:30", "ou_peer", "王伟", "下午*有空*吗"), 11)
	watch, rec := newTestWatchWithRelay(t, lark, nil, func(map[string]string) (int, string) {
		return http.StatusOK, `{"status":"accepted"}`
	})
	if err := watch.init(context.Background()); err != nil {
		t.Fatalf("init: %v", err)
	}
	rewind(watch, testPeerChat, 10)
	if err := watch.Poll(context.Background()); err != nil {
		t.Fatalf("poll: %v", err)
	}
	relays := rec.byPath("relay")
	if len(relays) != 1 {
		t.Fatalf("expected 1 relay, got %d", len(relays))
	}
	body := relays[0].body
	if body["session_id"] != testSession || !strings.HasPrefix(body["request_id"], "larkwatch-") {
		t.Errorf("relay identity wrong: %+v", body)
	}
	if !strings.Contains(body["prompt"], "下午*有空*吗") {
		t.Errorf("prompt must carry the raw message: %q", body["prompt"])
	}
	if body["title"] != "🐕 看门狗 · 1 条新消息" {
		t.Errorf("title = %q", body["title"])
	}
	if !strings.Contains(body["preview"], "**王伟**") || !strings.Contains(body["preview"], `下午\*有空\*吗`) {
		t.Errorf("preview must show escaped sender and content: %q", body["preview"])
	}
	if got := watch.state.Position(testPeerChat); got != 11 {
		t.Errorf("position after relay = %d, want 11", got)
	}
}

// TestRelayRejectedKeepsPositionForRetry：桥接在、但核心未受理时位点不动，下轮重试。
func TestRelayRejectedKeepsPositionForRetry(t *testing.T) {
	lark := standardLark(msgJSON("om_new", 11, "2026-11-12 09:30", "ou_peer", "王伟", "在吗"), 11)
	watch, rec := newTestWatchWithRelay(t, lark, nil, func(map[string]string) (int, string) {
		return http.StatusConflict, `{"code":"not_admitted","error":"relay task was not admitted"}`
	})
	if err := watch.init(context.Background()); err != nil {
		t.Fatalf("init: %v", err)
	}
	rewind(watch, testPeerChat, 10)
	if err := watch.Poll(context.Background()); err == nil {
		t.Fatal("rejected relay must surface an error")
	}
	if got := watch.state.Position(testPeerChat); got != 10 {
		t.Errorf("position must stay for retry, got %d", got)
	}
	if got := len(rec.byPath("relay")); got != 1 {
		t.Errorf("expected exactly one bridge request, got %d", got)
	}
}

func TestConfiguredGroupBaselineAndNewMessages(t *testing.T) {
	const group = "oc_test_group"
	latest := msgJSON("old", 10, "2026-11-12 09:30", "ou_peer", "群成员", "旧消息")
	lark := standardLark("", 0)
	original := lark.handler
	lark.handler = func(args []string) (string, error) {
		if strings.HasPrefix(strings.Join(args, " "), "im +chat-messages-list") && strings.Contains(strings.Join(args, " "), group) {
			return `{"ok":true,"data":` + messagesJSON(latest) + `}`, nil
		}
		return original(args)
	}
	watch, rec := newTestWatch(t, lark)
	watch.cfg.GroupChats = map[string]bool{group: true}
	if err := watch.init(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := watch.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rec.byPath("relay")) != 0 {
		t.Fatal("baseline triggered a wake")
	}
	latest = msgJSON("new", 11, "2026-11-12 09:31", "ou_peer", "群成员", "新消息")
	if err := watch.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	posts := rec.byPath("relay")
	if len(posts) != 1 || !strings.Contains(posts[0].body["prompt"], "新消息") || !strings.Contains(posts[0].body["prompt"], group) {
		t.Fatalf("unexpected posts: %+v", posts)
	}
	if err := watch.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rec.byPath("relay")) != 1 {
		t.Fatal("message processed twice")
	}
}

func TestReviewBaselineRetryWithRejectedPeer(t *testing.T) {
	const group = "oc_review_group"
	const emptyGroup = "oc_review_empty_group"
	baselineFail := true
	groupMessages := map[string]string{
		group:      msgJSON("old", 10, "2026-11-12 09:00", "ou_member", "Member", "old group history"),
		emptyGroup: "",
	}
	lark := standardLark(msgJSON("peer", 11, "2026-11-12 09:31", "ou_peer", "Peer", "peer new"), 11)
	original := lark.handler
	lark.handler = func(args []string) (string, error) {
		if strings.HasPrefix(strings.Join(args, " "), "im +chat-messages-list") {
			chatID := args[indexOf(args, "--chat-id")+1]
			if messages, ok := groupMessages[chatID]; ok {
				if baselineFail {
					return "", fmt.Errorf("temporary read failure")
				}
				return `{"ok":true,"data":` + messagesJSON(messages) + `}`, nil
			}
		}
		return original(args)
	}
	rejected := true
	watch, rec := newTestWatchWithRelay(t, lark, nil, func(map[string]string) (int, string) {
		if rejected {
			return http.StatusConflict, `{"code":"not_admitted"}`
		}
		return http.StatusOK, `{"status":"accepted"}`
	})
	watch.cfg.GroupChats = map[string]bool{group: true, emptyGroup: true}
	ctx := context.Background()
	if err := watch.init(ctx); err != nil {
		t.Fatal(err)
	}
	rewind(watch, testPeerChat, 10)
	baselineFail = false
	if err := watch.Poll(ctx); err == nil {
		t.Fatal("expected peer relay rejection")
	}
	if got := watch.state.Position(testPeerChat); got != 10 {
		t.Fatalf("rejected peer position = %d, want 10", got)
	}
	for _, id := range []string{group, emptyGroup} {
		if !watch.groupReady[id] {
			t.Errorf("recovered baseline not ready: %s", id)
		}
	}
	rejected = false
	if err := watch.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	posts := rec.byPath("relay")
	if len(posts) != 2 {
		t.Fatalf("relay attempts = %d, want 2", len(posts))
	}
	if strings.Contains(posts[1].body["prompt"], "old group history") {
		t.Fatal("recovered baseline history was replayed after unrelated peer relay rejection")
	}
	if posts[0].body["request_id"] != posts[1].body["request_id"] {
		t.Fatal("unchanged peer retry must preserve request_id")
	}

	// New messages after either baseline must still retry until admitted.
	groupMessages[group] = msgJSON("new", 11, "2026-11-12 09:32", "ou_member", "Member", "new group message")
	groupMessages[emptyGroup] = msgJSON("first", 1, "2026-11-12 09:32", "ou_member", "Member", "first group message")
	rejected = true
	if err := watch.Poll(ctx); err == nil {
		t.Fatal("expected group relay rejection")
	}
	if watch.state.Position(group) != 10 || watch.state.Position(emptyGroup) != 0 {
		t.Fatal("rejected group messages must not advance positions")
	}
	rejected = false
	if err := watch.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	posts = rec.byPath("relay")
	if len(posts) != 4 || !strings.Contains(posts[3].body["prompt"], "new group message") || !strings.Contains(posts[3].body["prompt"], "first group message") {
		t.Fatalf("unexpected group retry: %+v", posts)
	}
	if posts[2].body["request_id"] != posts[3].body["request_id"] {
		t.Fatal("unchanged group retry must preserve request_id")
	}
	if watch.state.Position(group) != 11 || watch.state.Position(emptyGroup) != 1 {
		t.Fatal("accepted group messages must advance positions")
	}
	if err := watch.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rec.byPath("relay")) != 4 {
		t.Fatal("accepted messages must not be delivered twice or via /chat")
	}
}

func TestGroupBaselineReadFailureDoesNotReplayHistory(t *testing.T) {
	const group = "oc_group"
	fail := true
	lark := standardLark("", 0)
	original := lark.handler
	lark.handler = func(args []string) (string, error) {
		if strings.Contains(strings.Join(args, " "), group) {
			if fail {
				return "", fmt.Errorf("unavailable")
			}
			return `{"ok":true,"data":` + messagesJSON(msgJSON("old", 10, "2026-11-12 09:30", "ou_peer", "群成员", "旧消息")) + `}`, nil
		}
		return original(args)
	}
	watch, rec := newTestWatch(t, lark)
	watch.cfg.GroupChats = map[string]bool{group: true}
	if err := watch.init(context.Background()); err != nil {
		t.Fatal(err)
	}
	fail = false
	if err := watch.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rec.byPath("relay")) != 0 || watch.state.Position(group) != 10 {
		t.Fatal("failed baseline should retry without waking")
	}
}

func newPendingTestLark() *fakeLark {
	return standardLark(msgJSON("om_private", 11, "09:30", "ou_peer", "peer", "private-canary"), 11)
}

func TestRelayFailureAndRecoveryProtocol(t *testing.T) {
	for _, tc := range []struct {
		name     string
		code     int
		response string
		reason   deliveryError
	}{
		{"offline", 503, `{"code":"bridge_unavailable","error":"upstream-canary"}`, ErrRelayUnavailable},
		{"no route", 503, `{"code":"bridge_unavailable","error":"private route missing"}`, ErrRelayUnavailable},
		{"old core", 404, "upstream-canary", errUnsupportedCore},
		{"old method", 405, "upstream-canary", errUnsupportedCore},
		{"rejected", 409, `{"code":"not_admitted","error":"upstream-canary"}`, errNotAdmitted},
		{"untrusted error", 500, `{"code":"upstream-canary","error":"private-canary"}`, errRelayFailed},
		{"untrusted status", 200, `{"status":"upstream-canary"}`, errRelayFailed},
		{"invalid success", 200, `<!doctype html>`, errRelayFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok := false
			lark := newPendingTestLark()
			w, rec := newTestWatchWithRelay(t, lark, nil, func(map[string]string) (int, string) {
				if ok {
					return 200, `{"status":"steered"}`
				}
				return tc.code, tc.response
			})
			var logs strings.Builder
			w.log = slog.New(slog.NewTextHandler(&logs, nil))
			var reasons []string
			w.DeliveryStatus = func(s string) { reasons = append(reasons, s) }
			ctx := context.Background()
			if err := w.init(ctx); err != nil {
				t.Fatal(err)
			}
			rewind(w, testPeerChat, 10)
			if err := w.Poll(ctx); err != tc.reason {
				t.Fatalf("got %v, want %v", err, tc.reason)
			}
			if w.state.Pending == nil || w.state.Position(testPeerChat) != 10 {
				t.Fatal("rejection lost the batch")
			}
			ok = true
			if err := w.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			if err := w.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			posts := rec.byPath("relay")
			if len(posts) != 2 || !reflect.DeepEqual(posts[0], posts[1]) || w.state.Pending != nil || w.state.Position(testPeerChat) != 11 {
				t.Fatal("retry or checkpoint contract violated")
			}
			if !reflect.DeepEqual(reasons, []string{string(tc.reason), "clear"}) || !strings.Contains(logs.String(), "watch relay pending") || !strings.Contains(logs.String(), "reason="+string(tc.reason)) {
				t.Fatalf("unexpected delivery signals: %v", reasons)
			}
			for _, secret := range []string{"private-canary", "upstream-canary", "private route missing", testSession, "ou_owner", "test-key"} {
				if strings.Contains(logs.String(), secret) {
					t.Fatal("private material logged")
				}
			}
		})
	}
}

func TestPendingSurvivesRestartAndRollingWindow(t *testing.T) {
	t.Setenv("EA_LARKWATCH_LOCAL_CORE_ID", t.TempDir())
	ctx := context.Background()
	source := newPendingTestLark()
	w, failed := newTestWatchWithRelay(t, source, nil, func(map[string]string) (int, string) { return 503, `{"code":"bridge_unavailable"}` })
	path := filepath.Join(t.TempDir(), "state.json")
	w.statePath = path
	if err := w.init(ctx); err != nil {
		t.Fatal(err)
	}
	rewind(w, testPeerChat, 10)
	if err := w.Poll(ctx); err != ErrRelayUnavailable {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("state mode %v", fi.Mode())
	}
	saved, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Position(testPeerChat) != 10 || saved.Pending == nil || saved.Pending.Request.SessionID != testSession || saved.Pending.Request.RequestID == "" {
		t.Fatal("missing durable batch")
	}
	// Different loopback port, same desktop core. No attempt to rebuild the missing
	// original prompt from the latest six messages before or during its recovery.
	later := standardLark(msgJSON("om_later", 40, "10:31", "ou_peer", "peer", "after rollover"), 40)
	fresh, accepted := newTestWatch(t, later)
	fresh.statePath = path
	if err := fresh.init(ctx); err != nil {
		t.Fatal(err)
	}
	// The restored relay request is sufficient for delivery; recovery must not
	// reconstruct private observation input or even query the observation setting.
	if err := fresh.poll(ctx, ctx); err != nil {
		t.Fatal(err)
	}
	fresh.waitObservation() // the mock core rejects every non-relay request
	if len(accepted.byPath("relay")) != 1 || !reflect.DeepEqual(failed.byPath("relay")[0], accepted.byPath("relay")[0]) {
		t.Fatal("restart changed frozen request")
	}
	if err := fresh.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	got := accepted.byPath("relay")
	if len(got) != 2 || !strings.Contains(got[1].body["prompt"], "after rollover") {
		t.Fatal("did not resume discovery")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "private-canary") || strings.Contains(string(raw), "pending") {
		t.Fatal("private payload survived acknowledgement")
	}
}

func TestChangedPendingTargetNeverReceivesRequest(t *testing.T) {
	for _, change := range []string{"core", "desktop-home", "session", "lark-user"} {
		t.Run(change, func(t *testing.T) {
			home := ""
			if change != "core" {
				home = t.TempDir()
			}
			t.Setenv("EA_LARKWATCH_LOCAL_CORE_ID", home)
			ctx := context.Background()
			source := newPendingTestLark()
			w, _ := newTestWatchWithRelay(t, source, nil, func(map[string]string) (int, string) { return 404, "old core" })
			path := filepath.Join(t.TempDir(), "state")
			w.statePath = path
			if err := w.init(ctx); err != nil {
				t.Fatal(err)
			}
			rewind(w, testPeerChat, 10)
			if err := w.Poll(ctx); err != errUnsupportedCore {
				t.Fatal(err)
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if change == "desktop-home" {
				t.Setenv("EA_LARKWATCH_LOCAL_CORE_ID", t.TempDir())
			}
			if change == "lark-user" {
				source.handler = func(args []string) (string, error) {
					if args[0] != "contact" {
						t.Fatal("scanned inbox before retry")
					}
					return `{"ok":true,"data":{"user":{"open_id":"ou_other"}}}`, nil
				}
			}
			fresh, rec := newTestWatch(t, source)
			fresh.statePath = path
			if change == "session" {
				fresh.cfg.SessionID = "other"
			}
			if err := fresh.init(ctx); err != nil {
				t.Fatal(err)
			}
			if err := fresh.Poll(ctx); err != errTargetChanged {
				t.Fatalf("wrong target: %v", err)
			}
			after, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(before, after) || fresh.state.Pending == nil || len(rec.byPath("relay")) != 0 {
				t.Fatal("wrong target sent, discarded or rewrote batch")
			}
		})
	}
}

func TestLocalCoreIdentityNotSharedWithRemoteOrProxy(t *testing.T) {
	t.Setenv("EA_LARKWATCH_LOCAL_CORE_ID", t.TempDir())
	id := func(base string) string { return (&Watch{inject: &Injector{BaseURL: base}}).coreID() }
	for _, base := range []string{"https://localhost", "http://not-local.invalid", "http://localhost:81/proxy", "http://user@localhost", "http://localhost?proxy=1"} {
		if id(base) == id("http://127.0.0.1:80") {
			t.Errorf("endpoint treated as same desktop: %s", base)
		}
	}
	if id("http://remote.invalid:81") == id("http://remote.invalid:82") {
		t.Fatal("remote port was ignored")
	}
}

func TestRelayWillNotFollowRedirect(t *testing.T) {
	dst := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("private relay reached redirect target") }))
	defer dst.Close()
	for _, code := range []int{307, 308} {
		src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dst.URL, code) }))
		shared := src.Client()
		i := Injector{BaseURL: src.URL, HTTP: shared}
		_, err := i.Relay(context.Background(), RelayRequest{Prompt: "private-canary"})
		src.Close()
		if err != errRelayFailed || shared.CheckRedirect != nil {
			t.Fatalf("redirect policy: %v", err)
		}
	}
}

// A state write can fail either before admission, or during the acknowledgement
// checkpoint. Neither case should create a second admission within the process.
func TestStateWriteFaultsDoNotRepeatAdmission(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "slot")
	path := filepath.Join(dir, "state.json")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Replace the state parent temporarily, without modifying the saved bytes.
	block := func() error {
		if err := os.Rename(dir, dir+".saved"); err != nil {
			return err
		}
		return os.WriteFile(dir, nil, 0600)
	}
	unblock := func() {
		t.Helper()
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(dir+".saved", dir); err != nil {
			t.Fatal(err)
		}
	}
	var settingsCalls, observations atomic.Int32
	observer := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/settings/model-services":
			settingsCalls.Add(1)
			fmt.Fprint(rw, `{"jev_observe_triage":true}`)
		case "/triage":
			observations.Add(1)
			fmt.Fprint(rw, `{"needs_owner":0.5,"confidence":0.8,"category":"work"}`)
		default:
			t.Error("unexpected observer request")
		}
	}))
	defer observer.Close()
	var attempts atomic.Int32
	w, rec := newTestWatchWithRelay(t, newPendingTestLark(), nil, func(map[string]string) (int, string) {
		persisted, err := LoadState(path)
		if err != nil || persisted.Pending == nil {
			t.Error("relay before outbox persisted")
		}
		if attempts.Add(1) == 1 {
			return 503, `{"code":"bridge_unavailable"}`
		}
		if err := block(); err != nil {
			t.Error(err)
		}
		return 200, `{"status":"accepted"}`
	})
	w.statePath, w.cfg.CoreURL = path, observer.URL
	poll := func() error {
		err := w.poll(ctx, ctx)
		w.waitObservation()
		return err
	}
	var notices []string
	w.DeliveryStatus = func(reason string) { notices = append(notices, reason) }
	if err := w.init(ctx); err != nil {
		t.Fatal(err)
	}
	rewind(w, testPeerChat, 10)
	if err := block(); err != nil {
		t.Fatal(err)
	}
	if err := poll(); err != errState || len(rec.byPath("relay")) != 0 || w.state.Pending == nil || settingsCalls.Load() != 0 {
		t.Fatalf("failed pre-admission write: %v", err)
	}
	unblock()
	if err := poll(); err != ErrRelayUnavailable || settingsCalls.Load() != 0 {
		t.Fatalf("unavailable bridge: %v", err)
	}
	if err := poll(); err != errState || w.state.Position(testPeerChat) != 10 || settingsCalls.Load() != 0 {
		t.Fatalf("failed acknowledgement write: %v", err)
	}
	unblock()
	if err := poll(); err != nil {
		t.Fatal(err)
	}
	if err := poll(); err != nil { // No new messages after recovery.
		t.Fatal(err)
	}
	posts := rec.byPath("relay")
	if len(posts) != 2 || !reflect.DeepEqual(posts[0], posts[1]) || settingsCalls.Load() != 1 || observations.Load() != 1 || w.pendingObservation != nil {
		t.Fatal("duplicate admission/observation or stale observation input")
	}
	if !reflect.DeepEqual(notices, []string{"state_error", "bridge_unavailable", "state_error", "clear"}) {
		t.Fatalf("bad status transitions: %v", notices)
	}
	persisted, err := LoadState(path)
	if err != nil || persisted.Pending != nil || persisted.Position(testPeerChat) != 11 {
		t.Fatal("checkpoint not recovered")
	}
}

func TestUnreadableStateDoesNotDiscardOrAdvertisePending(t *testing.T) {
	bad := []byte(`{"pending":{"request":{"prompt":"private-canary"}}}`)
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	w, _ := newTestWatch(t, newPendingTestLark())
	w.statePath = path
	w.DeliveryStatus = func(string) { t.Fatal("unknown state reported as a pending batch") }
	if err := w.init(context.Background()); err == nil || strings.Contains(err.Error(), "private-canary") {
		t.Fatalf("invalid state error: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != string(bad) {
		t.Fatal("invalid state was overwritten")
	}
}

type replyRunner struct {
	Runner
	sent [][]string
}

func (f *replyRunner) Output(_ context.Context, args ...string) ([]byte, error) {
	switch args[1] {
	case "+get-user":
		return []byte(`{"ok":true,"data":{"user":{"open_id":"ou_self"}}}`), nil
	case "+chat-list":
		return []byte(`{"ok":true,"data":{"chats":[{"chat_id":"oc_peer","name":"小林"},{"chat_id":"oc_bot","name":"小林","p2p_target_type":"bot"}]}}`), nil
	case "+messages-send":
		f.sent = append(f.sent, args)
		return []byte(`{"ok":true,"data":{"message_id":"om_1"}}`), nil
	default:
		return nil, fmt.Errorf("unexpected call")
	}
}

func TestApprovedPrivateText(t *testing.T) {
	items := []sighting{{chat: P2PChat{ChatID: "oc_group"}}, {chat: P2PChat{ChatID: "oc_peer"}}}
	if !reflect.DeepEqual(replyChats(items, map[string]bool{"oc_group": true}), map[int]string{2: "oc_peer"}) {
		t.Fatal("group must not be a reply target")
	}
	f := &replyRunner{}
	l := NewLark(f)
	for _, pair := range [][2]string{{"ou_other", "oc_peer"}, {"ou_self", "oc_bot"}, {"ou_self", "oc_group"}} {
		if l.SendPrivateText(context.Background(), pair[0], pair[1], "小林", "测试", "key") == nil {
			t.Fatal("invalid target")
		}
	}
	if err := l.SendPrivateText(context.Background(), "ou_self", "oc_peer", "小林", "你好", "key"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.sent, [][]string{{"im", "+messages-send", "--as", "user", "--chat-id", "oc_peer", "--msg-type", "text", "--content", `{"text":"你好"}`, "--idempotency-key", "key"}}) {
		t.Fatal("unexpected CLI invocation")
	}
}
