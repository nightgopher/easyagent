package feishu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (h *Handler) stewardCommand(ctx context.Context, chat, sender, kind, message, prompt string) string {
	if kind != "p2p" || !h.access.Allowed(sender) {
		return "仅支持已配对用户在私聊中使用管家。"
	}
	if prompt == "" || message == "" {
		return "用法：/管家 请文档专家整理活动方案"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.piAgentURL+"/agents/steward/session", strings.NewReader("{}"))
	if err != nil {
		return "无法连接管家。"
	}
	req.Header.Set("Content-Type", "application/json")
	setAgentAuth(req, h.piAgentAPIKey)
	resp, err := h.httpClient.Do(req)
	if err != nil {
		return "无法连接管家。"
	}
	var session struct {
		ID string `json:"session_id"`
	}
	err = json.NewDecoder(resp.Body).Decode(&session)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || session.ID == "" {
		return "无法打开管家，请检查个人管家是否启用。"
	}
	key := h.messageRequestID(message)
	answer, err := h.streamChat(ctx, chat, message, session.ID, prompt, nil, key)
	if err != nil {
		return "管家未能返回回复，请在桌面端查看任务状态。"
	}
	h.outboxMu.Lock()
	worker := h.reviewContext
	h.outboxMu.Unlock()
	if worker != nil && h.outbox != nil {
		go h.watchReview(worker, chat, sender, message, session.ID, key)
	}
	return answer
}

func (h *Handler) watchReview(parent context.Context, chat, sender, message, id, key string) {
	ctx, cancel := context.WithTimeout(parent, 32*time.Minute)
	defer cancel()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !h.access.Allowed(sender) {
			return
		}
		if h.fetchReview(ctx, chat, sender, message, id, key) {
			return
		}
	}
}
func (h *Handler) fetchReview(ctx context.Context, chat, sender, message, id, key string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.piAgentURL+"/sessions/"+url.PathEscape(id)+"/review?request_id="+url.QueryEscape(key), nil)
	if err != nil {
		return true
	}
	setAgentAuth(req, h.piAgentAPIKey)
	resp, err := h.httpClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return resp.StatusCode < 500
	}
	var v struct {
		State, Report string
		Quiet         bool
	}
	if json.NewDecoder(resp.Body).Decode(&v) != nil {
		return false
	}
	if v.State == "pending" {
		return false
	}
	if !v.Quiet && v.State == "ready" && v.Report != "" && h.access.Allowed(sender) {
		if h.enqueueBroadcast(ctx, chat, message, "review-"+key, "管家初审\n"+v.Report) != nil {
			return false
		}
		select {
		case h.outboxWake <- struct{}{}:
		default:
		}
	}
	return true
}

// Ordinary private chats may be routed to a configured expert. Keep their
// sessions separate from project routes and explicit /管家 requests.
func (h *Handler) privateRecipient(ctx context.Context, chat, sender, message, text string) (string, bool) {
	if message == "" || !h.access.Allowed(sender) {
		return "", false
	}
	if route := h.getRoute(chat); route != nil && route.ProjectRoot != "" {
		return "", false
	}
	req, err := http.NewRequestWithContext(ctx, "GET", h.piAgentURL+"/settings/steward", nil)
	if err != nil {
		return "无法读取接待设置。", true
	}
	setAgentAuth(req, h.piAgentAPIKey)
	resp, err := h.httpClient.Do(req)
	if err != nil {
		return "无法读取接待设置。", true
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return "", false
	}
	var p struct{ Recipient string }
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&p) != nil {
		return "无法读取接待设置。", true
	}
	switch p.Recipient {
	case "":
		return "", false
	case "agent-steward":
		return h.stewardCommand(ctx, chat, sender, "p2p", message, text), true
	}
	key := "expert/" + chat + "/" + p.Recipient
	route := h.getRoute(key)
	if route == nil || route.SessionID == "" {
		body, _ := json.Marshal(map[string]string{"channel": "feishu", "application": "business", "agent_id": p.Recipient})
		create, err := http.NewRequestWithContext(ctx, "POST", h.piAgentURL+"/sessions", strings.NewReader(string(body)))
		if err != nil {
			return "无法创建专家会话。", true
		}
		setAgentAuth(create, h.piAgentAPIKey)
		create.Header.Set("Content-Type", "application/json")
		result, err := h.httpClient.Do(create)
		if err != nil {
			return "无法创建专家会话。", true
		}
		defer result.Body.Close()
		var session struct{ ID string }
		if result.StatusCode != 200 || json.NewDecoder(result.Body).Decode(&session) != nil || session.ID == "" {
			return "专家不可用，请在连接器中检查默认接待。", true
		}
		route = &ChatRoute{SessionID: session.ID}
		h.setRoute(key, route)
	}
	reply, err := h.streamChat(ctx, chat, message, route.SessionID, text, nil, h.messageRequestID(message))
	if err != nil {
		return "专家暂时无法回复，请在桌面端查看会话。", true
	}
	return reply, true
}

func (h *Handler) ConnectionActivity() (bool, time.Time) {
	h.access.mu.Lock()
	paired := h.access.state.Owner != ""
	h.access.mu.Unlock()
	h.senderMu.Lock()
	defer h.senderMu.Unlock()
	return paired, h.lastInbound
}
