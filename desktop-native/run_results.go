package main

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) refreshRunResults(s *session) {
	if a.Live.Client == nil || s.RemoteID == "" {
		return
	}
	a.resource("run-results/"+s.RemoteID, sessionPath(s.RemoteID)+"/run-files")
}

type aggregateFile struct {
	Path, RunID    string
	File           map[string]any
	Before, After  string
	Known, Partial bool
}

func workspaceRuns(runs []any, workspace string) []map[string]any {
	var out []map[string]any
	norm := func(path string) string { return strings.TrimRight(strings.ReplaceAll(path, "\\", "/"), "/") }
	for _, raw := range runs {
		run := object(raw)
		if !boolean(run["complete"]) || norm(str(run["workspace"])) != norm(workspace) {
			continue
		}
		copy := map[string]any{}
		for k, v := range run {
			copy[k] = v
		}
		var files []any
		incomplete := boolean(run["incomplete"])
		for _, reason := range list(run["skipped"]) {
			if str(reason) == "扫描达到上限" || str(reason) == "快照达到文件或总大小上限" {
				incomplete = true
			}
		}
		for _, file := range list(run["files"]) {
			if !incomplete || str(object(file)["kind"]) == "modified" {
				files = append(files, file)
			}
		}
		copy["files"], copy["incomplete"] = files, incomplete
		if len(files) > 0 {
			out = append(out, copy)
		}
	}
	return out[max(0, len(out)-20):]
}
func aggregateRunFiles(runs []map[string]any, details map[string]any) []aggregateFile {
	var files []aggregateFile
	positions := map[string]int{}
	for _, run := range runs {
		id := str(run["run_id"])
		full, known := details[id]
		items := list(run["files"])
		if known {
			items = list(object(full)["files"])
		}
		for _, raw := range items {
			item := object(raw)
			path := str(item["path"])
			if boolean(run["incomplete"]) && str(item["kind"]) != "modified" {
				continue
			}
			at, exists := positions[path]
			current := aggregateFile{Path: path, RunID: id, File: item, Before: str(item["before"]), After: str(item["after"]), Known: known, Partial: boolean(item["binary"])}
			if exists {
				old := files[at]
				continuous := old.Known && current.Known && old.After == current.Before && str(old.File["attribution"]) == str(current.File["attribution"])
				current.Partial = current.Partial || old.Partial || !continuous
				if continuous {
					current.Before = old.Before
				}
				files[at] = current
			} else {
				positions[path] = len(files)
				files = append(files, current)
			}
		}
	}
	return files
}
func diffLineCounts(before, after string) (added, removed int, known bool) {
	split := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	old, next := split(before), split(after)
	for len(old) > 0 && len(next) > 0 && old[0] == next[0] {
		old, next = old[1:], next[1:]
	}
	for len(old) > 0 && len(next) > 0 && old[len(old)-1] == next[len(next)-1] {
		old, next = old[:len(old)-1], next[:len(next)-1]
	}
	if len(old)*len(next) > 2000000 {
		return 0, 0, false
	}
	row := make([]int, len(next)+1)
	for _, line := range old {
		previous := 0
		for j, value := range next {
			above := row[j+1]
			if line == value {
				row[j+1] = previous + 1
			} else {
				row[j+1] = max(row[j], row[j+1])
			}
			previous = above
		}
	}
	lcs := row[len(next)]
	return len(next) - lcs, len(old) - lcs, true
}
func (a *preview) openRunReview(s *session, run, path string) {
	if a.current() != s {
		a.selectSession(s.ID)
	}
	a.openResource("review")
	a.selectReviewRun(run)
	a.Live.Workbench.PendingReviewPath = path
}
func (a *preview) runResults(s *session) {
	ui.Show(live(func() bool { return s.RemoteID != "" }), func() {
		l := a.Live
		key := "run-results/" + s.RemoteID
		ui.Show(live(func() bool { return l.ResourceErrors[key] != "" }), func() {
			ui.Row().Style(style.Gap(8)).Children(func() {
				a.note("文件变更加载失败")
				a.action("重试变更").OnClick(tap(func() { a.refreshRunResults(s) }))
			})
		}, func() {
			runs := derived(func() []map[string]any { return workspaceRuns(list(l.Data[key]), s.Workspace) })
			ui.Show(live(func() bool { return len(runs.Get()) > 0 }), func() {
				for _, source := range []string{"file_tool", "observed"} {
					files := derived(func() []aggregateFile {
						details := map[string]any{}
						for _, run := range runs.Get() {
							id := str(run["run_id"])
							if value, ok := l.Data["run-result-detail/"+s.RemoteID+"/"+id]; ok {
								details[id] = value
							}
						}
						var filtered []aggregateFile
						for _, file := range aggregateRunFiles(runs.Get(), details) {
							kind := "observed"
							if str(file.File["attribution"]) == "file_tool" {
								kind = "file_tool"
							}
							if kind == source {
								filtered = append(filtered, file)
							}
						}
						return filtered
					})
					ui.Show(live(func() bool { return source != "observed" || len(files.Get()) > 0 }), func() {
						open := ui.NewSignal(source == "file_tool")
						shown := ui.NewSignal(6)
						cache := map[string]nativeLineStats{}
						type totals struct {
							added, removed int
							partial        bool
							byPath         map[string]nativeLineStats
						}
						summary := derived(func() totals {
							out := totals{byPath: make(map[string]nativeLineStats)}
							for _, file := range files.Get() {
								if !file.Known || file.Partial {
									out.partial = true
									continue
								}
								hash := sha256.Sum256([]byte(file.Before + "\x00" + file.After))
								stats, ok := cache[file.Path]
								if !ok || stats.Hash != hash {
									stats.Hash = hash
									stats.Added, stats.Removed, stats.Known = diffLineCounts(file.Before, file.After)
									cache[file.Path] = stats
								}
								out.byPath[file.Path] = stats
								if stats.Known {
									out.added += stats.Added
									out.removed += stats.Removed
								} else {
									out.partial = true
								}
							}
							return out
						})
						ui.Show(open, func() {
							ui.For(indexedItems(runs.Get), func(item indexed[map[string]any]) int { return item.Index }, func(item indexed[map[string]any]) {
								id := str(item.Item["run_id"])
								detailKey := "run-result-detail/" + s.RemoteID + "/" + id
								ui.Watch(live(func() bool {
									return l.Data[detailKey] == nil && !l.Loading[detailKey] && l.ResourceErrors[detailKey] == ""
								}), func(load, _ bool) {
									if load {
										a.resource(detailKey, sessionPath(s.RemoteID)+"/runs/"+pathSegment(id)+"/files")
										touch()
									}
								})
							})
						})
						title := live(func() string {
							if source == "observed" {
								return fmt.Sprintf("其他工作区变化：%d 个文件", len(files.Get()))
							}
							return fmt.Sprintf("文件工具累计修改 %d 个文件", len(files.Get()))
						})
						ui.Column().Key("file-summary/"+s.RemoteID+source).Style(style.Background(style.Palette.Surface), style.Gap(8), style.Padding(12), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8), style.MinWidth(0)).Children(func() {
							ui.Row().Style(style.Gap(8)).Children(func() {
								ui.ButtonBase().Label(title).Expanded(open.Get).Style(style.Justify(style.Start), style.MinWidth(0), style.Grow(1), style.Gap(6), style.Padding(5, 7), style.Radius(6), style.TextColor(style.Palette.TextMuted), style.FontSize(12), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text))).OnClick(func() { open.Update(func(value bool) bool { return !value }) }).Children(func() {
									ui.Icon(func() *ui.SVG {
										if open.Get() {
											return icons["chevron-down"]
										}
										return icons["chevron-right"]
									}).Style(style.FontSize(16))
									ui.Text(title).Style(style.SingleLine(true))
								})
								ui.Show(live(func() bool { return summary.Get().added > 0 }), func() {
									ui.Text(live(func() string { return fmt.Sprintf("+%d", summary.Get().added) })).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
								})
								ui.Show(live(func() bool { return summary.Get().removed > 0 }), func() {
									ui.Text(live(func() string { return fmt.Sprintf("−%d", summary.Get().removed) })).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
								})
								ui.Show(live(func() bool { return summary.Get().partial }), func() {
									ui.Text("部分").Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted)).Tooltip("仅已统计的文本文件；部分文件无法计算行数")
								})
								a.action("审查").Disabled(live(func() bool { return len(files.Get()) == 0 })).OnClick(tap(func() {
									current := files.Get()
									if len(current) > 0 {
										a.openRunReview(s, current[len(current)-1].RunID, "")
									}
								}))
							})
							ui.Show(open, func() {
								a.note(live(func() string {
									return fmt.Sprintf("当前工作区最近 %d 个有变更的任务，按路径去重，属于历史记录。", len(runs.Get()))
								}))
								if source == "observed" {
									a.note("Bash、外部进程等来源未确认的变化单独展示，不计入文件工具修改数量。")
								}
								visible := derived(func() []aggregateFile { all := files.Get(); return all[:min(len(all), shown.Get())] })
								ui.For(indexedItems(visible.Get), func(item indexed[aggregateFile]) int { return item.Index }, func(item indexed[aggregateFile]) {
									file := item.Item
									ui.Row().Key(file.Path).Style(style.Gap(8)).Children(func() {
										flatButton("file", relativeWorkspace(s.Workspace, file.Path)).Style(style.Justify(style.Start), style.FontSize(12), style.Grow(1), style.MinWidth(0)).Label("变更文件：" + file.Path).OnClick(tap(func() { a.openRunReview(s, file.RunID, file.Path) }))
										if stats, ok := summary.Peek().byPath[file.Path]; ok && stats.Known {
											nativeChangeStats(stats.Added, stats.Removed, false)
										}
										if boolean(file.File["undone"]) {
											a.note("已撤回")
										}
									})
								})
								ui.Show(live(func() bool { return shown.Get() < len(files.Get()) }), func() {
									a.action(live(func() string { return fmt.Sprintf("显示全部 %d 个文件", len(files.Get())) })).Style(style.AlignSelf(style.Start)).OnClick(func() { shown.Set(len(files.Peek())) })
								})
								ui.Show(live(func() bool {
									for _, run := range runs.Get() {
										if boolean(run["incomplete"]) {
											return true
										}
									}
									return false
								}), func() {
									ui.Text("工作区快照不完整，统计可能遗漏实际改动。").Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
								})
								ui.Show(live(func() bool {
									for _, run := range runs.Get() {
										if l.ResourceErrors["run-result-detail/"+s.RemoteID+"/"+str(run["run_id"])] != "" {
											return true
										}
									}
									return false
								}), func() {
									a.action("重试变更详情").Style(style.AlignSelf(style.Start)).OnClick(tap(func() {
										for _, run := range runs.Get() {
											detailKey := "run-result-detail/" + s.RemoteID + "/" + str(run["run_id"])
											if l.ResourceErrors[detailKey] != "" {
												delete(l.ResourceErrors, detailKey)
												delete(l.Data, detailKey)
											}
										}
									}))
								})
							})
						})
					})
				}
			})
		})
	})
}

type nativeLineStats struct {
	Hash           [32]byte
	Added, Removed int
	Known          bool
}

func nativeChangeStats(added, removed int, partial bool) {
	if added > 0 {
		ui.Textf("+%d", added).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
	}
	if removed > 0 {
		ui.Textf("−%d", removed).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
	}
	if partial {
		ui.Text("部分").Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted)).Tooltip("仅已统计的文本文件；部分文件无法计算行数")
	}
}
