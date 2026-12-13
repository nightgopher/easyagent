package main

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// desktopStewardID mirrors internal/agentdata.StewardID; the desktop is a
// separate module and cannot import it.
const desktopStewardID = "agent-steward"

// openSteward resolves the steward's single managed session through the
// server (which also consolidates stray duplicates) and opens it. The
// steward never gets a second conversation.
func (a *preview) openSteward() { a.openStewardDraft("") }

func (a *preview) openStewardDraft(draft string) { a.openStewardWithContext(draft, nil) }
func (a *preview) openStewardWithContext(draft string, web *webContext) {
	if !a.Live.Connected {
		return
	}
	origin := a.current()
	if origin.RemoteID == "" && origin.AgentID != desktopStewardID && (origin.Draft != "" || len(origin.Attachments) > 0 || len(origin.FileReferences) > 0) {
		// Persist the original conversation's identity first, without sending its
		// draft to a model or carrying it into the steward conversation.
		a.createBoundSession("", origin.Workspace, origin.Application, origin.AgentID, func(created *session) {
			if a.current() == created {
				a.openStewardWithContext(draft, web)
			}
		})
		return
	}
	a.operation("steward", "POST", "/agents/steward/session", map[string]any{}, func(v any) {
		if a.current() != origin {
			return
		}
		sessionID := str(object(v)["session_id"])
		if sessionID == "" {
			a.Live.Error = "无法打开管家会话"
			return
		}
		if v := object(v)["policy"]; v != nil {
			a.Live.Data["steward-policy"] = v
		}
		a.Search = ""
		delete(a.Live.Data, "steward-attention")
		delete(a.Live.ResourceErrors, "steward-attention")
		a.openSessionSearchHit(sessionSearchHit{SessionID: sessionID})
		a.current().AgentID = desktopStewardID
		if web != nil {
			s := a.current()
			if s.WebContext != nil {
				a.Live.Error = "管家已有待发送的上下文，已保留原内容"
				return
			}
			s.WebContext = web
			s.StewardOverview = false
			a.ReturnToComposer = true
		}
		if draft != "" {
			s := a.current()
			s.StewardOverview = false
			if !strings.HasSuffix(s.Draft, draft) {
				if s.Draft != "" {
					s.Draft += "\n\n"
				}
				s.Draft += draft
			}
			a.ReturnToComposer = true
		}
	})
}

func stewardAttentionLabel(item nativeWorkItem) string {
	switch item.Attention {
	case "approval", "confirmation":
		return "待审批"
	case "interrupted":
		return "执行中断"
	case "cancelled":
		return "已取消"
	case "session_missing":
		return "会话已移除"
	case "failed":
		return "执行失败"
	case "waiting_answer":
		return "等待回答"
	case "blocked":
		return "已阻塞"
	case "waiting_review":
		return "待验收"
	default:
		if item.RunState == "running" {
			return "执行中"
		}
		return "待处理"
	}
}

func (a *preview) stewardAttentionItems() []nativeWorkItem {
	l := a.Live
	if l == nil || !l.Connected {
		return nil
	}
	raw := l.Data["steward-attention"]
	if raw == nil {
		return nil
	}
	page := businessDecode[nativeWorkPage](raw)
	return page.Items
}

func (a *preview) stewardAttentionStrip() {
	l := a.Live
	ui.Watch(live(func() bool {
		return l != nil && l.Connected && l.Data["steward-attention"] == nil && !l.Loading["steward-attention"] && l.ResourceErrors["steward-attention"] == ""
	}), func(load, _ bool) {
		if load {
			a.resource("steward-attention", "/work?view=attention&limit=6")
			touch()
		}
	})
	items := derived(a.stewardAttentionItems)
	ui.Show(live(func() bool { return len(items.Get()) > 0 }), func() {
		ui.Column().Style(s.Padding(10, 20), s.Gap(8), s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(live(func() string { return fmt.Sprintf("待你拍板（%d 项）", len(items.Get())) })).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
				ui.Spacer()
				flatButton("refresh", "刷新").Style(s.FontSize(11)).Disabled(live(func() bool { return l.Loading["steward-attention"] })).OnClick(tap(func() {
					delete(l.Data, "steward-attention")
					delete(l.ResourceErrors, "steward-attention")
					a.resource("steward-attention", "/work?view=attention&limit=6")
				}))
				flatButton("sparkle", "让管家汇总").Style(s.FontSize(11)).OnClick(tap(func() {
					a.current().Draft = "请汇总当前待处理任务的最新进展和阻塞项，并给出下一步建议"
					a.ReturnToComposer = true
				}))
				flatButton("activity", "全部任务").Style(s.FontSize(11)).OnClick(tap(a.openWork))
			})
			ui.For(indexedItems(live(func() []nativeWorkItem {
				rows := items.Get()
				return rows[:min(len(rows), 3)]
			})), func(row indexed[nativeWorkItem]) int { return row.Index }, func(row indexed[nativeWorkItem]) {
				item := row.Item
				ui.Row().Key("steward-attn-"+item.ID).Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					a.accentBadge(stewardAttentionLabel(item))
					title := item.Title
					if title == "" {
						title = item.SessionID
					}
					ui.Text(title).Style(s.FontSize(12), s.MaxLines(1), s.Grow(1), s.MinWidth(0))
					if !item.SessionMissing && item.SessionID != "" {
						flatButton("arrow-right", "去处理").Style(s.FontSize(11)).OnClick(tap(func() { a.openWorkSession(item) }))
					}
				})
			})
		})
	}, func() {

		return

	})
}

func (a *preview) openAgentConversation(definition nativeBusinessAgent) {
	if !internalLinkID.MatchString(definition.ID) {
		a.Live.Error = "Agent 标识无效"
		return
	}
	if definition.Disabled {
		a.Live.Error = "该 Agent 已停用，请在专家 设置中启用。"
		return
	}
	origin := a.current()
	if origin.RemoteID == "" && origin.AgentID != definition.ID && (origin.Draft != "" || len(origin.Attachments) > 0 || len(origin.FileReferences) > 0) {
		// Persist the original conversation's identity first, without sending its
		// draft to a model or carrying it into a different agent's conversation.
		a.createBoundSession("", origin.Workspace, origin.Application, origin.AgentID, func(*session) { a.openAgentConversation(definition) })
		return
	}
	// Refresh host metadata so a conversation created on another client can be
	// reused too. Do not overwrite this client's in-memory conversation drafts.
	a.operation("agent-session", "GET", "/sessions", nil, func(v any) {
		if a.current() != origin {
			return
		}
		var newest *sessionSearchHit
		var latest time.Time
		for _, raw := range list(v) {
			meta := object(raw)
			stamp, _ := time.Parse(time.RFC3339, sessionActivityTime(meta))
			if str(meta["agent_id"]) != definition.ID || boolean(meta["archived"]) || str(meta["id"]) == "" {
				continue
			}
			if newest == nil || stamp.After(latest) {
				newest = &sessionSearchHit{SessionID: str(meta["id"]), Title: str(meta["title"]), Workspace: str(meta["workspace"])}
				latest = stamp
			}
		}
		a.Search = ""
		if newest != nil {
			a.openSessionSearchHit(*newest)
			a.current().AgentID = definition.ID
			return
		}
		a.startBusinessSession(definition.ID)
	})
}

var internalLinkID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// Links only navigate within the current host. They never execute tools, send
// a prompt, change host or open an arbitrary application URL.
func (a *preview) openAgentLink(href string) bool {
	if !strings.HasPrefix(strings.ToLower(href), "easyagent:") {
		return false
	}
	u, err := url.Parse(href)
	invalid := func() bool { a.Live.Error = "会话或 Agent 链接无效"; return true }
	if err != nil || u.Scheme != "easyagent" || u.User != nil || u.Opaque != "" || u.Fragment != "" {
		return invalid()
	}
	if !a.Live.Connected {
		a.Live.Error = "连接当前主机后即可打开此链接"
		return true
	}
	if u.Host == "work" && (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
		a.openWork()
		return true
	}
	id := strings.TrimPrefix(u.Path, "/")
	if !internalLinkID.MatchString(id) || (u.Host != "session" && u.Host != "agent") {
		return invalid()
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return invalid()
	}
	for key, entries := range values {
		if u.Host != "session" || (key != "entry" && key != "q") || len(entries) != 1 {
			return invalid()
		}
	}
	entry, keyword := values.Get("entry"), values.Get("q")
	if entry != "" && !internalLinkID.MatchString(entry) || len([]rune(keyword)) > 256 || strings.ContainsAny(keyword, "\x00\r\n") {
		return invalid()
	}
	origin := a.current()
	if u.Host == "agent" {
		a.operation("navigate-agent", "GET", "/agents/"+pathSegment(id), nil, func(v any) {
			if a.current() != origin {
				return
			}
			a.openAgentConversation(businessDecode[nativeBusinessAgent](v))
		})
		return true
	}
	// Resolve current metadata, including archives, before selecting. A link to
	// a deleted session must not manufacture an empty replacement conversation.
	a.operation("navigate-session", "GET", "/sessions", nil, func(v any) {
		if a.current() != origin {
			return
		}
		for _, raw := range list(v) {
			meta := object(raw)
			if str(meta["id"]) != id {
				continue
			}
			hit := sessionSearchHit{SessionID: id, EntryID: entry, Title: str(meta["title"]), Workspace: str(meta["workspace"]), Archived: boolean(meta["archived"])}
			a.openSessionSearchHit(hit)
			a.Live.SessionSearch.TargetQuery = keyword
			return
		}
		a.Live.Error = "原会话不存在或已删除"
	})
	return true
}
