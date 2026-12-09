package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type nativeHook struct {
	Event          string   `json:"event"`
	Tool           string   `json:"tool"`
	Command        string   `json:"command"`
	Args           []string `json:"args,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	Enabled        bool     `json:"enabled"`
}

type nativeHookDocument struct {
	Hooks []nativeHook `json:"hooks"`
}

var hookEvents = []struct{ label, value string }{
	{"工具执行前", "before_tool"}, {"工具执行后", "after_tool"},
	{"任务开始", "session_start"}, {"任务结束", "session_end"}, {"上下文压缩前", "pre_compact"},
}

func hookEventLabel(value string) string {
	for _, event := range hookEvents {
		if event.value == value {
			return event.label
		}
	}
	return value
}

func hookEventValue(label string) string {
	for _, event := range hookEvents {
		if event.label == label {
			return event.value
		}
	}
	return ""
}

func (a *preview) loadHookSettings(force bool) {
	l, s := a.Live, &a.Settings
	if l == nil || l.Client == nil {
		return
	}
	if !force && s.HookEpoch == l.epoch && s.HookRevision != "" {
		return
	}
	a.operation("hooks-load", "GET", "/settings/hooks", nil, func(value any) {
		m := object(value)
		data, err := json.Marshal(map[string]any{"hooks": m["hooks"]})
		var doc nativeHookDocument
		if err != nil || json.Unmarshal(data, &doc) != nil || doc.Hooks == nil || str(m["revision"]) == "" {
			s.Error = "无法读取 hooks 配置"
			return
		}
		s.HookDraft, s.HookSaved, s.HookRevision, s.HookEpoch = string(data), string(data), str(m["revision"]), l.epoch
	})
}

func (a *preview) saveHookSettings() {
	l, s := a.Live, &a.Settings
	if l == nil || s.HookEpoch != l.epoch || s.HookRevision == "" {
		return
	}
	var doc nativeHookDocument
	if json.Unmarshal([]byte(s.HookDraft), &doc) != nil || doc.Hooks == nil {
		s.Error = "Hooks 配置无效"
		return
	}
	draft := s.HookDraft
	a.operation("hooks-save", "PUT", "/settings/hooks", map[string]any{"hooks": doc.Hooks, "revision": s.HookRevision}, func(value any) {
		m := object(value)
		if str(m["revision"]) == "" {
			s.Error = "保存结果无效，请重新加载"
			return
		}
		s.HookRevision, s.HookSaved = str(m["revision"]), draft
		s.message("Hooks 已保存，下次对应事件生效")
	})
}

func (a *preview) hookItems() []nativeHook {
	var doc nativeHookDocument
	_ = json.Unmarshal([]byte(a.Settings.HookDraft), &doc)
	return doc.Hooks
}

func (a *preview) setHookItems(items []nativeHook) {
	if items == nil {
		items = []nativeHook{}
	}
	data, _ := json.Marshal(nativeHookDocument{Hooks: items})
	a.Settings.HookDraft = string(data)
}

// Compare the editable values as displayed, before validation or wire-format normalization.
type hookForm struct {
	HookEvent, HookTool, HookCommand, HookArgs, HookTimeout string
	HookEnabled                                             bool
}

func (s *settingsState) hookFormDirty() bool {
	return s.HookFormOpen && s.hookForm != s.HookBaseline
}

func (s *settingsState) hooksDirty() bool {
	return s.hookFormDirty() || s.HookRevision != "" && s.HookDraft != s.HookSaved
}

func (a *preview) cancelHookEdit() {
	s := &a.Settings
	cancel := func() { s.HookFormOpen = false }
	if s.hookFormDirty() {
		a.requestConfirmation("放弃未保存的修改？", "取消编辑将丢弃此 Hook 表单中的修改。", cancel)
		return
	}
	cancel()
}

func (a *preview) editHook(index int) {
	s := &a.Settings
	h := nativeHook{Event: "before_tool", Tool: "*", TimeoutSeconds: 10, Enabled: true}
	items := a.hookItems()
	if index >= 0 && index < len(items) {
		h = items[index]
	} else {
		index = -1
	}
	s.HookEditIndex, s.HookFormOpen = index, true
	s.HookEvent = hookEventLabel(h.Event)
	s.HookTool, s.HookCommand, s.HookArgs, s.HookEnabled = h.Tool, h.Command, strings.Join(h.Args, "\n"), h.Enabled
	if h.TimeoutSeconds == 0 {
		h.TimeoutSeconds = 10
	}
	s.HookTimeout = strconv.Itoa(h.TimeoutSeconds)
	s.HookBaseline = s.hookForm
}

func (a *preview) applyHookForm() {
	s := &a.Settings
	timeout, err := strconv.Atoi(strings.TrimSpace(s.HookTimeout))
	event := hookEventValue(s.HookEvent)
	tool := strings.TrimSpace(s.HookTool)
	if event != "before_tool" && event != "after_tool" && tool == "" {
		tool = "*"
	}
	if err != nil || timeout < 1 || timeout > 60 || tool == "" || strings.TrimSpace(s.HookCommand) == "" || event == "" {
		s.Error = "请填写工具名、命令和 1–60 秒的超时"
		return
	}
	var args []string
	if s.HookArgs != "" {
		args = strings.Split(strings.ReplaceAll(s.HookArgs, "\r\n", "\n"), "\n")
	}
	h := nativeHook{Event: event, Tool: tool, Command: strings.TrimSpace(s.HookCommand), Args: args, TimeoutSeconds: timeout, Enabled: s.HookEnabled}
	items := a.hookItems()
	if s.HookEditIndex < 0 {
		items = append(items, h)
	} else if s.HookEditIndex < len(items) {
		items[s.HookEditIndex] = h
	} else {
		s.Error = "Hook 已变化，请重新加载"
		return
	}
	a.setHookItems(items)
	s.HookFormOpen = false
	a.saveHookSettings()
}

func (a *preview) liveHookSettings() {
	l, s := a.Live, &a.Settings
	a.note("Hooks 以当前主机账号运行，不经过工具审批，可读取工具参数；请只配置你信任的程序。")
	ui.For(indexedItems(func() []string { return []string{"hooks-load", "hooks-save"} }), func(entry indexed[string]) int { return entry.Index }, func(entry indexed[string]) {
		_, key := entry.Index, entry.Item

		ui.Show(live(func() bool { return l.ResourceErrors[key] != "" }), func() {
			ui.Text(live(func() string { return l.ResourceErrors[key] })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
		})

	})
	ui.Show(live(func() bool { return !(l.Client == nil) }), func() {
		ui.Show(live(func() bool { return !(l.Loading["hooks-load"]) }), func() {
			ui.Show(live(func() bool { return !(s.HookEpoch != l.epoch || s.HookRevision == "") }), func() {
				busy := derived(func() bool { return l.Loading["hooks-save"] })
				ui.Show(busy.Get, func() { a.note("正在保存 Hooks…") })
				items := derived(func() []nativeHook { return a.hookItems() })
				a.heading(func() string { return fmt.Sprintf("已配置 Hooks · %d", len(items.Get())) })
				ui.Show(live(func() bool { return !s.HookFormOpen }), func() {

					ui.Show(func() bool { return len(items.Get()) == 0 }, func() {
						ui.Column().Style(style.Gap(4), style.Padding(12), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
							a.text("还没有配置 Hook。").Style(style.FontWeight(600))
							a.note("新建一个 Hook，指定事件发生时要运行的命令。")
						})
					})
					ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
						ui.Show(live(func() bool { return !busy.Get() && s.HookDraft != s.HookSaved }), func() {
							a.primary("重试保存 Hooks").OnClick(tap(a.saveHookSettings))
							a.action("新建 Hook").Disabled(busy.Get).OnClick(tap(func() { a.editHook(-1) }))
						}, func() {
							a.primary("新建 Hook").Disabled(busy.Get).OnClick(tap(func() { a.editHook(-1) }))
						})
						a.action("重新加载 Hooks").Disabled(busy.Get).OnClick(tap(func() {
							if s.HookDraft != s.HookSaved {
								a.requestConfirmation("放弃未保存的 Hooks 修改？", "重新加载会替换当前编辑内容。", func() { a.loadHookSettings(true) })
								return
							}
							a.loadHookSettings(true)
						}))
					})

				})
				ui.For(indexedItems(func() []nativeHook { return items.Peek() }), func(row indexed[nativeHook]) int { return row.Index }, func(row indexed[nativeHook]) {
					i, hook := row.Index, row.Item

					ui.Column().Key(fmt.Sprintf("hook-%d", i)).Style(style.Gap(6), style.Padding(12), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							label := derived(func() string {
								label := hookEventLabel(hook.Event)
								if hook.Event == "before_tool" || hook.Event == "after_tool" {
									label += " · " + hook.Tool
								}
								return label
							})
							ui.Text(label.Get).Style(style.Grow(1), style.MinWidth(0))
							enabled := ui.NewSignal(hook.Enabled)
							ui.Switch(enabled, "").Label(fmt.Sprintf("启用 Hook %d", i+1)).Disabled(live(func() bool { return busy.Get() || s.HookFormOpen })).OnChange(tap(func() {
								updated := a.hookItems()
								if i >= len(updated) {
									return
								}
								updated[i].Enabled = enabled.Peek()
								a.setHookItems(updated)
								a.saveHookSettings()
							}))
							a.action("编辑").Disabled(live(func() bool { return busy.Get() || s.HookFormOpen })).OnClick(tap(func() { a.editHook(i) }))
							a.danger("删除").Disabled(live(func() bool { return busy.Get() || s.HookFormOpen })).OnClick(tap(func() {
								a.requestConfirmation("删除 Hook？", hook.Command, func() {
									updated := a.hookItems()
									if i >= len(updated) {
										return
									}
									updated = append(updated[:i], updated[i+1:]...)
									a.setHookItems(updated)
									a.saveHookSettings()
								})
							}))
						})
						ui.Text(live(func() string { return hook.Command })).Style(style.Font("monospace"), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					})

				})
				ui.Show(live(func() bool { return s.HookFormOpen }), func() {

					ui.Show(live(func() bool { return s.HookEditIndex < 0 }), func() {

						a.heading("新建 Hook")

					}, func() {

						a.heading("编辑 Hook")

					})
					a.dropdown("触发事件", &s.HookEvent, []string{"工具执行前", "工具执行后", "任务开始", "任务结束", "上下文压缩前"})
					ui.Show(live(func() bool { return s.HookEvent == "工具执行前" || s.HookEvent == "工具执行后" }), func() {

						a.input("匹配工具", &s.HookTool, "例如 write，* 匹配全部", false)

					})
					a.input("可执行文件（绝对路径）", &s.HookCommand, "例如 /usr/local/bin/check", false)
					a.multiline("命令参数（每行一个）", &s.HookArgs, 2, 5)
					a.input("超时（秒）", &s.HookTimeout, "10", false)
					checkbox(&s.HookEnabled, "启用此 Hook")
					a.note("标准输入为 JSON；工具执行前退出失败或返回 deny 会阻止工具，其余事件失败仅记录日志。命令不自动经过 shell。")
					ui.Row().Style(style.Gap(8)).Children(func() {
						a.primary("保存 Hook").Disabled(busy.Get).OnClick(tap(a.applyHookForm))
						a.action("取消编辑").Disabled(busy.Get).OnClick(tap(a.cancelHookEdit))
					})

				})
			}, func() {

				a.action("加载 hooks").OnClick(tap(func() { a.loadHookSettings(true) }))
				return

			})
		}, func() {

			a.note("正在加载 hooks…")
			return

		})
	}, func() {

		a.note("请先连接运行主机。")
		return

	})
}
