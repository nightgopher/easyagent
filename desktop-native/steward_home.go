package main

import (
	"fmt"
	"net/url"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const overviewKey = "steward-task/overview/all"

func (a *preview) refreshOverview() {
	if a.Live.Connected && !a.Live.Loading[overviewKey] {
		a.resource(overviewKey, "/work?view=all&limit=30")
	}
}

func reviewKey(c *session) string { return "steward-task/review/" + c.runID() }
func (a *preview) pollReviews() {
	l := a.Live
	for _, c := range a.Sessions {
		if c.AgentID != desktopStewardID || c.Archived || c.RemoteID == "" || c.runID() == "" || c.Run.State != "completed" || time.Now().Before(c.ReviewPoll) {
			continue
		}
		c.ReviewPoll = time.Now().Add(5 * time.Second)
		key := reviewKey(c)
		if l.Loading[key] || l.ResourceErrors[key] != "" || (l.Data[key] != nil && str(object(l.Data[key])["state"]) != "pending") {
			continue
		}
		a.resource(key, sessionPath(c.RemoteID)+"/review?request_id="+url.QueryEscape(c.Run.RequestID))
	}
}
func (a *preview) reviewText(c *session) string {
	if c.AgentID != desktopStewardID || c.runID() == "" || c.Running {
		return ""
	}
	v := object(a.Live.Data[reviewKey(c)])
	if str(v["run_id"]) != c.runID() {
		return ""
	}
	if str(v["state"]) == "pending" {
		return "等待专家交付，收到回复后会自动汇总。"
	}
	return str(v["report"])
}
func (a *preview) reviewPanel(c *session) {
	ui.Show(live(func() bool { return a.reviewText(c) != "" }), func() {
		ui.Column().Style(s.Gap(8), s.Padding(14), s.Background(s.Palette.Surface), s.Radius(10)).Children(func() {
			ui.Text("管家初审").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Accent))
			ui.Text(live(func() string { return a.reviewText(c) })).Style(s.FontSize(14), s.LineHeight(1.6))
		})
	})
}
func (a *preview) stewardHome(c *session) {
	rows := derived(func() []nativeWorkItem { return businessDecode[nativeWorkPage](a.Live.Data[overviewKey]).Items })
	ui.Column().Style(s.Gap(10), s.Padding(20, 0, 6, 0)).Children(func() {
		ui.Text("ea·").Style(s.FontSize(40), s.FontWeight(600), s.TextColor(s.Palette.Accent))
		ui.Text("今天，想交给我什么？").Style(s.FontSize(26), s.FontWeight(500))
		a.note(live(func() string {
			if str(a.policy()["mode"]) == "direct" {
				return "当前由管家直接处理任务。你可以在设置中开启专家委派。"
			}
			if boolean(a.policy()["no_summary"]) {
				return "简单的事我来做，复杂的任务可以分给专家。"
			}
			return "简单的事我来做，复杂的任务可以分给专家，完成后我会汇总回复。"
		}))
	})
	a.reviewPanel(c)
	ui.Column().Style(s.Gap(12)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("最近任务").Style(s.FontSize(15), s.FontWeight(600))
			ui.Spacer()
			flatButton("refresh", "刷新").OnClick(tap(a.refreshOverview))
			flatButton("arrow-right", "查看全部").OnClick(tap(a.showAllWork))
		})
		ui.Show(live(func() bool { return len(rows.Get()) == 0 }), func() {
			ui.Text(live(func() string {
				if a.Live.ResourceErrors[overviewKey] != "" {
					return "暂时无法读取任务，请刷新重试。"
				}
				if a.Live.Loading[overviewKey] {
					return "正在读取任务…"
				}
				return "还没有任务。试试下面的说法，发送前可以修改。"
			})).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(13))
		})
		ui.For(indexedItems(live(func() []nativeWorkItem { v := rows.Get(); return v[:min(len(v), 5)] })), func(v indexed[nativeWorkItem]) int { return v.Index }, func(v indexed[nativeWorkItem]) {
			item := v.Item
			ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Padding(12, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
					ui.Text(item.Title).Style(s.FontSize(14), s.FontWeight(500), s.MaxLines(1))
					ui.Text(live(func() string {
						owner := a.businessAgentName(item.AgentID)
						if owner == "" {
							owner = "编程助手"
						}
						detail := item.Progress
						if detail == "" {
							detail = item.Question
						}
						if detail == "" {
							detail = item.Summary
						}
						if detail != "" {
							return fmt.Sprintf("%s  ·  %s", owner, detail)
						}
						return owner
					})).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
				})
				label := stewardAttentionLabel(item)
				if item.Attention == "" && item.RunState == "completed" {
					label = "本轮结束"
				}
				a.accentBadge(label)
				if !item.SessionMissing && item.SessionID != "" {
					flatButton("arrow-right", "查看").OnClick(tap(func() { a.openWorkSession(item) }))
				}
			})
		})
	})
	ui.Row().Style(s.Wrap(true), s.Gap(10)).Children(func() {
		for _, x := range [][2]string{{"梳理进展", "请梳理当前任务进度，列出需要我决定的事项。"}, {"分给专家", "请根据专家特长分派以下任务，并汇总交付结果："}, {"管家直接做", "这件事请你直接处理，不用分派给专家："}} {
			a.action(x[0]).Hidden(live(func() bool { return x[0] == "分给专家" && str(a.policy()["mode"]) == "direct" })).Disabled(live(func() bool { return c.Draft != "" })).OnClick(tap(func() {
				if c.Draft == "" {
					c.Draft = x[1]
					a.ReturnToComposer = true
				}
			}))
		}
	})
}
