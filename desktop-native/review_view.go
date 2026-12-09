package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (a *preview) bindWorkbench() {
	l, w, s := a.Live, &a.Live.Workbench, a.current()
	scope := l.Config.ActiveHost + "\x00" + s.RemoteID + "\x00" + s.Workspace
	if w.Scope == scope {
		return
	}
	if w.Scope != "" {
		for _, key := range []string{"inbox", "review", "run-files", "context", "profile", "kb", "kb-read", "kb-stats", "kb-health", "kb-tags", "kb-categories"} {
			l.Versions[key]++
			delete(l.Data, key)
			delete(l.ResourceErrors, key)
			l.Loading[key] = false
		}
	}
	w.Scope = scope
	w.SelectedRun = ""
	w.SelectedChange = ""
	w.PendingReviewPath = ""
	w.Diff = nil
	w.CompactInstructions = ""
	w.KBPath = ""
}
func (a *preview) selectReviewRun(id string) {
	w := &a.Live.Workbench
	w.SelectedRun = id
	w.SelectedChange = ""
	w.PendingReviewPath = ""
	w.Diff = nil
	a.resource("run-files", sessionPath(a.current().RemoteID)+"/runs/"+pathSegment(id)+"/files")
}
func (a *preview) selectReviewFile(file map[string]any) {
	w := &a.Live.Workbench
	w.SelectedChange = str(file["path"])
	w.Diff = &editor.DiffState{Old: editor.NewBuffer(str(file["before"])), New: editor.NewBuffer(str(file["after"])), Wrap: true, Layout: w.ReviewLayout}
}
func (a *preview) reviewWorkbench(contentWidth float32) {
	l, w, s := a.Live, &a.Live.Workbench, a.current()
	ui.Show(live(func() bool { return !w.ReviewLayoutSet }), func() {

		w.ReviewLayout = editor.DiffUnified
		if contentWidth >= 721 {
			w.ReviewLayout = editor.DiffSplit
		}
		w.ReviewLayoutSet = true

	})
	a.renderResourceFeedback("review")
	ui.Show(live(func() bool { return !(a.resourceFeedback("review")) }), func() {
		runs := derived(func() []any { return list(l.Data["review"]) })
		remountOn(func() string {
			var ids []string
			for _, raw := range runs.Get() {
				run := object(raw)
				if len(list(run["files"])) > 0 {
					ids = append(ids, str(run["run_id"]))
				}
			}
			return strings.Join(ids, "\x00")
		}, func() {
			choices := []string{}
			byID := map[string]map[string]any{}
			for _, raw := range runs.Peek() {
				run := derived(func() map[string]any { return object(raw) })
				if len(list(run.Peek()["files"])) == 0 {
					continue
				}
				id := derived(func() string { return str(run.Peek()["run_id"]) })
				choices = append(choices, id.Peek())
				byID[id.Peek()] = run.Peek()
			}
			if len(choices) == 0 {
				ui.Column().Style(style.Grow(1), style.Padding(20)).Children(func() { a.note("暂无文件变更。任务修改文件后，可以在这里审查差异。") })
				return
			}
			ui.Show(live(func() bool { return byID[w.SelectedRun] == nil }), func() {

				a.selectReviewRun(choices[len(choices)-1])

			})
			ui.Row().Style(style.Padding(8, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text("任务快照").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				a.selectControlWithText("选择任务快照", &w.SelectedRun, choices, func(id any) ui.Element {
					text := live(func() string { return textOf(id) })
					return ui.Text(text).TruncateMiddle().Tooltip(text)
				}).Style(style.Grow(1), style.MinWidth(0)).OnChange(tap(func() { a.selectReviewRun(w.SelectedRun) }))
			})
			a.renderResourceFeedback("run-files")
			ui.Show(live(func() bool { return !(a.resourceFeedback("run-files")) }), func() {
				set := derived(func() map[string]any { return object(l.Data["run-files"]) })
				ui.Show(live(func() bool { return !(str(set.Get()["run_id"]) != "" && str(set.Get()["run_id"]) != w.SelectedRun) }), func() {
					files := derived(func() []any { return list(set.Peek()["files"]) })
					ui.ScrollView().Style(style.MaxHeight(230), style.MinHeight(80), style.Padding(0, 12)).Children(func() {
						ui.Column().Style(style.Gap(6)).Children(func() {
							ui.Show(live(func() bool { return boolean(set.Get()["incomplete"]) }), func() {

								ui.Text("工作区快照不完整，统计可能遗漏实际改动。").Style(style.FontSize(11), style.TextColor(style.Palette.Warning))

							})
							ui.For(indexedItems(func() []any { return files.Peek() }), func(entry indexed[any]) int { return entry.Index }, func(entry indexed[any]) {
								_, raw := entry.Index, entry.Item

								file := derived(func() map[string]any { return object(raw) })
								path := derived(func() string { return str(file.Peek()["path"]) })
								ui.Row().Key(path.Peek()).Style(style.Gap(6)).Children(func() {
									selectedButton(ui.ButtonBase().Label("审查文件："+path.Peek()).Style(style.Grow(1), style.MinWidth(0), style.Justify(style.Start), style.Padding(7, 8), style.Radius(6)), live(func() bool { return w.SelectedChange == path.Peek() })).OnClick(tap(func() { a.selectReviewFile(file.Get()) })).Children(func() {
										icon("file")
										ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
											ui.Text(live(func() string { return portableBase(path.Peek()) })).Style(style.FontSize(12), style.SingleLine(true))
											label := derived(func() string {
												label := str(file.Peek()["kind"])
												if translated := map[string]string{"modified": "修改", "added": "新增", "deleted": "删除"}[label]; translated != "" {
													label = translated
												}
												if boolean(file.Peek()["undone"]) {
													label = "已撤回"
												} else if str(file.Peek()["attribution"]) == "file_tool" {
													label += " · 文件工具修改"
												} else {
													label += " · 来源未确认"
												}
												return label
											})
											ui.Text(label.Get).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
										})
									})
									ui.Show(live(func() bool { return boolean(file.Get()["can_undo"]) }), func() {

										iconButton("undo", "撤销文件修改："+path.Peek()).Style(style.Width(26), style.Height(28)).Disabled(live(func() bool { return l.Loading["undo"] })).OnClick(tap(func() {
											runID, sid, scope, epoch := w.SelectedRun, s.RemoteID, w.Scope, l.epoch
											undoPath, version := path.Get(), file.Get()["version"]
											l.Confirm = &nativeConfirmation{"撤销这项文件修改？", undoPath + "；文件在之后有变化时会拒绝覆盖。", func() {
												if l.epoch != epoch || w.Scope != scope || l.Config.ActiveHost+"\x00"+a.current().RemoteID+"\x00"+a.current().Workspace != scope {
													l.Error = "会话或运行主机已切换，请重新审查后撤销"
													return
												}
												a.operation("undo", "POST", sessionPath(sid)+"/runs/"+pathSegment(runID)+"/undo", map[string]any{"path": undoPath, "after_hash": version}, func(any) {
													if w.Scope == scope && a.current().RemoteID == sid {
														if w.SelectedRun == runID {
															a.selectReviewRun(runID)
														}
														a.resource("review", sessionPath(sid)+"/run-files")
													}
												})
											}}
										}))

									})
								})

							})
						})
					})
					ui.Show(live(func() bool {
						for _, raw := range files.Get() {
							if w.PendingReviewPath != "" && str(object(raw)["path"]) == w.PendingReviewPath {
								return true
							}
						}
						return false
					}), func() {
						for _, raw := range files.Peek() {
							if file := object(raw); str(file["path"]) == w.PendingReviewPath {
								a.selectReviewFile(file)
								w.PendingReviewPath = ""
								break
							}
						}
					})
					ui.Show(live(func() bool { return w.SelectedChange == "" && len(files.Get()) > 0 }), func() {

						a.selectReviewFile(object(files.Peek()[0]))

					})
					selected := derived(func() map[string]any {
						var selected map[string]any
						for _, raw := range files.Peek() {
							if file := object(raw); str(file["path"]) == w.SelectedChange {
								selected = file
								break
							}
						}
						return selected
					})
					ui.Show(live(func() bool { return selected.Get() != nil }), func() {
						ui.Row().Style(style.Padding(8, 12)).Children(func() {
							ui.Text(live(func() string { return w.SelectedChange })).Style(style.FontSize(11), style.SingleLine(true), style.MinWidth(0))
							ui.Spacer()
							ui.Show(live(func() bool { return str(selected.Get()["conflict"]) != "" }), func() {
								ui.Text(live(func() string { return str(selected.Get()["conflict"]) })).Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
							})
						})
					})
					ui.Show(live(func() bool { return selected.Get() != nil && boolean(selected.Get()["binary"]) }), func() {
						ui.Column().Style(style.Grow(1), style.Padding(14)).Children(func() {
							a.note(live(func() string { return "二进制文件 · " + marketBytes(selected.Get()["size"]) }))
							a.action("查看文件").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.openResource("files"); a.openNativeFile(w.SelectedChange) }))
						})
					}, func() {
						remountOn(func() *editor.DiffState { return w.Diff }, func() {
							ui.Show(live(func() bool { return w.Diff != nil }), func() {

								w.Diff.Layout = w.ReviewLayout
								ui.Show(live(func() bool { return w.ReviewLayout == editor.DiffSplit }), func() {

									// Keep both sides readable if the pane becomes narrower after opening.
									ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Label("审查差异横向滚动").Children(func() {
										editor.DiffView(w.Diff).Style(style.Width(max(contentWidth, 721)), style.NoShrink(true), style.Height(style.Fill))
									})

								}, func() {

									editor.DiffView(w.Diff).Style(style.Grow(1), style.Width(style.Fill))

								})

							}, func() {

								ui.Textf("%d 个文件", len(files.Peek())).Style(style.Padding(14))

							})
						})
					})
				}, func() {

					return

				})
			}, func() {

				return

			})
		})
	}, func() {

		return

	})
}
