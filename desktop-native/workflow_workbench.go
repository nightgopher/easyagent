package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
)

type workflowActorMeta struct {
	RunID           string
	RunName         string
	ParentSessionID string
	ActorName       string
}

// workflowActorSessionMap indexes all known dynamic workflow actor child
// sessions from the loaded workflow list and cached cards/details.
func (a *preview) workflowActorSessionMap() map[string]workflowActorMeta {
	l := a.Live
	if l == nil {
		return nil
	}
	out := map[string]workflowActorMeta{}
	record := func(run map[string]any) {
		if len(run) == 0 {
			return
		}
		runID := str(run["id"])
		runName := str(run["name"])
		parentID := str(run["parent_session_id"])
		for actorKey, rawSID := range object(run["sessions"]) {
			sid := str(rawSID)
			if sid == "" {
				continue
			}
			if _, exists := out[sid]; !exists {
				out[sid] = workflowActorMeta{
					RunID:           runID,
					RunName:         runName,
					ParentSessionID: parentID,
					ActorName:       actorKey,
				}
			}
		}
		state := object(run["state"])
		for _, raw := range list(state["actors"]) {
			actor := object(raw)
			sid := str(actor["sessionId"])
			if sid == "" {
				continue
			}
			name := str(actor["name"])
			if name == "" {
				name = str(actor["siteId"])
			}
			out[sid] = workflowActorMeta{
				RunID:           runID,
				RunName:         runName,
				ParentSessionID: parentID,
				ActorName:       name,
			}
		}
	}
	for _, raw := range list(object(l.Data["workflows"])["runs"]) {
		record(object(raw))
	}
	record(object(l.Data["workflow-detail"]))
	for k, v := range l.Data {
		if strings.HasPrefix(k, "workflow-card/") {
			record(object(v))
		}
	}
	return out
}

func (a *preview) openWorkflowWorkbench(runID string) {
	if a.Live == nil {
		return
	}
	a.Settings.Open = false
	if runID != "" {
		a.Live.WorkflowSelected = runID
	}
	a.openResource("workflow")
	if a.Live.Client != nil {
		a.resource("workflows", "/dynamic-workflows")
		if a.Live.WorkflowSelected != "" {
			a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(a.Live.WorkflowSelected))
		}
	}
}

// prettyJSONMessage checks whether text is a standalone JSON object or array
// and returns a 2-space indented version plus a compact summary.
func prettyJSONMessage(text string) (formatted string, summary string, ok bool) {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) < 2 {
		return "", "", false
	}
	first := trimmed[0]
	if first != '{' && first != '[' {
		return "", "", false
	}
	if !json.Valid([]byte(trimmed)) {
		return "", "", false
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(trimmed), "", "  "); err != nil {
		return "", "", false
	}
	if first == '{' {
		var m map[string]any
		if json.Unmarshal([]byte(trimmed), &m) == nil {
			return buf.String(), fmt.Sprintf("JSON 对象 · %d 个字段", len(m)), true
		}
	} else {
		var arr []any
		if json.Unmarshal([]byte(trimmed), &arr) == nil {
			return buf.String(), fmt.Sprintf("JSON 数组 · %d 项", len(arr)), true
		}
	}
	return buf.String(), "JSON 数据", true
}

func renderWorkflowPayload(c *ui.Context, key, raw string, maxHeight float32) {
	if formatted, _, ok := prettyJSONMessage(raw); ok {
		ui.Scroll(c.Key(key)).MaxHeight(maxHeight).Padding(10, 12).Radius(8).Background(c.Theme().Background.Alpha(.55)).Border(1, c.Theme().Border).Children(func() {
			ui.Text(c, formatted).Font("monospace").FontSize(11).LineHeight(1.5).Selectable()
		})
		return
	}
	ui.Scroll(c.Key(key)).MaxHeight(maxHeight).Padding(12, 14).Radius(8).Background(c.Theme().Background.Alpha(.55)).Border(1, c.Theme().Border).Children(func() {
		renderMarkdown(c, raw)
	})
}

func (a *preview) renderStructuredJSONCard(c *ui.Context, key, formatted, summary string) {
	root := ui.Column(c.Key(key)).FillWidth().MinWidth(0).Radius(8).Background(c.Theme().Surface).Border(1, c.Theme().Border)
	expanded := ui.Local(root, "open", func() bool { return true })
	root.Children(func() {
		ui.Row(c).Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			icon(c, "code")
			ui.Text(c, "结构化 JSON 输出").FontSize(12).FontWeight(600)
			ui.Text(c, summary).FontSize(11).TextColor(c.Theme().TextMuted).MinWidth(0).Grow(1).SingleLine()
			toggleLabel := "收起"
			if !*expanded {
				toggleLabel = "展开"
			}
			flatButton(c, "", toggleLabel).FontSize(11).OnClick(func() { *expanded = !*expanded })
			flatButton(c, "copy", "复制 JSON").FontSize(11).OnClick(func() {
				c.WriteClipboard(formatted)
				c.Toast(a.tr("已复制 JSON"))
			})
		})
		if *expanded {
			ui.Scroll(c.Key(key+"-body")).MaxHeight(360).Padding(10, 12).BorderWidth(1, 0, 0, 0).BorderColor(c.Theme().Border).Background(c.Theme().Background.Alpha(.55)).Children(func() {
				ui.Text(c, formatted).Font("monospace").FontSize(11).LineHeight(1.5).Selectable()
			})
		}
	})
}

// workflowTimeline renders a ZCode-inspired horizontal track timeline:
// dependency arcs above + phase station cards + clickable actor pills.
func workflowTimeline(c *ui.Context, keyPrefix string, stages []workflowStage, relations []workflowRelation, runStatus string, onOpenActor func(workflowActor)) {
	if len(stages) == 0 {
		return
	}
	ui.ScrollHorizontal(c.Key(keyPrefix+"-scroll")).FillWidth().Padding(10, 12).Radius(8).Background(c.Theme().Background.Alpha(.45)).Border(1, c.Theme().Border).Children(func() {
		ui.Column(c).Gap(6).Children(func() {
			workflowGraph(c, stages, relations)
			ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
				for idx, stage := range stages {
					st := stage
					if idx > 0 {
						ui.Column(c.Key(fmt.Sprintf("%s-conn-%d", keyPrefix, idx))).Padding(18, 0, 0, 0).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "→").FontSize(12).TextColor(c.Theme().TextMuted.Alpha(.7))
						})
					}
					borderColor := c.Theme().Border
					bgColor := c.Theme().Surface.Alpha(.75)
					if st.Status == "running" {
						borderColor = c.Theme().Accent.Alpha(.55)
						bgColor = c.Theme().Accent.Alpha(.07)
					} else if st.Status == "failed" || st.Status == "errored" {
						borderColor = c.Theme().Danger.Alpha(.45)
					}
					ui.Column(c.Key(keyPrefix+"-stage-"+st.ID)).MinWidth(164).MaxWidth(230).Padding(10, 12).Gap(7).Radius(8).Background(bgColor).Border(1, borderColor).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "●").FontSize(9).TextColor(workflowColor(c, st.Status))
							ui.Text(c, st.Name).FontSize(12).FontWeight(600).MinWidth(0).Grow(1).SingleLine().Tooltip(st.Name)
						})
						ui.Text(c, workflowDisplayStatus(st.Status, runStatus)).FontSize(10).TextColor(c.Theme().TextMuted)
						for _, actor := range st.Actors {
							ac := actor
							label := ac.Name
							if label == "" {
								label = "角色"
							}
							display := label
							if ac.Status != "" {
								display += " · " + workflowDisplayStatus(ac.Status, runStatus)
							}
							canOpen := ac.SessionID != "" && internalLinkID.MatchString(ac.SessionID) && onOpenActor != nil
							pill := ui.ButtonBase(c.Key(keyPrefix+"-actor-"+ac.SessionID+label)).Label("打开角色会话："+label).FillWidth().Padding(5, 8).Gap(6).Radius(6).Background(c.Theme().Background.Alpha(.7)).Border(1, c.Theme().Border).Disabled(!canOpen)
							pill.Children(func() {
								ui.Text(c, "●").FontSize(8).TextColor(workflowColor(c, ac.Status))
								icon(c, "user")
								ui.Text(c, display).FontSize(11).MinWidth(0).Grow(1).SingleLine().Tooltip(display)
							})
							pill.OnClick(func() {
								if onOpenActor != nil {
									onOpenActor(ac)
								}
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
		ui.Text(c, "流转关系 · "+strings.Join(parts, "  ·  ")).FontSize(11).TextColor(c.Theme().TextMuted).MaxLines(2)
	}
}

func workflowResultSnippet(result any) string {
	raw := formatWorkflowPayload(result)
	if raw == "" || raw == "null" {
		return ""
	}
	// Flatten newlines for compact single/two-line strip preview.
	flat := strings.Join(strings.Fields(raw), " ")
	runes := []rune(flat)
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return flat
}

func (a *preview) workflowWorkbench(c *ui.Context) {
	l := a.Live
	if l == nil {
		return
	}
	data := object(l.Data["workflows"])
	runs := list(data["runs"])
	curSessionID := a.current().RemoteID

	// Prioritize runs belonging to the current session (or its parent).
	parentID := a.current().ParentSessionID
	var currentRuns, otherRuns []map[string]any
	for _, raw := range runs {
		run := object(raw)
		if str(run["id"]) == "" {
			continue
		}
		rp := str(run["parent_session_id"])
		if (curSessionID != "" && rp == curSessionID) || (parentID != "" && rp == parentID) {
			currentRuns = append(currentRuns, run)
		} else {
			otherRuns = append(otherRuns, run)
		}
	}
	ordered := append(currentRuns, otherRuns...)

	// Auto-select the first available run when opening the workbench tab directly.
	if l.WorkflowSelected == "" && len(ordered) > 0 {
		l.WorkflowSelected = str(ordered[0]["id"])
		if l.Client != nil && !l.Loading["workflow-detail"] {
			a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(l.WorkflowSelected))
		}
	}

	ui.Scroll(c.Key("workflow-workbench-scroll")).Grow(1).MinHeight(0).Padding(12).Children(func() {
		ui.Column(c).Gap(14).MinWidth(0).Children(func() {
			if err := str(l.ResourceErrors["workflows"]); err != "" {
				ui.Text(c, err).FontSize(12).TextColor(c.Theme().Danger)
			}
			if len(ordered) == 0 {
				ui.Column(c).Padding(20, 14).Gap(8).Radius(10).Background(c.Theme().Surface).Border(1, c.Theme().Border).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						icon(c, "activity")
						ui.Text(c, "暂无动态工作流运行").FontSize(13).FontWeight(600)
					})
					ui.Text(c, "在编程会话或管家对话中输入 /workflow 与任务，即可启动多角色协作并在此实时查看时间线与产物。").FontSize(12).TextColor(c.Theme().TextMuted).LineHeight(1.5)
				})
				return
			}

			// Run picker strip.
			ui.Column(c).Gap(6).MinWidth(0).Children(func() {
				ui.Text(c, fmt.Sprintf("运行记录（%d）", len(ordered))).FontSize(11).FontWeight(600).TextColor(c.Theme().TextMuted)
				ui.ScrollHorizontal(c.Key("wf-wb-runs")).FillWidth().Children(func() {
					ui.Row(c).Gap(6).Children(func() {
						for _, run := range ordered {
							id, name, st := str(run["id"]), str(run["name"]), str(run["status"])
							if name == "" {
								name = id
							}
							selected := l.WorkflowSelected == id
							chip := ui.ButtonBase(c.Key("wf-wb-chip-"+id)).Label(name+" · "+workflowStatus(st)).Padding(6, 10).Gap(6).Radius(7).Background(c.Theme().Surface).Border(1, c.Theme().Border)
							if selected {
								chip.Background(c.Theme().Accent.Alpha(.14)).Border(1, c.Theme().Accent.Alpha(.45))
							}
							chip.Children(func() {
								ui.Text(c, "●").FontSize(8).TextColor(workflowColor(c, st))
								ui.Text(c, name).FontSize(11).FontWeight(500).SingleLine()
								ui.Text(c, workflowStatus(st)).FontSize(10).TextColor(c.Theme().TextMuted).SingleLine()
							})
							chip.OnClick(func() {
								l.WorkflowSelected = id
								a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(id))
							})
						}
					})
				})
			})

			detail := object(l.Data["workflow-detail"])
			if str(detail["id"]) != l.WorkflowSelected {
				// Fallback to cached conversation card if detail is still loading.
				if cached := object(l.Data["workflow-card/"+l.WorkflowSelected]); str(cached["id"]) == l.WorkflowSelected {
					detail = cached
				} else {
					ui.Text(c, "正在加载工作流详情…").FontSize(12).TextColor(c.Theme().TextMuted)
					return
				}
			}

			runID := str(detail["id"])
			status := str(detail["status"])
			finalResult := formatWorkflowPayload(detail["result"])
			stages, relations := projectWorkflow(detail)
			state := object(detail["state"])
			nodes := list(state["nodes"])
			actorRows := list(state["actors"])
			runParent := str(detail["parent_session_id"])

			// Status header card.
			ui.Column(c).Padding(12, 14).Gap(10).Radius(10).Background(c.Theme().Surface).Border(1, c.Theme().Border).Children(func() {
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					icon(c, "activity")
					ui.Text(c, str(detail["name"])).FontSize(14).FontWeight(600).MinWidth(0).Grow(1)
					a.workflowStatusBadge(c, status)
				})
				summary := fmt.Sprintf("%d 个阶段 · %d 个角色 · %d 个步骤", len(stages), len(actorRows), len(nodes))
				ui.Text(c, summary).FontSize(11).TextColor(c.Theme().TextMuted)
				ui.Row(c).Wrap().Gap(6).Children(func() {
					if finalResult != "" {
						a.action(c, "复制结果").OnClick(func() {
							c.WriteClipboard(finalResult)
							c.Toast(a.tr("已复制工作流结果"))
						})
					}
					if status == "running" {
						a.action(c, "取消运行").OnClick(func() {
							a.requestConfirmation("取消工作流？", "已完成的操作不会撤销。", func() { a.workflowAction(runID, "cancel", nil) })
						})
					}
					if status == "cancelled" || status == "interrupted" || status == "stopped" {
						a.action(c, "恢复运行").OnClick(func() {
							a.requestConfirmation("恢复工作流？", "未完成步骤可能重复执行写入或命令。请先检查执行记录。", func() {
								a.workflowAction(runID, "resume", map[string]any{"acknowledge_incomplete_actions": true})
							})
						})
					}
					if runParent != "" && runParent != curSessionID && internalLinkID.MatchString(runParent) {
						a.action(c, "回到发起会话").OnClick(func() {
							a.openSessionSearchHit(sessionSearchHit{SessionID: runParent})
						})
					}
				})
				if e := str(detail["error"]); e != "" {
					ui.Text(c, e).FontSize(12).TextColor(c.Theme().Danger)
				}
			})

			// Track Timeline.
			if len(stages) > 0 {
				ui.Column(c).Gap(6).MinWidth(0).Children(func() {
					ui.Text(c, "阶段时间线").FontSize(11).FontWeight(600).TextColor(c.Theme().TextMuted)
					workflowTimeline(c, "wf-wb", stages, relations, status, func(ac workflowActor) {
						a.openSessionSearchHit(sessionSearchHit{SessionID: ac.SessionID})
					})
				})
			}

			// Final Result / Artifact section.
			if finalResult != "" {
				ui.Column(c).Gap(6).MinWidth(0).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "产物与最终结果").FontSize(11).FontWeight(600).TextColor(c.Theme().TextMuted)
						ui.Spacer(c)
						flatButton(c, "copy", "复制").FontSize(11).OnClick(func() {
							c.WriteClipboard(finalResult)
							c.Toast(a.tr("已复制工作流结果"))
						})
					})
					renderWorkflowPayload(c, "wf-wb-result", finalResult, 340)
				})
			}

			// Execution Steps Spine.
			if len(nodes) > 0 {
				actorNames := map[string]string{}
				for _, v := range actorRows {
					actor := object(v)
					site, name := str(actor["siteId"]), str(actor["name"])
					if site != "" && name != "" {
						actorNames[site] = name
					}
				}
				ui.Column(c).Padding(12, 14).Gap(8).Radius(10).Background(c.Theme().Surface).Border(1, c.Theme().Border).Children(func() {
					ui.Text(c, fmt.Sprintf("执行步骤（%d）", len(nodes))).FontSize(12).FontWeight(600)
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
						row := ui.Column(c.Key(fmt.Sprintf("wf-wb-node-%d", idx))).Padding(8, 0, 4, 0).Gap(6)
						if idx > 0 {
							row.BorderWidth(1, 0, 0, 0).BorderColor(c.Theme().Border)
						}
						row.Children(func() {
							ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, "●").FontSize(8).TextColor(workflowColor(c, nodeStatus))
								ui.Text(c, label).FontSize(12).FontWeight(500).Grow(1).MinWidth(0)
								a.workflowStatusBadge(c, nodeStatus)
							})
							if nodeErr != "" {
								ui.Text(c, "错误："+nodeErr).FontSize(11).TextColor(c.Theme().Danger)
							}
							if nodeResult != "" {
								if finalResult != "" && nodeResult == finalResult {
									ui.Text(c, "输出与上方「产物与最终结果」一致。").FontSize(11).TextColor(c.Theme().TextMuted)
								} else {
									nativeDisclosure(c, fmt.Sprintf("wf-wb-node-res-%d", idx), "查看步骤输出", func() {
										renderWorkflowPayload(c, fmt.Sprintf("wf-wb-node-scroll-%d", idx), nodeResult, 220)
									})
								}
							}
						})
					}
				})
			}
		})
	})
}
