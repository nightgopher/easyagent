package main

import (
	"fmt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func capabilityPage(tab string) string {
	switch tab {
	case "agents", "capabilities":
		return tab
	case "connectors", "feishu", "mcp", "web-ai":
		return "connectors"
	}
	return ""
}

// Keep one editor and one dirty-form guard for each capability, whichever
// entry point opened it. Only the navigation chrome differs.
func (a *preview) openCapabilities(tab string) {
	if phoneClient {
		a.openSettings("agents")
		return
	}
	s := &a.Settings
	if tab == "" {
		tab = s.LastCapability
	}
	if capabilityPage(tab) == "" {
		tab = "agents"
	}
	s.Search = ""
	a.openSettings(tab)
	s.CapabilityHub = s.Open && s.Tab == tab
}

func (a *preview) capabilityNavigation() {
	s := &a.Settings
	ui.Row().Style(style.Align(style.Center), style.Gap(10), style.Padding(10, 20), style.BorderWidth(0, 0, 1, 0), style.BorderColor(style.Palette.Border)).Children(func() {
		flatButton("arrow-left", "返回工作区").OnClick(tap(a.closeSettings))
		ui.Spacer()
		for _, tab := range []struct{ id, icon, title string }{{"agents", "user", "专家"}, {"capabilities", "code", "技能"}, {"connectors", "link", "连接器"}} {
			selected := live(func() bool { return capabilityPage(s.Tab) == tab.id })
			flatButton(tab.icon, tab.title).Label("能力页："+tab.title).Checked(selected).Style(style.Padding(8, 16), style.When(selected, style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent))).OnClick(tap(func() {
				if !selected() {
					id := tab.id
					if id == "connectors" && (s.LastConnector == "mcp" || s.LastConnector == "web-ai") {
						id = s.LastConnector
					}
					a.openSettings(id)
				}
			}))
		}
		ui.Spacer()
		ui.Column().Style(style.Width(100))
	})
}
func (a *preview) connectorNavigation() {
	s := &a.Settings
	ui.Row().Style(style.Gap(6)).Children(func() {
		tabs := []businessChoice{{"connectors", "聊天软件"}, {"mcp", "MCP 服务"}}
		if !phoneClient && a.Live != nil {
			tabs = append(tabs, businessChoice{"web-ai", "网页 AI"})
		}
		for _, tab := range tabs {
			selected := live(func() bool { return s.Tab == tab.ID || tab.ID == "connectors" && s.Tab == "feishu" })
			a.action(tab.Label).Style(style.When(selected, style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent))).OnClick(tap(func() {
				if s.Tab != tab.ID {
					a.openSettings(tab.ID)
				}
			}))
		}
		if s.Tab == "connectors" && a.Live != nil {
			ui.Spacer()
			a.note(live(func() string {
				l := a.Live
				if l.ResourceErrors["connector-mcp"] != "" {
					return "MCP 状态未知"
				}
				if l.Data["connector-mcp"] == nil {
					return ""
				}
				return "MCP · " + mcpHealth(object(l.Data["connector-mcp"]))
			}))
			a.action("刷新").Disabled(live(func() bool { return a.Live.Loading["feishu"] || a.Live.Loading["connector-mcp"] })).OnClick(tap(a.loadSettingsPage))
		}
	})
}

func mcpHealth(m map[string]any) string {
	servers := list(m["servers"])
	if len(servers) == 0 {
		return "未配置"
	}
	ready, enabled := 0, 0
	for _, raw := range servers {
		s := object(raw)
		if !boolean(s["enabled"]) {
			continue
		}
		enabled++
		state := str(s["state"])
		if boolean(s["trusted"]) && (state == "connected" || state == "ready") {
			ready++
		}
	}
	if enabled == 0 {
		return "全部停用"
	}
	return fmt.Sprintf("%d/%d 已连接", ready, enabled)
}
