package main

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type nativeWorkArtifact struct {
	Title string `json:"title"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}
type nativeWorkItem struct {
	ID             string               `json:"id"`
	SessionID      string               `json:"session_id"`
	AgentID        string               `json:"agent_id"`
	Application    string               `json:"application"`
	Workspace      string               `json:"workspace"`
	Title          string               `json:"title"`
	State          string               `json:"state"`
	Summary        string               `json:"summary"`
	Question       string               `json:"question"`
	RecentFiles    []string             `json:"recent_files"`
	ExternalAgent  string               `json:"external_agent"`
	Artifacts      []nativeWorkArtifact `json:"artifacts"`
	Version        int64                `json:"version"`
	UpdatedAt      string               `json:"updated_at"`
	Progress       string               `json:"progress"`
	RunID          string               `json:"run_id"`
	CanContinue    bool                 `json:"can_continue"`
	RunState       string               `json:"run_state"`
	RunError       string               `json:"run_error"`
	Attention      string               `json:"attention"`
	SessionMissing bool                 `json:"session_missing"`
}
type nativeWorkPage struct {
	Items   []nativeWorkItem `json:"items"`
	HasMore bool             `json:"has_more"`
}
type nativeWorkState struct {
	Open, MoreFilters                   bool
	PreviewKey, PreviewText             string
	View, Query, AppliedQuery, Expanded string
	Offset                              int
	NextPoll                            time.Time
	Cancel                              context.CancelFunc
}

func (a *preview) cancelWorkRead() {
	l := a.Live
	l.Versions["work"]++
	if l.Work.Cancel != nil {
		l.Work.Cancel()
		l.Work.Cancel = nil
	}
	l.Loading["work"] = false
}
func (a *preview) closeWork() {
	if a.Live == nil {
		return
	}
	a.cancelWorkRead()
	a.Live.Work.Open = false
	a.Live.Work.PreviewKey, a.Live.Work.PreviewText = "", ""
}
func (a *preview) openWork() {
	l := a.Live
	l.Work.Open = true
	if l.Work.View == "" {
		l.Work.View = "all"
	}
	a.Workbench = false
	if l.Connected && l.Data["business-agents"] == nil {
		a.resource("business-agents", "/agents")
	}
	a.loadWorkPage(false)
}
func (a *preview) tickWork() {
	l := a.Live
	if !l.Work.Open || a.Settings.Open || !l.Connected || l.Client == nil || l.Loading["work-save"] {
		if l.Work.Cancel != nil {
			a.cancelWorkRead()
		}
		return
	}
	if l.Work.Cancel == nil && time.Now().After(l.Work.NextPoll) {
		a.loadWorkPage(true)
	}
}
func (a *preview) loadWorkPage(background bool) {
	l, s := a.Live, &a.Live.Work
	a.cancelWorkRead()
	if l.Client == nil || !l.Connected {
		l.ResourceErrors["work"] = "连接当前主机后即可查看任务"
		return
	}
	if !background {
		s.PreviewKey, s.PreviewText = "", ""
		delete(l.Data, "work")
		delete(l.ResourceErrors, "work")
		l.Loading["work"] = true
	}
	ctx, cancel := context.WithTimeout(l.hostCtx, 10*time.Second)
	s.Cancel = cancel
	version, epoch, b := l.Versions["work"], l.epoch, l.Client
	path := "/work" + query(map[string]string{"view": s.View, "q": s.AppliedQuery, "offset": strconv.Itoa(s.Offset), "limit": "30"})
	go func() {
		defer cancel()
		var v any
		err := b.request(ctx, http.MethodGet, path, nil, &v)
		a.post(epoch, func() {
			if version != l.Versions["work"] {
				return
			}
			s.Cancel = nil
			l.Loading["work"] = false
			s.NextPoll = time.Now().Add(5 * time.Second)
			if err != nil {
				l.ResourceErrors["work"] = err.Error()
				return
			}
			delete(l.ResourceErrors, "work")
			l.Data["work"] = v
		})
	}()
}
func (a *preview) trackSession(s *session) {
	if s.RemoteID == "" || !a.Live.Connected {
		return
	}
	// A just-created chat can still have its placeholder until the next
	// session list refresh. Use the same first sent line, never the draft.
	title := strings.TrimSpace(s.Title)
	if title == "" || title == "新会话" {
		for _, m := range s.Messages {
			if m.User && strings.TrimSpace(m.Text) != "" {
				title, _, _ = strings.Cut(strings.TrimSpace(m.Text), "\n")
				break
			}
		}
	}
	if text := []rune(title); len(text) > 160 {
		title = string(text[:159]) + "…"
	}
	a.cancelWorkRead()
	a.operation("work-save", "POST", "/work", map[string]any{"session_id": s.RemoteID, "title": title}, func(v any) {
		l := a.Live
		l.Work.View, l.Work.Offset, l.Work.Query, l.Work.AppliedQuery = "open", 0, "", ""
		l.Work.Expanded = str(object(v)["id"])
		a.openWork()
		a.refreshStewardWork()
	})
}
func (a *preview) updateWorkState(item nativeWorkItem, state string) {
	a.cancelWorkRead()
	question := item.Question
	if state != "waiting_answer" && state != "blocked" {
		question = ""
	}
	body := map[string]any{"title": item.Title, "state": state, "summary": item.Summary, "question": question, "artifacts": item.Artifacts, "version": item.Version}
	a.operation("work-save", "PUT", "/work/"+pathSegment(item.ID), body, func(any) {
		a.loadWorkPage(false)
		a.refreshStewardWork()
	})
}

// Supersede a read that started before the user accepted the task.
func (a *preview) refreshStewardWork() {
	l := a.Live
	if l.Data[overviewKey] != nil || l.Loading[overviewKey] {
		a.resource(overviewKey, overviewPath)
	}
	if l.Data["steward-attention"] != nil || l.Loading["steward-attention"] {
		a.resource("steward-attention", "/work?view=attention&limit=6")
	}
}
func (a *preview) openWorkSession(item nativeWorkItem) {
	if item.SessionMissing {
		return
	}
	a.closeWork()
	for _, s := range a.Sessions {
		if s.RemoteID == item.SessionID {
			a.Archived = s.Archived
			a.selectSession(s.ID)
			return
		}
	}
	a.refreshLiveSessions(item.SessionID)
}
func (a *preview) workOwner(item nativeWorkItem) string {
	if item.ExternalAgent != "" {
		return externalAgentDisplayName(item.ExternalAgent)
	}
	if item.AgentID != "" {
		return a.businessAgentName(item.AgentID)
	}
	return a.tr("普通对话")
}

func workLabel(item nativeWorkItem) string {
	if item.State == "completed" {
		return "已完成"
	}
	if item.State == "cancelled" {
		return "已结束跟进"
	}
	if label := map[string]string{"approval": "待审批", "confirmation": "待审批", "failed": "执行失败", "interrupted": "运行已中断", "cancelled": "运行已取消", "session_missing": "原会话已删除", "waiting_answer": "等待你回答", "waiting_review": "等待你验收", "blocked": "需要你处理"}[item.Attention]; label != "" {
		return label
	}
	if item.RunState == "completed" {
		return "本轮结束"
	}
	if item.RunState == "running" {
		return "执行中"
	}
	return "待继续"
}
func (a *preview) workItemsView() {
	c := ui.Current()
	l, s := a.Live, &a.Live.Work
	size := c.Size()
	compact := phoneClient && size.Peek().Width > size.Peek().Height
	padding, gap := float32(24), float32(16)
	if compact {
		padding, gap = 12, 8
	}
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(padding), style.Gap(gap)).Children(func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			a.text("任务中心").Style(style.FontSize(20), style.FontWeight(600), style.Grow(1))
			a.action("刷新任务").Disabled(live(func() bool { return l.Loading["work"] || l.Loading["work-save"] })).OnClick(tap(func() { a.loadWorkPage(false) }))
			a.action("返回对话").OnClick(tap(a.closeWork))
		})
		if !compact {
			a.note(live(func() string {
				return a.Settings.host().Name + " · 管家派发的任务和手动跟进的会话，每 5 秒自动更新。"
			}))
		}
		ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
			ui.For(indexedItems(live(func() []businessChoice {
				choices := []businessChoice{{"all", "全部任务"}, {"attention", "需我处理"}, {"open", "跟进中"}, {"history", "历史"}}
				for _, choice := range []businessChoice{{"running", "执行中"}, {"confirmation", "等我确认"}, {"completed", "已完成"}, {"failed", "失败或中断"}} {
					if s.MoreFilters || choice.ID == s.View {
						choices = append(choices, choice)
					}
				}
				return choices
			})), func(entry indexed[businessChoice]) int { return entry.Index }, func(entry indexed[businessChoice]) {
				_, choice := entry.Index, entry.Item

				a.action(live(func() string { return choice.Label })).OnClick(tap(func() { s.View, s.Offset, s.Expanded = choice.ID, 0, ""; a.loadWorkPage(false) })).Style(style.When(live(func() bool { return (s.View == choice.ID) }), style.TextColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.1))))

			})
			flatButton("chevron-down", live(func() string {
				if s.MoreFilters {
					return a.tr("收起筛选")
				}
				return a.tr("更多筛选")
			})).OnClick(tap(func() { s.MoreFilters = !s.MoreFilters }))
		})
		ui.Row().Style(style.Gap(8)).Children(func() {
			search := func() { s.AppliedQuery, s.Offset = strings.TrimSpace(s.Query), 0; a.loadWorkPage(false) }
			textInput(&s.Query).Placeholder(a.tr("搜索任务名称、进展或成果…")).OnSubmit(tap(search)).Label("搜索任务或成果").Style(style.Grow(1), style.MinWidth(0))
			a.action("搜索任务").OnClick(tap(search))
		})
		ui.Show(live(func() bool { return l.ResourceErrors["work-save"] != "" }), func() {
			ui.Text(live(func() string { return l.ResourceErrors["work-save"] + "；请刷新后重试。" })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
		})
		a.renderResourceFeedback("work", func() { a.loadWorkPage(false) })
		ui.Show(live(func() bool { return !(a.resourceFeedback("work", func() { a.loadWorkPage(false) })) }), func() {
			page := derived(func() nativeWorkPage { return businessDecode[nativeWorkPage](l.Data["work"]) })
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Show(live(func() bool { return len(page.Get().Items) == 0 }), func() {

					ui.Column().Style(style.Padding(24, 0), style.Gap(10)).Children(func() {
						ui.Show(live(func() bool { return s.View == "attention" && s.AppliedQuery == "" }), func() {

							a.text("当前没有需要你处理的事项").Style(style.FontSize(16))

						}, func() {

							a.text("没有匹配的任务").Style(style.FontSize(16))

						})
						ui.Show(live(func() bool { return s.AppliedQuery != "" || s.View != "all" }), func() {
							a.action("查看全部任务").Style(style.AlignSelf(style.Start)).OnClick(tap(a.showAllWork))
						}, func() { a.note("从管家派发任务，或在会话菜单选择「加入任务中心」。") })
						a.action("跟进当前会话").Style(style.AlignSelf(style.Start)).Disabled(live(func() bool { return a.current().RemoteID == "" || !l.Connected || l.Loading["work-save"] })).OnClick(tap(func() { a.trackSession(a.current()) }))
					})

				})
				ui.For(indexedItems(live(func() []nativeWorkItem { return page.Get().Items })), func(row indexed[nativeWorkItem]) int { return row.Index }, func(row indexed[nativeWorkItem]) {
					_, item := row.Index, row.Item

					a.workItemRow(item)

				})
			})
			ui.Show(live(func() bool { return s.Offset > 0 || page.Get().HasMore }), func() {

				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					a.action("上一页任务").Disabled(live(func() bool { return s.Offset == 0 || l.Loading["work"] })).OnClick(tap(func() { s.Offset = max(0, s.Offset-30); a.loadWorkPage(false) }))
					a.note(live(func() string { return fmt.Sprintf("第 %d 页", s.Offset/30+1) }))
					a.action("下一页任务").Disabled(live(func() bool { return !page.Get().HasMore || l.Loading["work"] })).OnClick(tap(func() { s.Offset += 30; a.loadWorkPage(false) }))
				})

			})
		}, func() {

			return

		})
	})
}
func (a *preview) workItemRow(item nativeWorkItem) {
	l, s := a.Live, &a.Live.Work
	ui.Column().Key(item.ID).Style(style.MinWidth(0), style.Padding(16, 0), style.Gap(8), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			button := ui.ButtonBase().Label("任务："+item.Title).Style(style.Grow(1), style.MinWidth(0), style.Padding(4, 0), style.Gap(8)).OnClick(tap(func() {
				if s.Expanded == item.ID {
					s.Expanded = ""
				} else {
					s.Expanded = item.ID
				}
			}))
			button.Children(func() {
				ui.Show(live(func() bool { return s.Expanded == item.ID }), func() { icon("chevron-down") }, func() { icon("chevron-right") })
				ui.Text(item.Title).Style(style.FontSize(14), style.FontWeight(600), style.MaxLines(2), style.Grow(1), style.MinWidth(0))
			})
			if item.RunState == "running" && item.State != "completed" && item.State != "cancelled" {
				ui.Spinner()
			}
			if item.Attention != "" {
				a.accentBadge(workLabel(item))
			} else {
				a.businessBadge(workLabel(item))
			}
		})
		owner := a.workOwner(item)
		if item.Workspace != "" {
			owner += " · " + filepath.Base(item.Workspace)
		}
		a.note(owner)
		if item.Progress != "" && item.Progress != item.Summary {
			a.text(item.Progress).Style(style.FontSize(13), style.MaxLines(2))
		}
		ui.Show(live(func() bool { return item.Summary != "" && s.Expanded != item.ID }), func() {

			ui.Text(item.Summary).Style(style.FontSize(13), style.MaxLines(2), style.TextColor(style.Palette.TextMuted))

		})
		if item.Question != "" {
			ui.Text(item.Question).Style(style.FontSize(13)).Style(style.When(live(func() bool { return (s.Expanded != item.ID) }), style.MaxLines(3)))

		}
		if item.RunError != "" && item.Attention != "" {
			a.failureDetails("work-"+item.ID, func() string { return item.RunError })

		}
		a.workFiles(item)
		ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
			a.workRunAction(item)
			a.action("回到会话").Label("回到会话：" + item.Title).Disabled(live(func() bool { return item.SessionMissing || !l.Connected })).OnClick(tap(func() { a.openWorkSession(item) }))
			if item.State != "completed" && item.State != "cancelled" {
				a.action("标记完成").Label("标记完成：" + item.Title).Disabled(live(func() bool {
					return l.Loading["work-save"] || !l.Connected || item.RunState == "running" || item.RunState == "waiting_confirmation"
				})).OnClick(tap(func() { a.updateWorkState(item, "completed") }))
			} else {
				a.action("重新跟进").Label("重新跟进：" + item.Title).Disabled(live(func() bool { return l.Loading["work-save"] || !l.Connected })).OnClick(tap(func() { a.updateWorkState(item, "active") }))
			}
		})
		ui.Show(live(func() bool { return !(s.Expanded != item.ID) }), func() {
			if item.Summary != "" {
				ui.Text(item.Summary).Style(style.FontSize(13), style.LineHeight(1.6))
			}
			if len(item.Artifacts) == 0 && len(item.RecentFiles) == 0 {
				a.note("还没有成果。回到会话，可让专家补充进展和文件链接。")
			}
			if item.State != "completed" && item.State != "cancelled" {
				a.action("结束跟进").Style(style.AlignSelf(style.Start)).Disabled(live(func() bool {
					return l.Loading["work-save"] || !l.Connected || item.RunState == "running" || item.RunState == "waiting_confirmation"
				})).OnClick(tap(func() { a.updateWorkState(item, "cancelled") }))
			}
		}, func() {

			return

		})
	})
}

func (a *preview) workFiles(item nativeWorkItem) {
	l, w, c := a.Live, &a.Live.Work, ui.Current()
	files := slices.Clip(item.Artifacts)
	for _, name := range item.RecentFiles {
		files = append(files, nativeWorkArtifact{Kind: "file", Value: name, Title: filepath.Base(name)})
	}
	for i, f := range files {
		recent := i >= len(item.Artifacts)
		ui.Show(live(func() bool { return i == 0 || w.Expanded == item.ID }), func() {
			title := a.tr("成果") + " · " + f.Title
			if recent {
				title = a.tr("最近文件") + " · " + f.Title
			}
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.MaxLines(2))
			if f.Title != f.Value {
				a.note(f.Value)
			}
			// Use the tracked session even if a different conversation owns the current draft.
			endpoint := "/workspace/download" + query(map[string]string{"work_id": item.ID, "session_id": item.SessionID, "path": f.Value})
			epoch := l.epoch
			available := f.Kind == "file" && !item.SessionMissing && item.SessionID != "" && item.ID != "" && validDeliveryPath(f.Value)
			unavailable := func() bool { return !l.Connected || l.Client == nil || l.epoch != epoch }
			ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
				if available {
					if previewableDelivery(f.Value) {
						visible := true
						ui.OnCleanup(func() { visible = false })
						a.action(live(func() string {
							if w.PreviewKey == endpoint {
								return "收起预览"
							}
							return "预览文本"
						})).Label("预览文件：" + f.Value).Disabled(live(func() bool { return unavailable() || l.Loading["delivery-preview"] })).OnClick(tap(func() {
							if w.PreviewKey == endpoint {
								w.PreviewKey, w.PreviewText = "", ""
								return
							}
							a.previewDelivery(endpoint, func(text string) {
								if visible && w.Open {
									w.PreviewKey, w.PreviewText = endpoint, text
								}
							})
						}))
					}
					a.action("另存到本机…").Label("另存文件：" + f.Value).Disabled(live(func() bool { return unavailable() || l.Loading["delivery-save"] })).OnClick(tap(func() { a.saveDelivery(endpoint, f.Value, mygo.Dialog.Save) }))
					if recent && item.State != "completed" && item.State != "cancelled" {
						a.action("登记为成果").Label("登记成果：" + f.Value).Disabled(live(func() bool { return unavailable() || l.Loading["work-save"] || len(item.Artifacts) >= 16 })).OnClick(tap(func() {
							updated := item
							updated.Artifacts = append(slices.Clip(item.Artifacts), f)
							a.updateWorkState(updated, item.State)
						}))
					}
				}
				a.action("复制成果位置").Label("复制成果：" + f.Title).OnClick(tap(func() {
					value := f.Value
					if f.Kind == "file" {
						value = filepath.Join(item.Workspace, f.Value)
					}
					c.WriteClipboard(value)
					c.Toast("已复制成果位置")
				}))
			})
			ui.Show(live(func() bool { return w.PreviewKey == endpoint }), func() {
				ui.ScrollView().Style(style.MaxHeight(160)).Children(func() { ui.Text(live(func() string { return w.PreviewText })).Style(style.FontSize(13)).Selectable() })
			})
		})
	}
	if len(files) > 1 {
		flatButton("chevron-down", live(func() string {
			if w.Expanded == item.ID {
				return a.tr("收起文件")
			}
			return fmt.Sprintf(a.tr("查看全部 %d 项"), len(files))
		})).Style(style.AlignSelf(style.Start)).OnClick(tap(func() {
			if w.Expanded == item.ID {
				w.Expanded = ""
			} else {
				w.Expanded = item.ID
			}
		}))
	}
}

func (a *preview) showAllWork() {
	w := &a.Live.Work
	w.View, w.Query, w.AppliedQuery, w.Expanded, w.Offset = "all", "", "", "", 0
	a.openWork()
}

func (a *preview) workRunAction(item nativeWorkItem) {
	if item.SessionMissing || item.SessionID == "" || item.State == "completed" || item.State == "cancelled" {
		return
	}
	l := a.Live
	label, path, detail := "取消执行", "cancel", "将停止当前这轮执行，已完成的操作不会撤销。"
	switch item.RunState {
	case "running", "waiting_confirmation":
	case "failed", "cancelled", "interrupted":
		if !item.CanContinue || item.RunID == "" {
			if item.RunState != "cancelled" {
				a.action("检查后重试").Disabled(live(func() bool { return !l.Connected })).OnClick(tap(func() { a.openWorkSession(item) }))
			}
			return
		}
		label, path, detail = "继续执行", "continue", "从已保存的工具结果继续。请先核对已完成的操作，避免重复执行。"
	default:
		return
	}
	if item.RunID == "" {
		return
	}
	busy := live(func() bool { return !l.Connected || l.configBusy() || l.Loading["work-save"] })
	a.action(label).Label(label + "：" + item.Title).Disabled(busy).OnClick(tap(func() {
		epoch := l.epoch
		a.requestConfirmation(label+"「"+item.Title+"」？", detail, func() {
			if epoch != l.epoch || !l.Work.Open || busy() {
				return
			}
			body := map[string]any{"run_id": item.RunID}
			if path == "continue" {
				body["request_id"] = requestID()
			}
			a.cancelWorkRead()
			a.operation("work-save", "POST", sessionPath(item.SessionID)+"/run/"+path, body, func(any) {
				if l.Work.Open {
					a.loadWorkPage(false)
				}
				a.refreshOverview()
			})
		})
	}))
}
