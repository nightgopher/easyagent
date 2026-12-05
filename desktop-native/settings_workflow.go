package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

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

func (a *preview) workflowStatusBadge(c *ui.Context, status string) {
	label := workflowStatus(status)
	switch status {
	case "running", "completed":
		a.accentBadge(c, label)
	case "failed", "errored":
		ui.Text(c, a.tr(label)).FontSize(10).Padding(2, 7).Radius(4).Background(c.Theme().Danger.Alpha(.16)).TextColor(c.Theme().Danger).SingleLine()
	default:
		a.businessBadge(c, label)
	}
}

func (a *preview) liveWorkflowSettings(c *ui.Context) {
	l := a.Live
	data := object(l.Data["workflows"])
	a.settingsCard(c, "workflows-list-card", func() {
		a.note(c, "在编程会话或管家对话中输入 /workflow 和任务；管家会新建编程会话承接。运行主机需要 Node.js 22.13 或更高版本。运行中的状态每 3 秒更新。")
		if err := str(l.ResourceErrors["workflows"]); err != "" {
			ui.Text(c, err).FontSize(12).TextColor(c.Theme().Danger)
			return
		}
		if !boolean(data["available"]) && str(data["error"]) != "" {
			a.note(c, str(data["error"]))
		}
		runs := list(data["runs"])
		if len(runs) == 0 {
			a.note(c, "还没有工作流运行记录。")
			return
		}
		a.heading(c, "运行记录")
		for _, v := range runs {
			run := object(v)
			id, name, status := str(run["id"]), str(run["name"]), str(run["status"])
			if id == "" {
				continue
			}
			selected := l.WorkflowSelected == id
			ui.Row(c.Key("wf-run-"+id)).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				btn := a.action(c, name+" · "+workflowStatus(status))
				if selected {
					btn.Background(c.Theme().Accent.Alpha(.15)).Border(1, c.Theme().Accent.Alpha(.34)).TextColor(c.Theme().Accent)
				}
				btn.OnClick(func() {
					l.WorkflowSelected = id
					a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(id))
				})
				if status == "running" {
					a.action(c, "取消运行").OnClick(func() {
						a.requestConfirmation("取消工作流？", "已完成的操作不会撤销。", func() { a.workflowAction(id, "cancel", nil) })
					})
				}
			})
		}
	})
	if l.WorkflowSelected == "" {
		return
	}
	detail := object(l.Data["workflow-detail"])
	if str(detail["id"]) != l.WorkflowSelected {
		return
	}
	status := str(detail["status"])
	finalResult := formatWorkflowPayload(detail["result"])
	stages, relations := projectWorkflow(detail)
	actors := object(detail["sessions"])

	a.settingsCard(c, "workflow-detail-card", func() {
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			icon(c, "activity")
			a.heading(c, str(detail["name"]))
			a.workflowStatusBadge(c, status)
			ui.Spacer(c)
			if finalResult != "" {
				a.action(c, "复制结果").OnClick(func() {
					c.WriteClipboard(finalResult)
					c.Toast(a.tr("已复制工作流结果"))
				})
			}
			if status == "cancelled" || status == "interrupted" || status == "stopped" {
				a.action(c, "恢复运行").OnClick(func() {
					id := l.WorkflowSelected
					a.requestConfirmation("恢复工作流？", "未完成步骤可能重复执行写入或命令。请先检查执行记录。", func() { a.workflowAction(id, "resume", map[string]any{"acknowledge_incomplete_actions": true}) })
				})
			}
		})
		if e := str(detail["error"]); e != "" {
			ui.Text(c, e).FontSize(12).TextColor(c.Theme().Danger)
		}
		if len(stages) > 0 {
			ui.ScrollHorizontal(c.Key("wf-settings-graph")).FillWidth().Padding(8, 10).Radius(8).Background(c.Theme().Background.Alpha(.45)).Border(1, c.Theme().Border).Children(func() {
				ui.Column(c).Gap(3).Children(func() {
					workflowGraph(c, stages, relations)
					ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
						for _, stage := range stages {
							st := stage
							ui.Column(c.Key("wf-stage-"+st.ID)).Width(154).Gap(6).Children(func() {
								ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
									ui.Text(c, "●").FontSize(9).TextColor(workflowColor(c, st.Status))
									ui.Text(c, st.Name).FontSize(12).FontWeight(600).MinWidth(0).SingleLine().Tooltip(st.Name)
								})
								ui.Text(c, workflowDisplayStatus(st.Status, status)).FontSize(11).TextColor(c.Theme().TextMuted)
								for _, actor := range st.Actors {
									ac := actor
									label := ac.Name
									if label == "" {
										label = "角色"
									}
									display := label
									if ac.Status != "" {
										display += " · " + workflowDisplayStatus(ac.Status, status)
									}
									button := flatButton(c.Key("wf-actor-"+ac.SessionID+label), "user", display).Label("打开角色会话：" + label).Justify(ui.Start).FontSize(11).MaxWidth(150).Disabled(ac.SessionID == "" || !internalLinkID.MatchString(ac.SessionID))
									button.OnClick(func() {
										a.Settings.Open = false
										a.openSessionSearchHit(sessionSearchHit{SessionID: ac.SessionID})
									})
								}
							})
						}
					})
				})
			})
			if len(relations) > 0 {
				parts := make([]string, 0, len(relations))
				for _, edge := range relations[:min(len(relations), 6)] {
					part := edge.From + " → " + edge.To
					if edge.Certainty == "maybe" {
						part += "（可能）"
					}
					parts = append(parts, part)
				}
				if len(relations) > 6 {
					parts = append(parts, fmt.Sprintf("另有 %d 条", len(relations)-6))
				}
				a.note(c, "流转关系 · "+strings.Join(parts, "  ·  "))
			}
		} else if len(actors) > 0 {
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for _, name := range sortedKeys(actors) {
					sid := str(actors[name])
					n := name
					btn := flatButton(c.Key("wf-sess-"+sid), "user", n).Label("打开角色会话：" + n).FontSize(11).Disabled(sid == "" || !internalLinkID.MatchString(sid))
					btn.OnClick(func() {
						a.Settings.Open = false
						a.openSessionSearchHit(sessionSearchHit{SessionID: sid})
					})
				}
			})
		}
		if finalResult != "" {
			a.heading(c, "最终结果")
			ui.Scroll(c.Key("wf-final-result")).MaxHeight(320).Padding(10, 12).Radius(8).Background(c.Theme().Background.Alpha(.55)).Border(1, c.Theme().Border).Children(func() {
				ui.Text(c, finalResult).FontSize(12).LineHeight(1.65).Selectable()
			})
		}
	})

	state := object(detail["state"])
	actorNames := map[string]string{}
	for _, v := range list(state["actors"]) {
		actor := object(v)
		site := str(actor["siteId"])
		name := str(actor["name"])
		if site != "" && name != "" {
			actorNames[site] = name
		}
	}
	nodes := list(state["nodes"])
	if len(nodes) > 0 {
		a.settingsCard(c, "workflow-steps-card", func() {
			a.heading(c, "执行步骤")
			for idx, v := range nodes {
				n := object(v)
				label := str(n["siteId"])
				if label == "" {
					label = str(n["site_id"])
				}
				nodeStatus := str(n["status"])
				if name := actorNames[str(n["actorSiteId"])]; name != "" {
					label = name + " / " + label
				}
				nodeResult := formatWorkflowPayload(n["result"])
				nodeErr := formatWorkflowPayload(n["error"])
				row := ui.Column(c.Key(fmt.Sprintf("wf-node-%d", idx))).Padding(8, 0, 4, 0).Gap(6)
				if idx > 0 {
					row.BorderWidth(1, 0, 0, 0).BorderColor(c.Theme().Border)
				}
				row.Children(func() {
					ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, label).FontSize(13).FontWeight(500).Grow(1).MinWidth(0)
						a.workflowStatusBadge(c, nodeStatus)
					})
					if nodeErr != "" {
						ui.Text(c, "错误："+nodeErr).FontSize(12).TextColor(c.Theme().Danger)
					}
					if nodeResult != "" {
						if finalResult != "" && nodeResult == finalResult {
							a.note(c, "输出与上方「最终结果」一致。")
						} else {
							previewText := nodeResult
							if runes := []rune(previewText); len(runes) > 180 {
								previewText = string(runes[:180]) + "…"
							}
							nativeDisclosure(c, fmt.Sprintf("wf-node-result-%d", idx), "查看步骤输出", func() {
								ui.Scroll(c.Key(fmt.Sprintf("wf-node-scroll-%d", idx))).MaxHeight(220).Padding(8, 10).Radius(6).Background(c.Theme().Background.Alpha(.55)).Border(1, c.Theme().Border).Children(func() {
									ui.Text(c, nodeResult).FontSize(12).LineHeight(1.6).Selectable()
								})
							})
							a.note(c, previewText)
						}
					}
				})
			}
		})
	}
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
