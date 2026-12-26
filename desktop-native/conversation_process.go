package main

import (
	"fmt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
)

type processRange struct {
	Start, End, Answer, Tools int
	Running, Abnormal         bool
}

const processPageSize = 25

// A user input is always a visible boundary. A trailing text becomes an answer
// only after the work stops; an earlier commentary cannot stand in for one.
func conversationProcess(s *session, start int) processRange {
	p := processRange{Start: start, End: start, Answer: -1}
	for p.End < len(s.Messages) && !s.Messages[p.End].User {
		m := s.Messages[p.End]
		if m.Kind == "tool" {
			p.Tools++
		}
		if m.Kind == "error" || m.Status == "失败" || m.Status == "未完成" || m.Status == "已拒绝" {
			p.Abnormal = true
		}
		p.End++
	}
	p.Running = p.End == len(s.Messages) && (s.Running || s.Pending)
	if p.End == len(s.Messages) && s.Run != nil && s.Run.State != "completed" && !s.Run.active() {
		p.Abnormal = true
	}
	if !p.Running && p.End > start {
		last := s.Messages[p.End-1]
		if last.Kind == "" && last.Tool == "" && strings.TrimSpace(last.Text) != "" {
			p.Answer = p.End - 1
		}
	}
	return p
}
func (a *preview) processMessages(s *session, p processRange, selected int) {
	end := p.End
	if p.Answer >= 0 {
		end = p.Answer
	}
	if end > p.Start && p.Start < len(s.Messages) {
		firstMessage := s.Messages[p.Start]
		if firstMessage.processGroup == nil {
			firstMessage.processGroup = &toolGroupState{Open: p.Running || p.Abnormal || p.Answer < 0, Running: p.Running, Failed: p.Abnormal, Shown: processPageSize}
		}
		state := firstMessage.processGroup
		if state.Running && !p.Running && !state.Touched {
			state.Open = p.Abnormal || p.Answer < 0
		}
		if p.Abnormal && !state.Failed {
			state.Open = true
		}
		state.Running, state.Failed = p.Running, p.Abnormal
		open := live(func() bool { return state.Open || s.Density == "verbose" || (selected >= p.Start && selected < end) })
		label := "工作过程"
		if p.Running {
			label = "正在工作"
		} else if p.Abnormal {
			label = "工作过程 · 有失败或中断"
		}
		counts := fmt.Sprintf(" · %d 个步骤 · %d 个工具调用", end-p.Start, p.Tools)
		ui.Column().Key(fmt.Sprintf("process/%s/%d", s.RemoteID, p.Start)).Style(style.Gap(8), style.MinWidth(0)).Children(func() {
			ui.ButtonBase().Label("展开或收起工作过程").Expanded(open).Style(style.Width(style.Fill), style.Justify(style.Start), style.FontSize(12), style.Gap(6), style.Padding(5, 7), style.Radius(6), style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text))).OnClick(tap(func() { state.Open = !open(); state.Touched = true })).Children(func() {
				ui.Icon(live(func() *ui.SVG {
					if open() {
						return icons["chevron-down"]
					}
					return icons["chevron-right"]
				})).Style(style.FontSize(16))
				ui.Text(live(func() string {
					if p.Running && s.Pending {
						return a.tr("等待审批") + counts
					}
					return label + counts
				})).Style(style.SingleLine(true))
			})
			ui.Show(open, func() {
				first := live(func() int { return max(p.Start, end-max(processPageSize, state.Shown)) })
				ui.Show(live(func() bool { return first() > p.Start }), func() {
					a.action(live(func() string { return fmt.Sprintf("显示更早步骤（还有 %d 个）", first()-p.Start) })).Style(style.AlignSelf(style.Start)).OnClick(tap(func() { state.Shown = max(processPageSize, state.Shown) + processPageSize }))
				})
				ui.Show(live(func() bool {
					return selected >= p.Start && selected < first() && selected < len(s.Messages) && s.Messages[selected].Kind != "file"
				}), func() {
					m := s.Messages[selected]
					if m.Kind == "thought" || m.Kind == "tool" {
						m.Expanded = true
					}
					a.conversationRow(s, selected, selected)
					a.note("中间步骤已折叠，可继续显示更早步骤。")
				})
				indexes := derived(func() []int {
					var out []int
					for i := first(); i < min(end, len(s.Messages)); i++ {
						out = append(out, i)
					}
					return out
				})
				ui.For(indexes, func(i int) int { return i }, func(i int) {
					m := s.Messages[i]
					ui.Show(live(func() bool { return m.Kind != "file" }), func() {
						if i == selected && (m.Kind == "thought" || m.Kind == "tool") {
							m.Expanded = true
						}
						a.conversationRow(s, i, selected)
					})
				})
			})
		})
	}
	for i := p.Start; i < end && i < len(s.Messages); i++ {
		index := i
		ui.Show(live(func() bool { return index < len(s.Messages) && s.Messages[index].Kind == "file" }), func() {
			a.conversationRow(s, index, selected)
		}, func() {
			ui.Show(live(func() bool {
				return index < len(s.Messages) && s.Messages[index].Kind == "tool" && s.Messages[index].Tool == "create_workflow"
			}), func() {
				a.conversationWorkflow(s, s.Messages[index])
			})
		})
	}
	if p.Answer >= 0 && p.Answer < len(s.Messages) {
		a.conversationRow(s, p.Answer, selected)
	}
}
