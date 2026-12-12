package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// teamMemberStatusLabels maps delegation states to roster labels.
var teamMemberStatusLabels = map[string]string{
	"done": "已完成", "running": "执行中", "failed": "失败", "declined": "已拒绝",
}

// teamFooter mirrors businessFooter for the team editor, including its own
// dirty-draft guard on cancel.
func (a *preview) teamFooter(label string, valid func() bool, save func()) {
	ui.Row().Style(style.Wrap(true), style.Gap(8), style.Padding(14, 0, 0, 0)).Children(func() {
		a.primary(label).Disabled(live(func() bool { return !valid() || !a.Live.Connected || a.Live.Loading["business-save"] })).OnClick(tap(save))
		a.action("取消").Disabled(live(func() bool { return a.Live.Loading["business-save"] })).OnClick(tap(func() { a.teamNavigate(func() { a.Settings.Teams.closeEditors() }) }))
	})
	ui.Show(live(func() bool { return a.Live.ResourceErrors["business-save"] != "" }), func() {
		ui.Text(live(func() string { return a.Live.ResourceErrors["business-save"] })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
		a.note("输入已保留。若版本冲突，请取消编辑并刷新后重新修改。")
	})
}

// teamRoster renders the frozen team of the current session with each member's
// latest delegation state; members never delegated to show as waiting.
func (a *preview) teamRoster(s *session) {
	ui.Show(live(func() bool { return !(s.TeamID == "" || a.Live == nil) }), func() {
		var team *nativeTeam
		for i := range a.teams() {
			if v := a.teams()[i]; v.ID == s.TeamID {
				team = &v
				break
			}
		}
		ui.Show(live(func() bool { return !(team == nil) }), func() {
			statuses := memberStatuses(s)
			nativeDisclosure("team-roster", fmt.Sprintf("团队：%s · 成员（%d）", team.Name, len(team.Members)), func() {
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text(live(func() string { return "负责人：" + a.businessAgentName(team.LeaderID) + "（统筹）" })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					for _, m := range team.Members {
						name := a.businessAgentName(m.AgentID)
						state := derived(func() string {
							state := statuses[m.AgentID]
							if state == "" {
								state = statuses[name]
							}
							return state
						})
						label := derived(func() string {
							label := "等待委派"
							if text := teamMemberStatusLabels[state.Peek()]; text != "" {
								label = text
							}
							return label
						})
						ui.Row().Key(m.AgentID).Style(style.Gap(8)).Children(func() {
							ui.Text(name).Style(style.FontSize(11))
							if m.Role != "" {
								ui.Text(live(func() string { return m.Role })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
							} else {
								ui.Spacer()
							}
							ui.Text(label.Get).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						})
					}
				})
			})
		}, func() {

			return

		})
	}, func() {

		return

	})
}

func (a *preview) teamSettings() {
	ui.Show(live(func() bool { return !(a.Live == nil) }), func() {
		s := &a.Settings.Teams
		ui.Show(live(func() bool { return !(s.Editor) }), func() {
			ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
				textInput(&s.TeamQuery).Placeholder("搜索名称或说明…").Label("搜索团队").Style(style.Grow(1), style.Basis(180), style.MinWidth(0))
				a.primary("创建团队").Disabled(live(func() bool { return !a.Live.Connected })).OnClick(tap(func() { a.editTeam(nativeTeam{}) }))
				a.action("刷新").Disabled(live(func() bool { return a.Live.Loading["business-teams"] })).OnClick(tap(a.refreshTeams))
			})
			a.renderResourceFeedback("business-teams", a.refreshTeams)
			ui.Show(live(func() bool { return !(a.resourceFeedback("business-teams", a.refreshTeams)) }), func() {
				teams := derived(func() []nativeTeam { return a.teams() })
				filtered := derived(func() []nativeTeam {
					q := strings.ToLower(strings.TrimSpace(s.TeamQuery))
					var result []nativeTeam
					for _, v := range teams.Get() {
						if q == "" || strings.Contains(strings.ToLower(v.Name+" "+v.Description), q) {
							result = append(result, v)
						}
					}
					return result
				})
				ui.For(filtered, func(v nativeTeam) string { return v.ID }, func(v nativeTeam) {
					unavailable := 0
					for _, m := range v.Members {
						if a.memberAvailability(m.AgentID) != "ok" {
							unavailable++
						}
					}
					// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Key(v.ID).Label(live(func() string { return "团队：" + v.Name })).Style(style.Padding(14, 16), style.Gap(8), style.Margin(4, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
						ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
							a.expertIconTile("sparkle")
							ui.Text(live(func() string { return v.Name })).Style(style.FontSize(15), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
							ui.Show(live(func() bool { return v.Disabled }), func() {

								a.businessBadge("已停用")

							})
							a.action("编辑").Label(live(func() string { return "编辑团队：" + v.Name })).OnClick(tap(func() { a.editTeam(v) }))
							startLabel := derived(func() string { return "启动团队：" + v.Name })
							a.primary("启动团队").Label(startLabel.Get).Disabled(live(func() bool { return v.Disabled || !a.Live.Connected || a.Live.Loading["create-session"] })).OnClick(tap(func() { a.startTeamSession(v) }))
						})
						ui.Show(live(func() bool { return v.Description != "" }), func() {

							ui.Text(live(func() string { return v.Description })).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxLines(2), style.LineHeight(1.6))

						})
						ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
							a.accentBadge("负责人：" + a.businessAgentName(v.LeaderID))
							ui.For(indexedItems(live(func() []nativeTeamMember { return v.Members })), func(entry indexed[nativeTeamMember]) int { return entry.Index }, func(entry indexed[nativeTeamMember]) {
								_, m := entry.Index, entry.Item

								label := a.businessAgentName(m.AgentID)
								switch a.memberAvailability(m.AgentID) {
								case "disabled":
									label += "（已停用）"
								case "missing":
									label += "（不存在）"
								}
								a.businessBadge(label)

							})
							ui.Show(live(func() bool { return len(v.Workspace) > 0 }), func() {

								a.businessBadge("共享工作区")

							})
						})
						if unavailable > 0 {
							a.note(fmt.Sprintf("有 %d 名成员当前不可用；启动时会被跳过，负责人也会被告知。", unavailable))
						}
					})
				})
				ui.Show(live(func() bool { return len(filtered.Get()) == 0 }), func() {
					ui.Show(live(func() bool { return len(teams.Get()) == 0 }), func() {

						a.heading("组建一个专家团")
						a.note("选择一名负责人和多名成员。会话中负责人按需把任务委派给成员，各成员使用自己的角色、工具与记忆。")

					}, func() {

						a.note("没有匹配的团队。")

					})
				})
				ui.Show(live(func() bool { return len(a.businessAgents()) == 0 }), func() {

					a.note("先在上方创建至少两名 Agent，再组建团队。")

				})
			}, func() {

				return

			})
		}, func() {

			a.teamEditor()
			return

		})
	}, func() {

		a.note("连接运行主机后，可把多个业务 Agent 组成团队协作。")
		return

	})
}

func (a *preview) teamEditor() {
	s := &a.Settings.Teams
	v := &s.Team
	title := "创建团队"
	if v.ID != "" {
		title = "编辑团队"
	}
	a.heading(title)
	a.input("团队名称", &v.Name, "例如：调研小组", false)
	a.multiline("团队说明", &v.Description, 2, 6)
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text("负责人").Style(style.FontSize(12), style.MinWidth(72))
		remountOn(live(func() uint64 { return a.Live.Versions["business-agents"] }), func() {
			var leaderChoices []businessChoice
			for _, agent := range a.businessAgents() {
				if !agent.Disabled {
					leaderChoices = append(leaderChoices, businessChoice{ID: agent.ID, Label: agent.Name})
				}
			}
			a.businessSelect("选择负责人", &v.LeaderID, leaderChoices)
		})
	})
	a.note("负责人负责统筹并在需要时委派成员；启动团队会话即授权它使用 team_delegate 委派工具。")

	a.heading("成员")
	agents := derived(func() []nativeBusinessAgent { return a.businessAgents() })
	ui.For(agents, func(agent nativeBusinessAgent) string { return agent.ID }, func(agent nativeBusinessAgent) {
		ui.Show(live(func() bool { return agent.ID != v.LeaderID && !agent.Disabled }), func() {
			ui.Column().Key(agent.ID).Style(style.Gap(6), style.Padding(8, 0)).Children(func() {
				on := ui.NewSignal(a.teamMemberIndex(agent.ID) >= 0)
				ui.Watch(live(func() bool { return a.teamMemberIndex(agent.ID) >= 0 }), func(value, _ bool) { on.Set(value) })
				ui.Checkbox(on, agent.Name).Key("join").OnChange(tap(func() { a.toggleTeamMember(agent.ID, on.Peek()) }))
				ui.Show(live(func() bool { return a.teamMemberIndex(agent.ID) >= 0 }), func() {
					role := ui.NewSignal("")
					ui.Watch(live(func() string {
						if i := a.teamMemberIndex(agent.ID); i >= 0 {
							return v.Members[i].Role
						}
						return ""
					}), func(value, _ string) { role.Set(value) })
					ui.TextInput(role).Placeholder("例如：负责资料检索（可留空）").Label("成员 " + agent.Name + " 的分工").Style(style.FontSize(12)).OnChange(tap(func() { a.teamMemberRole(agent.ID, role.Peek()) }))
				})
			})
		})
	})
	ui.Show(live(func() bool {
		for _, agent := range agents.Get() {
			if agent.ID != v.LeaderID && !agent.Disabled && a.teamMemberIndex(agent.ID) >= 0 {
				return false
			}
		}
		return true
	}), func() {
		a.note("至少选择一名成员。成员从业务 Agent 中选择，执行时使用各自的角色、工具、知识授权与记忆。")
	})

	a.heading("工作区")
	a.input("团队共享工作区（可选）", &v.Workspace, "留空则成员使用自己的工作区", false)
	a.note("填写后成员的文件访问都限制在该目录（只读）；留空时各成员只能访问自己的工作区。")
	checkbox(&v.Disabled, a.tr("停用团队"))
	a.teamFooter("保存团队", a.teamValid, a.saveTeam)
}
