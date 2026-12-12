package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type taskRevision struct {
	Open                      bool
	Draft, Request, Submitted string
}

func stewardTaskID(m *message) string {
	if m.Tool == "host_session_create" && m.Status == "完成" {
		if id := str(m.Details["session_id"]); internalLinkID.MatchString(id) {
			return id
		}
	}
	return ""
}

func (a *preview) tickStewardTasks() {
	l := a.Live
	if !l.Connected || l.Client == nil || a.Settings.Open || l.Work.Open || len(a.Sessions) == 0 {
		return
	}
	a.pollReviews()
	s := a.current()
	if s.AgentID != desktopStewardID || time.Now().Before(s.StewardTaskPoll) {
		return
	}
	if (s.StewardOverview || len(s.Messages) == 0) && !l.Loading[overviewKey] {
		a.resource(overviewKey, "/work?view=all&limit=30")
	}
	s.StewardTaskPoll = time.Now().Add(5 * time.Second)
	if l.Data["business-agents"] == nil && !l.Loading["business-agents"] && l.ResourceErrors["business-agents"] == "" {
		a.resource("business-agents", "/agents")
	}
	pending := 0
	for key, loading := range l.Loading {
		if loading && strings.HasPrefix(key, "steward-task/") {
			pending++
		}
	}
	for i := len(s.Messages) - 1; i >= 0 && pending < 6; i-- {
		m := s.Messages[i]
		id := stewardTaskID(m)
		if id == "" {
			continue
		}
		key := "steward-task/" + id
		v := object(l.Data[key])
		state := str(v["state"])
		if l.ResourceErrors[key] != "" || l.Loading[key] {
			continue
		}
		if expertID := str(object(m.Args)["agent_id"]); state == "" && expertID != "" && a.businessAgentName(expertID) == expertID && !l.Loading["business-agents"] {
			a.resource("business-agents", "/agents")
		}
		if state == "" || state == "running" || state == "waiting_confirmation" || number(v["queued"]) > 0 {
			pending++
			a.resource(key, sessionPath(id)+"/task-status")
		}
	}
}

func (a *preview) stewardTaskCards(s *session, start, end int) {
	if a.Live == nil {
		return
	}
	tasks := derived(func() []*message {
		var tasks []*message
		if s.AgentID == desktopStewardID && end <= len(s.Messages) {
			for _, m := range s.Messages[start:end] {
				if stewardTaskID(m) != "" {
					tasks = append(tasks, m)
				}
			}
		}
		return tasks
	})
	ui.For(tasks, stewardTaskID, func(m *message) { a.stewardTaskCard(s, m, stewardTaskID(m)) })
}
func taskStatusLabel(m *message, v map[string]any, unavailable bool) string {
	if unavailable {
		return "状态暂不可用"
	}
	status := map[string]string{"running": "正在处理", "waiting_confirmation": "等待确认", "completed": "本轮已结束", "failed": "执行失败", "cancelled": "已取消", "interrupted": "执行中断", "idle": "尚未开始"}[str(v["state"])]
	if progress := str(v["progress"]); progress != "" && str(v["state"]) == "running" {
		status = progress
	}
	if status == "" {
		status = "正在读取状态"
	}
	if number(v["queued"]) > 0 {
		if boolean(v["paused"]) {
			status += " · 队列已暂停"
		} else {
			status += " · 有消息排队"
		}
	}
	if !boolean(m.Details["queued"]) && (str(v["state"]) == "" || str(v["state"]) == "idle") {
		status = "会话已创建，尚未投递任务"
	}

	if status == "本轮已结束" && str(v["reply"]) != "" {
		return "已回复"
	}
	return status
}
func (a *preview) stewardTaskCard(s *session, m *message, id string) {
	l := a.Live
	key := "steward-task/" + id
	sendKey := "task-revision/" + id
	args := object(m.Args)
	title := str(args["title"])
	if title == "" {
		title = "委派任务"
	}
	owner := derived(func() string {
		expertID := str(args["agent_id"])
		if expertID == "" {
			return "编程助手"
		}
		name := a.businessAgentName(expertID)
		if name == expertID {
			return "专家"
		}
		return name
	})
	if s.TaskRevisions == nil {
		s.TaskRevisions = map[string]*taskRevision{}
	}
	draft := s.TaskRevisions[id]
	if draft == nil {
		draft = &taskRevision{}
		s.TaskRevisions[id] = draft
	}

	data := derived(func() map[string]any {
		if l.ResourceErrors[key] != "" {
			return nil
		}
		return object(l.Data[key])
	})
	ui.Column().Style(style.MinWidth(0), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(7), style.TextColor(style.Palette.Accent)).Children(func() {
			icon("user")
			ui.Text(owner.Get).Style(style.FontSize(12), style.FontWeight(600), style.MinWidth(0), style.SingleLine(true))
			ui.Spacer()
			ui.Text(live(func() string {
				return "● " + taskStatusLabel(m, data.Get(), !l.Connected || l.ResourceErrors[key] != "")
			})).Role(ui.RoleStatus).Style(style.FontSize(11), style.TextColor(live(func() style.Color { return workflowColor(str(data.Get()["state"])) })))
			iconButton("refresh", "刷新状态").Disabled(live(func() bool { return !l.Connected || l.Loading[key] })).OnClick(tap(func() { a.resource(key, sessionPath(id)+"/task-status") }))
		})
		ui.Column().Style(style.MinWidth(0), style.Gap(9), style.Padding(2, 0, 4, 14), style.BorderWidth(0, 0, 0, 2), style.BorderColor(style.Palette.Accent.Alpha(.35))).Children(func() {
			ui.Text(title).Style(style.FontSize(15), style.FontWeight(600))
			ui.Show(live(func() bool { return str(data.Get()["reply"]) != "" }), func() {
				ui.Text(live(func() string { return str(data.Get()["reply"]) })).Style(style.FontSize(14), style.LineHeight(1.65))
			})
			ui.Show(live(func() bool { return str(data.Get()["error"]) != "" }), func() {
				ui.Text(live(func() string { return str(data.Get()["error"]) })).Style(style.TextColor(style.Palette.Danger))
			})
			ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
				ui.Show(live(func() bool { return !draft.Open }), func() {
					flatButton("comment", "补充要求").Style(style.TextColor(style.Palette.Accent)).OnClick(tap(func() { draft.Open = true }))
				})
				flatButton("external-link", "打开任务会话").OnClick(tap(func() { a.openAgentLink("easyagent://session/" + id) }))
			})
			ui.Show(live(func() bool { return draft.Open }), func() {
				ui.Row().Style(style.MinWidth(0), style.Align(style.Center), style.Gap(6), style.Padding(6, 8), style.Radius(10), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
					textAreaBase(&draft.Draft).Lines(1, 5).Placeholder(live(func() string { return "回复" + owner.Get() + "…" })).Label("给原会话的修改意见").Style(style.Grow(1), style.MinWidth(0), style.FontSize(14), style.Padding(5))
					iconButton("x", "收起回复").OnClick(tap(func() { draft.Open = false }))
					iconButton("send", "发送到原会话").Style(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)).Disabled(live(func() bool { return !l.Connected || l.Loading[sendKey] || strings.TrimSpace(draft.Draft) == "" })).OnClick(tap(func() { a.sendTaskRevision(id, draft) }))
				})
				ui.Show(live(func() bool { return l.ResourceErrors[sendKey] != "" }), func() { a.note(live(func() string { return l.ResourceErrors[sendKey] })) })
			})
		})
	})
}
func (a *preview) sendTaskRevision(id string, d *taskRevision) {
	text := strings.TrimSpace(d.Draft)
	if text == "" {
		return
	}
	if d.Request == "" || d.Submitted != text {
		d.Request, d.Submitted = requestID(), text
	}
	key := "steward-task/" + id
	a.operation("task-revision/"+id, "POST", sessionPath(id)+"/queue", map[string]any{"action": "add", "id": d.Request, "prompt": text}, func(any) {
		if strings.TrimSpace(d.Draft) == text {
			d.Draft = ""
			d.Open = false
		}
		d.Request, d.Submitted = "", ""
		a.Live.Notice = "补充要求已提交到原任务会话。"
		a.resource(key, sessionPath(id)+"/task-status")
	})
}
