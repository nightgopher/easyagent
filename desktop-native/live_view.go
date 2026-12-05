package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *preview) liveNotices(c *ui.Context) {
	l := a.Live
	if l.Error == "" && l.Notice == "" {
		return
	}
	ui.Overlay(c, func() {
		ui.Row(c).Absolute().Top(48).Left(0).Right(0).Gap(12).Padding(7, 20).Background(c.Theme().Surface).BorderWidth(0, 0, 1, 0).BorderColor(c.Theme().Border).Children(func() {
			text := l.Notice
			color := c.Theme().Accent
			if l.Error != "" {
				text = l.Error
				color = c.Theme().Danger
			}
			ui.Text(c, text).FontSize(12).TextColor(color).Grow(1).MinWidth(0).Role(ui.RoleStatus)
			if l.Error == "" && l.Notice == a.tr(unconfiguredModelNotice) && !phoneClient {
				a.action(c, "配置模型").OnClick(func() { a.openSettings("models") })
			}
			if l.CredentialRepair {
				a.action(c, "重新填写访问令牌").OnClick(a.repairLiveCredential)
			}
			if !l.Connected {
				a.action(c, "重连").Disabled(l.Connecting).OnClick(a.connectLive)
			}
			iconButton(c, "x", "关闭提示").OnClick(func() { l.Error = ""; l.Notice = "" })
		})
	})
}
func (a *preview) liveChrome(c *ui.Context) {
	l := a.Live
	if phoneClient {
		a.phoneChrome(c)
		return
	}
	bar := c.TitleBar()
	viewportWidth, _ := c.Size()
	sidebarVisible := a.Sidebar && (!a.Workbench || viewportWidth >= 1100)
	ui.Row(c).Height(48).Padding(1, max(bar.Right, 14)+6, 0, max(bar.Left, 76)+6).Gap(10).AlignItems(ui.Center).DragWindow().BorderWidth(0, 0, 1, 0).BorderColor(c.Theme().Border).Children(func() {
		if !a.Settings.Open {
			iconButton(c, "panel", "切换会话侧栏").OnClick(func() {
				if a.Workbench && viewportWidth < 1100 {
					a.Workbench = false
					a.Sidebar = true
				} else {
					a.Sidebar = !a.Sidebar
				}
			})
		}
		ui.Text(c, "ea·").Label("品牌标记").Top(-3).FontSize(24).FontWeight(600).LineHeight(1).TextColor(c.Theme().Accent)
		ui.Text(c, "EasyAgent").Label("应用名称").Top(-1).FontSize(13).FontWeight(600).LineHeight(1)
		ui.Box(c).Label("标题栏分隔线").Height(18).Width(1).Background(c.Theme().Border).Margin(0, 4)
		host := ui.ButtonBase(c).Label(a.Settings.host().Name).Gap(8).Padding(6, 8).Radius(6).FontSize(12).TextColor(c.Theme().Text).MaxWidth(180).MinWidth(60).Disabled(l.Connecting).OnClick(func() { a.toggleMenu(&a.HostMenu) })
		if host.Hovered() {
			host.Background(c.Theme().SurfaceHover)
		}
		host.Children(func() {
			dot := c.Theme().TextMuted
			if l.Connected {
				dot = c.Theme().Accent
			}
			ui.Text(c, "●").FontSize(9).TextColor(dot)
			ui.Text(c, a.Settings.host().Name).SingleLine().MinWidth(0)
			ui.Icon(c, icons["chevron-down"]).FontSize(12)
		})
		popup := a.menuPanel(c, host, &a.HostMenu, func() {
			menuCaption(c, "运行主机")
			ui.Column(c).FocusGroup(ui.Vertical).Gap(2).Children(func() {
				for i, h := range l.Config.Hosts {
					selected := l.Config.ActiveHost == h.ID
					option := menuOption(c.Key(h.ID), "laptop", h.Name, selected)
					if selected {
						option.AutoFocus()
					}
					option.OnClick(func() { a.HostMenu = false; a.selectLiveHost(i) })
				}
				ui.Divider(c)
				menuOption(c, "settings", "管理运行主机", false).OnClick(func() { a.HostMenu = false; a.openSettings("connections") })
			})
		})
		if popup.Valid() {
			popup.Label("运行主机").Width(272)
		}
		caption := a.connectionLabel()
		if l.Connected {
			caption = "本地已连接"
			if !a.Settings.host().Local {
				caption = "远程已连接"
			}
		}
		ui.Text(c, caption).FontSize(11).TextColor(c.Theme().TextMuted)

		ui.Spacer(c)
		if !a.Settings.Open {
			iconButton(c, "terminal", "打开终端").OnClick(a.toggleTerminal)
			iconButton(c, "panel-right", "切换工作台").OnClick(func() {
				a.Workbench = !a.Workbench
				if a.Workbench {
					a.openResource("files")
				}
			})
			if !sidebarVisible {
				iconButton(c, "settings", "设置").OnClick(func() { a.openSettings("general") })
			}
		}
	})
}

// sidebarBucketThreshold is the number of unpinned sessions in a project from
// which they are grouped under date headings.
const sidebarBucketThreshold = 8

func (a *preview) liveSidebar(c *ui.Context) {
	l := a.Live
	sidebar := ui.Column(c).Background(c.Theme().Surface)
	if phoneClient {
		sidebar.FillWidth()
	} else {
		sidebar.Width(260)
	}
	sidebar.BorderWidth(0, 1, 0, 0).BorderColor(c.Theme().Border).Children(func() {
		ui.Column(c).Padding(14).Gap(12).Children(func() {
			flatButton(c, "user", "管家").Justify(ui.Start).Disabled(!l.Connected || l.Loading["steward"] || l.Loading["create-session"]).Tooltip("唯一的常驻对话：统筹目标、创建任务会话、跟踪结果").OnClick(a.openSteward)
			flatButton(c, "activity", "任务跟进").Justify(ui.Start).OnClick(func() {
				a.openWork()
				if phoneClient {
					a.Sidebar = false
				}
			})
			ui.Row(c).Gap(8).Children(func() {
				a.text(c, "对话").Bold()
				ui.Spacer(c)
				iconButton(c, "refresh", "刷新会话").OnClick(func() { a.refreshLiveSessions("") })
			})
			ui.Row(c).Gap(6).Children(func() {
				group := ui.Row(c).Grow(1).Gap(0).AlignItems(ui.Stretch)
				group.Children(func() {
					tip := "在当前会话所在的项目里新建"
					if a.current().AgentID == desktopStewardID {
						tip = "管家使用同一个会话；选择其他项目或模式可新建会话"
					}
					flatButton(c, "plus", "新建会话").Tooltip(a.tr(tip)).Grow(1).Height(36).Radius(6, 0, 0, 6).Padding(8, 10).TextColor(c.Theme().Accent).Background(c.Theme().Accent.Alpha(.07)).Border(1, c.Theme().Accent.Alpha(.28)).Disabled(!l.Connected || l.configBusy() || l.Loading["create-session"]).OnClick(a.newSession)
					flatButton(c, "chevron-down", "").Label("选择模式").Tooltip("选择模式").Width(26).Height(36).Padding(8, 6).Radius(0, 6, 6, 0).BorderWidth(1, 1, 1, 0).BorderColor(c.Theme().Border).Background(c.Theme().Surface).Disabled(!l.Connected || l.configBusy() || l.Loading["create-session"]).OnClick(func() {
						a.toggleMenu(&a.NewMenu)
						if a.NewMenu {
							a.resource("business-agents", "/agents")
						}
					})
				})
				popup := a.menuPanel(c, group, &a.NewMenu, func() {
					for _, item := range []struct{ Name, Icon, Application string }{{"编程", "cpu", ""}} {
						menuOption(c, item.Icon, item.Name, false).OnClick(func() { a.NewMenu = false; a.createLiveSessionIn("", a.current().Workspace, item.Application) })
					}
					ui.Divider(c)
					ui.Scroll(c).MaxHeight(240).MinHeight(0).Children(func() {
						for _, role := range a.businessAgents() {
							if role.ID == desktopStewardID {
								continue // 管家走侧栏专属入口，永不新建副本
							}
							if !role.Disabled {
								menuOption(c.Key(role.ID), "user", role.Name, false).OnClick(func() { a.NewMenu = false; a.startBusinessSession(role.ID) })
							}
						}
					})
					menuOption(c, "settings", "管理业务 Agent", false).OnClick(func() { a.openSettings("agents") })
				})
				if popup.Valid() {
					popup.Width(group.Bounds().W)
				}
				iconButton(c, "folder", "选择项目目录").Bind(&l.FolderButton).Disabled(!l.Connected || l.configBusy() || l.Loading["create-session"] || l.Loading["folder-picker"]).OnClick(a.openWorkspacePicker)
			})
			ui.Row(c).Height(32).Gap(7).Padding(0, 9).Background(searchSurface(c)).Border(1, c.Theme().Border).Radius(6).AlignItems(ui.Center).Children(func() {
				icon(c, "search")
				input := ui.TextInputBase(c, &a.Search).Label("搜索会话").Placeholder("搜索会话内容…").FontSize(12).Grow(1).MinWidth(0)
				if l.SessionSearch.Focus {
					input.AutoFocus()
					l.SessionSearch.Focus = false
				}
				l.SessionSearch.Composing = input.Composing()
				if input.Changed() && !input.Composing() {
					a.queueSessionSearch()
				}
				if input.Submitted() {
					a.queueSessionSearch()
					a.searchSessionPage(0)
				}
				if a.Search != "" {
					iconButton(c, "x", "清除会话搜索").Size(22, 24).OnClick(func() { a.Search = ""; a.queueSessionSearch() })
				}
			})
			if strings.TrimSpace(a.Search) != "" {
				a.sessionSearchControls(c)
				return
			}
			ui.Row(c).Gap(14).Children(func() {
				flatButton(c, "", "最近").TextColor(func() ui.Color {
					if !a.Archived {
						return c.Theme().Accent
					}
					return c.Theme().TextMuted
				}()).OnClick(func() { a.Archived = false })
				flatButton(c, "", "已归档").TextColor(func() ui.Color {
					if a.Archived {
						return c.Theme().Accent
					}
					return c.Theme().TextMuted
				}()).OnClick(func() { a.Archived = true })
			})
			if len(l.HiddenProjects) > 0 {
				label := "显示已移除项目"
				if l.ShowHiddenProjects {
					label = "隐藏已移除项目"
				}
				flatButton(c, "", label).OnClick(func() { l.ShowHiddenProjects = !l.ShowHiddenProjects })
			}
		})
		ui.Scroll(c).Grow(1).MinHeight(0).Padding(0, 10).Children(func() {
			if strings.TrimSpace(a.Search) != "" {
				a.sessionSearchResults(c)
				return
			}
			groups := []string{}
			byGroup := map[string][]*session{}
			emptyByGroup := map[string]bool{}
			workflowActors := a.workflowActorSessionMap()
			hiddenWorkflow := 0
			activeSession := a.current()
			for _, s := range a.Sessions {
				if s.Archived != a.Archived {
					continue
				}
				if _, isActor := workflowActors[s.RemoteID]; isActor && s != activeSession && !l.ShowWorkflowSessions {
					hiddenWorkflow++
					continue
				}
				group := s.Workspace
				if group != "" && l.HiddenProjects[l.Config.ActiveHost+"\x00"+group] && !l.ShowHiddenProjects {
					continue
				}
				emptyWorkspaceGroup := false
				if group == "" {
					// 空 workspace 的会话按当前主机归组；标题用主机名而不是
					// 「此 Mac/此电脑」文案——远程主机上它读起来指向错误设备。
					emptyWorkspaceGroup = true
					group = localHostName()
					if index := a.Settings.Host; index >= 0 && index < len(l.Config.Hosts) {
						if name := l.Config.Hosts[index].Name; name != "" {
							group = name
						}
					}
				}
				if _, ok := byGroup[group]; !ok {
					groups = append(groups, group)
				}
				emptyByGroup[group] = emptyWorkspaceGroup
				byGroup[group] = append(byGroup[group], s)
			}
			for _, group := range groups {
				groupKey := l.Config.ActiveHost + "/" + group
				collapsed := l.CollapsedProjects[groupKey]
				ui.Row(c.Key(groupKey)).MinWidth(0).Children(func() {
					ui.ButtonBase(c).Grow(1).MinWidth(0).Label("折叠项目："+filepath.Base(group)).Gap(6).Padding(10, 7, 6, 7).Justify(ui.Start).OnClick(func() { l.CollapsedProjects[groupKey] = !l.CollapsedProjects[groupKey] }).Children(func() {
						if collapsed {
							icon(c, "chevron-right")
						} else {
							icon(c, "chevron-down")
						}
						icon(c, "folder")
						title := filepath.Base(group)
						ui.Text(c, title).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0).MaxLines(1)
						// A count of one says nothing; keep it when collapsed or useful.
						if n := len(byGroup[group]); n > 1 || collapsed {
							ui.Text(c, fmt.Sprint(n)).FontSize(11).Padding(1, 5).Radius(8).Background(c.Theme().SurfaceHover).TextColor(c.Theme().TextMuted)
						}
					})
					if !emptyByGroup[group] {
						iconButton(c, "plus", "在项目中新建对话："+filepath.Base(group)).Tooltip("在 "+filepath.Base(group)+" 中新建会话").Size(24, 28).Disabled(!l.Connected || l.Loading["create-session"]).OnClick(func() { a.createLiveSessionIn("", group, a.current().Application) })
						key := l.Config.ActiveHost + "\x00" + group
						if l.HiddenProjects[key] {
							iconButton(c, "plus", "恢复项目："+filepath.Base(group)).Size(24, 28).OnClick(func() { a.setProjectHidden(key, false) })
						} else {
							iconButton(c, "x", "移除项目："+filepath.Base(group)).Size(24, 28).OnClick(func() {
								l.Confirm = &nativeConfirmation{"移除项目？", "项目将从侧边栏隐藏；文件与会话都会保留。可通过显示已移除项目恢复。", func() { a.setProjectHidden(key, true) }}
							})
						}
					}
				})
				if collapsed {
					continue
				}
				var stewardSession *session
				var pinned []*session
				buckets := [3][]*session{}
				for _, s := range byGroup[group] {
					if s.AgentID == desktopStewardID && !s.Archived {
						stewardSession = s
						continue
					}
					if s.Pinned {
						pinned = append(pinned, s)
						continue
					}
					buckets[sessionBucket(s.UpdatedAt)] = append(buckets[sessionBucket(s.UpdatedAt)], s)
				}
				// 管家会话是唯一常驻入口，固定显示在分组最上方。
				if stewardSession != nil {
					a.sessionRow(c, stewardSession)
				}
				for _, s := range pinned {
					a.sessionRow(c, s)
				}
				// Date headings only help once a project has many sessions; below
				// that they add a level and a count above every row.
				if unpinned := len(byGroup[group]) - len(pinned); unpinned < sidebarBucketThreshold {
					for _, list := range buckets {
						for _, s := range list {
							a.sessionRow(c, s)
						}
					}
					continue
				}
				first := -1
				for i, list := range buckets {
					if len(list) > 0 {
						first = i
						break
					}
				}
				for i, label := range sidebarBucketLabels {
					list := buckets[i]
					if len(list) == 0 {
						continue
					}
					bucketKey := groupKey + "/bucket/" + label
					open := i == first
					if state, ok := l.CollapsedBuckets[bucketKey]; ok {
						open = state
					}
					ui.ButtonBase(c.Key(bucketKey)).Label("折叠时间分组："+label).FillWidth().Height(28).Justify(ui.Start).Gap(6).Padding(4, 8, 4, 20).Radius(4).OnClick(func() { l.CollapsedBuckets[bucketKey] = !open }).Children(func() {
						if open {
							icon(c, "chevron-down")
						} else {
							icon(c, "chevron-right")
						}
						ui.Text(c, label).FontSize(11).TextColor(c.Theme().TextMuted)
						ui.Text(c, fmt.Sprint(len(list))).FontSize(10).Padding(1, 5).Radius(8).Background(c.Theme().SurfaceHover).TextColor(c.Theme().TextMuted)
					})
					if !open {
						continue
					}
					for _, s := range list {
						a.sessionRow(c, s)
					}
				}
			}
			if len(groups) == 0 {
				a.note(c, "没有匹配的会话")
			}
			if hiddenWorkflow > 0 || l.ShowWorkflowSessions {
				label := fmt.Sprintf("已折叠 %d 个工作流角色会话", hiddenWorkflow)
				if l.ShowWorkflowSessions {
					label = "隐藏工作流角色会话"
				}
				ui.Row(c).Padding(8, 4, 4, 4).Children(func() {
					flatButton(c, "activity", label).FontSize(11).TextColor(c.Theme().TextMuted).OnClick(func() {
						l.ShowWorkflowSessions = !l.ShowWorkflowSessions
					})
				})
			}
		})
		ui.Column(c).Padding(12).Gap(6).BorderWidth(1, 0, 0, 0).BorderColor(c.Theme().Border).Children(func() {
			ui.Row(c).Gap(10).Children(func() {
				flatButton(c, "settings", "设置").Justify(ui.Start).OnClick(func() { a.openSettings("general") })
				flatButton(c, "chat", "飞书").OnClick(func() { a.openSettings("feishu") })
			})

		})
	})
}
func (a *preview) liveToolbar(c *ui.Context) {
	s := a.current()
	l := a.Live
	ui.Row(c).Height(52).Padding(0, 20).Gap(10).AlignItems(ui.Center).Children(func() {
		width, height := c.Size()
		if phoneClient && width > height {
			iconButton(c, "panel", "会话列表").OnClick(func() { a.Sidebar = true; a.Workbench = false })
		}
		ui.Row(c).Grow(1).MinWidth(0).Gap(14).AlignItems(ui.Center).Children(func() {
			ui.Text(c, s.Title).FontSize(14).FontWeight(500).MinWidth(0).SingleLine()
			if s.AgentID != "" {
				agentName := a.businessAgentName(s.AgentID)
				if agentName != "" {
					pillIcon := "user"
					if s.AgentID == desktopStewardID {
						pillIcon = "sparkle"
					}
					flatButton(c, pillIcon, agentName).Label("当前专家："+agentName).Tooltip("点击编辑「"+agentName+"」的知识来源、工具与说明").FontSize(11).TextColor(c.Theme().Accent).Background(c.Theme().Accent.Alpha(.12)).Border(1, c.Theme().Accent.Alpha(.30)).OnClick(func() {
						a.openSettings("agents")
						a.Settings.Business.ExpertTab = "agents"
						for _, ag := range a.businessAgents() {
							if ag.ID == s.AgentID {
								a.editBusinessAgent(ag)
								break
							}
						}
					})
				}
			} else if s.TeamID != "" && s.TeamName != "" {
				a.accentBadge(c, "团队："+s.TeamName)
			}
			if actorMeta, ok := a.workflowActorSessionMap()[s.RemoteID]; ok && actorMeta.RunID != "" {
				wfLabel := "工作流"
				if actorMeta.RunName != "" {
					wfLabel = "工作流：" + actorMeta.RunName
				}
				flatButton(c, "activity", wfLabel).FontSize(11).TextColor(c.Theme().Accent).Background(c.Theme().Accent.Alpha(.1)).Border(1, c.Theme().Accent.Alpha(.28)).OnClick(func() {
					a.openWorkflowWorkbench(actorMeta.RunID)
				})
			}
			if s.ParentSessionID != "" {
				for _, parent := range a.Sessions {
					if parent.RemoteID == s.ParentSessionID {
						flatButton(c, "", "返回："+parent.Title).OnClick(func() {
							a.openSessionSearchHit(sessionSearchHit{SessionID: parent.RemoteID, Title: parent.Title, Workspace: parent.Workspace})
						})
						break
					}
				}
			}
			if !(s.AgentID != "" && strings.HasPrefix(s.Project, "agent-")) {
				ui.Row(c).MaxWidth(160).MinWidth(0).Gap(5).AlignItems(ui.Center).TextColor(c.Theme().TextMuted).Children(func() {
					icon(c, "folder")
					ui.Text(c, s.Project).FontSize(11).SingleLine().MinWidth(0).Tooltip(s.Workspace)
				})
			}
		})
		if phoneClient && a.livePermission() == "完全权限" {
			ui.Text(c, "完全权限").FontSize(11).TextColor(c.Theme().Warning)
		}
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			// Without a host the run state is unknown; say so instead of 「就绪」.
			status, dot := s.statusText(), c.Theme().Accent
			if !l.Connected {
				status, dot = a.connectionLabel(), c.Theme().TextMuted
			}
			ui.Text(c, "●").FontSize(9).TextColor(dot)
			ui.Text(c, status).FontSize(11).TextColor(c.Theme().TextMuted)
		})
		if n := a.runningBackgroundTasks(s); n > 0 {
			flatButton(c, "terminal", fmt.Sprintf("后台 %d", n)).Label("后台任务").Tooltip("本会话有后台命令正在运行").FontSize(11).OnClick(func() { a.openResource("background") })
		}
		if phoneClient && width > height {
			a.phoneStewardButton(c)
		}
		more := iconButton(c, "menu", "会话操作").OnClick(func() { a.toggleMenu(&a.MoreMenu) })
		a.menuPanel(c, more, &a.MoreMenu, func() {
			menuOption(c, "", "重命名会话", false).Disabled(s.RemoteID == "").OnClick(func() { a.renameNativeSession(s) })
			menuOption(c, "file", "生成交接单 (/handoff)", false).Disabled(s.RemoteID == "" || s.Running).OnClick(func() {
				a.MoreMenu = false
				s.Draft = "/handoff"
				a.submitLive()
			})
			menuOption(c, "external-link", "接力到其他主机…", false).OnClick(func() { a.openHandoffModal("") })
			if len(s.AutoApprove) > 0 {
				menuOption(c, "shield", "撤销本会话的自动批准", false).OnClick(func() { s.AutoApprove = nil; a.MoreMenu = false; a.Live.Notice = "已撤销本会话的自动批准" })
			}
			label := "置顶会话"
			if s.Pinned {
				label = "取消置顶"
			}
			menuOption(c, "pin", label, false).Disabled(s.RemoteID == "").OnClick(func() { a.patchLiveSession(map[string]any{"pinned": !s.Pinned}) })
			label = "归档会话"
			if s.Archived {
				label = "恢复会话"
			}
			menuOption(c, "archive", label, false).Disabled(s.RemoteID == "" || s.Running).OnClick(func() { a.patchLiveSession(map[string]any{"archived": !s.Archived}) })
			menuOption(c, "copy", "复制会话文本", false).OnClick(func() {
				c.WriteClipboard(copyNativeConversation(s))
				a.MoreMenu = false
			})
			menuCaption(c, "显示密度")
			for _, choice := range []struct{ id, label string }{{"summary", "简洁"}, {"normal", "标准"}, {"verbose", "详细"}} {
				menuOption(c.Key(choice.id), "", choice.label, s.Density == choice.id || s.Density == "" && choice.id == "normal").OnClick(func() { s.Density = choice.id; a.MoreMenu = false })
			}
			menuOption(c, "search", "搜索当前会话", false).OnClick(func() { s.FindOpen = true; s.FindFocus = true; a.MoreMenu = false })
			menuOption(c, "activity", "检查上下文", false).Disabled(s.RemoteID == "").OnClick(func() { a.openResource("context"); a.MoreMenu = false })
			menuOption(c, "", "删除会话", false).Disabled(s.RemoteID == "" || s.Running || s.Pending).OnClick(func() {
				id := s.RemoteID
				l.Confirm = &nativeConfirmation{"删除会话？", s.Title + "；这会永久删除当前主机上的会话记录。", func() {
					a.operation("delete-session", "DELETE", sessionPath(id), nil, func(any) { a.refreshLiveSessions("") })
				}}
				a.MoreMenu = false
			})
		})
	})
}
func (a *preview) liveComposer(c *ui.Context) {
	s := a.current()
	l := a.Live
	viewportWidth, viewportHeight := c.Size()
	compactPhone := phoneClient && viewportWidth > viewportHeight
	ui.Column(c).Padding(8, 20, 14, 20).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(776).MinWidth(0).Margin(0, ui.Auto).Gap(9).Children(func() {

			if len(s.Confirmations) > 0 {
				a.liveApproval(c, s)
			}
			if len(s.Queue.Items) > 0 {
				ui.Column(c).Gap(6).Padding(10).Background(c.Theme().Surface).Radius(8).Children(func() {
					ui.Row(c).Children(func() {
						label := "当前任务结束后执行"
						if s.Queue.Paused {
							label = "待发队列已暂停"
						}
						a.note(c, fmt.Sprintf(label+" · %d", len(s.Queue.Items)))
						ui.Spacer(c)
						label, act := "暂停队列", "pause"
						if s.Queue.Paused {
							label, act = "继续队列", "resume"
						}
						a.action(c, label).Disabled(l.Loading["queue/"+s.RemoteID]).OnClick(func() { a.queueAction(s, act, "", "") })
					})
					if err := l.ResourceErrors["queue/"+s.RemoteID]; err != "" {
						ui.Text(c, err).FontSize(11).TextColor(c.Theme().Danger)
					}
					for index, item := range s.Queue.Items {
						ui.Row(c.Key(item.ID)).Gap(6).Children(func() {
							ui.Text(c, fmt.Sprint(index+1)).FontSize(11).TextColor(c.Theme().TextMuted)
							if l.EditQueueOwner == s && l.EditQueueID == item.ID {
								id := item.ID
								ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
									ui.TextArea(c, &l.QueueDraft).Lines(2, 5).Label("编辑待发消息").AutoFocus().Disabled(l.Loading["queue/"+s.RemoteID])
									ui.Row(c).Gap(6).Children(func() {
										a.primary(c, "保存待发消息").Disabled(strings.TrimSpace(l.QueueDraft) == "" || l.Loading["queue/"+s.RemoteID]).OnClick(func() {
											a.queueAction(s, "edit", id, l.QueueDraft, func() {
												if l.EditQueueOwner == s && l.EditQueueID == id {
													l.EditQueueID = ""
													l.EditQueueOwner = nil
												}
											})
										})
										a.action(c, "取消编辑待发消息").Disabled(l.Loading["queue/"+s.RemoteID]).OnClick(func() { l.EditQueueID = ""; l.EditQueueOwner = nil })
									})
								})
								return
							}
							ui.Text(c, item.Prompt).Tooltip(item.Prompt).FontSize(12).MaxLines(2).Grow(1).MinWidth(0)
							if count := len(list(item.Inputs["attachments"])) + len(list(item.Inputs["files"])); count > 0 {
								a.note(c, fmt.Sprintf("%d 个上下文", count))
							}
							a.action(c, "编辑").Disabled(l.Loading["queue/"+s.RemoteID]).OnClick(func() { l.EditQueueID = item.ID; l.QueueDraft = item.Prompt; l.EditQueueOwner = s })
							a.action(c, "立即发送").Disabled(l.Loading["queue/"+s.RemoteID]).OnClick(func() { a.queueAction(s, "send_now", item.ID, "") })
							iconButton(c, "x", "移出队列").Disabled(l.Loading["queue/"+s.RemoteID]).OnClick(func() { a.queueAction(s, "remove", item.ID, "") })
						})
					}
				})
			}
			if l.PendingVoice != nil {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, "录音未转写").FontSize(12).TextColor(c.Theme().Warning).Grow(1)
					a.action(c, "重试转写").Disabled(!l.Connected || l.Config.ActiveHost != l.PendingVoice.Host || l.Loading["voice"]).OnClick(a.retryVoice)
					a.action(c, "放弃录音").Disabled(l.Loading["voice"]).OnClick(a.discardPendingVoice)
				})
			}
			if l.Loading["compact"] || l.Loading["compact/"+s.RemoteID] {
				ui.Row(c).Gap(10).FillWidth().AlignItems(ui.Center).Margin(2, 0).Children(func() {
					ui.Divider(c).Grow(1)
					ui.Text(c, "正在压缩上下文").FontSize(12).TextColor(c.Theme().TextMuted)
					ui.Divider(c).Grow(1)
				})
			}
			box := ui.Column(c).Label("输入面板").Padding(13, 14, 10, 14).Gap(6).Radius(12).Background(composerSurface(c)).Border(1, c.Theme().Accent.Alpha(.32))
			box.Children(func() {
				if s.SelectedExpertID != "" {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "发给专家："+s.SelectedExpertName).FontSize(12).TextColor(c.Theme().Accent)
						iconButton(c, "x", "移除专家").Size(22, 22).OnClick(func() { s.SelectedExpertID, s.SelectedExpertName = "", "" })
					})
				}
				a.inputReferences(c, s)
				a.attachmentChips(c, s)
				renderInput := func() {
					minLines, maxLines := 2, 6
					if phoneClient {
						minLines, maxLines = 1, 3
					}
					placeholder := "描述你想完成的事…"
					if !phoneClient {
						placeholder = "描述你想完成的事…  / 技能和命令 · @ 专家 · # 文件"
					}
					input := ui.TextAreaBase(c.Key(fmt.Sprintf("draft-%d", s.ID)), &s.Draft).Bind(&a.Composer).Lines(minLines, maxLines).FontSize(14).LineHeight(1.75).MinWidth(0).Grow(1).Label("消息输入").Placeholder(placeholder).Disabled(s.Archived)
					services := c.Services()
					input.OnPaste(func(string) bool { return a.pasteAttachments(services, s) })
					composing := input.Composing()
					if input.Changed() && !composing {
						if s.composerHistoryActive && s.Draft != s.composerHistoryValue {
							s.clearComposerHistory()
						}
						l.CommandIndex = 0
						l.CommandJump = true
						s.MentionIndex = 0
						s.MentionJump = true
						if _, fileQuery := mentionQuery(s.Draft); fileQuery && s.RemoteID == "" && s.Workspace != "" && l.Connected && !l.Loading["create-session"] {
							// File search is scoped to a server session. Bind the draft without
							// sending it so a new conversation can use # immediately too.
							a.createBoundSession("", s.Workspace, s.Application, s.AgentID)
						}
						if strings.HasPrefix(s.Draft, "/") && !strings.ContainsAny(s.Draft, " \n") && !a.SlashMenu {
							a.refreshComposerSkills(s)
						}
						a.SlashMenu = strings.HasPrefix(s.Draft, "/") && !strings.ContainsAny(s.Draft, " \n")
					}
					input.OnTextKey(func(ev ui.TextKey) bool {
						if composing || a.current() != s || s.Archived {
							return false
						}
						s.Draft = ev.Text()
						// Moving the caret leaves history browsing so subsequent vertical
						// arrows work normally while editing the recalled message.
						if s.composerHistoryActive && (ev.Key == ui.KeyLeft || ev.Key == ui.KeyRight || ev.Key == ui.KeyHome || ev.Key == ui.KeyEnd) {
							s.clearComposerHistory()
						}
						if _, mention := expertQuery(s.Draft); mention && s.MentionDismissed != s.Draft {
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
						if _, mention := mentionQuery(s.Draft); mention && s.MentionDismissed != s.Draft {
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
					})
				}
				ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					if phoneClient {
						_, _, keyboardBottom, _ := c.SafeArea()
						if compactPhone && keyboardBottom > 80 {
							a.phoneStewardButton(c)
						}
						iconButton(c, "plus", "更多输入工具").OnClick(func() { a.PhoneTools = !a.PhoneTools })
					}
					renderInput()
					if phoneClient {
						a.voiceControls(c, s)
						if s.Running {
							iconButton(c, "stop", "停止任务").OnClick(a.stop)
						}
						label := "发送消息"
						if s.Running || s.Pending {
							label = "加入发送队列"
						}
						iconButton(c, "send", label).Size(44, 44).Background(c.Theme().Accent).TextColor(c.Theme().AccentText).Disabled(!l.Connected || strings.TrimSpace(s.Draft) == "" || s.Sending || s.Archived || l.Loading["queue-add/"+s.RemoteID] || l.Loading["attachments/"+s.RemoteID] || l.Loading["voice"] || l.Voice != nil).OnClick(a.submit)
					}
				})
				if phoneClient && !l.Connected {
					ui.Text(c, "主机未连接，草稿已保留；连接恢复后可发送").FontSize(12).TextColor(c.Theme().Warning).Role(ui.RoleStatus)
				} else if phoneClient && s.Sending {
					ui.Text(c, "正在发送…").FontSize(12).TextColor(c.Theme().TextMuted).Role(ui.RoleStatus)
				}
				tools := ui.Row(c).Gap(3).AlignItems(ui.Center).Wrap()
				if phoneClient && !a.PhoneTools {
					tools.Height(0).Clip()
				}
				tools.Children(func() {
					iconButton(c, "plus", "添加附件").Disabled(!l.Connected || s.Archived || s.Sending || l.Loading["create-session"] || l.Loading["attachments/"+s.RemoteID]).OnClick(a.pickAttachments)
					permission := flatButton(c, "shield", a.livePermission()).Disabled(s.Running || s.Pending || s.Sending || l.configBusy()).OnClick(func() { a.toggleMenu(&a.PermissionMenu) })
					if a.livePermission() == "完全权限" {
						// Auto-approval must stand out from the neutral default.
						permission.TextColor(c.Theme().Warning).Background(c.Theme().Warning.Alpha(.12)).Tooltip("完全权限：普通工具的修改与命令会自动批准")
					}
					a.menuPanel(c, permission, &a.PermissionMenu, func() {
						menuCaption(c, "工具权限")
						ui.Column(c).FocusGroup(ui.Vertical).Gap(2).Children(func() {
							for _, mode := range []string{"每次询问", "完全权限"} {
								selected := a.livePermission() == mode
								option := menuOption(c.Key(mode), "shield", mode, selected).Label("权限：" + mode).Disabled(l.Loading["permission/"+s.RemoteID])
								if selected {
									option.AutoFocus()
								}
								option.OnClick(func() { a.switchLivePermission(mode) })
								text := "有风险的操作执行前由你确认"
								if mode == "完全权限" {
									text = "自动批准普通工具的修改与命令"
								}
								ui.Text(c, text).Padding(0, 8, 6, 8).FontSize(11).TextColor(c.Theme().TextMuted)
							}
							a.note(c, "只影响当前会话。MCP 独立批准规则及工作区访问限制仍然生效；服务重启后恢复启动配置。")
						})
					})
					// Context usage appears once the host reports it; an empty grey
					// 「上下文」 read as a disabled control.
					if len(s.Usage) > 0 {
						usage, tip, share := "上下文", "查看上下文占用", 0.0
						if window := number(s.Usage["context_window"]); window > 0 {
							used := number(s.Usage["estimated_tokens"])
							share = 100 * used / window
							usage = fmt.Sprintf("%.0f%%", share)
							tip = fmt.Sprintf("上下文已用约 %.0f / %.0f tokens（%.1f%%）", used, window, share)
							if share >= 80 {
								tip += "；接近上限，可以用 /compact 压缩"
							}
						}
						usageButton := flatButton(c, "activity", usage).Label("上下文占用").Tooltip(tip).OnClick(func() { a.toggleMenu(&a.ContextMenu) })
						if share >= 80 {
							usageButton.TextColor(c.Theme().Warning)
						}
						usagePopup := a.menuPanel(c, usageButton, &a.ContextMenu, func() { a.contextUsagePanel(c, s) })
						if usagePopup.Valid() {
							usagePopup.Width(332).Padding(16)
						}
					}
					name := s.Model
					if name == "" {
						name = "选择模型"
					}
					model := flatButton(c, "cpu", name).MaxWidth(180).MinWidth(60).Clip().Tooltip(name).Disabled(s.Running || s.Pending || s.Sending || l.configBusy()).OnClick(func() {
						a.toggleMenu(&a.ModelMenu)
						a.ModelSearch = ""
						l.ModelIndex = 0
						l.ModelJump = true
						a.refreshModels()
					})
					a.liveModelPicker(c, model)
					iconButton(c, "file", "先记下来").Disabled(strings.TrimSpace(s.Draft) == "" || s.Sending || len(s.Attachments) > 0 || len(s.FileReferences) > 0 || l.Loading["capture-save"]).OnClick(func() { a.saveDraftToInbox(s) })
					flatButton(c, "", "/ 命令").Label("斜杠命令").Tooltip("打开命令菜单（在输入框开头输入 / 也可以）").OnClick(func() { a.toggleMenu(&a.SlashMenu) })
					if !phoneClient {
						ui.Spacer(c)
						a.voiceControls(c, s)
					}
					if s.Running && !phoneClient {
						iconButton(c, "stop", "停止任务").Size(34, 34).Background(c.Theme().Accent).TextColor(c.Theme().AccentText).OnClick(a.stop)
					}
					label := "发送消息"
					if s.Running || s.Pending {
						label = "加入发送队列"
					}
					if !phoneClient {
						size := float32(36)
						if phoneClient {
							size = 44
						}
						iconButton(c, "send", label).Size(size, size).Background(c.Theme().Accent).TextColor(c.Theme().AccentText).Disabled(!l.Connected || strings.TrimSpace(s.Draft) == "" || s.Sending || s.Archived || l.Loading["queue-add/"+s.RemoteID] || l.Loading["attachments/"+s.RemoteID] || l.Loading["voice"] || l.Voice != nil).OnClick(a.submit)
					}
				})
			})
			if value, ok := ui.Drop[fileReference](box); ok {
				a.addFileReference(s, value)
			}
			a.promptFileMentions(c, box, s)
			a.promptExpertMentions(c, box, s)
			if paths := box.DroppedFiles(); len(paths) > 0 {
				a.attachNativeFiles(s, paths)
			}
			popup := a.menuPanel(c, box, &a.SlashMenu, func() {
				menuCaption(c, "命令 · Tab 补全 · Esc 关闭")
				ui.Scroll(c).Label("命令列表").MaxHeight(300).Children(func() {
					for index, cmd := range a.commandMatches(s.Draft) {
						row := menuOption(c.Key(cmd.Name), "", cmd.Name+" · "+cmd.Description, l.CommandIndex == index).OnClick(func() { s.Draft = cmd.Name + " "; a.SlashMenu = false; a.ReturnToComposer = true })
						if l.CommandJump && l.CommandIndex == index {
							row.ScrollIntoView()
						}
					}
				})
			})
			l.CommandJump = false
			if popup.Valid() {
				popup.Label("命令菜单").AttachTo(box, ui.AnchorTopLeft, ui.AnchorBottomLeft).Width(max(240, box.Bounds().W)).Margin(0, 0, 8, 0)
			}
			if !phoneClient {
				ui.Row(c).Gap(10).Children(func() {
					ui.Text(c, "Enter 发送 · Shift+Enter 换行 · 空输入框 ↑↓ 历史").FontSize(11).TextColor(c.Theme().TextMuted)
					ui.Spacer(c)
					newSessionShortcut := a.shortcutLabel("新会话")
					if newSessionShortcut == "" {
						newSessionShortcut = "⌘ N"
					}
					ui.Text(c, newSessionShortcut+" "+a.tr("新会话")).FontSize(11).TextColor(c.Theme().TextMuted)
				})
			}
		})
	})
}

func (a *preview) voiceControls(c *ui.Context, s *session) {
	l := a.Live
	if l.Voice != nil {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(2).AlignItems(ui.Center).Height(18).Children(func() {
				for _, lvl := range l.Voice.Levels() {
					ui.Box(c).Width(3).Height(max(4, lvl*16)).Radius(1.5).Background(c.Theme().Accent)
				}
			})
			ui.Text(c, fmt.Sprintf("录音 %ds", int(time.Since(l.VoiceStarted).Seconds()))).FontSize(11).TextColor(c.Theme().Accent)
		})
		if phoneClient {
			flatButton(c, "x", "取消").Label("取消录音").Height(44).OnClick(a.cancelVoice)
			flatButton(c, "stop", "转写").Label("结束录音并转写").Height(44).OnClick(a.startVoice)
		} else {
			iconButton(c, "x", "取消录音").OnClick(a.cancelVoice)
			iconButton(c, "stop", "结束录音并转写").OnClick(a.startVoice)
		}
	} else if phoneClient {
		iconButton(c, "mic", "语音输入").Disabled(!l.Connected || s.Archived || l.Loading["voice"] || l.PendingVoice != nil).OnClick(a.startVoice)
	} else {
		iconButton(c, "mic", "语音输入").Disabled(!l.Connected || s.Archived || l.Loading["voice"] || l.PendingVoice != nil).OnClick(a.startVoice)
	}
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
func (a *preview) liveApproval(c *ui.Context, s *session) {
	if a.autoApprove(s) {
		return
	}
	value := s.Confirmations[0]
	l := a.Live
	card := ui.Column(c).Label("工具审批").Padding(12, 14).Gap(8).Background(c.Theme().Surface).Border(1, c.Theme().Accent.Alpha(.4)).Radius(8)
	// Shortcuts act only with focus in the card, so a ⌘↩ typed in the
	// composer can never approve a command by accident.
	inCard := card.FocusWithin()
	card.Children(func() {
		_, hasQuestions := object(value.Args)["questions"]
		if hasQuestions || value.ToolName == "ask_user_question" {
			a.text(c, "需要你回答的问题").Bold()
			a.questionFields(c, s, value)
		} else {
			busy := l.Loading["confirm/"+s.RemoteID]
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				a.text(c, "工具需要你的批准").Bold()
				ui.Text(c, value.ToolName).Font("monospace").FontSize(11).Padding(1, 6).Radius(4).Background(c.Theme().SurfaceHover).TextColor(c.Theme().TextMuted)
			})
			// The reason (e.g. which danger rule matched) is what the user decides on.
			if value.Description != "" {
				reason := ui.Text(c, value.Description).Label("审批原因").FontSize(13).LineHeight(1.6)
				if value.ToolName == "bash" {
					reason.TextColor(c.Theme().Warning)
				}
			}
			if value.Args != nil {
				ui.Text(c, pretty(value.Args)).Font("monospace").FontSize(12).MaxLines(5)
			}
			ui.TextInput(c, &s.RejectReason).Label("拒绝原因").Placeholder("拒绝原因（可选，会告诉模型）").FontSize(12)
			if inCard && !busy && c.Shortcut(ui.Cmd, ui.KeyEnter) {
				a.confirmLive(true)
			} else if inCard && !busy && c.Shortcut(0, ui.KeyEscape) {
				a.confirmLive(false)
			}
			ui.Row(c).Gap(8).Wrap().Children(func() {
				a.primary(c, "允许一次 ⌘↩").Label("允许一次").Tooltip("焦点在审批卡片内时可按 ⌘↩").Disabled(busy).OnClick(func() { a.confirmLive(true) })
				if key, label := approvalScope(value); key != "" {
					a.action(c, label).Disabled(busy).OnClick(func() { a.allowForSession(key) })
				}
				a.action(c, "拒绝 Esc").Label("拒绝").Disabled(busy).OnClick(func() { a.confirmLive(false) })
			})
		}
	})
}
func (a *preview) liveModals(c *ui.Context) {
	a.mcpEditor(c)
	a.marketLightbox(c)
	a.imageLightbox(c)
	l := a.Live
	confirm := l.Confirm != nil
	ui.Modal(c, &confirm, func() {
		if l.Confirm == nil {
			return
		}
		value := l.Confirm
		ui.Text(c, value.Title).FontSize(18).Bold()
		a.note(c, value.Description)
		ui.Row(c).Gap(10).Children(func() {
			a.action(c, "取消").OnClick(func() { l.Confirm = nil })
			a.primary(c, "确认").OnClick(func() { l.Confirm = nil; value.Action() })
		})
	})
	if !confirm {
		l.Confirm = nil
	}
	ui.Modal(c, &l.Rename, func() {
		a.heading(c, "重命名会话")
		field := ui.TextInput(c, &l.TitleInput).Label("会话名称").Placeholder("输入会话名称").AutoFocus()
		if field.Submitted() {
			a.saveRename()
		}
		ui.Row(c).Gap(8).Children(func() {
			a.action(c, "取消").OnClick(func() { l.Rename = false })
			a.primary(c, "保存").Disabled(strings.TrimSpace(l.TitleInput) == "").OnClick(a.saveRename)
		})
	})
	a.workspacePathDialog(c)
	a.handoffModal(c)
}

type nativeCommand struct{ Name, Description string }

var nativeCommands = []nativeCommand{{"/help", "使用帮助"}, {"/new", "新建会话"}, {"/model", "切换模型"}, {"/sessions", "历史会话"}, {"/tools", "可用工具"}, {"/skills", "本项目技能"}, {"/workflow", "多角色动态工作流"}, {"/handoff", "生成交接文档，便于跨设备或新会话继续"}, {"/context", "检查上下文"}, {"/compact", "压缩上下文"}, {"/clear", "清空上下文（同一会话，不保留历史）"}, {"/stop", "停止任务"}, {"/mcp", "MCP 工具"}, {"/settings", "工作区设置"}}

func (a *preview) commandMatches(text string) []nativeCommand {
	if !strings.HasPrefix(text, "/") {
		return nativeCommands
	}
	var found []nativeCommand
	for _, cmd := range nativeCommands {
		if strings.Contains(cmd.Name+cmd.Description, text) {
			found = append(found, cmd)
		}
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
func (a *preview) completeLiveCommand() {
	matches := a.commandMatches(a.current().Draft)
	if len(matches) > 0 {
		a.current().Draft = matches[min(a.Live.CommandIndex, len(matches)-1)].Name + " "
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
