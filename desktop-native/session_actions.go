package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) renameNativeSession(s *session) {
	a.Live.Rename = true
	a.Live.RenameOwner = s
	a.Live.TitleInput = s.Title
	a.MoreMenu = false
}
func (a *preview) patchSessionPreference(s *session, patch map[string]any, done func()) {
	if s.RemoteID == "" {
		return
	}
	a.operation("preferences/"+s.RemoteID, "PATCH", sessionPath(s.RemoteID), patch, func(any) {
		if title, ok := patch["title"].(string); ok {
			s.Title = title
		}
		if pinned, ok := patch["pinned"].(bool); ok {
			s.Pinned = pinned
		}
		if archived, ok := patch["archived"].(bool); ok {
			s.Archived = archived
			if a.current() == s {
				a.Archived = archived
			}
		}
		a.refreshLiveSessions("")
		if done != nil {
			done()
		}
	})
}
func (a *preview) deleteNativeSession(s *session) {
	a.Live.Confirm = &nativeConfirmation{"删除会话？", s.Title + "；这会永久删除当前主机上的会话记录。", func() {
		a.operation("delete-session", "DELETE", sessionPath(s.RemoteID), nil, func(any) { a.refreshLiveSessions("") })
	}}
}
func (a *preview) forkNativeSession(s *session) { a.forkNativeSessionTo(s, nil) }

// exportNativeSession 把会话日志导出为 Markdown 文件:取服务端导出端点,
// 弹系统保存对话框落盘(模式同 workbench.go 的 exportNativeFile)。
func (a *preview) exportNativeSession(s *session) {
	if s.RemoteID == "" {
		return
	}
	a.run("export/"+s.RemoteID, func(ctx context.Context, b *backendClient) (any, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", b.URL+sessionPath(s.RemoteID)+"/export?format=md", nil)
		if err != nil {
			return nil, err
		}
		if b.Token != "" {
			req.Header.Set("Authorization", "Bearer "+b.Token)
		}
		res, err := b.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		data, err := io.ReadAll(io.LimitReader(res.Body, 32<<20+1))
		if err != nil {
			return nil, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, fmt.Errorf("服务返回 HTTP %d", res.StatusCode)
		}
		name := strings.TrimSpace(s.Title)
		if name == "" {
			name = "会话-" + s.RemoteID
		}
		name = strings.Map(func(r rune) rune {
			if strings.ContainsRune(`/\:*?"<>|`, r) {
				return '-'
			}
			return r
		}, name+".md")
		target, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "导出会话", DefaultPath: name})
		if err != nil {
			return nil, err
		}
		if target == "" {
			return nil, nil
		}
		return target, os.WriteFile(target, data, 0600)
	}, func(v any) {
		if str(v) != "" {
			a.Live.Notice = "会话已导出:" + str(v)
		}
	})
}
func (a *preview) forkNativeSessionTo(s *session, application *string) {
	body := map[string]any{}
	if application != nil {
		body["application"] = *application
	}
	a.operation("fork/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/fork", body, func(v any) { a.refreshLiveSessions(str(object(v)["id"])) })
}
func (a *preview) sessionOptions(s *session, close func()) {
	menuOption("activity", a.tr("加入任务中心"), false).Disabled(live(func() bool { return s.RemoteID == "" || !a.Live.Connected || a.Live.Loading["work-save"] })).OnClick(tap(func() { close(); a.trackSession(s) }))
	busy := live(func() bool { return s.Running || s.Pending || s.Sending })
	pin := live(func() string {
		if s.Pinned {
			return "取消置顶"
		}
		return "置顶"
	})
	menuOption("pin", pin, false).Disabled(live(func() bool { return a.Live.Loading["preferences/"+s.RemoteID] })).OnClick(tap(func() { close(); a.patchSessionPreference(s, map[string]any{"pinned": !s.Pinned}, nil) }))
	menuOption("git-branch", "分叉会话", false).Disabled(live(func() bool { return busy() || a.Live.Loading["fork/"+s.RemoteID] })).OnClick(tap(func() { close(); a.forkNativeSession(s) }))
	menuOption("download", "导出会话", false).Disabled(live(func() bool { return busy() || a.Live.Loading["export/"+s.RemoteID] })).OnClick(tap(func() { close(); a.exportNativeSession(s) }))
	for _, target := range []struct{ Name, ID string }{{"编程", ""}} {
		menuOption("git-branch", "分叉为："+target.Name, false).Disabled(live(func() bool { return busy() || a.Live.Loading["fork/"+s.RemoteID] })).OnClick(tap(func() { close(); a.forkNativeSessionTo(s, &target.ID) }))
	}
	menuOption("edit", "重命名", false).OnClick(tap(func() { close(); a.renameNativeSession(s) }))
	archive := live(func() string {
		if s.Archived {
			return "恢复对话"
		}
		return "归档"
	})
	menuOption("archive", archive, false).Disabled(live(func() bool { return busy() || a.Live.Loading["preferences/"+s.RemoteID] })).OnClick(tap(func() { close(); a.patchSessionPreference(s, map[string]any{"archived": !s.Archived}, nil) }))
	menuOption("delete", "删除", false).Disabled(busy).OnClick(tap(func() { close(); a.deleteNativeSession(s) }))
}
func (a *preview) sessionRow(s *session) {
	root := ui.Row().Key(s.ID).Style(style.Gap(1), style.MinWidth(0), style.Radius(6), style.When(live(func() bool { return a.Active == s.ID }), style.Background(style.Palette.Accent.Alpha(.12)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.26))), style.When(live(func() bool { return a.Active != s.ID }), style.Hover(style.Background(style.Palette.SurfaceHover))))
	open := false
	root.Children(func() {
		item := ui.ButtonBase().Label(live(func() string { return s.Title })).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(34), style.Padding(5, 8), style.Gap(7)).OnClick(tap(func() { a.selectSession(s.ID) }))
		item.Children(func() {
			ui.Text(live(func() string { return s.Title })).Style(style.FontSize(13), style.MaxLines(1), style.Grow(1), style.MinWidth(0))
			ui.Show(live(func() bool { return s.Pinned }), func() {

				icon("pin")

			})
			ui.Show(live(func() bool { return s.Unread > 0 }), func() {

				// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.15)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(live(func() string { return fmt.Sprint(s.Unread) })).Label("未读结果").Style(style.FontSize(10), style.Padding(2, 5), style.Radius(8), style.Background(style.Palette.Accent.Alpha(.15)), style.TextColor(style.Palette.Accent))

			})
			ui.Show(live(func() bool { return s.Application != "" }), func() {

				// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(live(func() string { return a.sessionApplicationLabel(s) })).Style(style.MaxWidth(80), style.SingleLine(true), style.FontSize(9), style.Padding(2, 5), style.Radius(8), style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent))

			})
			ui.Show(live(func() bool { return s.Running || s.Pending }), func() {

				ui.Text("●").Style(style.TextColor(style.Palette.Accent))

			}, func() {
				if label := relativeSessionTime(s.UpdatedAt); label != "" {
					ui.Text(label).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
				}
			})
		})
		trigger := iconButton("menu", live(func() string { return "会话操作：" + s.Title })).Style(style.Width(24), style.Height(28)).OnClick(tap(func() { open = !open }))
		a.menuPanel(trigger, &open, func(panel ui.Element) { a.sessionOptions(s, func() { open = false }) })
		item.ContextMenu(func(menu *ui.Menu) {
			menu.Item("重命名").OnClick(tap(func() { a.renameNativeSession(s) }))
			label := "置顶"
			if s.Pinned {
				label = "取消置顶"
			}
			menu.Item(label).OnClick(tap(func() { a.patchSessionPreference(s, map[string]any{"pinned": !s.Pinned}, nil) }))
			if !s.Running && !s.Pending && !s.Sending {
				menu.Item("分叉会话").OnClick(tap(func() {
					if !s.Running && !s.Pending && !s.Sending {
						a.forkNativeSession(s)
					}
				}))
			}
		})
	})
}

// SessionInfo lists activity as Unix seconds; creation responses only carry
// created_at. Normalize both before rendering relative dates or time buckets.
func sessionActivityTime(metadata map[string]any) string {
	for _, field := range []string{"last_active", "created_at"} {
		if seconds := int64(number(metadata[field])); seconds > 0 {
			return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
		}
	}
	return ""
}

func relativeSessionTime(raw string) string {
	stamp, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return ""
	}
	age := time.Since(stamp)
	if age < time.Minute {
		return "刚刚"
	}
	if age < time.Hour {
		return fmt.Sprintf("%d 分钟前", int(age.Minutes()))
	}
	if age < 24*time.Hour {
		return fmt.Sprintf("%d 小时前", int(age.Hours()))
	}
	return fmt.Sprintf("%d 天前", int(age.Hours()/24))
}

var sidebarBucketLabels = [3]string{"今天", "7 天内", "更早"}

// sessionBucket groups sidebar sessions by local calendar age: today, the
// previous seven days, or older. Unparsable and future stamps sort with the
// newest and oldest group respectively.
func sessionBucket(raw string) int {
	stamp, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return 2
	}
	local := stamp.Local()
	today := time.Now()
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.Local)
	if !local.Before(today) {
		return 0
	}
	if !local.Before(today.AddDate(0, 0, -6)) {
		return 1
	}
	return 2
}
func (a *preview) saveRename() {
	l := a.Live
	s := l.RenameOwner
	if s == nil {
		s = a.current()
	}
	title := strings.TrimSpace(l.TitleInput)
	if title == "" {
		return
	}
	a.patchSessionPreference(s, map[string]any{"title": title}, func() {
		if l.RenameOwner == s {
			l.Rename = false
			l.RenameOwner = nil
			a.MoreMenu = false
		}
	})
}
