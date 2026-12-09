package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// refreshSessionSkills asks the host to re-scan the skill directories for this session, so skills
// added after it started apply from the next prompt without a new session.
func (a *preview) refreshSessionSkills() {
	s := a.current()
	if s.RemoteID == "" {
		return
	}
	a.operation("skills-refresh", "POST", sessionPath(s.RemoteID)+"/skills/refresh", map[string]any{}, func(any) { a.refreshWorkbench() })
}

// relativeSkillPath shortens a skill file to a path inside the project for display.
func relativeSkillPath(workspace, source string) string {
	workspace = strings.TrimRight(strings.ReplaceAll(workspace, "\\", "/"), "/")
	source = strings.ReplaceAll(source, "\\", "/")
	if workspace != "" && strings.HasPrefix(source, workspace+"/") {
		return source[len(workspace)+1:]
	}
	return source
}

// skillsWorkbench is the workspace panel's 技能 tab: this project's own skills, and what the session
// actually loaded. Global skills are managed in settings; project skills live with the project, so
// they are shown next to it instead.
func (a *preview) skillsWorkbench() {
	l, s := a.Live, a.current()
	ui.Show(live(func() bool { return !(s.RemoteID == "") }), func() {
		a.renderResourceFeedback("capabilities", a.refreshWorkbench)
		ui.Show(live(func() bool { return !(a.resourceFeedback("capabilities", a.refreshWorkbench)) }), func() {
			remountOn(func() string {
				data, _ := json.Marshal(l.Data["capabilities"])
				return string(data)
			}, func() {
				data := derived(func() map[string]any { return object(l.Data["capabilities"]) })
				workspace := derived(func() string { return str(data.Peek()["workspace"]) })
				var project, personal []map[string]any
				for _, raw := range list(data.Peek()["skills"]) {
					skill := derived(func() map[string]any { return object(raw) })
					if str(skill.Peek()["scope"]) == "project" {
						project = append(project, skill.Peek())
					} else {
						personal = append(personal, skill.Peek())
					}
				}

				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(12)).Children(func() {
					ui.Column().Style(style.Gap(10)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Textf("本项目技能 · %d", len(project)).Style(style.FontSize(13), style.FontWeight(600))
							ui.Spacer()
							a.action("刷新技能").Disabled(live(func() bool { return s.Running || l.Loading["skills-refresh"] })).OnClick(tap(a.refreshSessionSkills))
						})
						a.note("读取项目的 .agents/skills，并兼容 .claude/skills。同名时项目里的技能优先于个人技能。在项目里新增或修改技能后，点「刷新技能」即可在本会话使用，不必新建会话；任务运行中需等它结束。")
						if len(project) == 0 {
							a.note("当前项目没有技能。在项目里创建 .agents/skills/<名称>/SKILL.md 后，点「刷新技能」。")
						}
						ui.For(indexedItems(func() []map[string]any { return project }), func(entry indexed[map[string]any]) int { return entry.Index }, func(entry indexed[map[string]any]) {
							_, skill := entry.Index, entry.Item

							a.projectSkillCard(skill, workspace.Peek())

						})
						if len(personal) > 0 {
							nativeDisclosure("session-personal-skills", fmt.Sprintf("本会话还加载了 %d 个个人技能", len(personal)), func() {
								for _, skill := range personal {
									ui.Column().Key(str(skill["source"])).Style(style.Gap(2), style.Padding(6, 0)).Children(func() {
										ui.Text(str(skill["name"])).Style(style.FontSize(12.5), style.FontWeight(500))
										// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
										if d := str(skill["description"]); d != "" {
											ui.Text(d).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.MaxLines(2)).Tooltip(d)
										}
									})
								}
								a.action("管理个人技能").Style(style.AlignSelf(style.Start)).OnClick(tap(func() {
									a.Settings.CapabilityTab = "mine"
									a.openSettings("capabilities")
								}))
							})
						}
					})
				})
			})
		}, func() {

			return

		})
	}, func() {

		ui.Column().Style(style.Padding(16)).Children(func() { a.note("选择一个项目会话后查看技能。") })
		return

	})
}

func (a *preview) projectSkillCard(skill map[string]any, workspace string) {
	name, source := str(skill["name"]), str(skill["source"])
	ui.Column().Key(source).Label("项目技能："+name).Style(style.Gap(6), style.Padding(10), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
			ui.Text(name).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true))
			if origin := str(skill["origin"]); origin == "claude" {
				skillBadge(".claude", false)
			} else if origin != "" {
				skillBadge(".agents", false)
			}
			ui.Show(live(func() bool { return !boolean(skill["model_invocation"]) }), func() {

				skillBadge("仅显式调用", false)

			})
			ui.Show(live(func() bool { return str(skill["overrides"]) != "" }), func() {

				skillBadge("覆盖个人同名技能", true)

			})
			ui.Spacer()
			a.action("使用").OnClick(tap(func() { a.current().Draft += "\n使用技能 " + name + " " }))
			ui.Show(live(func() bool { return a.Live.activeHostLocal() }), func() {

				a.action("打开文件夹").OnClick(tap(func() {
					if a.Live.activeHostLocal() {
						a.showInFileManager(source)
					}
				}))

			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d := str(skill["description"]); d != "" {
			ui.Text(d).Style(style.FontSize(12), style.LineHeight(1.5), style.TextColor(style.Palette.TextMuted), style.MaxLines(3)).Tooltip(d)
		}
		ui.Text(relativeSkillPath(workspace, source)).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Selectable()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if o := str(skill["overrides"]); o != "" {
			ui.Text("被它覆盖的个人技能："+o).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Selectable()
		}
	})
}
