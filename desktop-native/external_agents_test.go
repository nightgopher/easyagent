package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLiveExternalAgentsSettingsRendersCards(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Data["external-agents"] = map[string]any{
		"agents": []nativeExternalAgentStatus{
			{
				ID:          "claude",
				Name:        "Claude Code",
				Binary:      "claude",
				Description: "Anthropic 的编程 Agent 命令行（claude）",
				LoginHint:   "第一次用之前，先在终端运行 claude /login 登录。",
				Installed:   true,
				Version:     "2.1.311",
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
				Installed:   true,
				Version:     "0.177.3",
				Enabled:     true,
				AuthStatus:  "configured",
			},
			{
				ID:          "agy",
				Name:        "Antigravity",
				Binary:      "agy",
				Description: "Google Antigravity 的命令行（agy）",
				Installed:   true,
				Version:     "1.6.1",
				Enabled:     true,
				AuthStatus:  "configured",
			},
		},
	}
	a.openSettings("external-agents")
	tt := ui.NewTester(a.View, 1240, 820)
	for _, want := range []string{"Claude Code", "Codex", "Antigravity", "已安装", "检查登录状态", "开始对话"} {
		if !tt.HasText(want) {
			t.Fatalf("live external-agents page missing %q", want)
		}
	}
}
