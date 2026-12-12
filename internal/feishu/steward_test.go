package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestStewardOwnerDispatchAndReview(t *testing.T) {
	ctx := context.Background()
	h := &Handler{appID: "app", access: &OwnerAccess{state: ownerState{Owner: "owner"}}, outbox: &notificationOutbox{path: filepath.Join(t.TempDir(), "events.db"), appID: "app"}}
	key := h.messageRequestID("incoming")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/agents/steward/session":
			fmt.Fprint(w, `{"session_id":"steward"}`)
		case "/chat/stream":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["session_id"] != "steward" || body["request_id"] != key || body["prompt"] != "写稿" || body["channel"] != "feishu" {
				t.Error("unexpected task")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: text_delta\ndata: {\"text_delta\":\"已派单\"}\n\nevent: done\ndata: {}\n\n")
		case "/sessions/steward/review":
			if r.URL.Query().Get("request_id") != key {
				t.Error("wrong batch")
			}
			fmt.Fprint(w, `{"state":"ready","report":"文稿待核对"}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer api.Close()
	h.piAgentURL = api.URL
	h.httpClient = api.Client()
	for _, pair := range [][2]string{{"owner", "group"}, {"other", "p2p"}} {
		require.Contains(t, h.handleSlashCommand(ctx, "chat", pair[0], pair[1], "incoming", "/管家 写稿"), "仅支持")
	}
	require.Equal(t, "已派单", h.handleSlashCommand(ctx, "chat", "owner", "p2p", "incoming", "/管家 写稿"))
	for range 2 {
		require.True(t, h.fetchReview(ctx, "chat", "owner", "incoming", "steward", key))
	}
	db, err := h.outbox.open(ctx)
	require.NoError(t, err)
	defer db.Close()
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM notifications WHERE chat_id='chat' AND body=?", "管家初审\n文稿待核对").Scan(&count))
	require.Equal(t, 1, count)
}

func TestPrivateRecipientKeepsProjectAndOrdinaryRoutes(t *testing.T) {
	dir := t.TempDir()
	h := &Handler{appID: "app", access: &OwnerAccess{state: ownerState{Owner: "owner"}}, routesFile: filepath.Join(dir, "chat.json"), routes: map[string]*ChatRoute{"chat": {SessionID: "original"}, "project": {ProjectRoot: "/project"}}}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/settings/steward":
			fmt.Fprint(w, `{"recipient":"writer"}`)
		case "/sessions":
			var input map[string]string
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["agent_id"] != "writer" || input["channel"] != "feishu" {
				t.Error("unexpected session")
			}
			fmt.Fprint(w, `{"id":"writer-session"}`)
		case "/chat/stream":
			var input map[string]string
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["session_id"] != "writer-session" {
				t.Error("unexpected route")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: text_delta\ndata: {\"text_delta\":\"稿件已完成\"}\n\nevent: done\ndata: {}\n\n")
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer api.Close()
	h.piAgentURL = api.URL
	h.httpClient = api.Client()
	_, handled := h.privateRecipient(context.Background(), "project", "owner", "p", "hi")
	require.False(t, handled)
	_, handled = h.privateRecipient(context.Background(), "chat", "other", "x", "hi")
	require.False(t, handled)
	result, handled := h.privateRecipient(context.Background(), "chat", "owner", "c", "hi")
	require.True(t, handled)
	require.Equal(t, "稿件已完成", result)
	require.Equal(t, "original", h.getRoute("chat").SessionID)
	require.Equal(t, "writer-session", h.getRoute("expert/chat/writer").SessionID)
}
