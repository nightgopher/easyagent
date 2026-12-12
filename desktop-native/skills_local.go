package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const localSkillsKey = "local-skills"

// loadLocalSkills reads every skill in the host's global skill directories. The market's own
// "installed" list only knows skills it installed, so it cannot be used for this view.
func (a *preview) loadLocalSkills() { a.marketRead(localSkillsKey, "/skills/local", nil) }

// refreshSkillLists reloads both lists after a skill is installed or removed: the market view
// marks installed skills from the market list, "my skills" shows the host's whole directory.
func (a *preview) refreshSkillLists() {
	a.loadLocalSkills()
	a.marketRead("installed", "/skills/market/installed", nil)
}

func skillOriginLabel(origin string) string {
	switch origin {
	case "agents":
		return "个人 · .agents"
	case "claude":
		return "个人 · .claude（与 Claude Code 共用）"
	default:
		return "自定义目录"
	}
}

func skillSourceLabel(skill map[string]any) string {
	if boolean(skill["managed"]) {
		return "市场安装"
	}
	switch str(skill["origin"]) {
	case "agents":
		return "个人技能"
	case "claude":
		return "Claude Code"
	default:
		return "自定义目录"
	}
}

type localSkillGroup struct {
	Skill  map[string]any
	Copies []map[string]any
}

// Keep the host's loading precedence, including when its selected copy is disabled.
func groupLocalSkills(skills []any) []localSkillGroup {
	groups := make([]localSkillGroup, 0, len(skills))
	byPath := map[string]int{}
	for _, raw := range skills {
		skill := object(raw)
		if str(skill["shadowed_by"]) == "" {
			byPath[str(skill["path"])] = len(groups)
			groups = append(groups, localSkillGroup{Skill: skill})
		}
	}
	for _, raw := range skills {
		skill := object(raw)
		if winner := str(skill["shadowed_by"]); winner != "" {
			if index, ok := byPath[winner]; ok {
				groups[index].Copies = append(groups[index].Copies, skill)
			} else {
				groups = append(groups, localSkillGroup{Skill: skill})
			}
		}
	}
	return groups
}

func localSkillMatches(skill map[string]any, query string) bool {
	text := str(skill["name"]) + " " + str(skill["description"]) + " " + skillSourceLabel(skill) + " " + skillOriginLabel(str(skill["origin"]))
	return strings.Contains(strings.ToLower(text), query)
}

func skillBadge(text string, accent bool) {
	e := ui.Text(text).Style(style.FontSize(11), style.Padding(1, 8), style.Radius(20), style.SingleLine(true))
	if accent {
		e.Style(style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent))
		return
	}
	e.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Style(style.TextColor(style.Palette.TextMuted))
}

// liveLocalSkills is the "我的技能" tab: all global skills on the host, however they got there.
func (a *preview) liveLocalSkills() {
	l, s, m := a.Live, &a.Settings, a.marketState()
	data := derived(func() map[string]any { return object(l.Data[localSkillsKey]) })
	skills := derived(func() []any { return list(data.Peek()["skills"]) })

	ui.Row().Style(style.Gap(8), style.Padding(8, 12), style.Align(style.Center), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).Children(func() {
		icon("search")
		textInput(&s.LocalSkillQuery).Placeholder("搜索技能名称、描述或来源…").Label("搜索我的技能").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.FontSize(13), style.Padding(0), style.Background(style.Transparent), style.BorderWidth(0))
	})

	ui.Show(live(func() bool { return !(len(skills.Get()) == 0 && l.Loading[localSkillsKey]) }), func() {
		ui.Show(live(func() bool { return !(len(skills.Get()) == 0 && data.Get() == nil && m.Error != "") }), func() {
			ui.Show(live(func() bool { return str(data.Get()["installed_error"]) != "" }), func() {
				ui.Text(live(func() string {
					return "无法读取市场安装记录，下面的技能无法区分是否由市场安装，也暂时不能在这里卸载：" + str(data.Get()["installed_error"])
				})).Style(style.FontSize(12), style.LineHeight(1.5), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
			})
			query := derived(func() string { return strings.ToLower(strings.TrimSpace(s.LocalSkillQuery)) })
			groups := derived(func() []localSkillGroup { return groupLocalSkills(skills.Get()) })
			shown := derived(func() []localSkillGroup {
				var result []localSkillGroup
				for _, group := range groups.Get() {
					matches := localSkillMatches(group.Skill, query.Get())
					for _, copy := range group.Copies {
						matches = matches || localSkillMatches(copy, query.Get())
					}
					if matches {
						result = append(result, group)
					}
				}
				return result
			})
			ui.Show(live(func() bool { return len(groups.Get()) > 0 }), func() {
				a.text(live(func() string {
					enabled := 0
					for _, group := range groups.Get() {
						if boolean(group.Skill["enabled"]) && str(group.Skill["shadowed_by"]) == "" {
							enabled++
						}
					}
					if query.Get() != "" {
						return fmt.Sprintf("找到 %d 个技能", len(shown.Get()))
					}
					return fmt.Sprintf("%d 个技能 · %d 个已开启", len(groups.Get()), enabled)
				})).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Role(ui.RoleStatus)
			})
			ui.Show(live(func() bool { return len(shown.Get()) > 0 }), func() {
				ui.Column().Label("我的技能列表").Style(style.Gap(0), style.MinWidth(0), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8)).Children(func() {
					ui.For(indexedItems(shown.Get), func(entry indexed[localSkillGroup]) int { return entry.Index }, func(entry indexed[localSkillGroup]) {
						if entry.Index > 0 {
							ui.Box().Style(style.Height(1), style.Background(style.Palette.Border))
						}
						a.localSkillRow(entry.Item.Skill, entry.Item.Copies)
					})
				})
			})
			ui.Show(live(func() bool { return len(skills.Get()) == 0 }), func() {
				a.note("主机上还没有技能。可以把含 SKILL.md 的文件夹放进技能目录，或前往「市场」安装。")
				a.action("去技能市场安装").Style(style.AlignSelf(style.Start)).OnClick(tap(a.openSkillMarket))
			}, func() {
				ui.Show(live(func() bool { return len(shown.Get()) == 0 }), func() {
					a.note("没有匹配的技能。")
					a.action("清空搜索").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { s.LocalSkillQuery = "" }))
				})
			})
			a.note("开关自动保存，新会话生效；已有会话可在工作区刷新技能。")
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if roots := list(data.Peek()["roots"]); len(roots) > 0 {
				nativeDisclosure("skill-directories", "技能目录与加载说明", func() {
					for _, raw := range roots {
						ui.Text(str(object(raw)["path"])).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Selectable()
					}
					a.note("同名技能优先加载靠前目录中的版本，其他副本可在技能详情中查看。")
				})
			}

			if problems := list(data.Peek()["problems"]); len(problems) > 0 {
				nativeDisclosure("skill-problems", fmt.Sprintf("%d 条加载提示", len(problems)), func() {
					for _, raw := range problems {
						p := object(raw)
						a.note(str(p["message"]))
						nativePre(str(p["path"]))
					}
				})
			}
		}, func() {

			ui.Text(live(func() string { return m.Error })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
			a.action("重试").Style(style.AlignSelf(style.Start)).OnClick(tap(a.loadLocalSkills))
			return

		})
	}, func() {

		a.note("正在加载技能…")
		return

	})
}

func (a *preview) localSkillRow(skill map[string]any, copies []map[string]any) {
	c := ui.Current()
	l, m := a.Live, a.marketState()
	name, path, dirName := str(skill["name"]), str(skill["path"]), str(skill["dir_name"])
	shadowed := derived(func() string { return str(skill["shadowed_by"]) })
	managed := derived(func() bool { return boolean(skill["managed"]) })
	enabled, supported := skill["enabled"].(bool)
	size := c.Size()
	compact := func() bool { return size.Get().Width < 900 }
	row := ui.Column().Key(l.Config.ActiveHost+"\x00"+path).Label("技能："+name).Style(style.Padding(12, 14), style.Gap(10), style.MinWidth(0))
	expanded := ui.NewSignal(false)
	row.Children(func() {
		ui.Row().Style(style.Gap(14), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			details := ui.ButtonBase().Label("技能详情："+path).Style(style.Grow(1), style.MinWidth(0), style.Direction(style.Vertical), style.Align(style.Stretch), style.Gap(4), style.Padding(2, 0), style.Radius(4), style.Justify(style.Start)).Expanded(expanded.Get).Tooltip("查看技能详情").OnClick(func() { expanded.Update(func(value bool) bool { return !value }) }).Style(style.Hover(style.Background(style.Palette.SurfaceHover)))

			details.Children(func() {
				ui.Row().Style(style.Gap(8), style.MinWidth(0), style.Wrap(true), style.Align(style.Center)).Children(func() {
					ui.Text(name).Style(style.FontSize(13.5), style.FontWeight(600), style.MinWidth(0), style.Shrink(1), style.SingleLine(true)).Style(style.When(live(func() bool { return (shadowed.Get() != "" || supported && !enabled) }), style.TextColor(style.Palette.TextMuted)))

					if shadowed.Peek() != "" {
						skillBadge("已被覆盖", false)
					} else if !supported {
						skillBadge("需更新核心", false)
					} else if supported && !enabled {
						skillBadge("已禁用", false)
					}
					ui.Show(live(func() bool { return !boolean(skill["model_invocation"]) }), func() {

						skillBadge("仅显式调用", false)

					})
				})
				description := derived(func() string {
					description := strings.Join(strings.Fields(str(skill["description"])), " ")
					if description == "" {
						description = "暂无描述"
					}
					return description
				})
				ui.Text(description.Get).Style(style.FontSize(12), style.LineHeight(1.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(description.Get)
				ui.Show(compact, func() {
					ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() { a.localSkillSource(skill, len(copies)) })
				})
			})
			ui.Show(func() bool { return !compact() }, func() {
				ui.Column().Style(style.Gap(4), style.NoShrink(true), style.Align(style.End)).Children(func() { a.localSkillSource(skill, len(copies)) })
			})
			if shadowed.Peek() != "" {
				return
			}
			state := "已关闭"
			if enabled {
				state = "已开启"
			}
			if !supported {
				state = "需更新核心"
			}
			choice := ui.NewSignal(enabled)
			ui.Switch(choice, "").Label("启用技能：" + path).Tooltip(state).Style(style.NoShrink(true)).Disabled(live(func() bool { return !supported || l.Loading["skill-toggle"] })).OnChange(tap(func() {
				next := choice.Peek()
				a.operation("skill-toggle", "PUT", "/skills/local", map[string]any{"path": path, "enabled": next}, func(value any) {
					l.Data[localSkillsKey] = value
					l.Notice = "技能开关已保存，新会话生效；已有会话请在工作区刷新技能。"
				})
				choice.Set(enabled)
			}))
		})
		ui.Show(expanded, func() {
			if d := str(skill["description"]); d != "" {
				ui.Text(d).Style(style.FontSize(12), style.LineHeight(1.6), style.TextColor(style.Palette.TextMuted)).Selectable()
			}
			ui.Text(live(func() string { return skillOriginLabel(str(skill["origin"])) })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
				ui.Show(live(func() bool { return l.activeHostLocal() }), func() {

					a.action("打开文件夹").OnClick(tap(func() {
						if l.activeHostLocal() {
							a.showInFileManager(path)
						}
					}))

				})
				ui.Show(managed.Get, func() {
					ui.Show(live(func() bool { return m.ConfirmName == dirName }), func() {
						marketButton("确认卸载", false).Style(style.TextColor(style.Palette.Danger)).Disabled(live(func() bool { return l.Loading["uninstall/"+dirName] })).OnClick(tap(func() { a.uninstallMarketSkill(dirName, "") }))
						marketButton("取消", false).OnClick(tap(func() { m.ConfirmName = "" }))
					}, func() {
						flatButton("delete", "卸载").Style(style.FontSize(12.5), style.Padding(6, 8), style.TextColor(style.Palette.TextMuted)).OnClick(tap(func() { m.ConfirmName = dirName }))
					})
				})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if shadowed.Peek() != "" {
				ui.Text("同名技能已被更靠前的目录覆盖，这个不会被加载："+shadowed.Peek()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			}
			ui.Text(path).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Selectable()
			if len(copies) > 0 {
				nativeDisclosure("other-copies", fmt.Sprintf("已被覆盖的副本（%d）", len(copies)), func() {
					for _, copy := range copies {
						a.localSkillRow(copy, nil)
					}
				})
			}
		}, func() {

			return

		})
	})
}

func (a *preview) localSkillSource(skill map[string]any, copies int) {
	type sourceState struct {
		label   string
		managed bool
	}
	remountOn(live(func() sourceState { return sourceState{skillSourceLabel(skill), boolean(skill["managed"])} }), func() {
		skillBadge(skillSourceLabel(skill), boolean(skill["managed"]))
		if copies > 0 {
			ui.Textf("另有 %d 个副本", copies).Style(style.FontSize(10.5), style.TextColor(style.Palette.TextMuted))
		}
	})
}

// openSkillMarket switches to the market tab and loads its first page.
func (a *preview) openSkillMarket() {
	s := &a.Settings
	s.CapabilityTab = "market"
	if s.SkillFilter == "已安装" {
		s.SkillFilter = "推荐"
	}
	a.searchMarket()
}
