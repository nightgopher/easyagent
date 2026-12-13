package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) webChatView() {
	l := a.Live
	w := l.Research.Chat
	c := ui.Current()
	size := c.Size()
	showProjects := live(func() bool { return !w.hideProjects && (!w.panel || size.Get().Width >= 1080) })
	ui.Watch(live(func() bool { return l.Config.ActiveHost != w.host }), func(changed, _ bool) {
		if changed && l.Research.Chat == w {
			a.leaveWebChat()
			touch()
		}
	})
	project := filepath.Base(w.project)
	if w.project == "" {
		project = "默认工作区"
	}
	ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Height(48), style.Padding(0, 14), style.BorderWidth(0, 0, 1, 0), style.BorderColor(style.Palette.Border)).Children(func() {
		flatButton("arrow-left", "返回").OnClick(tap(a.leaveWebChat))
		iconButton("panel", "项目对话").Checked(showProjects).OnClick(tap(func() {
			w.hideProjects = showProjects()
			if !w.hideProjects && size.Get().Width < 1080 {
				w.panel = false
			}
		}))
		a.settingsTitle("ChatGPT 网页版").Style(style.NoShrink(true)).Tooltip("内嵌网页独立登录，可在 ego-lite 中继续")
		ui.Show(func() bool { return size.Get().Width >= 880 }, func() {
			a.note("·")
			a.text(project).Style(style.MaxLines(1), style.MinWidth(0), style.TextColor(style.Palette.TextMuted)).Tooltip(w.project)
		})
		ui.Spacer()
		if w.view != nil {
			iconButton("refresh", "重新加载网页").OnClick(tap(w.view.Page().Reload))
		}
		a.primary("在 EasyAgent 中继续").Disabled(live(func() bool { return w.view == nil || l.Loading["read-web-chat"] })).OnClick(tap(func() { a.readWebConversation(w) }))
		a.action("在 ego-lite 打开").Tooltip("使用 ego-lite 的登录状态，仅打开对话链接，不带草稿").Disabled(live(func() bool { return l.Loading["research-open"] })).OnClick(tap(func() {
			a.launchResearch(w.egoTarget(), "")
		}))
		a.action("调研管理").Disabled(live(func() bool { return a.current().Workspace != w.project })).OnClick(tap(func() { a.leaveWebChat(); a.openResearch(w.question) }))
		a.action("关联项目").OnClick(tap(func() { w.panel = true; w.transfer = nil; w.linking = !w.linking }))
		flatButton("panel", "上下文").Checked(live(func() bool { return w.panel })).OnClick(tap(func() { w.panel = !w.panel; w.transfer = nil; w.linking = false }))
	})
	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		ui.Show(showProjects, func() { a.webProjectRail(w, project) })
		if w.view != nil {
			ui.WebView(w.view).Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill))
		} else {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
				a.settingsTitle("当前环境无法显示内嵌网页")
				a.note("可在 ego-lite 打开 ChatGPT，再将选取的内容带回此处。")
			})
		}
		ui.DynamicOn(live(func() *webTransfer { return w.transfer }), func(t *webTransfer) {
			if t != nil {
				a.webTransferPanel(w, t)
			}
		})
		ui.Show(live(func() bool { return w.panel && w.transfer == nil }), func() {
			ui.Column().Style(style.Width(326), style.MinHeight(0), style.Padding(14), style.Gap(10), style.Background(style.Palette.Surface), style.BorderWidth(0, 0, 0, 1), style.BorderColor(style.Palette.Border)).Children(func() {
				ui.Show(live(func() bool { return w.linking }), func() {
					a.settingsTitle("关联当前网页对话")
					textInput(&w.title).Placeholder("给这条对话起个名字").Label("网页对话标题")
					a.note("保存当前 ChatGPT 对话链接到项目，网页内容不会同步。")
					a.primary("保存关联").OnClick(tap(func() {
						if err := w.associate(l); err != nil {
							c.Toast(err.Error())
							return
						}
						w.linking = false
						c.Toast("已关联到项目")
					}))
				})
				textArea(&w.question).Lines(2, 4).Placeholder("输入调研问题或继续追问…").Label("调研问题草稿").Style(style.Padding(9), style.FontSize(13), style.Background(style.Palette.Background), style.Radius(7))
				ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					enabled := live(func() bool { return w.outline })
					flatButton("", "调研提纲").Checked(enabled).Style(style.When(enabled, style.TextColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.1)))).Tooltip("补充方案对比、风险、一手来源和验证要求").OnClick(tap(func() { w.outline = !w.outline }))
					ui.Spacer()
					ready := live(func() bool { return strings.TrimSpace(w.question) != "" || len(w.selected) > 0 })
					a.action("复制提问").Disabled(live(func() bool { return !ready() })).OnClick(tap(func() { c.WriteClipboard(w.prompt(l)); c.Toast("已复制，请在网页输入框粘贴后发送") }))
					a.primary("填入 ego").Disabled(live(func() bool { return !ready() || l.Loading["research-open"] })).Tooltip("将问题和选中摘录填入 ego-lite，由你确认发送").OnClick(tap(func() { a.launchResearch(w.egoTarget(), w.prompt(l)) }))
				})
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					a.settingsTitle("项目摘录")
					ui.Spacer()
					a.action(live(func() string {
						if w.favorites {
							return "全部摘录"
						}
						return "仅收藏"
					})).OnClick(tap(func() { w.favorites = !w.favorites }))
				})
				a.note("网页选区可右键加入，已选摘录随问题填入。")
				if l.Research.ClipsInvalid {
					a.note("本机摘录文件无法读取，原文件已保留。")
					return
				}
				clipboard := c.Clipboard()
				a.action("从剪贴板保存摘录").OnClick(tap(func() {
					v := researchClip{Text: clipboard.Text()}
					if err := w.saveClip(l, v, false); err != nil {
						c.Toast(err.Error())
						return
					}
					w.favorites = false
					c.Toast("已保存到本机")
				}))
				items := live(func() []researchClip { items := w.clips(l, false); slices.Reverse(items); return items })
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
					ui.Show(live(func() bool { return len(items()) == 0 }), func() { a.note("暂无摘录") })
					ui.For(items, func(v researchClip) string { return fmt.Sprint(v.ID, v.Favorite) }, func(v researchClip) {
						ui.Column().Style(style.Gap(4), style.Padding(4, 0), style.MinWidth(0), style.BorderWidth(0, 0, 1, 0), style.BorderColor(style.Palette.Border)).Children(func() {
							ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								selected := live(func() bool { return w.selected[v.ID] })
								flatButton("", live(func() string {
									if selected() {
										return "已选"
									}
									return "选入"
								})).Checked(selected).Style(style.When(selected, style.TextColor(style.Palette.Accent))).OnClick(tap(func() {
									if selected() {
										delete(w.selected, v.ID)
									} else {
										w.selected[v.ID] = true
									}
								}))
								ui.Spacer()
								iconButton("copy", "复制摘录").OnClick(tap(func() { c.WriteClipboard(v.Text); c.Toast("已复制") }))
								label := "收藏"
								if v.Favorite {
									label = "取消收藏"
								}
								flatButton("", label).OnClick(tap(func() {
									next := v
									next.Favorite = !v.Favorite
									if err := w.saveClip(l, next, false); err != nil {
										c.Toast(err.Error())
									}
								}))
								iconButton("x", "删除摘录").OnClick(tap(func() {
									a.requestConfirmation("删除这条本机摘录？", "不会删除 ChatGPT 网页对话。", func() {
										if err := w.saveClip(l, v, true); err != nil {
											c.Toast(err.Error())
										}
									})
								}))
							})
							ui.Text(v.Text).Style(style.MaxLines(2), style.FontSize(13), style.MinWidth(0))
							nativeDisclosure("clip-"+v.ID, "查看 Markdown", func() { renderMarkdown(v.Text) })
						})
					})
				})
				ui.Show(live(func() bool { return len(w.selected) > 0 }), func() {
					a.note(live(func() string { return fmt.Sprintf("已选 %d 条，按保存顺序组合", len(w.selected)) }))
					ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						a.researchHandoff(w, project)
						a.action("复制上下文").OnClick(tap(func() { c.WriteClipboard(w.contextText(l)); c.Toast("已复制，可粘贴到原对话或新对话") }))
						a.action("整理成果").Disabled(live(func() bool { return a.current().Workspace != w.project })).Tooltip("带回网页调研，导入知识库或交给专家").OnClick(tap(func() {
							f := a.researchForm()
							body := w.contextText(l)
							transfer := func() {
								if !strings.HasSuffix(f.Notes, body) {
									if f.Notes != "" {
										f.Notes += "\n\n"
									}
									f.Notes += body
								}
								// A selection may span several conversations. Never attribute it
								// to the last link edited in the connector form.
								f.Title = "网页调研 · " + project
								f.URL = ""
								a.leaveWebChat()
								a.openCapabilities("web-ai")
							}
							if f.Notes != "" && !strings.HasSuffix(f.Notes, body) {
								a.requestConfirmation("追加到已有调研成果？", "原有笔记将保留，标题会换成项目名，来源链接将清空。", transfer)
								return
							}
							transfer()
						}))
						more := false
						anchor := iconButton("menu", "更多摘录操作").OnClick(tap(func() { more = !more }))
						a.menuPanel(anchor, &more, func(panel ui.Element) {
							panel.Style(style.Width(176))
							a.action("复制摘要提问").Tooltip("复制选中摘录和摘要要求，自行粘贴到网页").OnClick(tap(func() {
								more = false
								c.WriteClipboard("请提炼以下摘录的关键结论、分歧和待验证问题，保留资料出处。\n\n" + w.contextText(l))
								c.Toast("已复制摘要提问")
							}))
							a.action("导出 Markdown").Disabled(live(func() bool { return l.Loading["research-export"] })).OnClick(tap(func() { more = false; w.exportContext(a) }))
							flatButton("", "清空选择").OnClick(tap(func() { more = false; w.selected = map[string]bool{} }))
						})
					})
				})
			})
		})
	})
}
