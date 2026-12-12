package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func formatWorkflowPayload(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprint(v)
	}
	return strings.TrimSpace(string(b))
}

func (a *preview) workflowStatusBadge(status string) {
	label := derived(func() string { return workflowStatus(status) })
	switch status {
	case "running", "completed":
		a.accentBadge(label.Peek())
	case "failed", "errored":
		// TODO(mygo 1.0): .Background(style.Palette.Danger.Alpha(.16)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(live(func() string { return a.tr(label.Peek()) })).Style(style.FontSize(10), style.Padding(2, 7), style.Radius(4), style.Background(style.Palette.Danger.Alpha(.16)), style.TextColor(style.Palette.Danger), style.SingleLine(true))
	default:
		a.businessBadge(label.Peek())
	}
}

func (a *preview) liveWorkflowSettings() {
	c, l := ui.Current(), a.Live
	data := derived(func() map[string]any { return object(l.Data["workflows"]) })
	a.settingsCard("workflows-list-card", func() {
		a.note("在编程会话或管家对话中输入 /workflow 和任务；管家会新建编程会话承接。运行主机需要 Node.js 22.13 或更高版本。运行中的状态每 3 秒更新。")
		ui.Show(live(func() bool { return l.ResourceErrors["workflows"] != "" }), func() {
			ui.Text(live(func() string { return l.ResourceErrors["workflows"] })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}, func() {
			ui.Show(live(func() bool { return !boolean(data.Get()["available"]) && str(data.Get()["error"]) != "" }), func() { a.note(live(func() string { return str(data.Get()["error"]) })) })
			runs := derived(func() []any { return list(data.Get()["runs"]) })
			ui.Show(live(func() bool { return len(runs.Get()) == 0 }), func() { a.note("还没有工作流运行记录。") }, func() {
				a.heading("运行记录")
				ui.For(indexedItems(runs.Get), func(item indexed[any]) int { return item.Index }, func(item indexed[any]) {
					run := object(item.Item)
					id, name, status := str(run["id"]), str(run["name"]), str(run["status"])
					if id == "" {
						return
					}
					ui.Row().Key("wf-run-"+id).Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
						a.action(name + " · " + workflowStatus(status)).Style(style.When(live(func() bool { return l.WorkflowSelected == id }), style.Background(style.Palette.Accent.Alpha(.15)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.34)), style.TextColor(style.Palette.Accent))).OnClick(tap(func() {
							l.WorkflowSelected = id
							a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(id))
						}))
						if status == "running" {
							a.action("取消运行").OnClick(tap(func() {
								a.requestConfirmation("取消工作流？", "已完成的操作不会撤销。", func() { a.workflowAction(id, "cancel", nil) })
							}))
						}
					})
				})
			})
		})
	})
	ui.Show(live(func() bool { return l.WorkflowSelected != "" }), func() {
		detail := derived(func() map[string]any { return object(l.Data["workflow-detail"]) })
		ui.Show(live(func() bool { return str(detail.Get()["id"]) == l.WorkflowSelected }), func() {
			status := derived(func() string { return str(detail.Get()["status"]) })
			finalResult := derived(func() string { return formatWorkflowPayload(detail.Get()["result"]) })
			actors := derived(func() map[string]any { return object(detail.Get()["sessions"]) })
			a.settingsCard("workflow-detail-card", func() {
				ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
					icon("activity")
					a.settingsTitle(live(func() string { return str(detail.Get()["name"]) }))
					remountOn(status.Get, func() { a.workflowStatusBadge(status.Peek()) })
					ui.Spacer()
					a.action("在工作区侧栏打开").OnClick(tap(func() { a.openWorkflowWorkbench(l.WorkflowSelected) }))
					ui.Show(live(func() bool { return finalResult.Get() != "" }), func() {
						a.action("复制结果").OnClick(tap(func() { c.WriteClipboard(finalResult.Get()); c.Toast(a.tr("已复制工作流结果")) }))
					})
					ui.Show(live(func() bool {
						value := status.Get()
						return value == "cancelled" || value == "interrupted" || value == "stopped"
					}), func() {
						a.action("恢复运行").OnClick(tap(func() {
							id := l.WorkflowSelected
							a.requestConfirmation("恢复工作流？", "未完成步骤可能重复执行写入或命令。请先检查执行记录。", func() { a.workflowAction(id, "resume", map[string]any{"acknowledge_incomplete_actions": true}) })
						}))
					})
				})
				ui.Show(live(func() bool { return str(detail.Get()["error"]) != "" }), func() {
					ui.Text(live(func() string { return str(detail.Get()["error"]) })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
				})
				// The timeline is a view of a workflow snapshot, not an input. Rebuild it only when the snapshot changes.
				remountOn(live(func() string { encoded, _ := json.Marshal(detail.Get()); return string(encoded) }), func() {
					stages, relations := projectWorkflow(detail.Peek())
					if len(stages) > 0 {
						workflowTimeline("wf-settings", stages, relations, status.Peek(), func(ac workflowActor) {
							a.Settings.Open = false
							a.openSessionSearchHit(sessionSearchHit{SessionID: ac.SessionID})
						})
					} else {
						ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
							for _, name := range sortedKeys(actors.Peek()) {
								sid := str(actors.Peek()[name])
								flatButton("user", name).Label("打开角色会话：" + name).Style(style.FontSize(11)).Disabled(sid == "" || !internalLinkID.MatchString(sid)).OnClick(tap(func() { a.Settings.Open = false; a.openSessionSearchHit(sessionSearchHit{SessionID: sid}) }))
							}
						})
					}
				})
				ui.Show(live(func() bool { return finalResult.Get() != "" }), func() {
					a.heading("最终结果")
					remountOn(finalResult.Get, func() { renderWorkflowPayload("wf-final-result", finalResult.Peek(), 360) })
				})
			})
			state := derived(func() map[string]any { return object(detail.Get()["state"]) })
			actorNames := derived(func() map[string]string {
				out := map[string]string{}
				for _, raw := range list(state.Get()["actors"]) {
					actor := object(raw)
					if site, name := str(actor["siteId"]), str(actor["name"]); site != "" && name != "" {
						out[site] = name
					}
				}
				return out
			})
			nodes := derived(func() []any { return list(state.Get()["nodes"]) })
			ui.Show(live(func() bool { return len(nodes.Get()) > 0 }), func() {
				a.settingsCard("workflow-steps-card", func() {
					a.settingsTitle("执行步骤")
					ui.For(indexedItems(nodes.Get), func(item indexed[any]) int { return item.Index }, func(item indexed[any]) {
						n, idx := object(item.Item), item.Index
						label := live(func() string {
							value := str(n["siteId"])
							if value == "" {
								value = str(n["site_id"])
							}
							if name := actorNames.Get()[str(n["actorSiteId"])]; name != "" {
								value = name + " / " + value
							}
							return value
						})
						nodeStatus, nodeResult, nodeErr := str(n["status"]), formatWorkflowPayload(n["result"]), formatWorkflowPayload(n["error"])
						row := ui.Column().Key(fmt.Sprintf("wf-node-%d", idx)).Style(style.Padding(8, 0, 4, 0), style.Gap(6))
						if idx > 0 {
							row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border))
						}
						row.Children(func() {
							ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
								ui.Text(label).Style(style.FontSize(13), style.FontWeight(500), style.Grow(1), style.MinWidth(0))
								a.workflowStatusBadge(nodeStatus)
							})
							if nodeErr != "" {
								ui.Text("错误："+nodeErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
							}
							if nodeResult != "" {
								ui.Show(live(func() bool { return finalResult.Get() != "" && nodeResult == finalResult.Get() }), func() {
									a.note("输出与上方「最终结果」一致。")
								}, func() {
									preview := nodeResult
									if runes := []rune(preview); len(runes) > 180 {
										preview = string(runes[:180]) + "…"
									}
									nativeDisclosure(fmt.Sprintf("wf-node-result-%d", idx), "查看步骤输出", func() { renderWorkflowPayload(fmt.Sprintf("wf-node-scroll-%d", idx), nodeResult, 240) })
									a.note(preview)
								})
							}
						})
					})
				})
			})
		})
	})
}
func (a *preview) workflowAction(id, action string, body any) {
	a.operation("workflow-action", "POST", "/dynamic-workflows/"+url.PathEscape(id)+"/"+action, body, func(any) {
		delete(a.Live.Data, "workflow-card/"+id)
		a.resource("workflows", "/dynamic-workflows")
		a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(id))
	})
}
func workflowStatus(v string) string {
	switch v {
	case "running":
		return "运行中"
	case "completed":
		return "已完成"
	case "failed", "errored":
		return "失败"
	case "cancelled", "stopped":
		return "已取消"
	case "interrupted":
		return "已中断"
	default:
		return v
	}
}
