package main

import (
	"fmt"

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
								a.closeSettings()
								if cur := a.current(); cur != nil && cur.Draft == "" {
									cur.Draft = fmt.Sprintf("请调用外部 Agent（%s）协助处理：", agentItem.ID)
								}
								a.ReturnToComposer = true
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
