package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type nativeExternalAgentStatus struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Binary       string `json:"binary"`
	Description  string `json:"description"`
	LoginHint    string `json:"login_hint"`
	InstallHint  string `json:"install_hint"`
	Installed    bool   `json:"installed"`
	BinaryPath   string `json:"binary_path,omitempty"`
	Version      string `json:"version,omitempty"`
	Enabled      bool   `json:"enabled"`
	AuthStatus   string `json:"auth_status"`
	AuthDetail   string `json:"auth_detail,omitempty"`
	SessionCount int    `json:"session_count"`
}

var demoExternalAgents = []nativeExternalAgentStatus{
	{
		ID:          "claude",
		Name:        "Claude Code",
		Binary:      "claude",
		Description: "Anthropic 的编程 Agent 命令行（claude）",
		LoginHint:   "第一次用之前，先在终端运行 claude /login 登录。",
		InstallHint: "npm install -g @anthropic-ai/claude-code",
		Installed:   true,
		Enabled:     true,
		AuthStatus:  "configured",
		AuthDetail:  "已检测到本机 Claude 配置",
	},
	{
		ID:          "codex",
		Name:        "Codex",
		Binary:      "codex",
		Description: "OpenAI 的编程 Agent 命令行（codex）",
		LoginHint:   "第一次用之前，先在终端运行 codex login 登录。",
		InstallHint: "npm install -g @openai/codex",
		Installed:   true,
		Enabled:     true,
		AuthStatus:  "configured",
		AuthDetail:  "已检测到本机 Codex 配置",
	},
	{
		ID:          "agy",
		Name:        "Antigravity",
		Binary:      "agy",
		Description: "Google Antigravity 的命令行（agy）",
		LoginHint:   "第一次用之前，先在终端运行 agy 登录。",
		InstallHint: "在 Antigravity 客户端中安装 agy 命令行",
		Installed:   true,
		Enabled:     true,
		AuthStatus:  "configured",
		AuthDetail:  "已检测到本机 Antigravity 配置",
	},
	{
		ID:          "opencode",
		Name:        "OpenCode",
		Binary:      "opencode",
		Description: "开源的编程 Agent 命令行（opencode）",
		LoginHint:   "第一次用之前，先在终端运行 opencode auth login 登录。",
		InstallHint: "npm install -g @opencode/cli",
		Installed:   false,
		Enabled:     false,
		AuthStatus:  "unknown",
	},
}

func (a *preview) externalAgentsList() []nativeExternalAgentStatus {
	if a.Live == nil {
		return demoExternalAgents
	}
	items := businessDecode[[]nativeExternalAgentStatus](object(a.Live.Data["external-agents"])["agents"])
	if len(items) == 0 {
		return demoExternalAgents
	}
	return items
}

func externalAgentCardKey(item nativeExternalAgentStatus) string {
	return fmt.Sprintf("%s:%v:%v:%s:%s:%d", item.ID, item.Installed, item.Enabled, item.AuthStatus, item.Version, item.SessionCount)
}

func (a *preview) externalAgentsSettings() {
	c := ui.Current()
	a.note("把本机的其他编程 Agent 接进来：可以直接用它们协作对话，也可以让 EasyAgent 把任务外派给它们并保持上下文。它们使用各自的账号和额度。")
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		a.action("刷新全部状态").OnClick(tap(func() {
			if a.Live != nil {
				a.resource("external-agents", "/external-agents")
				c.Toast(a.tr("已刷新"))
			}
		}))
	})
	ui.Column().Style(style.Gap(12), style.Width(style.Fill)).Children(func() {
		ui.For(live(func() []nativeExternalAgentStatus { return a.externalAgentsList() }), externalAgentCardKey, func(agentItem nativeExternalAgentStatus) {
			a.settingsCard("ext-agent-"+agentItem.ID, func() {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12), style.Wrap(true)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(220), style.Gap(4)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
							ui.Text(agentItem.Name).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(style.Palette.Text))
							ui.Text(agentItem.Binary).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Padding(2, 6), style.Radius(4), style.Background(style.Palette.Background))
							if agentItem.Version != "" {
								ui.Text(agentItem.Version).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							}
							if agentItem.SessionCount > 0 {
								ui.Text(fmt.Sprintf("%d 个上下文会话", agentItem.SessionCount)).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
							}
						})
						a.text(agentItem.Description).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						if agentItem.Installed {
							hint := agentItem.LoginHint
							if agentItem.AuthDetail != "" {
								hint = agentItem.AuthDetail + " · " + hint
							}
							a.text(hint).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								a.action("检查登录状态").Key("check-" + agentItem.ID).OnClick(tap(func() {
									if a.Live != nil {
										a.operation("ext-agent-check-"+agentItem.ID, "POST", "/external-agents/"+agentItem.ID+"/check", nil, func(any) {
											a.resource("external-agents", "/external-agents")
											c.Toast(a.tr("检查完成"))
										})
									}
								}))
							})
						} else {
							a.text("安装命令：" + agentItem.InstallHint).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						}
					})
					ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
						if agentItem.Installed {
							ui.Text("已安装").Style(style.FontSize(11), style.TextColor(style.Palette.Accent), style.Padding(3, 8), style.Radius(6), style.Background(style.Palette.Accent.Alpha(.12)))
							enabled := ui.NewSignal(agentItem.Enabled)
							ui.Switch(enabled, "启用").Key("switch-" + agentItem.ID).Label("启用 " + agentItem.Name).OnChange(tap(func() {
								next := enabled.Peek()
								if a.Live != nil {
									a.operation("ext-agent-toggle-"+agentItem.ID, "PUT", "/external-agents/"+agentItem.ID, map[string]any{"enabled": next}, func(any) {
										a.resource("external-agents", "/external-agents")
										c.Toast(a.tr("已保存"))
									})
								}
							}))
							a.primary("开始对话").Key("start-" + agentItem.ID).Disabled(!agentItem.Enabled).OnClick(tap(func() {
								a.startExternalAgentChat(agentItem.ID)
							}))
						} else {
							ui.Text("未安装").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Padding(3, 8), style.Radius(6), style.Background(style.Palette.Background))
							a.action("重新检测").Key("recheck-" + agentItem.ID).OnClick(tap(func() {
								if a.Live != nil {
									a.operation("ext-agent-check-"+agentItem.ID, "POST", "/external-agents/"+agentItem.ID+"/check", nil, func(any) {
										a.resource("external-agents", "/external-agents")
									})
								}
							}))
						}
					})
				})
			})
		})
	})
}

func externalAgentDisplayName(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "agy":
		return "Antigravity"
	case "opencode":
		return "OpenCode"
	default:
		return id
	}
}

func (a *preview) startExternalAgentChat(agentID string) {
	a.closeSettings()
	cur := a.current()
	if cur != nil && len(cur.Messages) > 0 && cur.ExternalAgent != agentID {
		a.newSession()
		cur = a.current()
	}
	if cur != nil {
		cur.ExternalAgent = agentID
		cur.ExternalSessionID = ""
	}
	a.ReturnToComposer = true
}

func externalAgentContextSummary(messages []*message) string {
	var lines []string
	start := max(0, len(messages)-6)
	for _, m := range messages[start:] {
		if m == nil || m.Tool != "" || strings.TrimSpace(m.Text) == "" {
			continue
		}
		role := "Assistant"
		if m.User {
			role = "User"
		}
		text := strings.TrimSpace(m.Text)
		if len(text) > 400 {
			text = text[:400] + "…"
		}
		lines = append(lines, role+": "+text)
	}
	return strings.Join(lines, "\n")
}

func (a *preview) sendExternalAgentPrompt(s *session, text string) {
	if s == nil || s.ExternalAgent == "" || a.Live == nil {
		return
	}
	agentID := s.ExternalAgent
	handoff := ""
	if s.ExternalSessionID == "" && len(s.Messages) > 0 {
		handoff = externalAgentContextSummary(s.Messages)
	}
	sessionKey := s.RemoteID
	if sessionKey == "" {
		sessionKey = fmt.Sprintf("desktop-%d", s.ID)
	}
	if s.Title == "" || s.Title == "新会话" {
		title := strings.TrimSpace(text)
		if runes := []rune(title); len(runes) > 24 {
			title = string(runes[:24]) + "…"
		}
		if title != "" {
			s.Title = title
		}
	}
	s.Draft = ""
	s.Messages = append(s.Messages, &message{User: true, Text: text})
	reply := &message{Text: fmt.Sprintf("正在通过 %s 处理…", externalAgentDisplayName(agentID)), WaitingSince: time.Now()}
	s.Messages = append(s.Messages, reply)
	s.Running = true
	s.Sending = true

	payload := map[string]any{
		"prompt":          text,
		"workspace":       s.Workspace,
		"session_key":     sessionKey,
		"context_summary": handoff,
	}
	if s.ExternalSessionID != "" {
		payload["native_session_id"] = s.ExternalSessionID
	}
	l := a.Live
	epoch, ctx, b := l.epoch, l.hostCtx, l.Client
	go func() {
		var v any
		var err error
		if b == nil {
			err = fmt.Errorf("尚未连接运行主机")
		} else {
			err = b.request(ctx, "POST", "/external-agents/"+agentID+"/run", payload, &v)
		}
		a.post(epoch, func() {
			reply.WaitingSince = time.Time{}
			s.Running = false
			s.Sending = false
			if err != nil {
				a.reportLiveError(err)
				reply.Text = "外部 Agent 调用失败：" + err.Error()
				return
			}
			obj := object(v)
			out := strings.TrimSpace(str(obj["output"]))
			if out == "" {
				out = "（外部 Agent 未返回文本输出）"
			}
			if sid := str(obj["native_session_id"]); sid != "" {
				s.ExternalSessionID = sid
			}
			reply.Text = out
		})
	}()
}
