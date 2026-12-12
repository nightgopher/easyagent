package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"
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

func renderWorkflowPayload(key, raw string, maxHeight float32) {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if formatted, _, ok := prettyJSONMessage(raw); ok {
		// TODO(mygo 1.0): .Background(s.Palette.Background.Alpha(.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Key(key).Style(s.MaxHeight(maxHeight), s.Padding(10, 12), s.Radius(8), s.Background(s.Palette.Background.Alpha(.55)), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text(formatted).Style(s.Font("monospace"), s.FontSize(11), s.LineHeight(1.5)).Selectable()
		})
		return
	}
	// TODO(mygo 1.0): .Background(s.Palette.Background.Alpha(.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Key(key).Style(s.MaxHeight(maxHeight), s.Padding(12, 14), s.Radius(8), s.Background(s.Palette.Background.Alpha(.55)), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		renderMarkdown(raw)
	})
}

func (a *preview) renderStructuredJSONCard(key, formatted, summary string) {
	c := ui.Current()
	root := ui.Column().Key(key).Style(s.Width(s.Fill), s.MinWidth(0), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	expanded := ui.NewSignal(true)
	root.Children(func() {
		ui.Row().Style(s.Padding(8, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
			icon("code")
			ui.Text("结构化 JSON 输出").Style(s.FontSize(12), s.FontWeight(600))
			ui.Text(summary).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MinWidth(0), s.Grow(1), s.SingleLine(true))
			flatButton("", func() string {
				if expanded.Get() {
					return "收起"
				}
				return "展开"
			}).Expanded(expanded.Get).Style(s.FontSize(11)).OnClick(func() { expanded.Update(func(value bool) bool { return !value }) })
			flatButton("copy", "复制 JSON").Style(s.FontSize(11)).OnClick(tap(func() {
				c.WriteClipboard(formatted)
				c.Toast(a.tr("已复制 JSON"))
			}))
		})
		ui.Show(expanded, func() {
			ui.ScrollView().Key(key+"-body").Style(s.MaxHeight(360), s.Padding(10, 12), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Background.Alpha(.55)), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(formatted).Style(s.Font("monospace"), s.FontSize(11), s.LineHeight(1.5)).Selectable()
			})
		})
	})
}

// workflowTimeline renders a ZCode-inspired horizontal track timeline:
// dependency arcs above + phase station cards + clickable actor pills.
func workflowTimeline(keyPrefix string, stages []workflowStage, relations []workflowRelation, runStatus string, onOpenActor func(workflowActor)) {
	if len(stages) == 0 {
		return
	}
	// TODO(mygo 1.0): .Background(s.Palette.Background.Alpha(.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Padding(10, 12), s.Radius(8), s.Background(s.Palette.Background.Alpha(.45)), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Key(keyPrefix + "-scroll").Children(func() {
		ui.Column().Style(s.Gap(6)).Children(func() {
			workflowGraph(stages, relations)
			ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
				ui.For(indexedItems(func() []workflowStage { return stages }), func(row indexed[workflowStage]) int { return row.Index }, func(row indexed[workflowStage]) {
					idx, stage := row.Index, row.Item

					st := stage
					if idx > 0 {
						ui.Column().Key(fmt.Sprintf("%s-conn-%d", keyPrefix, idx)).Style(s.Padding(18, 0, 0, 0), s.Align(s.Center)).Children(func() {
							// TODO(mygo 1.0): .TextColor(s.Palette.TextMuted.Alpha(.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text("→").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted.Alpha(.7)))
						})
					}
					borderColor := s.Palette.Border
					bgColor := s.Palette.Surface.Alpha(.75)
					if st.Status == "running" {
						borderColor = s.Palette.Accent.Alpha(.55)
						bgColor = s.Palette.Accent.Alpha(.07)
					} else if st.Status == "failed" || st.Status == "errored" {
						borderColor = s.Palette.Danger.Alpha(.45)
					}
					ui.Column().Key(keyPrefix+"-stage-"+st.ID).Style(s.MinWidth(164), s.MaxWidth(230), s.Padding(10, 12), s.Gap(7), s.Radius(8), s.Background(bgColor), s.BorderWidth(1), s.BorderColor(borderColor)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							// TODO(mygo 1.0): .TextColor(workflowColor(st.Status)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text("●").Style(s.FontSize(9), s.TextColor(live(func() s.Color { return workflowColor(st.Status) })))
							ui.Text(live(func() string { return st.Name })).Style(s.FontSize(12), s.FontWeight(600), s.MinWidth(0), s.Grow(1), s.SingleLine(true)).Tooltip(live(func() string { return st.Name }))
						})
						ui.Text(live(func() string { return workflowDisplayStatus(st.Status, runStatus) })).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
						ui.For(indexedItems(func() []workflowActor { return st.Actors }), func(entry indexed[workflowActor]) int { return entry.Index }, func(entry indexed[workflowActor]) {
							_, actor := entry.Index, entry.Item

							ac := actor
							label := ac.Name
							if label == "" {
								label = "角色"
							}
							display := derived(func() string {
								display := label
								if ac.Status != "" {
									display += " · " + workflowDisplayStatus(ac.Status, runStatus)
								}
								return display
							})
							canOpen := derived(func() bool {
								return ac.SessionID != "" && internalLinkID.MatchString(ac.SessionID) && onOpenActor != nil
							})
							// TODO(mygo 1.0): .Background(s.Palette.Background.Alpha(.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							pill := ui.ButtonBase().Key(keyPrefix+"-actor-"+ac.SessionID+label).Label("打开角色会话："+label).Style(s.Width(s.Fill), s.Padding(5, 8), s.Gap(6), s.Radius(6), s.Background(s.Palette.Background.Alpha(.7)), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Disabled(!canOpen.Peek())
							pill.Children(func() {
								// TODO(mygo 1.0): .TextColor(workflowColor(ac.Status)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text("●").Style(s.FontSize(8), s.TextColor(live(func() s.Color { return workflowColor(ac.Status) })))
								icon("user")
								ui.Text(display.Get).Style(s.FontSize(11), s.MinWidth(0), s.Grow(1), s.SingleLine(true)).Tooltip(display.Get)
							})
							pill.OnClick(tap(func() {
								if onOpenActor != nil {
									onOpenActor(ac)
								}
							}))

						})
					})

				})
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
		ui.Text("流转关系 · "+strings.Join(parts, "  ·  ")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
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

// workflowViewKey snapshots JSON-backed data so in-place cache updates also
// rebuild the portions of the UI that project a workflow graph.
func workflowViewKey(values ...any) string {
	data, _ := json.Marshal(values)
	return string(data)
}

func (a *preview) workflowWorkbench() {
	c := ui.Current()
	l := a.Live
	ui.Show(live(func() bool { return l != nil }), func() {
		remountOn(func() string {
			return workflowViewKey(l.Data["workflows"], l.WorkflowSelected, l.Data["workflow-detail"], l.Data["workflow-card/"+l.WorkflowSelected], l.ResourceErrors["workflows"], l.ResourceErrors["workflow-detail"], l.ResourceErrors["workflow-action"], a.current().RemoteID, a.current().ParentSessionID)
		}, func() {
			data := derived(func() map[string]any { return object(l.Data["workflows"]) })
			runs := derived(func() []any { return list(data.Peek()["runs"]) })
			curSessionID := derived(func() string { return a.current().RemoteID })

			// Prioritize runs belonging to the current session (or its parent).
			parentID := derived(func() string { return a.current().ParentSessionID })
			var currentRuns, otherRuns []map[string]any
			for _, raw := range runs.Peek() {
				run := derived(func() map[string]any { return object(raw) })
				if str(run.Peek()["id"]) == "" {
					continue
				}
				rp := derived(func() string { return str(run.Peek()["parent_session_id"]) })
				if (curSessionID.Peek() != "" && rp.Peek() == curSessionID.Peek()) || (parentID.Peek() != "" && rp.Peek() == parentID.Peek()) {
					currentRuns = append(currentRuns, run.Peek())
				} else {
					otherRuns = append(otherRuns, run.Peek())
				}
			}
			ordered := derived(func() []map[string]any { return append(currentRuns, otherRuns...) })

			// Auto-select the first available run when opening the workbench tab directly.
			ui.Show(live(func() bool { return l.WorkflowSelected == "" && len(ordered.Get()) > 0 }), func() {

				l.WorkflowSelected = str(ordered.Peek()[0]["id"])
				ui.Show(live(func() bool { return l.Client != nil && !l.Loading["workflow-detail"] }), func() {

					a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(l.WorkflowSelected))

				})

			})

			ui.ScrollView().Key("workflow-workbench-scroll").Style(s.Grow(1), s.MinHeight(0), s.Padding(12)).Children(func() {
				ui.Column().Style(s.Gap(14), s.MinWidth(0)).Children(func() {
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if err := l.ResourceErrors["workflows"]; err != "" {
						ui.Text(err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					}
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if len(ordered.Peek()) == 0 {
						ui.Column().Style(s.Padding(20, 14), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								icon("activity")
								ui.Text("暂无动态工作流运行").Style(s.FontSize(13), s.FontWeight(600))
							})
							ui.Text("在编程会话或管家对话中输入 /workflow 与任务，即可启动多角色协作并在此实时查看时间线与产物。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.5))
						})
						return
					}

					// Run picker strip.
					ui.Column().Style(s.Gap(6), s.MinWidth(0)).Children(func() {
						ui.Textf("运行记录（%d）", len(ordered.Peek())).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
						ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill)).Key("wf-wb-runs").Children(func() {
							ui.Row().Style(s.Gap(6)).Children(func() {
								ui.For(indexedItems(func() []map[string]any { return ordered.Peek() }), func(entry indexed[map[string]any]) int { return entry.Index }, func(entry indexed[map[string]any]) {
									_, run := entry.Index, entry.Item

									id, name, st := str(run["id"]), str(run["name"]), str(run["status"])
									if name == "" {
										name = id
									}
									selected := derived(func() bool { return l.WorkflowSelected == id })
									chip := ui.ButtonBase().Key("wf-wb-chip-"+id).Label(name+" · "+workflowStatus(st)).Style(s.Padding(6, 10), s.Gap(6), s.Radius(7), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.When(selected.Get, s.Background(s.Palette.Accent.Alpha(.14)), s.BorderColor(s.Palette.Accent.Alpha(.45))))
									chip.Children(func() {
										// TODO(mygo 1.0): .TextColor(workflowColor(st)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										ui.Text("●").Style(s.FontSize(8), s.TextColor(workflowColor(st)))
										ui.Text(name).Style(s.FontSize(11), s.FontWeight(500), s.SingleLine(true))
										ui.Text(workflowStatus(st)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
									})
									chip.OnClick(tap(func() {
										l.WorkflowSelected = id
										a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(id))
									}))

								})
							})
						})
					})

					if err := l.ResourceErrors["workflow-detail"]; err != "" {
						ui.Text(err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					}
					if err := l.ResourceErrors["workflow-action"]; err != "" {
						ui.Text(err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					}
					detail := object(l.Data["workflow-detail"])
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if str(detail["id"]) != l.WorkflowSelected {
						// Fallback to cached conversation card if detail is still loading.
						if cached := object(l.Data["workflow-card/"+l.WorkflowSelected]); str(cached["id"]) == l.WorkflowSelected {
							detail = cached
						} else {
							ui.Text("正在加载工作流详情…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							return
						}
					}

					runID := derived(func() string { return str(detail["id"]) })
					status := derived(func() string { return str(detail["status"]) })
					finalResult := derived(func() string { return formatWorkflowPayload(detail["result"]) })
					stages, relations := projectWorkflow(detail)
					state := derived(func() map[string]any { return object(detail["state"]) })
					nodes := derived(func() []any { return list(state.Peek()["nodes"]) })
					actorRows := derived(func() []any { return list(state.Peek()["actors"]) })
					runParent := derived(func() string { return str(detail["parent_session_id"]) })

					// Status header card.
					ui.Column().Style(s.Padding(12, 14), s.Gap(10), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
						ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
							icon("activity")
							ui.Text(str(detail["name"])).Style(s.FontSize(14), s.FontWeight(600), s.MinWidth(0), s.Grow(1))
							a.workflowStatusBadge(status.Peek())
						})
						summary := derived(func() string {
							return fmt.Sprintf("%d 个阶段 · %d 个角色 · %d 个步骤", len(stages), len(actorRows.Peek()), len(nodes.Peek()))
						})
						ui.Text(summary.Get).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
							if finalResult.Peek() != "" {
								a.action("复制结果").OnClick(tap(func() {
									c.WriteClipboard(finalResult.Get())
									c.Toast(a.tr("已复制工作流结果"))
								}))
							}
							if status.Peek() == "running" {
								a.action("取消运行").OnClick(tap(func() {
									id := runID.Get()
									a.requestConfirmation("取消工作流？", "已完成的操作不会撤销。", func() { a.workflowAction(id, "cancel", nil) })
								}))
							}
							if status.Peek() == "cancelled" || status.Peek() == "interrupted" || status.Peek() == "stopped" {
								a.action("恢复运行").OnClick(tap(func() {
									id := runID.Get()
									a.requestConfirmation("恢复工作流？", "未完成步骤可能重复执行写入或命令。请先检查执行记录。", func() {
										a.workflowAction(id, "resume", map[string]any{"acknowledge_incomplete_actions": true})
									})
								}))
							}
							ui.Show(live(func() bool {
								return runParent.Get() != "" && runParent.Get() != curSessionID.Get() && internalLinkID.MatchString(runParent.Get())
							}), func() {

								a.action("回到发起会话").OnClick(tap(func() {
									a.openSessionSearchHit(sessionSearchHit{SessionID: runParent.Get()})
								}))

							})
						})
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if e := str(detail["error"]); e != "" {
							ui.Text(e).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
						}
					})

					// Track Timeline.
					ui.Show(live(func() bool { return len(stages) > 0 }), func() {

						ui.Column().Style(s.Gap(6), s.MinWidth(0)).Children(func() {
							ui.Text("阶段时间线").Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
							workflowTimeline("wf-wb", stages, relations, status.Peek(), func(ac workflowActor) {
								a.openSessionSearchHit(sessionSearchHit{SessionID: ac.SessionID})
							})
						})

					})

					// Final Result / Artifact section.
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if finalResult.Peek() != "" {
						ui.Column().Style(s.Gap(6), s.MinWidth(0)).Children(func() {
							ui.Row().Style(s.Align(s.Center)).Children(func() {
								ui.Text("产物与最终结果").Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
								ui.Spacer()
								flatButton("copy", "复制").Style(s.FontSize(11)).OnClick(tap(func() {
									c.WriteClipboard(finalResult.Get())
									c.Toast(a.tr("已复制工作流结果"))
								}))
							})
							renderWorkflowPayload("wf-wb-result", finalResult.Peek(), 340)
						})
					}

					// Execution Steps Spine.
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if len(nodes.Peek()) > 0 {
						actorNames := map[string]string{}
						ui.For(indexedItems(func() []any { return actorRows.Peek() }), func(slot indexed[any]) int { return slot.Index }, func(slot indexed[any]) {
							_, v := slot.Index, slot.Item

							actor := derived(func() map[string]any { return object(v) })
							site, name := str(actor.Peek()["siteId"]), str(actor.Peek()["name"])
							ui.Show(live(func() bool { return site != "" && name != "" }), func() {

								actorNames[site] = name

							})

						})
						ui.Column().Style(s.Padding(12, 14), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Textf("执行步骤（%d）", len(nodes.Peek())).Style(s.FontSize(12), s.FontWeight(600))
							ui.For(indexedItems(func() []any { return nodes.Peek() }), func(place indexed[any]) int { return place.Index }, func(place indexed[any]) {
								idx, v := place.Index, place.Item

								n := derived(func() map[string]any { return object(v) })
								label := str(n.Peek()["siteId"])
								if label == "" {
									label = str(n.Peek()["site_id"])
								}
								nodeStatus := derived(func() string { return str(n.Peek()["status"]) })
								if name := actorNames[str(n.Peek()["actorSiteId"])]; name != "" {
									label = name + " / " + label
								}
								nodeResult := derived(func() string { return formatWorkflowPayload(n.Peek()["result"]) })
								nodeErr := derived(func() string { return formatWorkflowPayload(n.Peek()["error"]) })
								row := ui.Column().Key(fmt.Sprintf("wf-wb-node-%d", idx)).Style(s.Padding(8, 0, 4, 0), s.Gap(6)).Style(s.When(live(func() bool { return (idx > 0) }), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)))

								row.Children(func() {
									ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
										// TODO(mygo 1.0): .TextColor(workflowColor(nodeStatus)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										ui.Text("●").Style(s.FontSize(8), s.TextColor(workflowColor(nodeStatus.Peek())))
										ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.Grow(1), s.MinWidth(0))
										a.workflowStatusBadge(nodeStatus.Peek())
									})
									if nodeErr.Peek() != "" {
										ui.Text("错误："+nodeErr.Peek()).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
									}
									if nodeResult.Peek() != "" {
										if finalResult.Peek() != "" && nodeResult.Peek() == finalResult.Peek() {
											ui.Text("输出与上方「产物与最终结果」一致。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
										} else {
											nativeDisclosure(fmt.Sprintf("wf-wb-node-res-%d", idx), "查看步骤输出", func() {
												remountOn(nodeResult.Get, func() { renderWorkflowPayload(fmt.Sprintf("wf-wb-node-scroll-%d", idx), nodeResult.Peek(), 220) })
											})
										}
									}
								})

							})
						})
					}
				})
			})
		})
	}, func() {

		return

	})
}
