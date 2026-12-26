package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) profileWorkbench() {
	ui.Show(live(func() bool { return a.current().AgentID != "" }), a.businessMemoryWorkbench, func() {
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(14)).Children(a.profileFacts)
	})
}

func (a *preview) profileFacts() {
	l := a.Live
	reload := func() { a.resource("profile", "/profile") }
	a.renderResourceFeedback("profile", reload)
	ui.Show(live(func() bool { return !a.resourceFeedback("profile") }), func() {
		m := derived(func() map[string]any { return object(l.Data["profile"]) })
		ui.Column().Style(style.Gap(12), style.MinWidth(0)).Children(func() {
			a.note("这些个人资料保存在当前主机。管家和专家各自的记忆在其他页签中管理。")
			a.action("刷新记忆").Style(style.AlignSelf(style.Start)).OnClick(tap(reload))
			a.note(live(func() string { return fmt.Sprintf(a.tr("%s 条记忆"), formatCount(m.Get()["total_facts"])) }))
			ui.Show(live(func() bool { return str(m.Get()["summary"]) != "" }), func() {
				a.text("个人资料摘要").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				var doc markdownDocument
				doc.render(live(func() string { return str(m.Get()["summary"]) }))
			})
			categories := derived(func() []any { return list(m.Peek()["categories"]) })
			ui.Show(live(func() bool { return len(categories.Get()) == 0 }), func() {
				a.note("还没有普通对话记忆。")
			})
			ui.For(indexedItems(func() []any { return categories.Peek() }), func(row indexed[any]) int { return row.Index }, func(row indexed[any]) {
				_, raw := row.Index, row.Item

				category := derived(func() map[string]any { return object(raw) })
				name := derived(func() string { return str(category.Peek()["name"]) })
				box := ui.Column().Key(name.Peek()).Style(style.Gap(8))
				open := ui.NewSignal(true)
				box.Children(func() {
					label := live(func() string {
						return fmt.Sprintf("%s · %d", str(category.Get()["label"]), len(list(category.Get()["facts"])))
					})
					ui.Show(open, func() {
						flatButton("chevron-down", label).Style(style.Justify(style.Start), style.Width(style.Fill), style.FontSize(12)).Expanded(true).OnClick(func() { open.Set(false) })
					}, func() {
						flatButton("chevron-right", label).Style(style.Justify(style.Start), style.Width(style.Fill), style.FontSize(12)).Expanded(false).OnClick(func() { open.Set(true) })
					})
					ui.Show(open, func() {
						ui.For(indexedItems(live(func() []any { return list(category.Peek()["facts"]) })), func(entry indexed[any]) int { return entry.Index }, func(entry indexed[any]) {
							_, raw := entry.Index, entry.Item

							fact := derived(func() map[string]any { return object(raw) })
							ui.Column().Key(str(fact.Peek()["key"])).Style(style.Padding(10, 0), style.Gap(6), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
								ui.Row().Style(style.Gap(8)).Children(func() {
									ui.Text(live(func() string { return str(fact.Peek()["key"]) })).Style(style.FontSize(12), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
									a.profileCorrection(name.Peek(), fact.Peek())
									iconButton("delete", live(func() string { return fmt.Sprintf(a.tr("移除记忆：%s"), str(fact.Peek()["key"])) })).Style(style.Width(24), style.Height(24)).OnClick(tap(func() {
										l.Confirm = &nativeConfirmation{"移除这条记忆？", str(fact.Get()["value"]), func() {
											a.operation("profile-delete", "DELETE", "/profile", map[string]any{"category": name.Get(), "key": fact.Get()["key"], "updated": fact.Get()["updated"]}, func(any) { a.resource("profile", "/profile") })
										}}
									}))
								})
								ui.Text(live(func() string { return str(fact.Peek()["value"]) })).Style(style.FontSize(12), style.LineHeight(1.65)).Selectable()
								a.note(live(func() string { return str(fact.Peek()["source"]) + " · " + str(fact.Peek()["updated"]) }))
							})
						})
					})
				})

			})
		})
	})
}
func (a *preview) profileCorrection(category string, fact map[string]any) {
	open := ui.NewSignal(false)
	key := str(fact["key"])
	const op = "profile-edit"
	a.action("修正").Label(fmt.Sprintf(a.tr("修正记忆：%s"), key)).Disabled(live(func() bool { return a.Live.Loading[op] })).OnClick(tap(func() {
		delete(a.Live.ResourceErrors, op)
		open.Set(true)
	}))
	ui.Dialog(open, func(panel ui.Element) {
		panel.Style(style.Width(420), style.Padding(20), style.Gap(12))
		a.heading(fmt.Sprintf(a.tr("修正普通对话记忆 · %s"), key))
		draft := str(fact["value"])
		textArea(&draft).Lines(3, 6).Label(a.tr("修正内容")).AutoFocus()
		a.note("只修改这条个人资料，不改动已有对话。")
		l := a.Live
		a.note(live(func() string { return l.ResourceErrors[op] }))
		ui.Row().Style(style.Gap(10)).Children(func() {
			a.action("取消").OnClick(func() { open.Set(false) })
			a.primary("保存修正").Disabled(live(func() bool {
				return l.Loading[op] || strings.TrimSpace(draft) == "" || strings.TrimSpace(draft) == str(fact["value"])
			})).OnClick(tap(func() {
				body := map[string]any{"category": category, "key": key, "updated": fact["updated"], "value": strings.TrimSpace(draft)}
				a.operation(op, "PUT", "/profile", body, func(any) { open.Set(false); a.resource("profile", "/profile") })
			}))
		})
	})
}

func (a *preview) openKBEntry(entry map[string]any) {
	w := &a.Live.Workbench
	path := str(entry["rel_path"])
	if path == "" {
		path = str(entry["path"])
	}
	w.KBPath = path
	w.KBEntry = entry
	a.resource("kb-read", "/kb/read"+query(map[string]string{"path": path}))
}
func (a *preview) kbWorkbench() {
	ui.Show(live(func() bool { return !(a.current().AgentID != "") }), func() {
		l, w := a.Live, &a.Live.Workbench
		stats := derived(func() map[string]any { return object(l.Data["kb-stats"]) })
		totalCount := derived(func() string { return formatCount(stats.Peek()["total_entries"]) })
		catCount := derived(func() string { return formatCount(stats.Peek()["categories"]) })
		tagCount := derived(func() string { return formatCount(stats.Peek()["tags"]) })

		ui.Column().Style(style.Padding(10, 12), style.Gap(8), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Gap(4)).Children(func() {
					ui.For(indexedItems(func() []struct {
						id    string
						label string
						icon  string
					} {
						return []struct{ id, label, icon string }{
							{"", "浏览", "book"},
							{"tags", "标签", "tag"},
							{"health", "健康", "activity"},
						}
					}), func(slot indexed[struct {
						id    string
						label string
						icon  string
					}]) int {
						return slot.Index
					}, func(slot indexed[struct {
						id    string
						label string
						icon  string
					}]) {
						_, tab := slot.Index, slot.Item
						active := derived(func() bool { return w.KBView == tab.id })
						btn := ui.ButtonBase().Label(tab.label).Style(style.Gap(5), style.Padding(5, 10), style.Radius(6), style.FontSize(12)).Style(style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)))
						if active.Peek() {
							btn.Style(style.Background(style.Palette.Accent.Alpha(.14)), style.TextColor(style.Palette.Accent))
						} else {
							btn.Style(style.TextColor(style.Palette.TextMuted))

						}
						btn.OnClick(tap(func() {
							w.KBView = tab.id
							w.KBPath = ""
							w.KBEntry = nil
							a.refreshWorkbench()
						})).Children(func() {
							icon(tab.icon)
							ui.Text(tab.label)
						})
					})
				})
				ui.Spacer()
				ui.Row().Style(style.Gap(4)).Children(func() {
					ui.Text(totalCount.Peek()+" 条目").Style(style.SingleLine(true), style.FontSize(10), style.FontWeight(600), style.TextColor(style.Palette.
						TextMuted), style.Background(style.Palette.
						SurfaceHover), style.Radius(4), style.Padding(2, 6))
					ui.Text(catCount.Peek()+" 分类").Style(style.SingleLine(true), style.FontSize(10), style.FontWeight(600), style.TextColor(style.Palette.
						TextMuted), style.Background(style.Palette.
						SurfaceHover), style.Radius(4), style.Padding(2, 6))
					ui.Text(tagCount.Peek()+" 标签").Style(style.SingleLine(true), style.FontSize(10), style.FontWeight(600), style.TextColor(style.Palette.
						TextMuted), style.Background(style.Palette.
						SurfaceHover), style.Radius(4), style.Padding(2, 6))
				})
			})
		})
		ui.Show(live(func() bool { return w.KBPath != "" }), func() {
			ui.Column().Style(style.Padding(10, 14), style.Gap(10), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					flatButton("arrow-left", "返回").Style(style.Padding(4, 8)).OnClick(tap(func() {
						w.KBPath = ""
						w.KBEntry = nil
					}))
					title := derived(func() string {
						title := w.KBPath
						if w.KBEntry != nil && str(w.KBEntry["title"]) != "" {
							title = str(w.KBEntry["title"])
						}
						return title
					})
					ui.Text(title.Get).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				})
				ui.Show(live(func() bool { return w.KBEntry != nil }), func() {

					category := derived(func() string { return str(w.KBEntry["category"]) })
					tags := derived(func() []any { return list(w.KBEntry["tags"]) })
					modified := derived(func() string { return str(w.KBEntry["modified"]) })
					ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
						if category.Peek() != "" {
							ui.Text(category.Get).Style(style.FontSize(10), style.FontWeight(500), style.TextColor(style.Palette.
								TextMuted), style.Padding(2, 6), style.Background(style.Palette.
								SurfaceHover), style.Radius(4))
						}
						ui.For(indexedItems(func() []any { return tags.Peek() }), func(place indexed[any]) int { return place.Index }, func(place indexed[any]) {
							_, rawTag := place.Index, place.Item

							tagStr := derived(func() string { return str(rawTag) })
							// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.ButtonBase().Label("标签："+tagStr.Peek()).Style(style.Gap(2), style.Padding(2, 6), style.Radius(4), style.Background(style.Palette.
								Accent.Alpha(.14))).
								OnClick(tap(func() {
									w.KBTag = tagStr.Get()
									w.KBPath = ""
									w.KBEntry = nil
									w.KBView = ""
									a.refreshWorkbench()
								})).
								Children(func() {
									ui.Text("#"+tagStr.Peek()).Style(style.FontSize(10), style.FontWeight(500), style.TextColor(style.Palette.Accent))
								})

						})
						if modified.Peek() != "" {
							ui.Spacer()
							ui.Text(modified.Get).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
						}
					})

				})
			})
			ui.Row().Style(style.Padding(8, 14), style.Wrap(true), style.Gap(6)).Children(func() {
				a.action("引用这篇知识").OnClick(tap(func() { a.referenceKnowledge(w.KBPath, "") }))
				a.action("结合当前项目检查").OnClick(tap(func() {
					a.referenceKnowledge(w.KBPath, "请结合引用的知识检查当前项目，先报告发现与依据。")
				}))
				a.action("起草更新内容").OnClick(tap(func() {
					a.referenceKnowledge(w.KBPath, "请结合本次对话结果，为引用的知识起草更新内容，先提供差异建议，不直接覆盖原文。")
				}))
			})
			a.renderResourceFeedback("kb-read")
			ui.Show(live(func() bool { return !(a.resourceFeedback("kb-read")) }), func() {
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(14)).Children(func() {
					renderMarkdown(live(func() string { return str(object(l.Data["kb-read"])["content"]) }))
				})
				return
			}, func() {

				return

			})
		}, func() {
			ui.Show(live(func() bool { return !(w.KBView == "tags") }), func() {
				ui.Show(live(func() bool { return !(w.KBView == "health") }), func() {
					ui.Column().Style(style.Padding(10, 12, 6, 12), style.Gap(8)).Children(func() {
						ui.Row().Style(style.Gap(6)).Children(func() {
							input := textInput(&w.KBQuery).Placeholder("搜索条目…").OnSubmit(tap(func() {
								w.KBSearchAt = time.Time{}
								a.refreshWorkbench()
							})).Label("搜索知识库").Style(style.FontSize(12), style.Padding(6, 8), style.Grow(1), style.MinWidth(0))

							input.OnChange(tap(func() {
								w.KBSearchAt = time.Now().Add(250 * time.Millisecond)
							}))

							ui.Show(live(func() bool { return w.KBQuery != "" }), func() {

								iconButton("x", "清除知识库搜索").Style(style.Width(24), style.Height(24)).OnClick(tap(func() {
									w.KBQuery = ""
									w.KBSearchAt = time.Time{}
									a.refreshWorkbench()
								}))

							})
							iconButton("search", "搜索知识条目").OnClick(tap(a.refreshWorkbench))
						})
						ui.Row().Style(style.Wrap(true), style.Gap(5)).Children(func() {
							allActive := derived(func() bool { return w.KBCategory == "" })
							allChip := ui.ButtonBase().Label("全部分类").Style(style.Gap(4), style.Padding(3, 8), style.Radius(6), style.FontSize(11), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.TextColor(style.Palette.TextMuted), style.When(allActive, style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)), style.When(live(func() bool { return !allActive.Get() }), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text))))
							allChip.OnClick(tap(func() { w.KBCategory = ""; a.refreshWorkbench() })).Children(func() {
								ui.Text("全部")
							})

							ui.For(indexedItems(live(func() []any { return list(object(l.Data["kb-categories"])["categories"]) })), func(pair indexed[any]) int { return pair.Index }, func(pair indexed[any]) {
								_, raw := pair.Index, pair.Item

								category := derived(func() map[string]any { return object(raw) })
								name := derived(func() string { return str(category.Peek()["name"]) })
								count := derived(func() int { return int(number(category.Peek()["count"])) })
								active := derived(func() bool { return w.KBCategory == name.Peek() })
								chip := ui.ButtonBase().Label("分类："+name.Peek()).Style(style.Gap(4), style.Padding(3, 8), style.Radius(6), style.FontSize(11), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.TextColor(style.Palette.TextMuted), style.When(active, style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)), style.When(live(func() bool { return !active.Get() }), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text))))
								chip.OnClick(tap(func() {
									if w.KBCategory == name.Get() {
										w.KBCategory = ""
									} else {
										w.KBCategory = name.Get()
									}
									a.refreshWorkbench()
								})).Children(func() {
									ui.Text(name.Get)
									if count.Peek() > 0 {
										ui.Text(live(func() string { return formatCount(count.Peek()) })).Style(style.FontSize(9), style.Opacity(.75))
									}
								})

							})
							ui.Show(live(func() bool { return w.KBTag != "" }), func() {

								// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								flatButton("x", live(func() string { return "#" + w.KBTag })).Style(style.FontSize(11), style.Padding(3, 8), style.Radius(6), style.Background(style.Palette.
									Accent.Alpha(.14)), style.TextColor(style.Palette.
									Accent)).
									OnClick(tap(func() { w.KBTag = ""; a.refreshWorkbench() }))

							})
						})
					})
					a.renderResourceFeedback("kb")
					ui.Show(live(func() bool { return !(a.resourceFeedback("kb")) }), func() {
						entries := derived(func() []any { return list(object(l.Data["kb"])["entries"]) })
						ui.Show(live(func() bool { return len(entries.Get()) == 0 }), func() {
							a.note("没有符合条件的知识条目。")
						})
						ui.List(indexedItems(entries.Get), func(item indexed[any]) string {
							return fmt.Sprintf("%d:%s", item.Index, str(object(item.Item)["path"]))
						}, func(item indexed[any], row ui.ListRow) {
							entry := object(item.Item)
							title := str(entry["title"])
							if title == "" {
								title = filepath.Base(str(entry["rel_path"]))
							}
							tags, category := list(entry["tags"]), str(entry["category"])
							summary, modified := str(entry["summary"]), str(entry["modified"])
							ui.ButtonBase().Key(str(entry["path"])).Label("知识条目："+title).Style(
								style.Width(style.Fill), style.MinWidth(0), style.Justify(style.Start), style.Padding(10, 12),
								style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
								style.Hover(style.Background(style.Palette.SurfaceHover)),
							).OnClick(tap(func() { a.openKBEntry(entry) })).Children(func() {
								ui.Column().Style(style.MinWidth(0), style.Gap(5)).Children(func() {
									ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true))
									if summary != "" {
										ui.Text(summary).Style(style.FontSize(11), style.MaxLines(2), style.TextColor(style.Palette.TextMuted), style.LineHeight(1.5))
									}
									ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
										if category != "" {
											ui.Text(category).Style(style.FontSize(10), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
										}
										for _, rawTag := range tags[:min(3, len(tags))] {
											ui.Text(str(rawTag)).Style(style.FontSize(9), style.FontWeight(500), style.TextColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.14)), style.Radius(3), style.Padding(1, 5))
										}
										if len(tags) > 3 {
											ui.Text(fmt.Sprintf("+%d", len(tags)-3)).Style(style.FontSize(9), style.TextColor(style.Palette.TextMuted))
										}
										if modified != "" {
											ui.Spacer()
											ui.Text(modified).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
										}
									})
								})
							})
						}).Label("知识条目列表").Style(style.Grow(1), style.MinHeight(0), style.Padding(10, 12), style.Gap(8))
					}, func() {

						return

					})
				}, func() {

					a.kbHealthView()
					return

				})
			}, func() {

				a.kbTagsView()
				return

			})
		})
	}, func() {

		a.businessKnowledgeWorkbench()
		return

	})
}
func (a *preview) kbHealthView() {
	a.renderResourceFeedback("kb-health")
	ui.Show(live(func() bool { return !(a.resourceFeedback("kb-health")) }), func() {
		m := derived(func() map[string]any { return object(a.Live.Data["kb-health"]) })
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(14)).Children(func() {
			ui.Column().Style(style.Gap(12)).Children(func() {
				totalEntries := derived(func() int { return int(number(m.Peek()["total_entries"])) })
				categories := derived(func() int { return int(number(m.Peek()["categories"])) })
				tagsCount := derived(func() int { return int(number(m.Peek()["tags"])) })
				missingTitle := derived(func() int { return len(list(m.Peek()["entries_missing_title"])) })
				missingSummary := derived(func() int { return len(list(m.Peek()["entries_missing_summary"])) })
				missingTags := derived(func() int { return len(list(m.Peek()["entries_missing_tags"])) })
				duplicateGroups := derived(func() int { return len(list(m.Peek()["duplicate_groups"])) })
				tagClusters := derived(func() int { return len(list(m.Peek()["tag_clusters"])) })
				totalIssues := derived(func() int {
					return missingTitle.Peek() + missingSummary.Peek() + missingTags.Peek() + duplicateGroups.Peek() + tagClusters.Peek()
				})

				ui.Row().Style(style.Gap(6)).Children(func() {
					ui.For(indexedItems(func() []struct {
						label string
						value int
						warn  bool
					} {
						return []struct {
							label string
							value int
							warn  bool
						}{
							{"条目", totalEntries.Peek(), false},
							{"分类", categories.Peek(), false},
							{"标签", tagsCount.Peek(), false},
							{"待优化", totalIssues.Peek(), totalIssues.Peek() > 0},
						}
					}), func(entry indexed[struct {
						label string
						value int
						warn  bool
					}]) int {
						return entry.Index
					}, func(entry indexed[struct {
						label string
						value int
						warn  bool
					}]) {
						_, stat := entry.Index, entry.Item
						card := ui.Column().Style(style.Grow(1), style.Padding(8, 10), style.Gap(2), style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
						card.Children(func() {
							ui.Text(live(func() string { return formatCount(stat.value) })).Style(style.FontSize(15), style.FontWeight(600)).Style(style.When(live(func() bool { return (stat.warn) }), style.TextColor(style.Palette.Danger)))

							ui.Text(stat.label).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
						})
					})
				})

				ui.For(indexedItems(func() []struct {
					key   string
					label string
				} {
					return []struct{ key, label string }{
						{"entries_missing_title", "缺少标题"},
						{"entries_missing_summary", "缺少摘要"},
						{"entries_missing_tags", "缺少标签"},
					}
				}), func(slot indexed[struct {
					key   string
					label string
				}]) int {
					return slot.Index
				}, func(slot indexed[struct {
					key   string
					label string
				}]) {
					_, group := slot.Index, slot.Item
					entries := derived(func() []any { return list(m.Peek()[group.key]) })
					nativeDisclosure(group.key, live(func() string { return fmt.Sprintf("%s · %d", group.label, len(entries.Get())) }), func() {
						ui.Show(live(func() bool { return len(entries.Get()) == 0 }), func() { a.note("没有发现问题。") })
						a.kbHealthEntries(entries.Get)
					})
				})
				groups := derived(func() []any { return list(m.Peek()["duplicate_groups"]) })
				nativeDisclosure("duplicates", live(func() string { return fmt.Sprintf("重复标题 · %d 组", len(groups.Get())) }), func() {
					ui.Show(live(func() bool { return len(groups.Get()) == 0 }), func() { a.note("没有发现重复标题。") })
					ui.List(indexedItems(groups.Get), func(item indexed[any]) int { return item.Index }, func(item indexed[any], row ui.ListRow) {
						group := object(item.Item)
						ui.Column().Style(style.Gap(4)).Children(func() {
							ui.Text(str(group["canonical_title"])).Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(600))
							a.kbHealthEntries(func() []any { return list(group["entries"]) })
						})
					}).Style(style.Height(live(func() float32 { return float32(min(320, len(groups.Get())*100)) })))
				})
				clusters := derived(func() []any { return list(m.Peek()["tag_clusters"]) })
				nativeDisclosure("clusters", live(func() string { return fmt.Sprintf("相似标签 · %d 组", len(clusters.Get())) }), func() {
					ui.Show(live(func() bool { return len(clusters.Get()) == 0 }), func() { a.note("标签命名一致。") })
					ui.List(indexedItems(clusters.Get), func(item indexed[any]) int { return item.Index }, func(item indexed[any], row ui.ListRow) {
						cluster := object(item.Item)
						ui.Text(str(cluster["canonical"])+" · "+displayText(cluster["variants"])).Style(style.SingleLine(true), style.FontSize(12))
					}).Style(style.Height(live(func() float32 { return float32(min(320, len(clusters.Get())*36)) })))
				})
			})
		})
	}, func() {

		return

	})
}

// Expanded health findings can contain the entire library too.
func (a *preview) kbHealthEntries(entries func() []any) {
	ui.List(indexedItems(entries), func(item indexed[any]) int { return item.Index }, func(item indexed[any], row ui.ListRow) {
		entry := object(item.Item)
		label := str(entry["title"]) + " " + str(entry["rel_path"])
		ui.ButtonBase().Label(label).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(8)).OnClick(tap(func() { a.openKBEntry(entry) })).Children(func() {
			ui.Text(label).Style(style.SingleLine(true), style.FontSize(12))
		})
	}).Style(style.Height(live(func() float32 { return float32(min(260, len(entries())*36)) })))
}

func (a *preview) referenceKnowledge(path, prompt string) {
	s := a.current()
	if s.Sending || s.Archived || a.Live.Loading["queue-add/"+s.RemoteID] {
		a.Live.Error = "请等待提交完成或切换到可编辑会话"
		return
	}
	a.addFileReference(s, fileReference{Path: path, Workspace: s.Workspace, Host: a.Live.Config.ActiveHost, Scope: "knowledge"})
	if prompt != "" {
		appendDraft(s, prompt)
	}
	a.ReturnToComposer = true
}
