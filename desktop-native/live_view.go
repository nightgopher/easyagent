package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) liveNotices() {
	l := a.Live
	ui.Show(live(func() bool {
		if l.Error == "" && l.Notice == a.tr(unconfiguredModelNotice) {
			return !a.Settings.Open && len(a.current().Messages) > 0 && a.needsConversationSetup(a.current())
		}
		return l.Error != "" || l.Notice != ""
	}), func() {
		banner := func() {
			row := ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Shrink(0), style.Padding(7, 20), style.Background(style.Palette.Surface), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0))
			if phoneClient {
				row.Style(style.Position(style.Absolute), style.Top(48), style.Left(0), style.Right(0))
			}
			row.Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Show(live(func() bool { return l.Error != "" }), func() { a.failureDetails("live", func() string { return l.Error }) }, func() {
						ui.Text(live(func() string { return l.Notice })).Style(style.FontSize(12), style.TextColor(style.Palette.Accent)).Role(ui.RoleStatus)
					})
				})
				ui.Show(live(func() bool { return l.Error == "" && l.Notice == a.tr(unconfiguredModelNotice) && !phoneClient }), func() {

					a.action("选择对话方式").OnClick(tap(a.openConversationSetup))

				})
				ui.Show(live(func() bool { return l.CredentialRepair }), func() {

					a.action("重新填写访问令牌").OnClick(tap(a.repairLiveCredential))

				})
				ui.Show(live(func() bool { return !l.Connected }), func() {

					a.action("重连").Disabled(live(func() bool { return l.Connecting })).OnClick(tap(a.connectLive))

				})
				iconButton("x", "关闭提示").OnClick(tap(func() { l.Error = ""; l.Notice = "" }))
			})
		}
		if phoneClient {
			ui.Overlay(banner)
		} else {
			banner()
		}
	})
}
func (a *preview) liveChrome() {
	c := ui.Current()
	l := a.Live
	if phoneClient {
		a.phoneChrome()
		return
	}
	bar := c.TitleBar()
	size := c.Size()
	sidebarVisible := live(func() bool { return a.Sidebar && (!a.Workbench || size.Get().Width >= 1100) })
	ui.Row().Style(style.Height(48), style.Padding(func() style.Edges {
		b := bar.Get()
		return style.Pad(1, max(b.Right, 14)+6, 0, max(b.Left, 76)+6)
	}), style.Gap(10), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).DragWindow().Children(func() {
		ui.Show(live(func() bool { return !a.Settings.Open && !a.hasWebChat() }), func() {

			iconButton("panel", "切换会话侧栏").OnClick(tap(func() {
				if a.Workbench && size.Get().Width < 1100 {
					a.Workbench = false
					a.Sidebar = true
				} else {
					a.Sidebar = !a.Sidebar
				}
			}))

		})
		ui.Text("ea·").Label("品牌标记").Style(style.Top(-3), style.FontSize(24), style.FontWeight(600), style.LineHeight(1), style.TextColor(style.Palette.Accent))
		ui.Text("EasyAgent").Label("应用名称").Style(style.Top(-1), style.FontSize(13), style.FontWeight(600), style.LineHeight(1))
		ui.Box().Label("标题栏分隔线").Style(style.Height(18), style.Width(1), style.Background(style.Palette.Border), style.Margin(0, 4))
		host := ui.ButtonBase().Label(live(func() string { return a.Settings.host().Name })).Style(style.Gap(8), style.Padding(6, 8), style.Radius(6), style.FontSize(12), style.TextColor(style.Palette.Text), style.MaxWidth(180), style.MinWidth(60)).Disabled(live(func() bool { return l.Connecting || a.hasWebChat() })).OnClick(tap(func() { a.toggleMenu(&a.HostMenu) })).Style(style.Hover(style.Background(style.Palette.SurfaceHover)))

		host.Children(func() {
			ui.Text("●").Style(style.FontSize(9), style.TextColor(live(func() style.Color {
				if l.Connected {
					return style.Palette.Accent
				}
				return style.Palette.TextMuted
			})))
			ui.Text(live(func() string { return a.Settings.host().Name })).Style(style.SingleLine(true), style.MinWidth(0))
			ui.Icon(live(func() *ui.SVG { return icons["chevron-down"] })).Style(style.FontSize(12))
		})
		a.menuPanel(host, &a.HostMenu, func(panel ui.Element) {
			panel.Label("运行主机").Style(style.Width(272))
			menuCaption("运行主机")
			ui.Column().FocusGroup(ui.Vertical).Style(style.Gap(2)).Children(func() {
				for i, h := range l.Config.Hosts {
					selected := derived(func() bool { return l.Config.ActiveHost == h.ID })
					option := menuOption("laptop", live(func() string { return h.Name }), selected.Get)
					if selected.Peek() {
						autoFocus(option)
					}
					option.OnClick(tap(func() { a.HostMenu = false; a.selectLiveHost(i) }))
				}
				ui.Divider()
				menuOption("settings", "管理运行主机", false).OnClick(tap(func() { a.HostMenu = false; a.openSettings("connections") }))
			})
		})
		caption := derived(func() string {
			caption := a.connectionLabel()
			if l.Connected {
				caption = "本地已连接"
				if !a.Settings.host().Local {
					caption = "远程已连接"
				}
			}
			return caption
		})
		ui.Text(caption.Get).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))

		ui.Spacer()
		ui.Show(live(func() bool { return !a.Settings.Open && !a.hasWebChat() }), func() {

			iconButton("terminal", "打开终端").OnClick(tap(a.toggleTerminal))
			iconButton("panel-right", "切换工作台").OnClick(tap(func() {
				a.Workbench = !a.Workbench
				if a.Workbench {
					a.openResource("files")
				}
			}))
			ui.Show(live(func() bool { return !sidebarVisible() }), func() {

				iconButton("settings", "设置").OnClick(tap(func() { a.openSettings("general") }))

			})

		})
	})
}

// sidebarBucketThreshold is the number of unpinned sessions in a project from
// which they are grouped under date headings.
const sidebarBucketThreshold = 8

func (a *preview) liveSidebar() {
	l := a.Live
	sidebar := ui.Column().Style(style.MinHeight(0), style.Height(style.Fill), style.Overflow(style.Clip), style.Background(style.Palette.Surface)).Style(style.When(live(func() bool { return (phoneClient) }), style.Width(style.Fill))).Style(style.When(live(func() bool { return (true) && !(phoneClient) }), style.Width(260)))

	sidebar.Style(style.BorderWidth(0, 1, 0, 0), style.BorderColor(style.Palette.Border)).Children(func() {
		ui.Column().Style(style.Shrink(0), style.Padding(10, 12, 8, 12), style.Gap(8)).Children(func() {
			ui.Row().Style(style.Gap(6)).Children(func() {
				flatButton("plus", live(func() string { return a.tr("新建对话") })).Tooltip(a.tr("新建普通对话，可在输入框用 @ 选择专家或专家团")).Style(style.Grow(1), style.Height(34), style.Padding(6, 10), style.TextColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.07)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.28)), style.Radius(6)).Disabled(live(func() bool { return !l.Connected || l.configBusy() || l.Loading["create-session"] })).OnClick(tap(a.newSession))
				// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
				withoutRing(iconButton("folder", "选择项目目录")).Ref(&l.FolderButton).Disabled(live(func() bool {
					return !l.Connected || l.configBusy() || l.Loading["create-session"] || l.Loading["folder-picker"]
				})).OnClick(tap(a.openWorkspacePicker))
			})
			ui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
				flatButton("user", live(func() string { return a.tr("管家") })).Style(style.Grow(1)).Disabled(live(func() bool { return !l.Connected || l.Loading["steward"] || l.Loading["create-session"] })).Tooltip(a.tr("交办任务、查看进展和结果")).OnClick(tap(a.openSteward))
				flatButton("activity", live(func() string { return a.tr("任务中心") })).Style(style.Grow(1)).OnClick(tap(func() {
					a.openWork()
					if phoneClient {
						a.Sidebar = false
					}
				}))
				if phoneClient {
					return
				}
				navLabel := live(func() string {
					if a.Settings.Preferences.SidebarNavExpanded {
						return a.tr("收起顶部导航")
					}
					return a.tr("展开顶部导航")
				})
				flatButton("chevron-down", live(func() string { return a.tr("更多") })).Key("sidebar-nav-toggle").Label(navLabel).Tooltip(navLabel).Checked(live(func() bool { return a.Settings.Preferences.SidebarNavExpanded })).OnClick(tap(func() {
					a.Settings.Preferences.SidebarNavExpanded = !a.Settings.Preferences.SidebarNavExpanded
					a.Settings.savePreferences()
				}))
			})
			ui.Show(live(func() bool { return !phoneClient && a.Settings.Preferences.SidebarNavExpanded }), func() {
				ui.Column().Style(style.Gap(6)).Children(func() {
					flatButton("sparkle", live(func() string { return a.tr("专家 · 技能 · 连接器") })).Style(style.Justify(style.Start), style.Padding(7, 8)).OnClick(tap(func() { a.openCapabilities("") }))
					flatButton("book", live(func() string { return a.tr("知识库") })).Style(style.Justify(style.Start), style.Padding(7, 8)).OnClick(tap(func() { a.Settings.Business.Tab = "sources"; a.openSettings("memory-knowledge") }))
				})
			})
			ui.Row().Style(style.Gap(8)).Children(func() {
				a.text("对话").Style(style.FontWeight(style.Bold))
				ui.Spacer()
				iconButton("refresh", "刷新会话").OnClick(tap(func() { a.refreshLiveSessions("") }))
			})
			ui.Row().Style(style.Height(32), style.Gap(7), style.Padding(0, 9), style.Background(searchSurface()), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Align(style.Center)).Children(func() {
				icon("search")
				input := textInputBase(&a.Search).Placeholder("搜索会话内容…")
				input.Label("搜索会话").Style(style.FontSize(12), style.Grow(1), style.MinWidth(0))
				ui.Show(live(func() bool { return l.SessionSearch.Focus }), func() {
					input.AutoFocus()
					l.SessionSearch.Focus = false
				})
				ui.Watch(input.Composing, func(composing, previous bool) {
					l.SessionSearch.Composing = composing
					if previous && !composing {
						a.queueSessionSearch()
					}
					if previous != composing {
						touch()
					}
				})
				input.OnChange(tap(func() {
					if !input.Composing() {
						a.queueSessionSearch()
					}
				}))
				input.OnSubmit(tap(func() {
					a.queueSessionSearch()
					a.searchSessionPage(0)
				}))
				ui.Show(live(func() bool { return a.Search != "" }), func() {

					iconButton("x", "清除会话搜索").Style(style.Width(22), style.Height(24)).OnClick(tap(func() { a.Search = ""; a.queueSessionSearch() }))

				})
			})
			ui.Show(live(func() bool { return !(strings.TrimSpace(a.Search) != "") }), func() {
				ui.Row().Style(style.Gap(14)).Children(func() {
					flatButton("", "最近").Style(style.When(live(func() bool { return !a.Archived }), style.TextColor(style.Palette.Accent))).OnClick(tap(func() { a.Archived = false }))
					flatButton("", "已归档").Style(style.When(live(func() bool { return a.Archived }), style.TextColor(style.Palette.Accent))).OnClick(tap(func() { a.Archived = true }))
				})
				ui.Show(live(func() bool { return len(l.HiddenProjects) > 0 }), func() {

					flatButton("", live(func() string {
						if l.ShowHiddenProjects {
							return "隐藏已移除项目"
						}
						return "显示已移除项目"
					})).OnClick(tap(func() { l.ShowHiddenProjects = !l.ShowHiddenProjects }))

				})
			}, func() {

				a.sessionSearchControls()
				return

			})
		})
		ui.ScrollView().Style(style.Grow(1), style.Basis(0), style.MinHeight(0), style.Padding(0, 10)).Children(func() {
			ui.Show(live(func() bool { return !(strings.TrimSpace(a.Search) != "") }), func() {
				a.liveProjectList()
			}, func() {

				a.sessionSearchResults()
				return

			})
		})
		ui.Column().Style(style.Shrink(0), style.Padding(10, 12), style.Gap(6), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Row().Style(style.Gap(10)).Children(func() {
				flatButton("settings", "设置").Style(style.Justify(style.Start)).OnClick(tap(func() { a.openSettings("general") }))
				a.feishuShortcut()
			})

		})
	})
}

type sidebarProject struct {
	name     string
	empty    bool
	sessions []*session
}

type sidebarProjects struct {
	groups         []sidebarProject
	children       map[string][]*session
	hiddenWorkflow int
}

func (a *preview) sidebarProjects() sidebarProjects {
	l := a.Live
	result := sidebarProjects{children: map[string][]*session{}}
	parents := map[string]bool{}
	for _, item := range a.Sessions {
		if item.AgentID == desktopStewardID && item.RemoteID != "" && !item.Archived && !a.Archived && (l.ShowHiddenProjects || !l.HiddenProjects[l.Config.ActiveHost+"\x00"+item.Workspace]) {
			parents[item.RemoteID] = true
		}
	}
	positions := map[string]int{}
	actors, active := a.workflowActorSessionMap(), a.current()
	for _, session := range a.Sessions {
		if session.Archived != a.Archived {
			continue
		}
		if _, actor := actors[session.RemoteID]; actor && session != active && !l.ShowWorkflowSessions {
			result.hiddenWorkflow++
			continue
		}
		group := session.Workspace
		if group != "" && l.HiddenProjects[l.Config.ActiveHost+"\x00"+group] && !l.ShowHiddenProjects {
			continue
		}
		if parents[session.ParentSessionID] && !session.Pinned && session.AgentID != desktopStewardID {
			result.children[session.ParentSessionID] = append(result.children[session.ParentSessionID], session)
			continue
		}
		empty := group == ""
		if empty {
			group = localHostName()
			if index := a.Settings.Host; index >= 0 && index < len(l.Config.Hosts) && l.Config.Hosts[index].Name != "" {
				group = l.Config.Hosts[index].Name
			}
		}
		index, exists := positions[group]
		if !exists {
			index = len(result.groups)
			positions[group] = index
			result.groups = append(result.groups, sidebarProject{name: group})
		}
		result.groups[index].empty = empty
		result.groups[index].sessions = append(result.groups[index].sessions, session)
	}
	return result
}

func (a *preview) liveProjectList() {
	l := a.Live
	snapshot := derived(a.sidebarProjects)
	ui.For(live(func() []sidebarProject { return snapshot.Get().groups }), func(group sidebarProject) string { return group.name }, func(group sidebarProject) {
		key := l.Config.ActiveHost + "/" + group.name
		collapsed := live(func() bool { return l.CollapsedProjects[key] })
		ui.Row().Key(key).Style(style.MinWidth(0)).Children(func() {
			ui.ButtonBase().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Padding(10, 7, 6, 7), style.Justify(style.Start)).Label("折叠项目：" + filepath.Base(group.name)).Expanded(live(func() bool { return !collapsed() })).OnClick(tap(func() { l.CollapsedProjects[key] = !l.CollapsedProjects[key] })).Children(func() {
				ui.Icon(live(func() *ui.SVG {
					if collapsed() {
						return icons["chevron-right"]
					}
					return icons["chevron-down"]
				})).Style(style.FontSize(16))
				icon("folder")
				ui.Text(live(func() string {
					if len(group.sessions) > 0 && group.sessions[0].AgentID == desktopStewardID && filepath.Base(group.name) == desktopStewardID {
						return "个人管家"
					}
					return filepath.Base(group.name)
				})).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.MaxLines(1))
				ui.Show(live(func() bool { return len(group.sessions) > 1 || collapsed() }), func() {
					ui.Text(fmt.Sprint(len(group.sessions))).Style(style.FontSize(11), style.Padding(1, 5), style.Radius(8), style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.TextMuted))
				})
			})
			if !group.empty {
				iconButton("plus", "在项目中新建对话："+filepath.Base(group.name)).Tooltip("在 "+filepath.Base(group.name)+" 中新建会话").Style(style.Width(24), style.Height(28)).Disabled(live(func() bool { return !l.Connected || l.Loading["create-session"] })).OnClick(tap(func() { a.createLiveSessionIn("", group.name, "") }))
				hiddenKey := l.Config.ActiveHost + "\x00" + group.name
				ui.Show(live(func() bool { return l.HiddenProjects[hiddenKey] }), func() {
					iconButton("plus", "恢复项目："+filepath.Base(group.name)).Style(style.Width(24), style.Height(28)).OnClick(tap(func() { a.setProjectHidden(hiddenKey, false) }))
				}, func() {
					iconButton("x", "移除项目："+filepath.Base(group.name)).Style(style.Width(24), style.Height(28)).OnClick(tap(func() {
						l.Confirm = &nativeConfirmation{"移除项目？", "项目将从侧边栏隐藏；文件与会话都会保留。可通过显示已移除项目恢复。", func() { a.setProjectHidden(hiddenKey, true) }}
					}))
				})
			}
		})
		ui.Show(live(func() bool { return !collapsed() }), func() {
			if !phoneClient && !group.empty {
				a.researchSidebar(group.name)
			}
			steward := derived(func() *session {
				for _, item := range group.sessions {
					if item.AgentID == desktopStewardID && !item.Archived {
						return item
					}
				}
				return nil
			})
			pinned := derived(func() []*session {
				var out []*session
				for _, item := range group.sessions {
					if item.Pinned && item != steward.Get() {
						out = append(out, item)
					}
				}
				return out
			})
			type bucketData struct {
				lists    [3][]*session
				first    int
				unpinned int
			}
			buckets := derived(func() bucketData {
				out := bucketData{first: -1, unpinned: len(group.sessions) - len(pinned.Get())}
				for _, item := range group.sessions {
					if item == steward.Get() || item.Pinned {
						continue
					}
					i := sessionBucket(item.UpdatedAt)
					out.lists[i] = append(out.lists[i], item)
				}
				for i, list := range out.lists {
					if len(list) > 0 {
						out.first = i
						break
					}
				}
				return out
			})
			ui.Show(live(func() bool { return steward.Get() != nil }), func() {
				ui.For(live(func() []*session {
					if item := steward.Get(); item != nil {
						return []*session{item}
					}
					return nil
				}), func(item *session) int { return item.ID }, func(item *session) {
					a.sessionRow(item)
					children := live(func() []*session { return snapshot.Get().children[item.RemoteID] })
					ui.Show(live(func() bool { return len(children()) > 0 }), func() {
						flatButton("", live(func() string {
							count := 0
							for _, child := range children() {
								count += child.Unread
							}
							title := fmt.Sprintf("委派任务 · %d", len(children()))
							if count > 0 {
								title += fmt.Sprintf(" · %d 未读", count)
							}
							if item.TasksCollapsed {
								return "▸ " + title
							}
							return "▾ " + title
						})).Label("展开或折叠委派任务").Style(style.Justify(style.Start)).OnClick(tap(func() { item.TasksCollapsed = !item.TasksCollapsed }))
						ui.Show(live(func() bool { return !item.TasksCollapsed }), func() {
							ui.Column().Style(style.Margin(0, 0, 0, 12), style.Padding(0, 0, 0, 5), style.BorderWidth(0, 0, 0, 1), style.BorderColor(style.Palette.Border)).Children(func() {
								ui.For(children, func(child *session) int { return child.ID }, func(child *session) { a.sessionRow(child) })
							})
						})
					})
				})
			})
			ui.For(pinned, func(item *session) int { return item.ID }, func(item *session) { a.sessionRow(item) })
			ui.Show(live(func() bool { return buckets.Get().unpinned < sidebarBucketThreshold }), func() {
				for index := 0; index < len(sidebarBucketLabels); index++ {
					i := index
					ui.For(live(func() []*session { return buckets.Get().lists[i] }), func(item *session) int { return item.ID }, func(item *session) { a.sessionRow(item) })
				}
			}, func() {
				for index, label := range sidebarBucketLabels {
					i, title := index, label
					items := live(func() []*session { return buckets.Get().lists[i] })
					ui.Show(live(func() bool { return len(items()) > 0 }), func() {
						bucketKey := key + "/bucket/" + title
						open := live(func() bool {
							if value, ok := l.CollapsedBuckets[bucketKey]; ok {
								return value
							}
							return i == buckets.Get().first
						})
						ui.ButtonBase().Key(bucketKey).Label("折叠时间分组："+title).Expanded(open).Style(style.Width(style.Fill), style.Height(28), style.Justify(style.Start), style.Gap(6), style.Padding(4, 8, 4, 20), style.Radius(4)).OnClick(tap(func() { l.CollapsedBuckets[bucketKey] = !open() })).Children(func() {
							ui.Icon(live(func() *ui.SVG {
								if open() {
									return icons["chevron-down"]
								}
								return icons["chevron-right"]
							})).Style(style.FontSize(16))
							ui.Text(title).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							ui.Text(live(func() string { return fmt.Sprint(len(items())) })).Style(style.FontSize(10), style.Padding(1, 5), style.Radius(8), style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.TextMuted))
						})
						ui.Show(open, func() {
							ui.For(items, func(item *session) int { return item.ID }, func(item *session) { a.sessionRow(item) })
						})
					})
				}
			})
		})
	})
	ui.Show(live(func() bool { return len(snapshot.Get().groups) == 0 }), func() { a.note("没有匹配的会话") })
	ui.Show(live(func() bool { return snapshot.Get().hiddenWorkflow > 0 || l.ShowWorkflowSessions }), func() {
		label := live(func() string {
			if l.ShowWorkflowSessions {
				return "隐藏工作流角色会话"
			}
			return fmt.Sprintf("已折叠 %d 个工作流角色会话", snapshot.Get().hiddenWorkflow)
		})
		ui.Row().Style(style.Padding(8, 4, 4, 4)).Children(func() {
			flatButton("activity", label).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)).OnClick(tap(func() { l.ShowWorkflowSessions = !l.ShowWorkflowSessions }))
		})
	})
}

func (a *preview) liveToolbar() {
	c := ui.Current()
	s := a.current()
	l := a.Live
	ui.Row().Style(style.Height(52), style.Padding(0, 20), style.Gap(10), style.Align(style.Center)).Children(func() {
		size := c.Size()
		if phoneClient && size.Peek().Width > size.Peek().Height {
			iconButton("panel", "会话列表").OnClick(tap(func() { a.Sidebar = true; a.Workbench = false }))
		}
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(14), style.Align(style.Center)).Children(func() {
			ui.Show(live(func() bool { return s.AgentID == "" || s.Title != a.businessAgentName(s.AgentID) }), func() {
				ui.Text(live(func() string { return s.Title })).Style(style.FontSize(14), style.FontWeight(500), style.MinWidth(0), style.SingleLine(true))
			})
			ui.Show(live(func() bool { return s.AgentID != "" }), func() {

				agentName := a.businessAgentName(s.AgentID)
				ui.Show(live(func() bool { return agentName != "" }), func() {

					pillIcon, label, tooltip := "user", "当前专家："+agentName, "点击编辑「"+agentName+"」的知识来源、工具与说明"
					if s.AgentID == desktopStewardID {
						pillIcon, label, tooltip = "sparkle", a.tr("个人管家设置"), a.tr("设置委派偏好和完成通知")
					}
					// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(style.Palette.Accent.Alpha(.30)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					flatButton(pillIcon, agentName).Label(label).Tooltip(tooltip).Style(style.FontSize(11), style.TextColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.12)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.30))).OnClick(tap(func() {
						if s.AgentID == desktopStewardID {
							a.openSettings("steward")
							return
						}
						a.openSettings("agents")
						a.Settings.Business.ExpertTab = "agents"
						for _, ag := range a.businessAgents() {
							if ag.ID == s.AgentID {
								a.editBusinessAgent(ag)
								break
							}
						}
					}))

				})

			}, func() {
				ui.Show(live(func() bool { return s.TeamID != "" && s.TeamName != "" }), func() {

					a.accentBadge("团队：" + s.TeamName)

				})
			})
			if actorMeta, ok := a.workflowActorSessionMap()[s.RemoteID]; ok && actorMeta.RunID != "" {
				wfLabel := derived(func() string {
					wfLabel := "工作流"
					if actorMeta.RunName != "" {
						wfLabel = "工作流：" + actorMeta.RunName
					}
					return wfLabel
				})
				// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(style.Palette.Accent.Alpha(.28)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				flatButton("activity", wfLabel.Get).Style(style.FontSize(11), style.TextColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.1)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.28))).OnClick(tap(func() {
					a.openWorkflowWorkbench(actorMeta.RunID)
				}))
			}
			if s.ParentSessionID != "" {
				for _, parent := range a.Sessions {
					if parent.RemoteID == s.ParentSessionID {
						flatButton("", live(func() string { return "返回：" + parent.Title })).OnClick(tap(func() {
							a.openSessionSearchHit(sessionSearchHit{SessionID: parent.RemoteID, Title: parent.Title, Workspace: parent.Workspace})
						}))
						break
					}
				}
			}
			ui.Show(live(func() bool { return !(s.AgentID != "" && strings.HasPrefix(s.Project, "agent-")) }), func() {

				ui.Row().Style(style.MaxWidth(160), style.MinWidth(0), style.Gap(5), style.Align(style.Center), style.TextColor(style.Palette.TextMuted)).Children(func() {
					icon("folder")
					ui.Text(live(func() string { return s.Project })).Style(style.FontSize(11), style.SingleLine(true), style.MinWidth(0)).Tooltip(live(func() string { return s.Workspace }))
				})

			})
		})
		ui.Show(live(func() bool { return phoneClient && a.livePermission() == "完全权限" }), func() {

			ui.Text("完全权限").Style(style.FontSize(11), style.TextColor(style.Palette.Warning))

		})
		ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
			// Without a host the run state is unknown; say so instead of 「就绪」.
			ui.Text("●").Style(style.FontSize(9), style.TextColor(live(func() style.Color {
				if !l.Connected {
					return style.Palette.TextMuted
				}
				return style.Palette.Accent
			})))
			ui.Text(live(func() string {
				if !l.Connected {
					return a.connectionLabel()
				}
				if a.needsConversationSetup(s) {
					return a.tr("待选择助手")
				}
				if s.ExternalAgent != "" && !s.Sending && !s.Pending && !s.Running {
					if s.Run == nil || str(s.Run.Inputs["external_agent"]) != s.ExternalAgent {
						return a.tr("待首次发送")
					}
					if s.Run.State == "completed" && s.Run.AssistantEntry != "" {
						return a.tr("已回复")
					}
				}
				return a.tr(s.statusText())
			})).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		})
		ui.Show(live(func() bool { return a.runningBackgroundTasks(s) > 0 }), func() {
			flatButton("terminal", live(func() string { return fmt.Sprintf("后台 %d", a.runningBackgroundTasks(s)) })).Label("后台任务").Tooltip("本会话有后台命令正在运行").Style(style.FontSize(11)).OnClick(tap(func() { a.openResource("background") }))
		})
		if phoneClient && size.Peek().Width > size.Peek().Height {
			a.phoneStewardButton()
		}
		more := iconButton("menu", "会话操作").OnClick(tap(func() { a.toggleMenu(&a.MoreMenu) }))
		a.menuPanel(more, &a.MoreMenu, func(panel ui.Element) {
			menuOption("", "重命名会话", false).Disabled(live(func() bool { return s.RemoteID == "" })).OnClick(tap(func() { a.renameNativeSession(s) }))
			menuOption("file", "生成交接单 (/handoff)", false).Disabled(live(func() bool { return s.RemoteID == "" || s.Running })).OnClick(tap(func() {
				a.MoreMenu = false
				s.Draft = "/handoff"
				a.submitLive()
			}))
			menuOption("external-link", "接力到其他主机…", false).OnClick(tap(func() { a.openHandoffModal("") }))
			if len(s.AutoApprove) > 0 {
				menuOption("shield", "撤销本会话的自动批准", false).OnClick(tap(func() { s.AutoApprove = nil; a.MoreMenu = false; a.Live.Notice = "已撤销本会话的自动批准" }))
			}
			label := "置顶会话"
			if s.Pinned {
				label = "取消置顶"
			}
			menuOption("pin", label, false).Disabled(live(func() bool { return s.RemoteID == "" })).OnClick(tap(func() { a.patchLiveSession(map[string]any{"pinned": !s.Pinned}) }))
			label = "归档会话"
			if s.Archived {
				label = "恢复会话"
			}
			menuOption("archive", label, false).Disabled(live(func() bool { return s.RemoteID == "" || s.Running })).OnClick(tap(func() { a.patchLiveSession(map[string]any{"archived": !s.Archived}) }))
			menuOption("copy", "复制会话文本", false).OnClick(tap(func() {
				c.WriteClipboard(copyNativeConversation(s))
				a.MoreMenu = false
			}))
			menuCaption("显示密度")
			for _, choice := range []struct{ id, label string }{{"summary", "简洁"}, {"normal", "标准"}, {"verbose", "详细"}} {
				menuOption("", choice.label, live(func() bool { return s.Density == choice.id || s.Density == "" && choice.id == "normal" })).OnClick(tap(func() { s.Density = choice.id; a.MoreMenu = false }))
			}
			menuOption("search", "搜索当前会话", false).OnClick(tap(func() { s.FindOpen = true; s.FindFocus = true; a.MoreMenu = false }))
			menuOption("activity", "检查上下文", false).Disabled(live(func() bool { return s.RemoteID == "" })).OnClick(tap(func() { a.openResource("context"); a.MoreMenu = false }))
			menuOption("", "删除会话", false).Disabled(live(func() bool { return s.RemoteID == "" || s.Running || s.Pending })).OnClick(tap(func() {
				id := s.RemoteID
				l.Confirm = &nativeConfirmation{"删除会话？", s.Title + "；这会永久删除当前主机上的会话记录。", func() {
					a.operation("delete-session", "DELETE", sessionPath(id), nil, func(any) { a.refreshLiveSessions("") })
				}}
				a.MoreMenu = false
			}))
		})
	})
}
func (a *preview) liveComposer() {
	c := ui.Current()
	s := a.current()
	l := a.Live
	sizeWindow := c.Size()
	compactPhone := phoneClient && sizeWindow.Peek().Width > sizeWindow.Peek().Height
	ui.Column().Style(style.Padding(8, 20, 14, 20)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(776), style.MinWidth(0), style.Margin(0, style.AutoMargin), style.Gap(9)).Children(func() {
			a.webContextChip(s)
			ui.Show(live(func() bool { return len(s.Confirmations) > 0 }), func() {

				a.liveApproval(s)

			})
			ui.Show(live(func() bool { return len(s.Queue.Items) > 0 }), func() {

				ui.Column().Style(style.Gap(6), style.Padding(10), style.Background(style.Palette.Surface), style.Radius(8)).Children(func() {
					ui.Row().Children(func() {
						label := "当前任务结束后执行"
						if s.Queue.Paused {
							label = "待发队列已暂停"
						}
						a.note(live(func() string { return fmt.Sprintf(label+" · %d", len(s.Queue.Items)) }))
						ui.Spacer()
						label, act := "暂停队列", "pause"
						if s.Queue.Paused {
							label, act = "继续队列", "resume"
						}
						a.action(label).Disabled(live(func() bool { return l.Loading["queue/"+s.RemoteID] })).OnClick(tap(func() { a.queueAction(s, act, "", "") }))
					})
					if err := l.ResourceErrors["queue/"+s.RemoteID]; err != "" {
						ui.Text(err).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
					}
					ui.For(indexedItems(live(func() []queueItem { return s.Queue.Items })), func(entry indexed[queueItem]) int { return entry.Index }, func(entry indexed[queueItem]) {
						index, item := entry.Index, entry.Item

						ui.Row().Key(item.ID).Style(style.Gap(6)).Children(func() {
							ui.Text(fmt.Sprint(index+1)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							ui.Show(live(func() bool { return !(l.EditQueueOwner == s && l.EditQueueID == item.ID) }), func() {
								ui.Text(live(func() string { return item.Prompt })).Tooltip(live(func() string { return item.Prompt })).Style(style.FontSize(12), style.MaxLines(2), style.Grow(1), style.MinWidth(0))
								if count := len(list(item.Inputs["attachments"])) + len(list(item.Inputs["files"])); count > 0 {
									a.note(fmt.Sprintf("%d 个上下文", count))
								}
								a.action("编辑").Disabled(live(func() bool { return l.Loading["queue/"+s.RemoteID] })).OnClick(tap(func() { l.EditQueueID = item.ID; l.QueueDraft = item.Prompt; l.EditQueueOwner = s }))
								a.action("立即发送").Disabled(live(func() bool { return l.Loading["queue/"+s.RemoteID] })).OnClick(tap(func() { a.queueAction(s, "send_now", item.ID, "") }))
								iconButton("x", "移出队列").Disabled(live(func() bool { return l.Loading["queue/"+s.RemoteID] })).OnClick(tap(func() { a.queueAction(s, "remove", item.ID, "") }))
							}, func() {

								id := derived(func() string { return item.ID })
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
									textArea(&l.QueueDraft).Lines(2, 5).Label("编辑待发消息").AutoFocus().Disabled(live(func() bool { return l.Loading["queue/"+s.RemoteID] }))
									ui.Row().Style(style.Gap(6)).Children(func() {
										a.primary("保存待发消息").Disabled(live(func() bool { return strings.TrimSpace(l.QueueDraft) == "" || l.Loading["queue/"+s.RemoteID] })).OnClick(tap(func() {
											a.queueAction(s, "edit", id.Get(), l.QueueDraft, func() {
												if l.EditQueueOwner == s && l.EditQueueID == id.Get() {
													l.EditQueueID = ""
													l.EditQueueOwner = nil
												}
											})
										}))
										a.action("取消编辑待发消息").Disabled(live(func() bool { return l.Loading["queue/"+s.RemoteID] })).OnClick(tap(func() { l.EditQueueID = ""; l.EditQueueOwner = nil }))
									})
								})
								return

							})
						})

					})
				})

			})
			ui.Show(live(func() bool { return l.PendingVoice != nil }), func() {

				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Text("录音未转写").Style(style.FontSize(12), style.TextColor(style.Palette.Warning), style.Grow(1))
					a.action("重试转写").Disabled(live(func() bool { return !l.Connected || l.Config.ActiveHost != l.PendingVoice.Host || l.Loading["voice"] })).OnClick(tap(a.retryVoice))
					a.action("放弃录音").Disabled(live(func() bool { return l.Loading["voice"] })).OnClick(tap(a.discardPendingVoice))
				})

			})
			ui.Show(live(func() bool { return l.Loading["compact"] || l.Loading["compact/"+s.RemoteID] }), func() {

				ui.Row().Style(style.Gap(10), style.Width(style.Fill), style.Align(style.Center), style.Margin(2, 0)).Children(func() {
					ui.Divider().Style(style.Grow(1))
					ui.Text("正在压缩上下文").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					ui.Divider().Style(style.Grow(1))
				})

			})
			// TODO(mygo 1.0): .Border(style.Palette.Accent.Alpha(.32)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			box := ui.Column().Label("输入面板").Style(style.Padding(13, 14, 10, 14), style.Gap(6), style.Radius(12), style.Background(live(func() style.Color { return a.composerSurface() })), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.24)))
			box.Children(func() {
				ui.Show(live(func() bool { return s.SelectedExpertID != "" }), func() {

					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Text(live(func() string {
							if s.SelectedTeam {
								return "另开专家团对话 · " + s.SelectedExpertName
							}
							return "另开专家对话 · " + s.SelectedExpertName
						})).Style(style.FontSize(12), style.TextColor(style.Palette.Accent))
						iconButton("x", "移除专家").Style(style.Width(22), style.Height(22)).OnClick(tap(func() { s.clearRecipient() }))
					})

				})
				a.inputReferences(s)
				a.attachmentChips(s)
				renderInput := func() {
					minLines, maxLines := 2, 6
					if phoneClient {
						minLines, maxLines = 1, 3
					}
					placeholder := "描述你想完成的事…"
					if !phoneClient {
						placeholder = "描述你想完成的事…  / 技能和命令 · @ 专家或专家团 · # 文件"
					}
					input := textAreaBase(&s.Draft).Lines(minLines, maxLines).Placeholder(live(func() string {
						if s.ExternalAgent != "" {
							return a.tr("输入文字或粘贴内容…")
						}
						return a.tr(placeholder)
					}))
					input.Key(fmt.Sprintf("draft-%d", s.ID)).Ref(&a.Composer).Style(style.FontSize(14), style.LineHeight(1.75), style.MinWidth(0), style.Grow(1)).Label("消息输入").Disabled(live(func() bool { return s.Archived }))
					clipboard := c.Clipboard()
					input.OnPaste(tapB1(func(string) bool { return a.pasteAttachments(clipboard, s) }))
					updateDraft := func() {
						if s.composerHistoryActive && s.Draft != s.composerHistoryValue {
							s.clearComposerHistory()
						}
						l.CommandIndex = 0
						l.CommandJump = true
						s.ShowAllExperts = false
						s.MentionIndex = 0
						s.MentionJump = true
						if _, fileQuery := mentionQuery(s.Draft); fileQuery && s.ExternalAgent == "" && s.RemoteID == "" && s.Workspace != "" && l.Connected && !l.Loading["create-session"] {
							// File search is scoped to a server session. Bind the draft without
							// sending it so a new conversation can use # immediately too.
							a.createBoundSession("", s.Workspace, s.Application, s.AgentID)
						}
						if s.ExternalAgent == "" && strings.HasPrefix(s.Draft, "/") && !strings.ContainsAny(s.Draft, " \n") && !a.SlashMenu {
							a.refreshComposerSkills(s)
						}
						a.SlashMenu = strings.HasPrefix(s.Draft, "/") && !strings.ContainsAny(s.Draft, " \n")
					}
					input.OnChange(tap(func() {
						if !input.Composing() {
							updateDraft()
						}
					}))
					ui.Watch(input.Composing, func(composing, previous bool) {
						if previous && !composing {
							updateDraft()
							touch()
						}
					})
					input.OnTextKey(tapB1(func(ev ui.TextKey) bool {
						if input.Composing() || a.current() != s || s.Archived {
							return false
						}
						s.Draft = ev.Text()
						// Moving the caret leaves history browsing so subsequent vertical
						// arrows work normally while editing the recalled message.
						if s.composerHistoryActive && (ev.Key == ui.KeyLeft || ev.Key == ui.KeyRight || ev.Key == ui.KeyHome || ev.Key == ui.KeyEnd) {
							s.clearComposerHistory()
						}
						if _, mention := expertQuery(s.Draft); mention && s.ExternalAgent == "" && s.MentionDismissed != s.Draft {
							matches := a.atMentionMatches(s)
							if ev.Key == ui.KeyEscape {
								s.MentionDismissed = s.Draft
								return true
							}
							if len(matches) > 0 {
								if ev.Key == ui.KeyUp || ev.Key == ui.KeyDown {
									step := 1
									if ev.Key == ui.KeyUp {
										step = -1
									}
									s.MentionIndex = (s.MentionIndex + step + len(matches)) % len(matches)
									s.MentionJump = true
									return true
								}
								if ev.Key == ui.KeyTab || ev.Key == ui.KeyEnter && ev.Mods&ui.Shift == 0 {
									a.completeExpert(s)
									ev.SetText(s.Draft)
									return true
								}
							}
						}
						if _, mention := mentionQuery(s.Draft); mention && s.ExternalAgent == "" && s.MentionDismissed != s.Draft {
							matches := a.mentionMatches(s)
							if ev.Key == ui.KeyEscape {
								s.MentionDismissed = s.Draft
								return true
							}
							if len(matches) > 0 {
								if ev.Key == ui.KeyUp || ev.Key == ui.KeyDown {
									step := 1
									if ev.Key == ui.KeyUp {
										step = -1
									}
									s.MentionIndex = (s.MentionIndex + step + len(matches)) % len(matches)
									s.MentionJump = true
									return true
								}
								if ev.Key == ui.KeyTab || ev.Key == ui.KeyEnter && ev.Mods&ui.Shift == 0 {
									a.completeMention(s)
									ev.SetText(s.Draft)
									return true
								}
							}
						}
						if a.SlashMenu && (ev.Key == ui.KeyDown || ev.Key == ui.KeyUp) {
							l.CommandJump = true
							count := len(a.commandMatches(s.Draft))
							if count > 0 {
								if ev.Key == ui.KeyDown {
									l.CommandIndex = (l.CommandIndex + 1) % count
								} else {
									l.CommandIndex = (l.CommandIndex + count - 1) % count
								}
							}
							return true
						}
						if a.SlashMenu && (ev.Key == ui.KeyTab || ev.Key == ui.KeyEnter && ev.Mods&ui.Shift == 0) {
							a.completeLiveCommand()
							ev.SetText(s.Draft)
							return true
						}
						if !phoneClient && ev.Mods == 0 && (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown) {
							if text, ok := s.navigateComposerHistory(ev.Key == ui.KeyUp, ev.Text()); ok {
								ev.SetText(text)
								return true
							}
						}
						if !phoneClient && ev.Key == ui.KeyEnter && ev.Mods&ui.Shift == 0 {
							s.clearComposerHistory()
							a.submit()
							ev.SetText(s.Draft)
							return true
						}
						return false
					}))
				}
				ui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center)).Children(func() {
					if phoneClient {
						insets := c.SafeArea()
						if compactPhone && insets.Peek().Bottom > 80 {
							a.phoneStewardButton()
						}
						iconButton("plus", "更多输入工具").OnClick(tap(func() { a.PhoneTools = !a.PhoneTools }))
					}
					renderInput()
					if phoneClient {
						a.voiceControls(s)
						ui.Show(live(func() bool { return s.Running }), func() {

							iconButton("stop", "停止任务").OnClick(tap(a.stop))

						})
						a.composerSend(s)
					}
				})
				ui.Show(live(func() bool { return phoneClient && !l.Connected }), func() {

					ui.Text("主机未连接，草稿已保留；连接恢复后可发送").Style(style.FontSize(12), style.TextColor(style.Palette.Warning)).Role(ui.RoleStatus)

				}, func() {
					ui.Show(live(func() bool { return phoneClient && s.Sending }), func() {

						ui.Text("正在发送…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)).Role(ui.RoleStatus)

					})
				})
				compact := live(func() bool {
					if phoneClient {
						return false
					}
					width, _, _ := a.desktopWidths(sizeWindow.Get().Width)
					if s.ExternalAgent != "" {
						return width < 425 || l.Voice != nil
					}
					return width < 515 || width < 575 && s.Running || l.Voice != nil
				})
				ui.Show(compact, func() {
					ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() { a.composerOptions(s, true) })
				})
				tools := ui.Row().Style(style.Gap(3), style.Align(style.Center), style.Wrap(phoneClient)).Style(style.When(live(func() bool { return (phoneClient && !a.PhoneTools) }), style.Height(0), style.Overflow(style.Clip)))

				tools.Children(func() {
					a.composerActions(s)
					ui.Show(live(func() bool { return !compact() }), func() { a.composerOptions(s, false) })
					if !phoneClient {
						ui.Spacer()
						a.voiceControls(s)
					}
					ui.Show(live(func() bool { return s.Running && !phoneClient }), func() {

						iconButton("stop", "停止任务").Style(style.Width(34), style.Height(34)).Style(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)).OnClick(tap(a.stop))

					})
					if !phoneClient {
						a.composerSend(s)
					}
				})
			})
			box.OnDrop(tap2(func(value fileReference, _ ui.Point) { a.addFileReference(s, value) }))
			a.promptFileMentions(box, s)
			a.promptExpertMentions(box, s)
			box.OnFileDrop(tap1(func(paths []string) {
				if len(paths) > 0 {
					a.attachNativeFiles(s, paths)
				}
			}))
			a.menuPanel(box, &a.SlashMenu, func(panel ui.Element) {
				panel.Label("命令菜单").Style(style.Width(max(240, box.Bounds().W)))
				menuCaption("命令 · Tab 补全 · Esc 关闭")
				ui.ScrollView().Label("命令列表").Style(style.MaxHeight(300)).Children(func() {
					ui.For(indexedItems(live(func() []nativeCommand { return a.commandMatches(s.Draft) })), func(entry indexed[nativeCommand]) string { return entry.Item.Name }, func(entry indexed[nativeCommand]) {
						index, cmd := entry.Index, entry.Item
						row := menuOption("", cmd.Name+" · "+cmd.Description, live(func() bool { return l.CommandIndex == index })).OnClick(tap(func() { a.insertCommand(s, cmd.Name) }))
						ui.Watch(live(func() bool { return l.CommandJump && l.CommandIndex == index }), func(jump, _ bool) {
							if jump {
								row.ScrollIntoView(ui.ScrollIntoViewOptions{})
								l.CommandJump = false
								touch()
							}
						})
					})
				})
			}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !phoneClient {
				ui.Row().Style(style.Gap(10)).Children(func() {
					ui.Show(live(func() bool { return s.ExternalAgent != "" }), func() {
						a.text("仅发送文字").Style(style.FontSize(12), style.TextColor(style.Palette.Accent))
						a.text(live(func() string {
							if len(s.Messages) != 0 {
								return "首次交接最多包含最近 6 条消息的文字"
							}
							return "添加文件请切回普通模型"
						})).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MinWidth(0), style.MaxLines(2))
					}, func() {
						a.text(live(func() string {
							if width, _, _ := a.desktopWidths(sizeWindow.Get().Width); width < 450 {
								return "Enter 发送 · Shift+Enter 换行"
							}
							return "Enter 发送 · Shift+Enter 换行 · 空输入框 ↑↓ 历史"
						})).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MinWidth(0), style.SingleLine(true))
					})
					ui.Spacer()
					newSessionShortcut := derived(func() string {
						newSessionShortcut := a.shortcutLabel("新会话")
						if newSessionShortcut == "" {
							newSessionShortcut = "⌘ N"
						}
						return newSessionShortcut
					})
					ui.Text(live(func() string { return newSessionShortcut.Get() + " " + a.tr("新会话") })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Hidden(live(func() bool {
						width, _, _ := a.desktopWidths(sizeWindow.Get().Width)
						return width < 400 && s.ExternalAgent != ""
					}))
				})
			}
		})
	})
}

func (a *preview) composerSend(s *session) {
	l := a.Live
	size := float32(36)
	if phoneClient {
		size = 44
	}
	label := live(func() string {
		if s.Running || s.Pending {
			if s.ExternalAgent != "" {
				return a.tr("当前助手执行结束后可发送")
			}
			return a.tr("加入发送队列")
		}
		return a.tr("发送消息")
	})
	iconButton("send", label).Style(style.Width(size), style.Height(size), style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)).Disabled(live(func() bool {
		return !l.Connected || strings.TrimSpace(s.Draft) == "" || s.Sending || s.Archived || s.ExternalAgent != "" && (s.Pending || s.Running) ||
			l.Loading["model/"+s.RemoteID] || l.Loading["permission/"+s.RemoteID] || l.Loading["queue-add/"+s.RemoteID] || l.Loading["attachments/"+s.RemoteID] || l.Loading["voice"] || l.Voice != nil
	})).OnClick(tap(a.submit))
}

func (a *preview) composerOptions(s *session, compact bool) {
	l := a.Live
	permission := flatButton("shield", live(func() string { return a.tr(a.livePermission()) })).Disabled(live(func() bool { return s.Running || s.Pending || s.Sending || l.configBusy() })).Style(style.When(live(func() bool { return a.livePermission() == "完全权限" }), style.TextColor(style.Palette.Warning), style.Background(style.Palette.Warning.Alpha(.12)))).Tooltip(live(func() string {
		if s.ExternalAgent != "" {
			return "文件和命令权限由运行主机上的 " + externalAgentDisplayName(s.ExternalAgent) + " 管理"
		}
		if a.livePermission() == "完全权限" {
			return "完全权限：普通工具的修改与命令会自动批准"
		}
		return ""
	})).OnClick(tap(func() { a.toggleMenu(&a.PermissionMenu) }))
	a.menuPanel(permission, &a.PermissionMenu, func(panel ui.Element) {
		if s.ExternalAgent != "" {
			menuCaption(a.tr("外部 Agent 权限"))
			a.note(externalAgentDisplayName(s.ExternalAgent) + " 使用运行主机上的权限设置。")
			if s.ExternalAgent == "codex" || s.ExternalAgent == "claude" {
				a.note("收到命令或文件审批请求时，可在对话里允许一次或拒绝。")
			}
			a.note("写入文件后，请在文件变更中核对结果。")
			return
		}
		menuCaption("工具权限")
		ui.Column().FocusGroup(ui.Vertical).Style(style.Gap(2)).Children(func() {
			for _, mode := range []string{"每次询问", "完全权限"} {
				selected := derived(func() bool { return a.livePermission() == mode })
				option := menuOption("shield", a.tr(mode), selected.Get).Label("权限：" + mode).Disabled(live(func() bool { return l.Loading["permission/"+s.RemoteID] }))
				if selected.Peek() {
					autoFocus(option)
				}
				option.OnClick(tap(func() { a.switchLivePermission(mode) }))
				text := "有风险的操作执行前由你确认"
				if mode == "完全权限" {
					text = "自动批准普通工具的修改与命令"
				}
				a.text(text).Style(style.Padding(0, 8, 6, 8), style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			}
			a.note("只影响当前会话。MCP 独立批准规则及工作区访问限制仍然生效；服务重启后恢复启动配置。")
		})
	})
	// Context usage appears once the host reports it; an empty grey
	// 「上下文」 read as a disabled control.
	ui.Show(live(func() bool { return s.ExternalAgent == "" && len(s.Usage) > 0 }), func() {

		share := live(func() float64 {
			if window := number(s.Usage["context_window"]); window > 0 {
				return 100 * number(s.Usage["estimated_tokens"]) / window
			}
			return 0
		})
		usage := live(func() string {
			if number(s.Usage["context_window"]) > 0 {
				return fmt.Sprintf("%.0f%%", share())
			}
			return "上下文"
		})
		tip := live(func() string {
			window := number(s.Usage["context_window"])
			if window <= 0 {
				return "查看上下文占用"
			}
			text := fmt.Sprintf("上下文已用约 %.0f / %.0f tokens（%.1f%%）", number(s.Usage["estimated_tokens"]), window, share())
			if share() >= 80 {
				text += "；接近上限，可以用 /compact 压缩"
			}
			return text
		})
		usageButton := flatButton("activity", usage).Label("上下文占用").Tooltip(tip).OnClick(tap(func() { a.toggleMenu(&a.ContextMenu) })).Style(style.When(live(func() bool { return share() >= 80 }), style.TextColor(style.Palette.Warning)))

		a.menuPanel(usageButton, &a.ContextMenu, func(panel ui.Element) {
			panel.Style(style.Width(332), style.Padding(16))
			a.contextUsagePanel(s)
		})

	})
	name := derived(func() string {
		if s.ExternalAgent != "" {
			return externalAgentDisplayName(s.ExternalAgent)
		}
		name := s.Model
		if name == "" {
			name = a.tr("选择模型")
		}
		return name
	})
	glyph := "cpu"
	if compact {
		glyph = ""
	}
	displayName := live(func() string {
		full := name.Get()
		if i := strings.LastIndexByte(full, '/'); i >= 0 && i < len(full)-1 && (compact || len(full) > 20) {
			return full[i+1:]
		}
		return full
	})
	model := flatButton(glyph, displayName).Label(name.Get).Style(style.MaxWidth(180), style.MinWidth(60), style.Overflow(style.Clip)).Tooltip(name.Get).Disabled(live(func() bool {
		return l.Loading["model/"+s.RemoteID] || s.Running || s.Pending || s.Sending || l.configBusy()
	})).OnClick(tap(func() {
		a.toggleMenu(&a.ModelMenu)
		a.ModelSearch = ""
		l.ModelIndex = 0
		l.ModelJump = true
		a.refreshModels()
		if l.Data["external-agents"] == nil {
			a.resource("external-agents", "/external-agents")
		}
	}))
	a.liveModelPicker(model)
}

func (a *preview) composerActions(s *session) {
	l := a.Live
	local := live(func() bool { return s.ExternalAgent == "" })
	noAttachment := live(func() bool {
		return !l.Connected || s.Archived || s.Sending || l.Loading["create-session"] || l.Loading["attachments/"+s.RemoteID]
	})
	noNote := live(func() bool {
		return strings.TrimSpace(s.Draft) == "" || s.Sending || len(s.Attachments) > 0 || len(s.FileReferences) > 0 || l.Loading["capture-save"]
	})
	commandMenu := tap(func() { a.toggleMenu(&a.SlashMenu) })
	if phoneClient {
		ui.Show(local, func() {
			iconButton("plus", "添加附件").Disabled(noAttachment).OnClick(tap(a.pickAttachments))
		})
		iconButton("file", "先记下来").Disabled(noNote).OnClick(tap(func() { a.saveDraftToInbox(s) }))
		flatButton("", "/ 命令").Label("斜杠命令").OnClick(commandMenu)
		return
	}
	plus := iconButton("plus", a.tr("添加与工具")).OnClick(tap(func() { a.toggleMenu(&a.ComposerMenu) }))
	a.menuPanel(plus, &a.ComposerMenu, func(panel ui.Element) {
		panel.Style(style.Width(194))
		ui.Show(local, func() {
			menuOption("plus", a.tr("添加附件"), false).Disabled(noAttachment).OnClick(tap(func() {
				a.ComposerMenu = false
				a.pickAttachments()
			}))
			menuOption("globe", a.tr("网页调研"), false).Tooltip(a.tr("将问题带到 ChatGPT 网页版")).OnClick(tap(func() {
				a.ComposerMenu = false
				a.startWebChat(s.Workspace, chatHome, "", s.Draft)
			}))
		})
		menuOption("file", a.tr("先记下来"), false).Disabled(noNote).OnClick(tap(func() {
			a.ComposerMenu = false
			a.saveDraftToInbox(s)
		}))
		menuOption("", a.tr("/ 命令"), false).Label("斜杠命令").OnClick(commandMenu)
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8})
	ui.Show(local, func() {
		flatButton("", live(func() string { return a.tr("@ 专家") })).Label(a.tr("选择专家或专家团")).Tooltip(a.tr("另开专家或专家团对话")).Disabled(live(func() bool { return !l.Connected || s.Archived || s.Sending })).OnClick(tap(func() {
			a.SlashMenu = false
			s.ExpertPicker = true
			s.ExpertSearch = ""
			s.ShowAllExperts = false
			s.MentionIndex = 0
		}))
	})
}

func (a *preview) voiceControls(s *session) {
	l := a.Live
	ui.Show(live(func() bool { return l.Voice != nil }), func() {

		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Gap(2), style.Align(style.Center), style.Height(18)).Children(func() {
				for i := 0; i < 6; i++ {
					ui.Box().Style(style.Width(3), style.Height(live(func() float32 {
						if l.Voice == nil {
							return 4
						}
						return max(4, l.Voice.Levels()[i]*16)
					})), style.Radius(1.5), style.Background(style.Palette.Accent))
				}
			})
			ui.Text(live(func() string { return fmt.Sprintf("录音 %ds", int(time.Since(l.VoiceStarted).Seconds())) })).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
		})
		if phoneClient {
			flatButton("x", "取消").Label("取消录音").Style(style.Height(44)).OnClick(tap(a.cancelVoice))
			flatButton("stop", "转写").Label("结束录音并转写").Style(style.Height(44)).OnClick(tap(a.startVoice))
		} else {
			iconButton("x", "取消录音").OnClick(tap(a.cancelVoice))
			iconButton("stop", "结束录音并转写").OnClick(tap(a.startVoice))
		}

	}, func() {
		if phoneClient {
			iconButton("mic", "语音输入").Disabled(live(func() bool { return !l.Connected || s.Archived || l.Loading["voice"] || l.PendingVoice != nil })).OnClick(tap(a.startVoice))
		} else {
			iconButton("mic", "语音输入").Disabled(live(func() bool { return !l.Connected || s.Archived || l.Loading["voice"] || l.PendingVoice != nil })).OnClick(tap(a.startVoice))
		}
	})
}
func (a *preview) queueAction(s *session, action, id, text string, done ...func()) {
	if s == nil || a.Live.configBusy() {
		a.Live.Error = "正在应用连接配置，请稍后操作队列"
		return
	}
	a.operation("queue/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/queue", map[string]any{"action": action, "id": id, "prompt": text}, func(v any) {
		raw, _ := json.Marshal(v)
		var next messageQueue
		if json.Unmarshal(raw, &next) == nil && next.Revision >= s.Queue.Revision {
			s.Queue = next
		}
		if len(done) > 0 {
			done[0]()
		}
	})
}
func (a *preview) liveApproval(s *session) {
	l := a.Live
	type autoRequest struct {
		run, id  string
		eligible bool
	}
	ui.Watch(live(func() autoRequest {
		if len(s.Confirmations) == 0 {
			return autoRequest{}
		}
		item, run := s.Confirmations[0], s.runID()
		key, _ := approvalScope(item)
		alreadySent := s.confirmationAttempted && s.confirmationAttemptRun == run && s.confirmationAttemptID == item.ID
		return autoRequest{run, item.ID, key != "" && s.AutoApprove[key] && !l.Loading["confirm/"+s.RemoteID] && !alreadySent}
	}), func(request, _ autoRequest) {
		if request.eligible && a.autoApprove(s) {
			touch()
		}
	})
	type approvalKey struct{ run, id string }
	remountOn(live(func() approvalKey {
		if len(s.Confirmations) == 0 {
			return approvalKey{}
		}
		return approvalKey{s.runID(), s.Confirmations[0].ID}
	}), func() {
		if len(s.Confirmations) == 0 {
			return
		}
		id, run := s.Confirmations[0].ID, s.runID()
		value := derived(func() confirmation {
			if len(s.Confirmations) == 0 || s.runID() != run || s.Confirmations[0].ID != id {
				return confirmation{}
			}
			return s.Confirmations[0]
		})
		busy := live(func() bool { return l.Loading["confirm/"+s.RemoteID] })
		stillCurrent := func() bool {
			return a.current() == s && s.runID() == run && len(s.Confirmations) > 0 && s.Confirmations[0].ID == id && !busy()
		}
		card := ui.Column().Label("工具审批").Style(style.Padding(12, 14), style.Gap(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.4)), style.Radius(8))
		// A shortcut belongs to this card only, and never answers a question.
		card.OnKey(func(event ui.KeyEvent) bool {
			if event.Repeat || !stillCurrent() {
				return false
			}
			item := value.Peek()
			_, hasQuestions := object(item.Args)["questions"]
			if hasQuestions || item.ToolName == "ask_user_question" {
				return false
			}
			switch {
			case event.Mods == ui.Cmd && event.Key == ui.KeyEnter:
				a.confirmLive(true)
			case event.Mods == 0 && event.Key == ui.KeyEscape:
				a.confirmLive(false)
			default:
				return false
			}
			touch()
			return true
		})
		card.Children(func() {
			ui.Show(live(func() bool {
				item := value.Get()
				_, hasQuestions := object(item.Args)["questions"]
				return hasQuestions || item.ToolName == "ask_user_question"
			}), func() {
				a.text("需要你回答的问题").Style(style.FontWeight(style.Bold))
				a.questionFields(s, value.Peek())
			}, func() {
				item := value.Peek()
				args := object(item.Args)
				task, hasTask := args["任务"].(string)
				dir, hasDir := args["工作目录"].(string)
				// Only render the server's complete handoff payload this way.
				// New or unrecognized fields must stay visible for review.
				if (item.ToolName == "host_session_create" || item.ToolName == "host_session_send") && strings.HasPrefix(item.ToolCallID, "delegate_") && item.Description != "" && len(args) == 2 && hasTask && hasDir {
					ui.Text(item.Description).Label("审批原因").Style(style.FontWeight(style.Bold))
					ui.ScrollView().Style(style.MaxHeight(158)).Children(func() {
						ui.Column().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
							a.text("工作目录").Label("工作目录").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							if dir == "" {
								dir = a.tr("主机默认目录")
							}
							ui.Text(dir).Style(style.FontSize(13)).Selectable()
							a.text("将发送的任务").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							ui.Text(task).Style(style.FontSize(13), style.LineHeight(1.5)).Selectable()
						})
					})
				} else {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						a.text("工具需要你的批准").Style(style.FontWeight(style.Bold))
						ui.Text(live(func() string {
							name := value.Get().ToolName
							if id, ok := strings.CutPrefix(name, "external_"); ok {
								return externalAgentDisplayName(id)
							}
							return name
						})).Style(style.Font("monospace"), style.FontSize(11), style.Padding(1, 6), style.Radius(4), style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.TextMuted))
					})
					ui.Show(live(func() bool { return value.Get().Description != "" }), func() {
						ui.Text(live(func() string { return value.Get().Description })).Label("审批原因").Style(style.FontSize(13), style.LineHeight(1.6), style.When(live(func() bool { return value.Get().ToolName == "bash" }), style.TextColor(style.Palette.Warning)))
					})
					ui.Show(live(func() bool { return value.Get().Args != nil }), func() {
						if strings.HasPrefix(value.Peek().ToolName, "external_") {
							ui.ScrollView().Style(style.MaxHeight(152)).Children(func() {
								ui.Text(live(func() string { return externalApprovalText(value.Get().Args) })).Style(style.Font("monospace"), style.FontSize(12)).Selectable()
							})
						} else {
							ui.Text(live(func() string { return pretty(value.Get().Args) })).Style(style.Font("monospace"), style.FontSize(12), style.MaxLines(5))
						}
					})
					if !strings.HasPrefix(value.Peek().ToolName, "external_") {
						textInput(&s.RejectReason).Placeholder("拒绝原因（可选，会告诉模型）").Label("拒绝原因").Style(style.FontSize(12))
					}
				}
				ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
					a.primary("允许一次 ⌘↩").Label("允许一次").Tooltip("焦点在审批卡片内时可按 ⌘↩").Disabled(busy).OnClick(tap(func() {
						if stillCurrent() {
							a.confirmLive(true)
						}
					}))
					ui.Show(live(func() bool { key, _ := approvalScope(value.Get()); return key != "" }), func() {
						label := live(func() string { _, label := approvalScope(value.Get()); return label })
						a.action(label).Disabled(busy).OnClick(tap(func() {
							if stillCurrent() {
								key, _ := approvalScope(value.Get())
								if key != "" {
									a.allowForSession(key)
								}
							}
						}))
					})
					a.action("拒绝 Esc").Label("拒绝").Disabled(busy).OnClick(tap(func() {
						if stillCurrent() {
							a.confirmLive(false)
						}
					}))
				})
			})
		})
	})
}
func (a *preview) liveModals() {
	a.mcpEditor()
	a.marketLightbox()
	a.imageLightbox()
	l := a.Live
	ui.DialogFor(modalFor(&l.Confirm, func() bool { return true }), func(value *nativeConfirmation, panel ui.Element) {
		ui.Text(value.Title).Style(style.FontSize(18), style.FontWeight(style.Bold))
		a.note(value.Description)
		ui.Row().Style(style.Gap(10)).Children(func() {
			a.action("取消").OnClick(tap(func() { l.Confirm = nil }))
			a.primary("确认").OnClick(tap(func() {
				l.Confirm = nil
				if value.Action != nil {
					value.Action()
				}
			}))
		})
	})
	ui.Dialog(mirror(&l.Rename), func(panel ui.Element) {
		a.heading("重命名会话")
		field := textInput(&l.TitleInput).Placeholder("输入会话名称").OnSubmit(tap(a.saveRename))
		field.Label("会话名称").AutoFocus()
		ui.Row().Style(style.Gap(8)).Children(func() {
			a.action("取消").OnClick(tap(func() { l.Rename = false }))
			a.primary("保存").Disabled(live(func() bool { return strings.TrimSpace(l.TitleInput) == "" })).OnClick(tap(a.saveRename))
		})
	})
	a.workspacePathDialog()
	a.handoffModal()
}

type nativeCommand struct{ Name, Description string }

var nativeCommands = []nativeCommand{{"/help", "使用帮助"}, {"/new", "新建对话"}, {"/model", "切换模型"}, {"/sessions", "历史会话"}, {"/tools", "可用工具"}, {"/skills", "本项目技能"}, {"/workflow", "多角色动态工作流"}, {"/handoff", "生成交接文档，便于跨设备或新会话继续"}, {"/context", "检查上下文"}, {"/compact", "压缩上下文"}, {"/clear", "清空上下文（同一会话，不保留历史）"}, {"/stop", "停止任务"}, {"/mcp", "MCP 工具"}, {"/settings", "工作区设置"}}

func (a *preview) commandMatches(text string) []nativeCommand {
	commands := nativeCommands
	if a.current().ExternalAgent != "" {
		commands = []nativeCommand{{"/new", "新建对话"}, {"/export", "导出会话"}}
	}
	if !strings.HasPrefix(text, "/") {
		return commands
	}
	var found []nativeCommand
	for _, cmd := range commands {
		if strings.Contains(cmd.Name+cmd.Description, text) {
			found = append(found, cmd)
		}
	}
	if a.current().ExternalAgent != "" {
		return found
	}
	key := "composer-skills/" + a.current().RemoteID
	seen := map[string]bool{}
	for _, cmd := range nativeCommands {
		seen[strings.ToLower(cmd.Name)] = true
	}
	for _, raw := range list(object(a.Live.Data[key])["skills"]) {
		item := object(raw)
		if enabled, ok := item["enabled"]; ok && !boolean(enabled) {
			continue
		}
		if str(item["shadowed_by"]) != "" {
			continue
		}
		name := "/" + str(item["name"])
		if name == "/" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		if strings.Contains(strings.ToLower(name), strings.ToLower(text)) {
			found = append(found, nativeCommand{name, "技能 · " + str(item["description"])})
		}
	}
	return found
}

func (a *preview) refreshComposerSkills(s *session) {
	if !a.Live.Connected {
		return
	}
	key := "composer-skills/" + s.RemoteID
	if s.RemoteID == "" {
		endpoint := "/skills/local"
		if s.Workspace != "" {
			endpoint += "?workspace=" + url.QueryEscape(s.Workspace)
		}
		a.resource(key, endpoint)
		return
	}
	if s.Running || s.Pending {
		a.resource(key, sessionPath(s.RemoteID)+"/capabilities")
		return
	}
	a.operation("composer-refresh/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/skills/refresh", nil, func(any) {
		a.resource(key, sessionPath(s.RemoteID)+"/capabilities")
	})
}
func (a *preview) insertCommand(s *session, name string) {
	if strings.HasPrefix(s.Draft, "/") && !strings.ContainsAny(s.Draft, " \n") {
		s.Draft = ""
	}
	s.Draft = name + " " + s.Draft
	a.SlashMenu = false
	a.ReturnToComposer = true
}

func (a *preview) completeLiveCommand() {
	matches := a.commandMatches(a.current().Draft)
	if len(matches) > 0 {
		a.insertCommand(a.current(), matches[min(a.Live.CommandIndex, len(matches)-1)].Name)
		return
	}
	a.SlashMenu = false
	a.ReturnToComposer = true
}
func (a *preview) executeLiveCommand(text string) bool {
	parts := strings.SplitN(text, " ", 2)
	name := parts[0]
	args := ""
	if len(parts) > 1 {
		args = strings.TrimSpace(parts[1])
	}
	s := a.current()
	l := a.Live
	switch name {
	case "/settings":
		a.openSettings("general")
	case "/mcp":
		a.Settings.Workspace = s.Workspace
		a.Live.SavedMCPForm.Workspace = s.Workspace
		a.openSettings("mcp")
	case "/new":
		s.Draft = ""
		a.newSession()
	case "/sessions":
		a.Sidebar = !a.Sidebar
	case "/stop":
		a.cancelLive()
	case "/context":
		a.openResource("context")
	case "/tools":
		a.openResource("tools")
	case "/skills":
		a.openResource("skills")
	case "/model":
		if args != "" {
			a.switchLiveModel(args)
		} else {
			a.ModelMenu = true
		}
	case "/compact":
		a.operation("compact", "POST", sessionPath(s.RemoteID)+"/compact", map[string]any{"custom_instructions": args}, func(any) { a.loadSession(s) })
	case "/clear":
		a.clearNativeSessionContext(s)
	case "/help":
		l.Notice = "⌘N 新会话 · ⌘, 设置 · ⌘P 工作台 · /model 切换模型 · /compact 压缩上下文"
	default:
		original := s.Draft
		a.operation("command/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/command", map[string]any{"command": text}, func(v any) {
			m := object(v)
			if output := str(m["output"]); output != "" {
				s.Messages = append(s.Messages, &message{Text: output})
			}
			if id := str(m["session_id"]); id != "" {
				if a.current() == s {
					a.refreshLiveSessions(id)
				} else {
					a.refreshLiveSessions("")
				}
			}
			if boolean(m["should_query"]) {
				inputs := promptInputMap(s, s.Attachments)
				if selected := str(m["skill"]); selected != "" {
					inputs["skill"] = selected
				}
				a.sendLivePrompt(s, str(m["query_prompt"]), original, s.Attachments, inputs)
			} else if s.Draft == original {
				s.Draft = ""
			}
		})
		a.SlashMenu = false
		return true
	}
	if strings.TrimSpace(s.Draft) == text {
		s.Draft = ""
	}
	a.SlashMenu = false
	return true
}
