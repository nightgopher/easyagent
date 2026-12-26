package main

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type businessChoice struct{ ID, Label string }

func (a *preview) businessSelect(label string, value *string, choices []businessChoice) ui.Element {
	sig := mirror(value)
	sel := ui.SelectBase(sig)
	sel.Trigger.OnChange(func() { *value = sig.Peek(); touch() }).Label(label).Style(style.Height(36), style.MinWidth(130), style.MaxWidth(420), style.Padding(6, 10), style.Gap(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).Children(func() {
		ui.Text(live(func() string {
			for _, choice := range choices {
				if choice.ID == *value {
					return a.tr(choice.Label)
				}
			}
			if *value != "" {
				return a.tr("当前项不可用")
			}
			return a.tr("请选择")
		})).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		icon("chevron-down")
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(style.Padding(4)).Style(style.Background(style.Palette.SurfaceHover)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.MinWidth(220))
		panel.Children(func() {
			ui.ScrollView().Style(style.MaxHeight(260)).Children(func() {
				for _, choice := range choices {
					sel.Item(choice.ID).Label(choice.Label).Style(style.Padding(8), style.Justify(style.Start), style.FontSize(12)).Children(func() { ui.Text(live(func() string { return a.tr(choice.Label) })).Style(style.SingleLine(true)) })
				}
			})
		})
	})
	return sel.Trigger
}
func (a *preview) businessBadge(text string) {
	ui.Text(live(func() string { return a.tr(text) })).Style(style.FontSize(10), style.Padding(2, 6), style.Radius(4), style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
}
func (a *preview) businessFooter(label string, valid func() bool, save func()) {
	a.editorFooter(label, valid, save, a.cancelBusinessEditor)
}
func (a *preview) editorFooter(label string, valid func() bool, save, cancel func()) {
	ui.Row().Style(style.Wrap(true), style.Gap(8), style.Padding(14, 0, 0, 0)).Children(func() {
		a.primary(label).Disabled(live(func() bool { return !valid() || !a.Live.Connected || a.Live.Loading["business-save"] })).OnClick(tap(save))
		a.action("取消").Disabled(live(func() bool { return a.Live.Loading["business-save"] })).OnClick(tap(cancel))
	})
	ui.Show(live(func() bool { return a.Live.ResourceErrors["business-save"] != "" }), func() {
		a.failureDetails("business-save", func() string { return a.Live.ResourceErrors["business-save"] })
		a.note("输入已保留。若版本冲突，请取消编辑并刷新后重新修改。")
	})
}
func (a *preview) businessSettings() {
	ui.Show(live(func() bool { return !(a.Live == nil) }), func() {
		s := &a.Settings.Business
		ui.Show(live(func() bool { return !(s.AgentEditor) }), func() {
			ui.Show(live(func() bool { return !(a.Settings.Teams.Editor) }), func() {
				ui.Row().Style(style.Gap(4)).Children(func() {
					ui.For(indexedItems(func() []businessChoice {
						return []businessChoice{{"mine", "我的专家"}, {"teams", "专家团"}, {"market", "专家市场"}}
					}), func(entry indexed[businessChoice]) int { return entry.Index }, func(entry indexed[businessChoice]) {
						_, tab := entry.Index, entry.Item

						selected := derived(func() bool { return (s.ExpertTab == "" && tab.ID == "mine") || s.ExpertTab == tab.ID })
						btn := a.action(live(func() string { return tab.Label })).Style(style.When(live(func() bool { return (selected.Get()) }), style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent)))

						btn.OnClick(tap(func() {
							a.businessNavigate(func() {
								s.closeEditors()
								if s.ExpertTab == tab.ID {
									return
								}
								s.ExpertTab = tab.ID
								s.ExpertDetail, s.ExpertHint = "", ""
								a.Settings.Notice, a.Settings.Error = "", ""
								if tab.ID == "market" {
									a.loadExpertMarket()
								}
							})
						}))

					})
				})
				ui.Show(live(func() bool { return !(s.ExpertTab == "market") }), func() {
					ui.Show(live(func() bool { return !(s.ExpertTab == "teams") }), func() {
						a.heading("专家")
						a.businessAgentList()
					}, func() {

						a.heading("专家团")
						a.teamSettings()
						return

					})
				}, func() {

					a.expertMarketView()
					return

				})
			}, func() {

				a.teamEditor()
				return

			})
		}, func() {

			a.businessAgentEditor()
			return

		})
	}, func() {

		a.note("连接运行主机后，可创建拥有独立说明、工具与记忆的专家。")
		return

	})
}

func (a *preview) businessAgentList() {
	s := &a.Settings.Business
	ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
		textInput(&s.AgentQuery).Placeholder("搜索名称或角色说明…").Label("搜索专家").Style(style.Grow(1), style.Basis(180), style.MinWidth(0))
		a.primary("创建专家").Disabled(live(func() bool { return !a.Live.Connected })).OnClick(tap(func() { a.editBusinessAgent(nativeBusinessAgent{}) }))
		a.action("刷新").Disabled(live(func() bool { return a.Live.Loading["business-agents"] })).OnClick(tap(a.refreshBusiness))
	})
	a.renderResourceFeedback("business-agents", a.refreshBusiness)
	ui.Show(live(func() bool { return !(a.resourceFeedback("business-agents", a.refreshBusiness)) }), func() {
		agents := derived(func() []nativeBusinessAgent { return a.businessAgents() })
		filtered := derived(func() []nativeBusinessAgent {
			q := strings.ToLower(strings.TrimSpace(s.AgentQuery))
			var result []nativeBusinessAgent
			for _, v := range agents.Get() {
				if q == "" || strings.Contains(strings.ToLower(v.Name+" "+v.Instructions), q) {
					result = append(result, v)
				}
			}
			return result
		})
		ui.For(filtered, func(v nativeBusinessAgent) string { return v.ID }, func(v nativeBusinessAgent) {
			isSteward := derived(func() bool { return v.ID == desktopStewardID })
			iconName := "user"
			borderColor := style.Palette.Border
			if isSteward.Peek() {
				iconName = "sparkle"
				borderColor = style.Palette.Accent.Alpha(.30)
			} else if strings.Contains(v.Name, "知识") || strings.Contains(v.Name, "笔记") {
				iconName = "book"
			} else if strings.Contains(v.Name, "编程") || strings.Contains(v.Name, "代码") || strings.Contains(v.Name, "审查") {
				iconName = "code"
			}
			summary := derived(func() string {
				summary := v.Instructions
				if isSteward.Peek() && strings.HasPrefix(strings.TrimSpace(v.Instructions), "你是用户的个人管家") {
					summary = "常驻统筹入口：理解目标、拆解并派发独立任务会话，持续跟踪进度与结果。"
				}
				return summary
			})
			// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Key(v.ID).Label(live(func() string { return "专家：" + v.Name })).Style(style.Padding(14, 16), style.Gap(8), style.Margin(4, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(borderColor)).Children(func() {
				ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
					a.expertIconTile(iconName)
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Text(live(func() string { return v.Name })).Style(style.FontSize(15), style.FontWeight(600))
							if isSteward.Peek() {
								a.accentBadge("常驻入口")
							}
							ui.Show(live(func() bool { return v.Disabled }), func() {

								a.businessBadge("已停用")

							})
						})
					})
					a.action("记忆").Label(live(func() string { return "查看记忆：" + v.Name })).OnClick(tap(func() { a.editBusinessAgentMemory(v) }))
					a.action("编辑").Label(live(func() string { return "编辑专家：" + v.Name })).OnClick(tap(func() { a.editBusinessAgent(v) }))
					if isSteward.Peek() {
						// 管家会话唯一且受管：从这里进入与侧栏等价。
						a.primary("打开管家会话").Label("打开管家会话").Disabled(live(func() bool { return v.Disabled || !a.Live.Connected || a.Live.Loading["steward"] })).OnClick(tap(a.openSteward))
					} else {
						a.primary("开始会话").Label(live(func() string { return "开始会话：" + v.Name })).Disabled(live(func() bool { return v.Disabled || !a.Live.Connected || a.Live.Loading["create-session"] })).OnClick(tap(func() { a.startBusinessSession(v.ID) }))
					}
				})
				ui.Text(summary.Get).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxLines(2), style.LineHeight(1.6))
				ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
					ui.Show(live(func() bool { return len(v.Knowledge) > 0 }), func() {

						a.accentBadge(fmt.Sprintf("%d 个知识来源", len(v.Knowledge)))

					})
					ui.Show(live(func() bool { return len(v.Tools) > 0 }), func() {

						a.businessBadge(fmt.Sprintf("%d 项工具", len(v.Tools)))

					})
					ui.Show(live(func() bool { return len(v.Skills) > 0 }), func() {

						a.businessBadge(fmt.Sprintf("%d 个技能", len(v.Skills)))

					})
					ui.Show(live(func() bool { return v.MemoryEnabled }), func() {

						a.businessBadge("独立记忆")

					})
				})
			})
		})
		ui.Show(live(func() bool { return len(filtered.Get()) == 0 }), func() {
			ui.Show(live(func() bool { return len(agents.Get()) == 0 }), func() {

				a.heading("创建你的第一位专家")
				a.action("浏览专家市场").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { s.ExpertTab = "market"; s.ExpertDetail, s.ExpertHint = "", ""; a.loadExpertMarket() }))
				a.note("写下它的职责，选择可使用的工具和知识来源。每次会话继续使用同一个角色与记忆空间。")

			}, func() {

				a.note("没有匹配的专家。")
				a.action("清空搜索").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { s.AgentQuery = "" }))

			})
		})
	}, func() {

		return

	})
}
func (a *preview) businessAgentEditor() {
	s := &a.Settings.Business
	v := &s.Agent
	title := derived(func() string {
		title := "创建专家"
		if v.ID != "" {
			title = "编辑专家"
			if name := strings.TrimSpace(v.Name); name != "" {
				title = "编辑专家 · " + name
			}
		}
		return title
	})
	a.heading(title.Peek())
	ui.Show(live(func() bool { return v.ID != "" }), func() {

		ui.Row().Style(style.Gap(4)).Children(func() {
			ui.For(indexedItems(func() []businessChoice {
				return []businessChoice{{"basic", "基本配置"}, {"memory", "独立记忆"}}
			}), func(entry indexed[businessChoice]) int { return entry.Index }, func(entry indexed[businessChoice]) {
				_, tab := entry.Index, entry.Item

				selected := derived(func() bool { return (s.AgentEditorTab == "" && tab.ID == "basic") || s.AgentEditorTab == tab.ID })
				btn := a.action(live(func() string { return tab.Label })).Style(style.When(live(func() bool { return (selected.Get()) }), style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent)))

				btn.OnClick(tap(func() { a.switchAgentEditorTab(tab.ID) }))

			})
		})

	})
	ui.Show(live(func() bool { return !(v.ID != "" && s.AgentEditorTab == "memory") }), func() {
		a.input("专家名称", &v.Name, "例如：客户反馈助手", false)
		a.multiline("角色说明", &v.Instructions, 4, 10)
		checkbox(&v.MemoryEnabled, a.tr("启用独立记忆"))
		a.note("开启后，这位专家能在自己的对话间记住偏好。普通对话和管家的记忆分开保存。")
		if v.ID != "" {
			checkbox(&v.Disabled, a.tr("停用此专家"))
		} else {
			a.note("默认可在工作目录读写文件，仍需遵守主机权限。可在「工具与技能」中调整。")
		}
		a.businessFooter("保存专家", func() bool { return strings.TrimSpace(v.Name) != "" && strings.TrimSpace(v.Instructions) != "" }, a.saveBusinessAgent)
		nativeDisclosure("expert-details", a.tr("模型、目录与资料"), func() {
			ui.Row().Style(style.Wrap(true), style.Gap(12)).Children(func() {
				ui.Column().Style(style.Basis(240), style.Grow(1), style.MinWidth(0)).Children(func() { a.input("默认模型（可选）", &v.Model, "留空使用主机默认模型", false) })
				ui.Column().Style(style.Basis(240), style.Grow(1), style.MinWidth(0)).Children(func() { a.input("工作目录（可选）", &v.Workspace, "留空自动建立专属目录", false) })
			})
			a.note("路径属于当前运行主机。修改工作目录后，需要重新开始会话。")
			a.heading("知识来源")
			a.renderResourceFeedback("knowledge-sources", a.refreshBusiness)
			ui.Show(live(func() bool { return !(a.resourceFeedback("knowledge-sources", a.refreshBusiness)) }), func() {
				sources := a.knowledgeSources()
				ui.Show(live(func() bool { return len(sources) == 0 }), func() {

					a.note("尚未配置来源。先在「记忆与资料」中添加目录，再回来绑定。")

				}, func() {

					a.note("默认只读检索。如需人工发布，请先在「记忆与资料」中为该来源开启「允许人工发布知识文档」。")

				})
				known := map[string]bool{}
				ui.For(indexedItems(live(func() []nativeKnowledgeSource { return sources })), func(row indexed[nativeKnowledgeSource]) int { return row.Index }, func(row indexed[nativeKnowledgeSource]) {
					_, source := row.Index, row.Item

					known[source.ID] = true
					access := "none"
					for _, b := range v.Knowledge {
						if b.SourceID == source.ID {
							access = b.Access
						}
					}
					ui.Row().Key(source.ID).Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Column().Style(style.Basis(180), style.Grow(1), style.MinWidth(0)).Children(func() {
							ui.Text(live(func() string { return source.Name })).Style(style.FontSize(12))
							ui.Show(live(func() bool { return source.Disabled }), func() {

								a.note("来源已停用，请取消绑定或先启用来源。")

							})
						})
						choices := []businessChoice{{"none", "不绑定"}, {"read", "只读检索"}}
						if source.Writable {
							choices = append(choices, businessChoice{"write", "检索与人工发布"})
						}
						if access == "write" && !source.Writable {
							choices = append(choices, businessChoice{"write", "写入权限已撤销"})
						}
						a.businessSelect("知识权限："+source.Name, &access, choices).OnChange(tap(func() {
							v.Knowledge = slices.DeleteFunc(v.Knowledge, func(b nativeKnowledgeBinding) bool { return b.SourceID == source.ID })
							if access != "none" {
								v.Knowledge = append(v.Knowledge, nativeKnowledgeBinding{source.ID, access})
							}
						}))
					})

				})
				ui.For(indexedItems(live(func() []nativeKnowledgeBinding { return v.Knowledge })), func(slot indexed[nativeKnowledgeBinding]) int { return slot.Index }, func(slot indexed[nativeKnowledgeBinding]) {
					_, binding := slot.Index, slot.Item

					ui.Show(live(func() bool { return !known[binding.SourceID] }), func() {

						a.note(live(func() string { return "不可用来源：" + binding.SourceID }))
						a.action("移除不可用绑定").OnClick(tap(func() {
							v.Knowledge = slices.DeleteFunc(v.Knowledge, func(b nativeKnowledgeBinding) bool { return b.SourceID == binding.SourceID })
						}))

					})

				})

			})
		})
		nativeDisclosure("expert-tools", a.tr("工具与技能"), func() {
			labels := []string{"读取工作区文件", "写入工作区文件", "向用户提问", "获取当前时间", "按需发现已授权工具", "读取网页（需主机开启）", "搜索网页（需主机开启）", "查询当前主机全部跟进任务", "搜索当前主机全部会话（含归档）", "查看当前主机 Agent 目录", "按用户要求结束跟进任务（管家）"}
			ui.Row().Style(style.Wrap(true), style.Gap(12)).Children(func() {
				ui.For(indexedItems(live(func() []string { return businessBaseTools })), func(place indexed[string]) int { return place.Index }, func(place indexed[string]) {
					i, name := place.Index, place.Item

					if name == "host_work_close" && v.ID != "agent-steward" {
						return
					}
					on := ui.NewSignal(slices.Contains(v.Tools, name))
					ui.Watch(live(func() bool { return slices.Contains(v.Tools, name) }), func(value, _ bool) { on.Set(value) })
					ui.Checkbox(on, a.tr(labels[i])).Key(name).OnChange(tap(func() {
						v.Tools = slices.DeleteFunc(v.Tools, func(x string) bool { return x == name })
						if on.Peek() {
							v.Tools = append(v.Tools, name)
						}
					}))

				})
			})
			a.multiline("额外工具名称（每行一个）", &s.ExtraTools, 2, 4)
			a.note("仅填写主机已提供的扩展或 MCP 工具名称。主机权限与 MCP 授权仍会生效。")
			a.multiline("绑定技能名称（每行一个）", &s.SkillNames, 2, 4)
			groups := groupLocalSkills(list(object(a.Live.Data[localSkillsKey])["skills"]))
			ui.Show(live(func() bool { return len(groups) > 0 }), func() {

				a.note("可从当前主机的技能中选择：")

			})
			ui.Row().Style(style.Wrap(true), style.Gap(12)).Children(func() {
				ui.For(indexedItems(live(func() []localSkillGroup { return groups })), func(pair indexed[localSkillGroup]) int { return pair.Index }, func(pair indexed[localSkillGroup]) {
					_, g := pair.Index, pair.Item

					name := derived(func() string { return str(g.Skill["name"]) })
					on := ui.NewSignal(slices.Contains(businessLines(s.SkillNames), name.Peek()))
					ui.Watch(live(func() bool { return slices.Contains(businessLines(s.SkillNames), name.Get()) }), func(value, _ bool) { on.Set(value) })
					ui.Checkbox(on, name.Peek()).Key(name.Peek()).Disabled(live(func() bool { return !boolean(g.Skill["enabled"]) })).OnChange(tap(func() {
						names := businessLines(s.SkillNames)
						names = slices.DeleteFunc(names, func(x string) bool { return x == name.Get() })
						if on.Peek() {
							names = append(names, name.Get())
						}
						s.SkillNames = strings.Join(names, "\n")
					}))

				})
			})
			a.note("绑定技能会加载摘要，并按需读取正文；技能不会扩大工具权限。")
		})
	}, func() {

		a.renderAgentMemoryPanel(false)
		ui.Show(live(func() bool { return !s.MemoryEditor && !s.Publishing }), func() {

			ui.Row().Style(style.Padding(12, 0, 0, 0)).Children(func() {
				a.action("返回专家列表").OnClick(tap(func() { a.businessNavigate(func() { s.closeEditors() }) }))
			})

		})
		return

	})
}
func (a *preview) memoryKnowledgeSettings() {
	ui.Show(live(func() bool { return !(a.Live == nil) }), func() {
		s := &a.Settings.Business
		ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
			for _, tab := range []businessChoice{{"profile", "普通对话"}, {"steward", "个人管家记忆"}, {"memories", "专家记忆"}, {"sources", "可查阅的资料"}} {
				active := live(func() bool {
					if s.Tab == "memories" && s.MemoryAgentID == desktopStewardID {
						return tab.ID == "steward"
					}
					return s.Tab == tab.ID || s.Tab == "" && tab.ID == "sources"
				})
				selectedButton(a.action(tab.Label), active).OnClick(tap(func() {
					if active() {
						return
					}
					a.businessNavigate(func() {
						s.closeEditors()
						a.Settings.Notice, a.Settings.Error = "", ""
						s.Tab = tab.ID
						switch tab.ID {
						case "profile":
							a.resource("profile", "/profile")
						case "steward":
							s.Tab = "memories"
							a.selectMemoryAgent(desktopStewardID)
						case "memories":
							id := ""
							for _, agent := range a.businessAgents() {
								if agent.ID != desktopStewardID {
									id = agent.ID
									break
								}
							}
							a.selectMemoryAgent(id)
						}
					})
				}))
			}
		})
		ui.Show(live(func() bool { return s.Tab == "profile" }), a.profileFacts)
		ui.Show(live(func() bool { return s.Tab != "memories" && s.Tab != "profile" }), func() {
			ui.Show(live(func() bool { return !(s.SourceEditor) }), func() {
				ui.Show(live(func() bool { return !(s.BrowseSourceID != "") }), func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						a.note("目录位于当前运行主机，Markdown 原文保留在原处。")
						ui.Spacer()
						a.primary("添加来源").Disabled(live(func() bool { return !a.Live.Connected })).OnClick(tap(func() { a.editKnowledgeSource(nativeKnowledgeSource{}) }))
						a.action("刷新").OnClick(tap(a.refreshBusiness))
					})
					a.renderResourceFeedback("knowledge-sources", a.refreshBusiness)
					ui.Show(live(func() bool { return !(a.resourceFeedback("knowledge-sources", a.refreshBusiness)) }), func() {
						sources := a.knowledgeSources()
						ui.Show(live(func() bool { return !(len(sources) == 0) }), func() {
							ui.For(indexedItems(live(func() []nativeKnowledgeSource { return sources })), func(row indexed[nativeKnowledgeSource]) int { return row.Index }, func(row indexed[nativeKnowledgeSource]) {
								_, v := row.Index, row.Item

								// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Column().Key(v.ID).Label(live(func() string { return "知识来源：" + v.Name })).Style(style.Padding(14, 16), style.Gap(8), style.Margin(4, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
									ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
										a.expertIconTile("book")
										ui.Text(live(func() string { return v.Name })).Style(style.FontSize(15), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
										ui.Show(live(func() bool { return v.Disabled }), func() {

											a.businessBadge("已停用")

										}, func() {
											ui.Show(live(func() bool { return v.Available }), func() {

												a.accentBadge("目录可用")

											}, func() {

												a.businessBadge("目录不可用")

											})
										})
										a.action("编辑").Label(live(func() string { return "编辑来源：" + v.Name })).OnClick(tap(func() { a.editKnowledgeSource(v) }))
										a.action("浏览与检索").Label(live(func() string { return "浏览来源：" + v.Name })).Disabled(live(func() bool { return v.Disabled || !v.Available })).OnClick(tap(func() { a.browseKnowledge(v.ID) }))
										a.action("移除").Label(live(func() string { return "移除来源：" + v.Name })).Disabled(live(func() bool { return a.Live.Loading["business-delete-source"] })).OnClick(tap(func() {
											a.requestConfirmation("移除知识来源「"+v.Name+"」？", "仅从 EasyAgent 移除此来源、索引与 Agent 绑定，不会删除磁盘上的原始文档。", func() {
												a.deleteKnowledgeSource(v.ID)
											})
										}))
									})
									ui.Text(live(func() string { return v.Path })).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)).Selectable()
									a.note(live(func() string { return "纳入目录：" + strings.Join(v.Directories, "、") }))
									ui.Show(live(func() bool { return v.Problem != "" }), func() {

										a.note(live(func() string { return v.Problem }))

									})
								})

							})
							a.quietFoldersImportSection()
						}, func() {

							a.heading("添加一个知识来源")
							a.note("把主机上的一个目录作为知识库，Agent 绑定后可以检索其中的 Markdown 文档；原文始终保留在原处。")
							a.action("了解绑定方式").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.openSettings("agents") }))
							a.quietFoldersImportSection()
							return

						})
					}, func() {

						return

					})
				}, func() {

					a.sourceBrowser()
					return

				})
			}, func() {

				a.sourceEditor()
				return

			})
		})
		ui.Show(live(func() bool { return s.Tab == "memories" }), a.agentMemorySettings)
	}, func() {

		a.note("连接运行主机后，可配置知识来源并管理 Agent 的独立记忆。")
		return

	})
}
func (a *preview) sourceEditor() {
	s := &a.Settings.Business
	v := &s.Source
	a.heading("配置知识来源")
	a.input("来源名称", &v.Name, "例如：团队操作手册", false)
	ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() { a.input("主机目录", &v.Path, "当前主机的绝对目录路径", false) })
		a.action("选择目录").Disabled(live(func() bool { return !a.Settings.host().Local || a.Live.Loading["source-folder-picker"] })).OnClick(tap(a.pickKnowledgeSourceDir))
	})
	a.multiline("纳入的相对目录（每行一个）", &s.Directories, 3, 6)
	a.note("填写 . 表示整个来源；例如 knowledge、docs。隐藏目录、原始对话导出与规则文件不会被索引。")
	checkbox(&v.Writable, a.tr("允许人工发布知识文档"))
	checkbox(&v.Disabled, a.tr("停用此来源"))
	a.note("发布还需要 Agent 的写入绑定；保存来源不会改动原文。")
	ui.Show(live(func() bool { return v.ID != "" }), func() {

		a.action("移除此来源").Style(style.AlignSelf(style.Start)).Disabled(live(func() bool { return a.Live.Loading["business-delete-source"] })).OnClick(tap(func() {
			a.requestConfirmation("移除知识来源「"+v.Name+"」？", "仅从 EasyAgent 移除此来源、索引与 Agent 绑定，不会删除磁盘上的原始文档。", func() {
				a.deleteKnowledgeSource(v.ID)
			})
		}))

	})
	a.businessFooter("保存来源", func() bool { return strings.TrimSpace(v.Name) != "" && strings.TrimSpace(v.Path) != "" }, a.saveKnowledgeSource)
}
func (a *preview) sourceBrowser() {
	s := &a.Settings.Business
	flatButton("arrow-left", "返回知识来源").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { s.BrowseSourceID = ""; s.DocumentPath = "" }))
	ui.Show(live(func() bool { return !(s.DocumentPath != "") }), func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
			textInput(&s.KnowledgeQuery).Placeholder("搜索内容…").OnSubmit(tap(a.searchBusinessKnowledge)).Label("检索知识来源").Style(style.Grow(1), style.MinWidth(0))
			a.primary("搜索").OnClick(tap(a.searchBusinessKnowledge))
			a.action("重建索引").Disabled(live(func() bool { return a.Live.Loading["business-index"] })).OnClick(tap(func() {
				id := s.BrowseSourceID
				a.operation("business-index", "POST", "/knowledge/sources/"+url.PathEscape(id)+"/reindex", nil, func(any) { a.Settings.message("索引已更新。"); a.searchBusinessKnowledge() })
			}))
		})
		a.renderResourceFeedback("knowledge-results", a.searchBusinessKnowledge)
		ui.Show(live(func() bool { return !(a.resourceFeedback("knowledge-results", a.searchBusinessKnowledge)) }), func() {
			hits := derived(func() []any { return list(object(a.Live.Data["knowledge-results"])["entries"]) })
			if len(hits.Peek()) == 0 {
				a.note("没有匹配内容。请检查目录中是否有 Markdown 文档，或换一个关键词。")
			}
			ui.For(indexedItems(func() []any { return hits.Peek() }), func(entry indexed[any]) int { return entry.Index }, func(entry indexed[any]) {
				_, raw := entry.Index, entry.Item

				h := derived(func() map[string]any { return object(raw) })
				// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Key(str(h.Peek()["path"])).Style(style.Padding(12, 14), style.Gap(6), style.Margin(4, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
					flatButton("file", live(func() string { return str(h.Peek()["title"]) })).Style(style.Justify(style.Start)).OnClick(tap(func() { a.readSourceDocument(str(h.Get()["path"])) }))
					ui.Text(live(func() string { return str(h.Peek()["snippet"]) })).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxLines(3))
					a.note(live(func() string { return str(h.Peek()["path"]) }))
				})

			})
		}, func() {

			return

		})
	}, func() {

		a.heading(live(func() string { return s.DocumentPath }))
		a.action("返回检索结果").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { s.DocumentPath = "" }))
		a.renderResourceFeedback("knowledge-document", func() { a.readSourceDocument(s.DocumentPath) })
		ui.Show(live(func() bool {
			return !a.resourceFeedback("knowledge-document", func() { a.readSourceDocument(s.DocumentPath) })
		}), func() {

			renderMarkdown(str(object(a.Live.Data["knowledge-document"])["content"]))

		})
		return

	})
}
func (a *preview) readSourceDocument(path string) {
	s := &a.Settings.Business
	s.DocumentPath = path
	delete(a.Live.Data, "knowledge-document")
	a.resource("knowledge-document", "/knowledge/sources/"+url.PathEscape(s.BrowseSourceID)+"/document"+query(map[string]string{"path": path}))
}
func (a *preview) agentMemorySettings() {
	s := &a.Settings.Business
	l := a.Live
	remountOn(live(func() string {
		return fmt.Sprintf("%s/%d/%t", s.MemoryAgentID, l.Versions["business-agents"], l.Loading["business-agents"])
	}), func() {
		if s.MemoryAgentID == desktopStewardID {
			ui.Show(live(func() bool { return !s.MemoryEditor && !s.Publishing }), func() {
				a.action("管理委派偏好").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.openSettings("steward") }))
			})
			if !slices.ContainsFunc(a.businessAgents(), func(v nativeBusinessAgent) bool { return v.ID == desktopStewardID }) && l.Data["agent-memories"] == nil && !l.Loading["agent-memories"] {
				a.note("可以直接告诉管家想长期记住的偏好。")
				return
			}
			a.renderAgentMemoryPanel(false)
			return
		}
		a.renderAgentMemoryPanel(true)
	})
}
func (a *preview) renderAgentMemoryPanel(showAgentPicker bool) {
	s := &a.Settings.Business
	ui.Show(live(func() bool { return !(s.MemoryEditor) }), func() {
		ui.Show(live(func() bool { return !(s.Publishing) }), func() {
			choices := []businessChoice{}
			enabled := false
			found := false
			for _, v := range a.businessAgents() {
				if v.ID != desktopStewardID {
					choices = append(choices, businessChoice{v.ID, v.Name})
				}
				if v.ID == s.MemoryAgentID {
					enabled = v.MemoryEnabled && !v.Disabled
					found = true
				}
			}
			if !found && s.AgentEditor && s.Agent.ID == s.MemoryAgentID {
				enabled = s.Agent.MemoryEnabled && !s.Agent.Disabled
			}
			if showAgentPicker {
				ui.Show(live(func() bool { return !(len(choices) == 0) }), func() {
					selected := s.MemoryAgentID
					ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
						a.businessSelect("选择记忆所属 Agent", &selected, choices).OnChange(tap(func() {
							a.selectMemoryAgent(selected)
						}))
						ui.Spacer()
						a.primary("添加记忆").Disabled(!enabled || !a.Live.Connected).OnClick(tap(func() { a.editAgentMemory(nativeAgentMemory{}) }))
						a.action("刷新").Disabled(live(func() bool { return s.MemoryAgentID == "" })).OnClick(tap(a.loadAgentMemories))
					})
				}, func() {

					a.note("还没有自定义专家。个人偏好请在「普通对话」或「个人管家记忆」查看。")
					a.action("管理专家").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.openSettings("agents") }))
					return

				})
			} else {
				ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
					a.note("此处只显示当前助手的独立记忆。发布为知识文档前需另行确认。")
					ui.Spacer()
					a.primary("添加记忆").Disabled(!enabled || !a.Live.Connected).OnClick(tap(func() { a.editAgentMemory(nativeAgentMemory{}) }))
					a.action("刷新").Disabled(live(func() bool { return s.MemoryAgentID == "" })).OnClick(tap(a.loadAgentMemories))
				})
			}
			ui.Show(live(func() bool { return !(s.MemoryAgentID == "") }), func() {
				ui.Show(live(func() bool { return !enabled }), func() {

					a.note("此 Agent 的独立记忆已关闭或角色已停用。已有记录保留供查看和删除。")

				})
				ui.Row().Style(style.Gap(8)).Children(func() {
					textInput(&s.MemoryQuery).Placeholder("搜索记忆标题或内容…").OnSubmit(tap(func() { s.AppliedMemoryQuery = s.MemoryQuery; s.MemoryOffset = 0; a.loadAgentMemories() })).Label("搜索 Agent 记忆").Style(style.Grow(1), style.MinWidth(0))
					a.action("搜索记忆").OnClick(tap(func() { s.AppliedMemoryQuery = s.MemoryQuery; s.MemoryOffset = 0; a.loadAgentMemories() }))
				})
				a.renderResourceFeedback("agent-memories", a.loadAgentMemories)
				ui.Show(live(func() bool { return !(a.resourceFeedback("agent-memories", a.loadAgentMemories)) }), func() {
					data := derived(func() map[string]any { return object(a.Live.Data["agent-memories"]) })
					memories := ui.NewMemoFunc(func() []nativeAgentMemory {
						return businessDecode[[]nativeAgentMemory](data.Get()["memories"])
					}, nil)
					ui.Show(func() bool { return len(memories.Get()) == 0 }, func() {
						a.note("还没有匹配的记忆。可以手动添加，或在对话中明确告诉这个 Agent 需要记住的事实。")
					})
					ui.For(indexedItems(memories.Get), func(entry indexed[nativeAgentMemory]) int { return entry.Index }, func(entry indexed[nativeAgentMemory]) {
						_, m := entry.Index, entry.Item

						// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Column().Key(m.ID).Label(live(func() string { return "记忆：" + m.Key })).Style(style.Padding(14, 16), style.Gap(7), style.Margin(4, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
							ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
								ui.Text(live(func() string { return m.Key })).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
								scope := "此 Agent 通用"
								if m.Scope == "workspace" {
									scope = "工作区记忆"
								}
								a.accentBadge(scope)
								if m.Expired {
									a.businessBadge("已过期")
								}
							})
							ui.Text(live(func() string { return m.Content })).Style(style.FontSize(12), style.MaxLines(4), style.LineHeight(1.6)).Selectable()
							origin := derived(func() string {
								origin := "手动保存"
								if m.SourceKind == "agent" {
									origin = "对话保存"
								}
								if m.UpdatedAt != "" {
									origin += " · " + businessTimestamp(m.UpdatedAt)
								}
								return origin
							})
							a.note(origin.Peek())
							if m.SourceSession != "" {
								a.note(live(func() string { return "来源会话：" + m.SourceSession }))
							}
							if m.Workspace != "" {
								a.note(live(func() string { return m.Workspace }))
							}
							if m.ExpiresAt != "" {
								a.note(live(func() string { return "有效期至：" + businessTimestamp(m.ExpiresAt) }))
							}
							ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
								a.action("修正").Label(live(func() string { return "修正记忆：" + m.Key })).Disabled(!enabled).OnClick(tap(func() { a.editAgentMemory(m) }))
								a.action("整理为知识").Label(live(func() string { return "整理记忆：" + m.Key })).OnClick(tap(func() { a.prepareMemoryPublication(m) }))
								a.danger("删除").Label(live(func() string { return "删除记忆：" + m.Key })).Disabled(live(func() bool { return a.Live.Loading["business-save"] })).OnClick(tap(func() { a.deleteAgentMemory(m) }))
							})
						})

					})
					ui.Row().Style(style.Gap(8)).Children(func() {
						a.action("上一页").Disabled(live(func() bool { return s.MemoryOffset == 0 || a.Live.Loading["agent-memories"] })).OnClick(tap(func() { s.MemoryOffset = max(0, s.MemoryOffset-50); a.loadAgentMemories() }))
						a.note(live(func() string { return fmt.Sprintf("第 %d 页", s.MemoryOffset/50+1) }))
						a.action("下一页").Disabled(live(func() bool { return !boolean(data.Get()["has_more"]) || a.Live.Loading["agent-memories"] })).OnClick(tap(func() { s.MemoryOffset += 50; a.loadAgentMemories() }))
					})
				}, func() {

					return

				})
			}, func() {

				a.note("请选择要查看的专家。")
				return

			})
		}, func() {

			a.memoryPublicationEditor()
			return

		})
	}, func() {

		a.memoryEditor()
		return

	})
}
func (a *preview) memoryEditor() {
	s := &a.Settings.Business
	m := &s.Memory
	a.heading(live(func() string { return "保存记忆 · " + a.businessAgentName(s.MemoryAgentID) }))
	a.note("记忆只保存在所选助手名下。选择「仅当前工作区」可进一步限制使用范围。")
	a.input("记忆标题", &m.Key, "例如：周报格式", false).Disabled(live(func() bool { return m.ID != "" }))
	a.multiline("记忆内容", &m.Content, 4, 10)
	ui.Show(live(func() bool { return m.ID == "" }), func() {

		a.businessSelect("记忆范围", &m.Scope, []businessChoice{{"agent", "此 Agent 通用"}, {"workspace", "仅当前工作区"}})

	}, func() {

		a.note("范围与标题保持不变；如需更换，请另建一条记忆。")

	})
	a.input("有效期（可选）", &m.ExpiresAt, "例如：2027-01-01T00:00:00Z，留空永久保存", false)
	a.businessFooter("保存记忆", func() bool { return strings.TrimSpace(m.Key) != "" && strings.TrimSpace(m.Content) != "" }, a.saveAgentMemory)
}
func (a *preview) memoryPublicationEditor() {
	s := &a.Settings.Business
	a.heading("整理为知识")
	a.note("检查并编辑下方正文后再发布。原记忆保留，知识文档单独保存到所选来源。")
	sources := a.writableMemorySources()
	choices := []businessChoice{}
	for _, v := range sources {
		choices = append(choices, businessChoice{v.ID, v.Name})
	}
	ui.Show(live(func() bool { return !(len(sources) == 0) }), func() {
		a.businessSelect("发布到知识来源", &s.PublishSourceID, choices).OnChange(tap(func() {
			s.PublishDirectory = ""
			for _, source := range sources {
				if source.ID == s.PublishSourceID && len(source.Directories) > 0 {
					s.PublishDirectory = source.Directories[0]
					break
				}
			}
		}))
		remountOn(live(func() string { return s.PublishSourceID }), func() {
			dirs := []businessChoice{}
			for _, source := range sources {
				if source.ID == s.PublishSourceID {
					for _, dir := range source.Directories {
						dirs = append(dirs, businessChoice{dir, dir})
					}
				}
			}
			a.businessSelect("发布目录", &s.PublishDirectory, dirs)
		})
		a.input("知识标题", &s.PublishTitle, "整理后的知识标题", false)
		a.multiline("Markdown 正文", &s.PublishContent, 5, 14)
		a.heading("发布预览")
		renderMarkdown(live(func() string { return "# " + s.PublishTitle + "\n\n" + s.PublishContent }))
		a.businessFooter("确认发布", func() bool {
			return s.PublishSourceID != "" && strings.TrimSpace(s.PublishTitle) != "" && strings.TrimSpace(s.PublishContent) != ""
		}, a.publishAgentMemory)
	}, func() {

		a.note("此 Agent 尚未绑定可写知识来源。请先在来源中允许人工发布，再在 Agent 中选择“检索与人工发布”。")
		a.action("返回记忆").Style(style.AlignSelf(style.Start)).OnClick(tap(a.cancelBusinessEditor))
		return

	})
}

func businessTimestamp(raw string) string {
	if stamp, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return stamp.Local().Format("2006-01-02 15:04")
	}
	return raw
}

func (a *preview) embeddingSettings() {
	s := &a.Settings.Business
	a.settingsCard("embedding-settings-card", func() {
		a.settingsTitle("向量模型")
		a.note("启用后，Agent 检索知识时会将已授权的知识内容和查询发送到所配置的服务。请先确认服务商和可能产生的费用。每个知识来源最多 500 个文档、4 MB 和 400 万个向量数值；超限来源自动回退为关键词检索；首次检索需要建立索引。")
		ui.Show(live(func() bool { return !s.EmbeddingLoaded }), func() {
			ui.Show(live(func() bool { return a.Live.ResourceErrors["embedding-load"] != "" }), func() {
				a.note(live(func() string { return "读取向量模型配置失败：" + a.Live.ResourceErrors["embedding-load"] }))
			}, func() {
				ui.Show(live(func() bool { return a.Live.Loading["embedding-load"] }), func() {
					a.note("正在读取配置…")
				}, func() { a.note("尚未读取向量模型配置。") })
			})
			ui.Row().Children(func() {
				a.action("重新读取").Disabled(live(func() bool { return a.Live.Loading["embedding-load"] })).OnClick(tap(func() {
					a.operation("embedding-load", "GET", "/knowledge/embeddings", nil, func(v any) { s.setEmbedding(v) })
				}))
			})
		}, func() {
			v := &s.Embedding
			checkbox(&v.Enabled, "启用语义检索")
			a.input("接口地址", &v.Endpoint, "https://api.siliconflow.cn/v1/embeddings", false)
			a.input("向量模型", &v.Model, "BAAI/bge-m3", false)
			a.input("API 密钥", &v.APIKey, "留空保留当前服务的密钥", true)
			ui.Show(live(func() bool { return v.HasKey }), func() {
				a.note("当前服务已保存密钥。更换地址后须填写新密钥。")
			})
			ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
				a.primary("保存向量模型").Disabled(live(func() bool { return a.Live.Loading["embedding-save"] })).OnClick(tap(func() {
					payload := map[string]any{"enabled": v.Enabled, "endpoint": v.Endpoint, "model": v.Model, "api_key": v.APIKey}
					a.operation("embedding-save", "PUT", "/knowledge/embeddings", payload, func(result any) { s.setEmbedding(result); a.Settings.message("向量模型配置已保存。") })
				}))
				a.action("测试已保存的模型").Disabled(live(func() bool { return !v.Enabled || !v.HasKey || a.Live.Loading["embedding-test"] })).OnClick(tap(func() {
					a.operation("embedding-test", "POST", "/knowledge/embeddings/test", nil, func(result any) {
						a.Settings.message(fmt.Sprintf("向量模型连接成功，维度：%v。", object(result)["dimensions"]))
					})
				}))
				ui.Show(live(func() bool { return v.HasKey }), func() {
					a.action("停用并清除密钥").Disabled(live(func() bool { return a.Live.Loading["embedding-save"] })).OnClick(tap(func() {
						payload := map[string]any{"enabled": false, "endpoint": v.Endpoint, "model": v.Model, "clear_key": true}
						a.operation("embedding-save", "PUT", "/knowledge/embeddings", payload, func(result any) {
							s.setEmbedding(result)
							a.Settings.message("向量检索已停用，密钥已清除。")
						})
					}))
				})
			})
		})
	})
}
