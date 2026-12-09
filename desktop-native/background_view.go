package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// backgroundRefresh is how often the 「后台」 page reloads while a task runs.
const backgroundRefresh = 3 * time.Second

func backgroundKey(s *session) string { return "background/" + s.RemoteID }

// loadBackgroundTasks fetches the session's background bash tasks.
func (a *preview) loadBackgroundTasks(s *session) {
	if s.RemoteID == "" || a.Live.Client == nil {
		return
	}
	a.resource(backgroundKey(s), sessionPath(s.RemoteID)+"/background-tasks")
	if id := a.Live.Workbench.BackgroundTask; id != "" {
		a.resource(backgroundKey(s)+"/output", sessionPath(s.RemoteID)+"/background-tasks/"+id+"?tail=16384")
	}
	a.Live.Workbench.BackgroundFetched = time.Now()
}

func (a *preview) backgroundTasks(s *session) []map[string]any {
	var out []map[string]any
	for _, raw := range list(object(a.Live.Data[backgroundKey(s)])["tasks"]) {
		out = append(out, object(raw))
	}
	return out
}

func (a *preview) runningBackgroundTasks(s *session) int {
	n := 0
	for _, task := range a.backgroundTasks(s) {
		if task["running"] == true {
			n++
		}
	}
	return n
}

// backgroundWorkbench lists the session's background tasks with their status,
// lets the user read recent output and stop a running task (#244).
func (a *preview) backgroundWorkbench() {
	c := ui.Current()
	l := a.Live
	w := &l.Workbench
	s := a.current()
	tasks := derived(func() []map[string]any { return a.backgroundTasks(s) })
	running := derived(func() int { return a.runningBackgroundTasks(s) })
	ui.Watch(live(func() bool {
		return running.Get() > 0 && s.RemoteID != "" && l.Client != nil && !l.Loading[backgroundKey(s)] && time.Since(w.BackgroundFetched) >= backgroundRefresh
	}), func(refresh, _ bool) {
		if refresh {
			a.loadBackgroundTasks(s)
			touch()
		}
	})
	ui.Show(live(func() bool { return running.Get() > 0 }), func() {
		var cancel func()
		active := true
		var schedule func()
		schedule = func() {
			cancel = c.After(backgroundRefresh, func() {
				if !active {
					return
				}
				touch()
				if active {
					schedule()
				}
			})
		}
		schedule()
		ui.OnCleanup(func() { active = false; cancel() })
	})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(12)).Children(func() {
		ui.Column().Style(style.Gap(10)).Children(func() {
			a.note(live(func() string { return l.ResourceErrors[backgroundKey(s)] }))
			ui.Show(live(func() bool { return len(tasks.Get()) == 0 }), func() {
				a.note("本会话没有后台任务。bash 以 run_in_background 启动的命令会出现在这里。")
			})
			ui.For(indexedItems(tasks.Get), func(entry indexed[map[string]any]) int { return entry.Index }, func(entry indexed[map[string]any]) {
				_, task := entry.Index, entry.Item

				id := derived(func() string { return str(task["id"]) })
				ui.Column().Key(id.Peek()).Style(style.Gap(6), style.Padding(10), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						dot := style.Palette.TextMuted
						if task["running"] == true {
							dot = style.Palette.Accent
						}
						ui.Text("●").Style(style.FontSize(9), style.TextColor(dot))
						ui.Text(id.Get).Style(style.Font("monospace"), style.FontSize(12), style.FontWeight(500))
						ui.Text(str(task["status"])+backgroundElapsed(task)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						a.action("输出").Label("查看输出：" + id.Peek()).OnClick(tap(func() {
							w.BackgroundTask = id.Get()
							a.loadBackgroundTasks(s)
						}))
						if task["running"] == true {
							a.action("停止").Label("停止后台任务：" + id.Peek()).Disabled(live(func() bool { return l.Loading["background-stop/"+id.Get()] })).OnClick(tap(func() {
								a.operation("background-stop/"+id.Get(), "POST", sessionPath(s.RemoteID)+"/background-tasks/"+id.Get()+"/stop", map[string]any{}, func(any) { a.loadBackgroundTasks(s) })
							}))
						}
					})
					ui.Text(str(task["command"])).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MaxLines(2)).Selectable()
					ui.Show(live(func() bool { return w.BackgroundTask == id.Get() }), func() {

						output := derived(func() string {
							output := str(object(l.Data[backgroundKey(s)+"/output"])["output"])
							if output == "" {
								output = "（暂无输出）"
							}
							return output
						})
						nativePre(live(func() string { return ansiSequence.ReplaceAllString(output.Get(), "") }))

					})
				})

			})
		})
	})
}

func backgroundElapsed(task map[string]any) string {
	started, err := time.Parse(time.RFC3339Nano, str(task["started"]))
	if err != nil {
		return ""
	}
	end := time.Now()
	if finished, err := time.Parse(time.RFC3339Nano, str(task["finished"])); err == nil && !finished.IsZero() && finished.After(started) {
		end = finished
	}
	return fmt.Sprintf(" · %s", end.Sub(started).Round(time.Second))
}
