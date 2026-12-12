package feishu

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	"github.com/nightgopher/easyagent/internal/larkwatch"
)

type watchMessenger interface {
	SelfOpenID(context.Context) (string, error)
	P2PChats(context.Context) ([]larkwatch.P2PChat, error)
	SendPrivateText(context.Context, string, string, string, string, string) error
}

func (h *Handler) messenger() watchMessenger {
	if h.watchCLI != nil {
		return h.watchCLI
	}
	return larkwatch.NewLark(larkwatch.ExecRunner{Bin: os.Getenv("EA_LARKWATCH_LARK_CLI")})
}

type watchReply struct {
	id, owner, user, chat, name, text, cardID, messageID string
	expires                                              time.Time
	used                                                 bool
}

var draftLine = regexp.MustCompile(`^拟回复\[([1-9][0-9]*)\][：:]\s*(.+)$`)

func (h *Handler) offerWatchReplies(ctx context.Context, req RelayRequest, owner, answer string) string {
	if req.RequestID == "" || owner == "" || owner != h.ownerOpenID() {
		return answer
	}
	drafts := map[string]string{}
	for _, line := range strings.Split(answer, "\n") {
		match := draftLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		n, err := strconv.Atoi(match[1])
		chat := req.ReplyChats[n]
		if err != nil || !strings.HasPrefix(chat, "oc_") {
			continue
		}
		text := strings.TrimSpace(match[2])
		if _, dup := drafts[chat]; dup || utf8.RuneCountInString(text) > 1500 || strings.ContainsAny(text, "\x00\r") {
			text = ""
		}
		drafts[chat] = text
	}
	if len(drafts) == 0 {
		return answer
	}
	const unavailable = "\n\n草稿未发送。无法创建确认卡，请检查核心主机的飞书登录、私聊对象和草稿格式。"
	cli := h.messenger()
	read, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	user, err := cli.SelfOpenID(read)
	if err != nil || user != req.WatchUser {
		return answer + unavailable
	}
	chats, err := cli.P2PChats(read)
	if err != nil {
		return answer + unavailable
	}
	for _, c := range chats {
		text := drafts[c.ChatID]
		if text == "" || c.IsBotChat || strings.TrimSpace(c.Name) == "" {
			continue
		}
		d := watchReply{owner: owner, user: user, chat: c.ChatID, name: c.Name, text: text,
			id: notificationID(h.appID, c.ChatID, req.RequestID, "watch-reply"), expires: time.Now().Add(10 * time.Minute)}
		if h.sendWatchCard(ctx, d) == nil {
			delete(drafts, c.ChatID)
		}
	}
	if len(drafts) > 0 {
		return answer + unavailable
	}
	return answer + "\n\n草稿已提交确认，尚未发送给对方。"
}

func watchReplyCard(d watchReply, status string) map[string]any {
	line := func(s string) any { return map[string]any{"tag": "div", "text": plainText(s)} }
	elements := []any{line("飞书私聊 · 以你的身份发送"), line("收件人：" + d.name + "（" + d.chat + "）"), line(d.text)}
	if status == "" {
		button := func(label, style, choice string) any {
			return map[string]any{"tag": "button", "text": plainText(label), "type": style, "behaviors": []any{map[string]any{"type": "callback", "value": map[string]string{"watch_reply": d.id, "decision": choice}}}}
		}
		elements = append(elements, button("确认发送", "primary", "allow"), button("不发送", "default", "deny"), line("10 分钟内有效，超时不发送。"))
	} else {
		elements = append(elements, line(status))
	}
	return map[string]any{"schema": "2.0", "config": map[string]any{"update_multi": true}, "body": map[string]any{"elements": elements}}
}

func (h *Handler) sendWatchCard(ctx context.Context, d watchReply) error {
	h.approvalsMu.Lock()
	if h.watchReplies == nil {
		h.watchReplies = make(map[string]*watchReply)
	}
	for k, v := range h.watchReplies {
		if time.Now().After(v.expires) {
			delete(h.watchReplies, k)
		}
	}
	if h.watchReplies[d.id] != nil {
		h.approvalsMu.Unlock()
		return errors.New("duplicate draft")
	}
	h.watchReplies[d.id] = &d
	h.approvalsMu.Unlock()
	send, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cid, err := h.client.createCardKitCard(send, watchReplyCard(d, ""))
	var mid string
	if err == nil && cid != "" {
		mid, err = h.client.sendCardKitMessage(send, d.owner, cid, "")
	}
	h.approvalsMu.Lock()
	defer h.approvalsMu.Unlock()
	if err != nil || mid == "" {
		delete(h.watchReplies, d.id)
		return errors.New("cannot deliver watch card")
	}
	d.cardID, d.messageID = cid, mid
	// Release the draft even if there is no further inbox activity.
	time.AfterFunc(time.Until(d.expires), func() {
		h.approvalsMu.Lock()
		defer h.approvalsMu.Unlock()
		if h.watchReplies[d.id] == &d {
			delete(h.watchReplies, d.id)
		}
	})
	return nil
}

// HandleCardAction has already checked the paired operator. Bind the decision
// to the original private message and consume it before starting any CLI work.
func (h *Handler) handleWatchReply(event *callback.CardActionTriggerEvent) *callback.CardActionTriggerResponse {
	e := event.Event
	id := stringValue(e.Action.Value["watch_reply"])
	decision := stringValue(e.Action.Value["decision"])
	h.approvalsMu.Lock()
	p := h.watchReplies[id]
	if p == nil || p.used || time.Now().After(p.expires) || p.owner != e.Operator.OpenID || e.Context == nil || p.messageID == "" || e.Context.OpenMessageID != p.messageID || (decision != "allow" && decision != "deny") {
		h.approvalsMu.Unlock()
		return cardToast("warning", "草稿已处理、已过期或卡片不匹配")
	}
	p.used = true
	d := *p
	h.approvalsMu.Unlock()
	go func() {
		status := "已取消，未发送"
		if decision == "allow" {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			if !h.access.Allowed(d.owner) || h.messenger().SendPrivateText(ctx, d.user, d.chat, d.name, d.text, d.id) != nil {
				status = "未确认发送成功，请先检查原会话和飞书权限，避免重复发送。"
			} else {
				status = "已发送"
			}
			cancel()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = h.client.updateCardKitCard(ctx, d.cardID, watchReplyCard(d, status), 2)
	}()
	if decision == "deny" {
		return cardToast("success", "已取消，未发送")
	}
	return cardToast("success", "已确认，正在发送")
}
