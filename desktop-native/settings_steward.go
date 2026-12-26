package main

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) policy() map[string]any {
	if a.Live == nil {
		return nil
	}
	return object(a.Live.Data["steward-policy"])
}
func (a *preview) savePolicy(key string, value any) {
	l := a.Live
	if l == nil || !l.Connected || l.Loading["policy-write"] {
		return
	}
	a.Settings.Notice = ""
	a.operation("policy-write", "PUT", "/settings/steward", map[string]any{key: value}, func(v any) {
		l.Data["steward-policy"] = v
		if a.Settings.Tab == "steward" || a.Settings.Tab == "connectors" {
			a.Settings.message("已保存")
		}
	})
}
func (a *preview) policyForm(body func()) {
	l := a.Live
	ui.Show(live(func() bool { return l != nil && (!l.Connected || l.Data["steward-policy"] == nil) }), func() {
		a.note(live(func() string {
			if l.Loading["steward-policy"] {
				return "正在读取主机设置…"
			}
			return "无法读取设置，请检查主机连接与核心版本。"
		}))
		a.action("重新读取").Disabled(live(func() bool { return l.Loading["steward-policy"] })).OnClick(tap(a.loadSettingsPage))
	}, func() {
		remountOn(live(func() string {
			if l == nil {
				return "demo"
			}
			data, _ := json.Marshal([]any{a.policy(), l.ResourceErrors["policy-write"], l.Models, l.Versions["business-agents"], l.Loading["business-agents"]})
			return string(data)
		}), func() {
			ui.Column().Style(style.Gap(10)).Disabled(live(func() bool { return l == nil || l.Loading["policy-write"] || l.Loading["steward-policy"] })).Children(body)
		})
		ui.Show(live(func() bool { return l != nil && l.ResourceErrors["policy-write"] != "" }), func() { a.note("保存失败，已保留原设置。") })
	})
}
func (a *preview) policyToggle(key, title, hint string, invert bool) {
	a.preferenceRow(title, hint, func() {
		value := ui.NewSignal(boolean(a.policy()[key]) != invert)
		ui.Switch(value, "").Label(title).OnChange(tap(func() { a.savePolicy(key, value.Peek() != invert) }))
	})
}
func (a *preview) policyChoice(key, title, hint string, labels, ids []string) {
	current := str(a.policy()[key])
	selected := "已不可用，请重新选择"
	for i, id := range ids {
		if current == id {
			selected = labels[i]
		}
	}
	a.preferenceRow(title, hint, func() {
		a.selectControl(title, &selected, labels).Style(style.Width(205)).OnChange(tap(func() {
			for i, name := range labels {
				if selected == name {
					a.savePolicy(key, ids[i])
					return
				}
			}
		}))
	})
}
func (a *preview) stewardSettings() {
	if a.Live != nil {
		// A policy refresh must not remount the unsaved preference editor.
		a.settingsCard("steward-delegation", a.delegationPreference)
	}
	a.policyForm(func() {
		p := a.policy()
		a.settingsCard("steward-dispatch", func() {
			hint := map[string]string{"": "管家按需要委派，外发前由你确认。", "direct": "委派暂停，保留已保存的偏好。", "delegate": "有合适的专家时，优先交给专家处理。"}[str(p["mode"])]
			a.policyChoice("mode", "处理方式", hint, []string{"智能判断", "管家直接处理", "优先委派专家"}, []string{"", "direct", "delegate"})
			a.policyToggle("quiet", "完成通知", "在桌面提示结果，并向发起派单的飞书私聊回报。", true)
		})
		nativeDisclosure("steward-advanced", a.tr("管家高级选项"), func() {
			if str(p["mode"]) != "direct" {
				a.policyToggle("single", "允许多专家并行", "关闭后，每轮只能新建一个委派任务。", true)
			}
			models := []string{"跟随主机默认模型"}
			if a.Live != nil {
				for _, id := range a.Live.Models {
					if strings.TrimSpace(id) != "" {
						models = append(models, id)
					}
				}
			}
			if id := str(p["model"]); id != "" {
				found := false
				for _, name := range models {
					found = found || name == id
				}
				if !found {
					models = append(models, id)
				}
			}
			a.policyChoice("model", "管家专属模型", "仅用于管家会话，专家沿用各自的模型。", models, append([]string{""}, models[1:]...))
			if str(p["mode"]) == "direct" {
				return
			}
			a.policyToggle("no_summary", "自动汇总", "按同一轮派单收集专家回复。", true)
			if !boolean(p["no_summary"]) {
				a.policyToggle("no_review", "文字初审", "使用管家模型核对需求和回复，不检查文件内容。", true)
				if !boolean(p["no_review"]) {
					a.policyToggle("retry", "初审失败后重试", "仅重试一次文字初审，不重复执行专家任务。", false)
				}
			}
		})
	})
}

func (a *preview) connectorRole() {
	a.policyForm(func() {
		names, ids := []string{"普通对话", "个人管家"}, []string{"", desktopStewardID}
		if a.Live != nil {
			for _, v := range a.businessAgents() {
				if !v.Disabled && v.ID != desktopStewardID {
					label := v.Name
					for _, name := range names {
						if name == label {
							label += " · " + v.ID
							break
						}
					}
					names = append(names, label)
					ids = append(ids, v.ID)
				}
			}
		}
		a.policyChoice("recipient", "默认处理人", "仅影响已配对的飞书私聊，群聊和项目绑定保持原样。", names, ids)
	})
}

func (a *preview) delegationPreference() {
	const key = "business-delegation"
	const path = "/agents/" + desktopStewardID + "/memories"
	l := a.Live
	a.settingsTitle("委派偏好")
	a.note("告诉管家「以后开发用 Codex，写文档用 Antigravity」。只说「这次」就不会改动偏好。")
	a.note("仅供个人管家选择助手，手动选择优先。偏好不会授予执行权限。")
	load := func() { a.resource(key, path+query(map[string]string{"key": "委派偏好"})) }
	remountOn(live(func() string { data, _ := json.Marshal(l.Data[key]); return string(data) }), func() {
		data := object(l.Data[key])
		if l.Data[key] == nil {
			a.action("查看和编辑偏好").Disabled(live(func() bool { return l.Loading[key] })).OnClick(tap(func() {
				a.operation(key, "POST", "/agents/steward", map[string]any{}, func(any) { load() })
			}))
			return
		}
		m := businessDecode[nativeAgentMemory](data["memory"])
		enabled := boolean(data["enabled"])
		if !enabled {
			a.note("管家或记忆已停用，已有偏好仍可查看和忘记。")
		} else if m.Expired {
			a.note("这条偏好已过期，重新保存后生效。")
		}
		draft := m.Content
		busy := live(func() bool { return !l.Connected || l.Loading[key] })
		textArea(&draft).Lines(2, 5).Placeholder(a.tr("你希望管家怎样分配任务？")).Label(a.tr("委派偏好内容")).Style(style.FontSize(13), style.Padding(10), style.Background(style.Palette.Background), style.Radius(7)).Disabled(live(func() bool { return !enabled || busy() })).OnChange(tap(func() {
			a.Settings.DelegationDirty = strings.TrimSpace(draft) != m.Content
		}))
		save := func(forget bool) {
			method, target := "POST", path
			body := map[string]any{"key": "委派偏好", "scope": "agent", "content": strings.TrimSpace(draft)}
			if m.ID != "" {
				method, target = "PUT", path+"/"+m.ID
				body["version"] = m.Version
				if forget {
					method = "DELETE"
					body = map[string]any{"version": m.Version}
				}
			}
			a.operation(key, method, target, body, func(v any) {
				a.Settings.DelegationDirty = false
				if forget {
					v = nil
					a.Settings.message("已忘记委派偏好")
				} else {
					a.Settings.message("管家已记住委派偏好")
				}
				l.Data[key] = map[string]any{"enabled": enabled, "memory": v}
			})
		}
		ui.Row().Style(style.Gap(8), style.Wrap(true)).Disabled(busy).Children(func() {
			if enabled {
				a.primary("保存偏好").Disabled(live(func() bool {
					return strings.TrimSpace(draft) == "" || !m.Expired && strings.TrimSpace(draft) == m.Content
				})).OnClick(tap(func() { save(false) }))
			}
			if m.ID != "" {
				a.action("忘记偏好").OnClick(tap(func() {
					a.requestConfirmation("忘记管家的委派偏好？", "删除保存的偏好和本页未保存的修改。已有对话仍然保留。", func() { save(true) })
				}))
			}
			a.action("重新读取偏好").OnClick(tap(func() {
				if a.Settings.DelegationDirty {
					a.requestConfirmation("放弃未保存的修改？", "重新读取管家当前的委派偏好。", func() { a.Settings.DelegationDirty = false; delete(l.Data, key); load() })
					return
				}
				load()
			}))
		})
	})
	a.note(live(func() string { return l.ResourceErrors[key] }))
}
