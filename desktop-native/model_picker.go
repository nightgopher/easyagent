package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type nativeModelChoice struct {
	ID, Name, Provider string
	Window             int // known context window in tokens, 0 if unknown
}

// recentModelLimit is how many recently chosen models are listed first.
const recentModelLimit = 3

// thinkingLevels are the picker's discrete 思考强度 levels; "" inherits the
// global configuration from the model settings page.
var thinkingLevels = []struct{ Level, Label string }{
	{"", "默认"}, {"off", "关"}, {"low", "低"}, {"medium", "中"}, {"high", "高"},
}

// thinkingBody maps a picker level to the session thinking request fields.
func thinkingBody(level string) map[string]any {
	switch level {
	case "off":
		return map[string]any{"mode": "disabled"}
	case "low", "medium", "high":
		return map[string]any{"effort": level}
	}
	return map[string]any{}
}

// thinkingLevelFrom maps server thinking fields back to a picker level.
func thinkingLevelFrom(mode, effort string) string {
	switch {
	case mode == "disabled":
		return "off"
	case effort == "low" || effort == "medium" || effort == "high":
		return effort
	}
	return ""
}

// detail is the second line of a choice: provider, ID when it differs from the
// name, and the context window when the host knows it.
func (m nativeModelChoice) detail() string {
	var parts []string
	if m.Provider != "" {
		parts = append(parts, m.Provider)
	}
	if m.ID != "" && m.ID != m.Name && !strings.HasPrefix(m.ID, "ext:") {
		parts = append(parts, m.ID)
	}
	if m.Window > 0 {
		parts = append(parts, formatWindow(m.Window)+" 上下文")
	}
	return strings.Join(parts, " · ")
}

func formatWindow(tokens int) string {
	if tokens >= 1000000 && tokens%1000000 == 0 {
		return fmt.Sprintf("%dM", tokens/1000000)
	}
	return fmt.Sprintf("%dK", (tokens+500)/1000)
}

// rememberModel moves a chosen model to the front of the recent list.
func (l *liveState) rememberModel(id string) {
	recent := []string{id}
	for _, m := range l.RecentModels {
		if m != id && len(recent) < recentModelLimit {
			recent = append(recent, m)
		}
	}
	l.RecentModels = recent
}

func (a *preview) modelChoices(query string) []nativeModelChoice {
	all := map[string]nativeModelChoice{}
	for _, raw := range list(object(a.Live.Data["models"])["models"]) {
		item := object(raw)
		id := str(item["id"])
		if id == "" {
			id = str(item["modelId"])
		}
		if id == "" {
			continue
		}
		name := str(item["name"])
		if name == "" {
			name = id
		}
		all[id] = nativeModelChoice{id, name, str(item["provider"]), int(number(item["context_window"]))}
	}
	var out []nativeModelChoice
	query = strings.ToLower(query)
	// Recently chosen models come first, then the host's order.
	order := []string{}
	seen := map[string]bool{}
	for _, id := range append(append([]string(nil), a.Live.RecentModels...), a.Live.Models...) {
		// A recent model the host no longer offers is skipped.
		if !seen[id] && slices.Contains(a.Live.Models, id) {
			seen[id] = true
			order = append(order, id)
		}
	}
	for _, id := range order {
		choice := all[id]
		if choice.ID == "" {
			choice = nativeModelChoice{ID: id, Name: id}
		}
		if strings.Contains(strings.ToLower(choice.ID+" "+choice.Name+" "+choice.Provider), query) {
			out = append(out, choice)
		}
	}
	// Append enabled & installed external CLI agents when loaded from the host.
	s := a.current()
	if s.AgentID == "" && s.TeamID == "" && s.Application != "business" && a.Live.Data["external-agents"] != nil {
		for _, ext := range a.externalAgentsList() {
			if !ext.Installed || !ext.Enabled || ext.needsLogin() {
				continue
			}
			choice := nativeModelChoice{
				ID:       "ext:" + ext.ID,
				Name:     ext.Name,
				Provider: "外部 Agent · " + ext.Binary,
			}
			if strings.Contains(strings.ToLower(choice.ID+" "+choice.Name+" "+choice.Provider+" "+ext.Binary), query) {
				out = append(out, choice)
			}
		}
	}
	return out
}

const egoChatName = "ChatGPT · ego-lite"

func (m nativeModelChoice) listKey() string {
	if m.ID == "" {
		return "web:" + m.Name
	}
	return "model:" + m.ID
}

// Web research is a client destination. It must never be sent to the
// host as a model ID or saved in the API model history.
func (a *preview) pickerChoices(query string) []nativeModelChoice {
	choices := a.modelChoices(query)
	if phoneClient || a.current().ExternalAgent != "" {
		return choices
	}
	q := strings.ToLower(strings.TrimSpace(query))
	for _, web := range []nativeModelChoice{
		{Name: "ChatGPT 网页版", Provider: "内嵌窗口 · 独立登录"},
		{Name: egoChatName, Provider: "在 ego-lite 中打开 · 使用浏览器登录状态"},
	} {
		if strings.Contains(strings.ToLower(web.Name)+" 网页调研 web", q) {
			choices = append(choices, web)
		}
	}
	return choices
}

func (a *preview) chooseModel(choice nativeModelChoice) {
	if choice.ID != "" {
		a.switchLiveModel(choice.ID)
		return
	}
	a.ModelMenu = false
	a.ModelSearch = ""
	s := a.current()
	if choice.Name == egoChatName {
		draft := strings.TrimSpace(s.Draft)
		if draft == "" {
			a.launchResearch(chatHome, "")
			return
		}
		a.requestConfirmation("将草稿填入 ego-lite 的 ChatGPT？", "将在浏览器中打开新对话，仅填入当前文字草稿，发送前可修改。原草稿会保留。", func() { a.launchResearch(chatHome, draft) })
		return
	}
	a.startWebChat(s.Workspace, chatHome, "", s.Draft)
}

func (a *preview) liveModelPicker(anchor ui.Element) {
	l, s := a.Live, a.current()
	a.menuPanel(anchor, &a.ModelMenu, func(panel ui.Element) {
		panel.Style(style.Width(328))
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			menuCaption("选择模型 · ↑↓ 切换 · Enter 确认")
			ui.Spacer()
			ui.Show(live(func() bool { return l.Loading["model-list"] }), func() {
				ui.Text("刷新中…").Label("正在刷新模型目录").Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.Padding(0, 8))
			})
		})
		input := textInput(&a.ModelSearch).Placeholder("搜索模型…")
		input.Label("搜索模型").AutoFocus().Style(style.Padding(7), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
		input.OnChange(tap(func() { l.ModelIndex = 0; l.ModelJump = true }))
		input.OnTextKey(tapB1(func(k ui.TextKey) bool {
			if input.Composing() || a.current() != s {
				return false
			}
			a.ModelSearch = k.Text()
			choices := a.pickerChoices(a.ModelSearch)
			if len(choices) > 0 {
				if k.Key == ui.KeyUp || k.Key == ui.KeyDown {
					step := 1
					if k.Key == ui.KeyUp {
						step = -1
					}
					l.ModelIndex = (l.ModelIndex + step + len(choices)) % len(choices)
					l.ModelJump = true
					return true
				}
				if k.Key == ui.KeyEnter {
					a.chooseModel(choices[(l.ModelIndex%len(choices)+len(choices))%len(choices)])
					return true
				}
			}
			return false
		}))
		ui.Show(live(func() bool { return l.ResourceErrors["model-list"] != "" }), func() {
			a.note(live(func() string { return l.ResourceErrors["model-list"] }))
			a.action("重试模型目录").OnClick(tap(a.refreshModels))
		})
		choices := derived(func() []nativeModelChoice { return a.pickerChoices(a.ModelSearch) })
		ui.Show(live(func() bool { return len(choices.Get()) == 0 && !l.Loading["model-list"] }), func() { a.note("没有匹配的模型") })
		list := ui.List(choices, nativeModelChoice.listKey, func(choice nativeModelChoice, row ui.ListRow) {
			selected := live(func() bool {
				if s.ExternalAgent != "" {
					return choice.ID == "ext:"+s.ExternalAgent
				}
				return choice.ID != "" && s.Model == choice.ID
			})
			key := choice.ID
			if key == "" {
				key = choice.Name
			}
			ui.ButtonBase().Key(choice.listKey()).Style(
				style.TextColor(style.Palette.Text), style.Width(style.Fill), style.MinWidth(0), style.Padding(8, 10), style.Gap(8), style.Radius(5),
				style.When(selected, style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent)),
				style.When(live(func() bool { return row.Index() == l.ModelIndex }), style.Background(style.Palette.Text.Alpha(.08))),
			).Checked(selected).Label("选择模型：" + key).Disabled(live(func() bool { return l.Loading["model/"+s.RemoteID] })).OnClick(tap(func() { a.chooseModel(choice) })).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(choice.Name).Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0))
					if detail := choice.detail(); detail != "" {
						ui.Text(detail).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0))
					}
				})
				ui.Show(selected, func() { icon("check") })
			})
		}).Label("模型列表").Style(style.MaxHeight(260), style.NoShrink(true))
		type jumpState struct {
			jump         bool
			index, count int
		}
		ui.Watch(live(func() jumpState { return jumpState{l.ModelJump, l.ModelIndex, len(choices.Get())} }), func(state, _ jumpState) {
			if state.count == 0 {
				return
			}
			index := max(0, min(state.index, state.count-1))
			if state.jump || index != state.index {
				list.ScrollTo(index, 0)
				l.ModelIndex = index
				l.ModelJump = false
				touch()
			}
		})
		ui.Row().Style(style.Gap(4), style.Margin(6, 0, 0, 0), style.Align(style.Center)).Children(func() {
			ui.Text("思考强度").Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
			ui.Spacer()
			for _, tl := range thinkingLevels {
				level := tl.Level
				ui.ButtonBase().Key("thinking-"+tl.Label).Label("思考强度："+tl.Label).Style(style.Padding(5, 8), style.Radius(5), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.When(live(func() bool { return s.ThinkingLevel == level }), style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent))).Disabled(live(func() bool { return l.Loading["thinking/"+s.RemoteID] })).OnClick(tap(func() { a.setSessionThinking(level) })).Children(func() {
					ui.Text(tl.Label).Style(style.SingleLine(true))
				})
			}
		})
		ui.Show(live(func() bool { return str(object(l.Data["models"])["source"]) == "configured" }), func() { a.note("仅显示已配置模型，连接尚未验证") })
		a.note(live(func() string { return str(object(l.Data["models"])["notice"]) }))
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			a.action("模型连接设置").OnClick(tap(func() { a.ModelMenu = false; a.openSettings("models") }))
			a.action("外部 Agent 设置").OnClick(tap(func() { a.ModelMenu = false; a.openSettings("external-agents") }))
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8})
}
