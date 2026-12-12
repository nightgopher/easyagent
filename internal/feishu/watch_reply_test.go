package feishu

import (
	"context"
	"encoding/json"
	"github.com/nightgopher/easyagent/internal/larkwatch"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type watchFake struct{ sent chan []string }

func (f watchFake) SelfOpenID(context.Context) (string, error) { return "ou_watch", nil }
func (f watchFake) P2PChats(context.Context) ([]larkwatch.P2PChat, error) {
	return []larkwatch.P2PChat{{ChatID: "oc_private", Name: "小林"}, {ChatID: "oc_bot", Name: "机器人", IsBotChat: true}}, nil
}
func (f watchFake) SendPrivateText(_ context.Context, user, chat, name, text, key string) error {
	f.sent <- []string{user, chat, name, text, key}
	return nil
}

func TestWatchReplyOwnerApproval(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeEvent(w, "accepted", `{"session_id":"session","run_id":"run"}`)
		writeEvent(w, "done", `{"final_message":{"text":"拟回复[1]：明天见。\n拟回复[2]：不能发给群聊"}}`)
	}))
	defer core.Close()
	for _, choice := range []string{"allow", "deny", "expired"} {
		t.Run(choice, func(t *testing.T) {
			f := &relayFeishu{}
			h := relayHandler(t, core, f)
			cli := watchFake{make(chan []string, 2)}
			h.watchCLI = cli
			req := RelayRequest{SessionID: "session", Prompt: "hello", RequestID: "batch", WatchUser: "ou_watch", ReplyChats: map[int]string{1: "oc_private"}}
			_, err := h.Relay(context.Background(), req)
			require.NoError(t, err)
			require.Len(t, h.watchReplies, 1)
			cards, receivers, _ := f.snapshot()
			for _, to := range receivers {
				require.Equal(t, "ou_owner", to)
			}
			var id string
			for _, c := range cards {
				if strings.Contains(c, "确认发送") {
					require.Contains(t, c, "小林")
					require.Contains(t, c, "明天见。")
					require.NotContains(t, c, "不能发给群聊")
					var body struct {
						Body struct {
							Elements []struct {
								Behaviors []struct{ Value map[string]string }
							}
						}
					}
					require.NoError(t, json.Unmarshal([]byte(c), &body))
					for _, el := range body.Body.Elements {
						if len(el.Behaviors) > 0 {
							id = el.Behaviors[0].Value["watch_reply"]
						}
					}
				}
			}
			require.NotEmpty(t, id)
			click := func(actor, msg, action string) string {
				e := approvalEvent("unused", action, actor, msg)
				e.Event.Action.Value = map[string]any{"watch_reply": id, "decision": action, "text": "篡改正文", "chat_id": "oc_other"}
				r, err := h.HandleCardAction(context.Background(), e)
				require.NoError(t, err)
				return r.Toast.Type
			}
			require.NotEqual(t, "success", click("ou_other", "om_relay", "allow"))
			require.NotEqual(t, "success", click("ou_owner", "wrong", "allow"))
			require.Empty(t, cli.sent)
			if choice == "expired" {
				h.watchReplies[id].expires = time.Now().Add(-time.Second)
				require.Equal(t, "warning", click("ou_owner", "om_relay", "allow"))
				require.Empty(t, cli.sent)
				return
			}
			require.Equal(t, "success", click("ou_owner", "om_relay", choice))
			require.Equal(t, "warning", click("ou_owner", "om_relay", "allow"))
			require.Eventually(t, func() bool {
				cards, _, _ := f.snapshot()
				want := "已取消，未发送"
				if choice == "allow" {
					want = "已发送"
				}
				return strings.Contains(cards[len(cards)-1], want)
			}, 2*time.Second, 10*time.Millisecond)
			if choice == "allow" {
				require.Len(t, cli.sent, 1)
				require.Equal(t, []string{"ou_watch", "oc_private", "小林", "明天见。", id}, <-cli.sent)
			}
			require.Empty(t, cli.sent)
		})
	}
}
