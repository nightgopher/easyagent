package main

import (
	"fmt"
	"strings"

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
	return businessDecode[[]nativeExternalAgentStatus](object(a.Live.Data["external-agents"])["agents"])
}

func (agent nativeExternalAgentStatus) needsLogin() bool {
	return agent.AuthStatus == "missing" || agent.AuthStatus == "login_required"
}

func externalAgentCardKey(item nativeExternalAgentStatus) string {
	return fmt.Sprintf("%s:%v:%v:%s:%s:%d", item.ID, item.Installed, item.Enabled, item.AuthStatus+":"+item.AuthDetail, item.Version, item.SessionCount)
}

func (a *preview) externalAgentsSettings() {
	c := ui.Current()
	a.note("这些助手在当前运行主机上执行任务，使用各自的账号和额度。你可以直接选择助手，也可以让管家代为委派。")
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		refreshing := live(func() bool { return a.Live != nil && a.Live.Loading["external-agents"] })
		a.action(live(func() string {
			if refreshing() {
				return "正在检测助手…"
			}
			return "刷新全部状态"
		})).Disabled(refreshing).OnClick(tap(func() {
			if a.Live != nil {
				a.resource("external-agents", "/external-agents")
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
							hint := agentItem.AuthDetail
							if hint == "" {
								hint = agentItem.LoginHint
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
							a.text("安装命令："+agentItem.InstallHint).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.TextMuted))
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
							switch agentItem.AuthStatus {
							case "login_required", "missing":
								a.note("请先登录，再重新检测")
							case "unknown", "":
								a.action("试用").Key("start-" + agentItem.ID).Disabled(!agentItem.Enabled).OnClick(tap(func() { a.startExternalAgentChat(agentItem.ID) }))
							default:
								a.primary("开始对话").Key("start-" + agentItem.ID).Disabled(!agentItem.Enabled).OnClick(tap(func() { a.startExternalAgentChat(agentItem.ID) }))
							}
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
	if a.Settings.Open {
		return
	}
	cur := a.current()
	selectAgent := func(target *session) {
		target.ExternalAgent, target.externalChoice = agentID, true
		a.ReturnToComposer = true
	}
	if cur != nil && cur.RemoteID != "" && (cur.AgentID != "" || len(cur.Messages) > 0 && cur.ExternalAgent != agentID) {
		// Session creation is asynchronous. Never change the previous conversation.
		workspace := cur.Workspace
		if cur.AgentID != "" || workspace == "" {
			workspace = a.Live.workspace()
		}
		a.createLiveSessionIn("", workspace, "", selectAgent)
		return
	}
	if cur != nil && a.canUseExternalAgent(cur) {
		selectAgent(cur)
	}
}

func (a *preview) rejectExternalInput(s *session) bool {
	if s.ExternalAgent == "" {
		return false
	}
	a.Live.Error = "当前助手只接收文字。请切回普通模型再添加文件。草稿已保留"
	return true
}

// Check before changing the recipient and again before dispatch, in case an
// attachment or a draft was restored while the model picker was open.
func (a *preview) canUseExternalAgent(s *session) bool {
	switch {
	case s.AgentID != "" || s.TeamID != "" || s.Application == "business" || s.SelectedExpertID != "":
		a.Live.Error = "请在普通对话中使用外部助手。草稿已保留"
	case len(s.Attachments)+len(s.FileReferences) > 0 || s.WebContext != nil || a.Live.Loading["attachments/"+s.RemoteID]:
		a.Live.Error = "外部助手只接收文字。请先移除附件、文件引用或网页上下文。草稿已保留"
	default:
		return true
	}
	return false
}

func (a *preview) sendExternalAgentPrompt(s *session, text string) {
	if s.Running || s.Pending {
		a.Live.Error = "外部 Agent 正在执行，请等待完成或停止当前任务。草稿已保留"
		return
	}
	if !a.canUseExternalAgent(s) {
		return
	}
	if s.RemoteID == "" {
		a.createLiveSession(s.Draft)
		return
	}
	a.dispatchPrompt(s, text, s.Draft, nil, s.ExternalAgent)
}

func externalApprovalText(v any) string {
	args := object(v)
	var lines []string
	known := 0
	for _, field := range [][2]string{{"cwd", "工作目录"}, {"file_path", "文件"}, {"path", "路径"}, {"paths", "文件"}, {"command", "命令"}, {"url", "网址"}, {"pattern", "搜索内容"}, {"reason", "原因"}, {"description", "说明"}} {
		val, ok := args[field[0]]
		if !ok {
			continue
		}
		known++
		if val == nil {
			continue
		}
		text := str(val)
		if text == "" {
			text = pretty(val)
		}
		lines = append(lines, field[1]+"  "+text)
	}
	// A newer host may add approval details this desktop cannot format yet.
	if len(lines) == 0 || known != len(args) {
		return pretty(v)
	}
	return strings.Join(lines, "\n")
}
