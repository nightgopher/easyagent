package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// Web chat is the actual site, in its own browser profile. Conversation transfer is
// explicit and kept in memory until the user sends a follow-up.
type webChat struct {
	transfer                                         *webTransfer
	view                                             *mygo.WebView
	host, project, target, title, question           string
	panel, favorites, linking, outline, hideProjects bool
	selected                                         map[string]bool
}

type researchClip struct {
	ID, Host, Project, Text string
	Favorite                bool
}

const clipsFile = "web-research-clips.json"

func allowedChatNavigation(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Host) {
	case "chatgpt.com", "auth.openai.com", "auth0.openai.com", "accounts.google.com", "appleid.apple.com", "account.apple.com", "login.live.com", "login.microsoftonline.com":
		return true
	}
	return false
}

func (a *preview) hasWebChat() bool {
	return a.Live != nil && a.Live.Research.Chat != nil
}

func (a *preview) startWebChat(project, target, title, question string) {
	if a.Live == nil || phoneClient || a.hasWebChat() {
		return
	}
	if target != chatHome && (target == "" || chatURL(target) != target) {
		a.Live.Error = "请使用 ChatGPT 原对话链接"
		return
	}
	w := &webChat{host: a.Live.Config.ActiveHost, project: project, target: target, title: title, question: question, panel: question != "", selected: map[string]bool{}}
	if a.Window != nil && mygo.WebViewAvailable() {
		v, err := a.Window.NewWebView(mygo.WebViewOptions{URL: target, Page: mygo.PageOptions{Untrusted: true, Session: mygo.NewSession("easyagent-chatgpt")}})
		if err == nil {
			w.view = v
			a.bindResearchSelection(w)
			v.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
				if !allowedChatNavigation(e.URL) {
					e.PreventDefault()
				}
			})
		}
	}
	a.Live.Research.Chat = w
	a.ReturnToComposer = false
}

func (a *preview) leaveWebChat() {
	if !a.hasWebChat() {
		return
	}
	w := a.Live.Research.Chat
	a.Live.Research.Chat = nil
	if w.view != nil {
		w.view.Destroy()
	}
	a.ReturnToComposer = !a.Settings.Open
}

func (w *webChat) link() string {
	if w.view == nil {
		return chatURL(w.target)
	}
	return chatURL(w.view.Page().URL())
}

func (w *webChat) associate(l *liveState) error {
	target := w.link()
	if target == "" {
		return errors.New("请先在网页中打开一条已保存的 ChatGPT 对话")
	}
	v := researchLink{Host: w.host, Project: w.project, Title: strings.TrimSpace(w.title), URL: target}
	for _, old := range l.Research.Links {
		if old.Host == w.host && old.Project == w.project && old.URL == target {
			if v.Title == "" {
				v.Title = old.Title
			}
			v.Pinned = old.Pinned
		}
	}
	if v.Title == "" {
		return errors.New("请填写对话标题")
	}
	return l.changeResearch(v, false)
}

func (w *webChat) clips(l *liveState, selectedOnly bool) []researchClip {
	var out []researchClip
	for _, v := range l.Research.Clips {
		if v.Host != w.host || v.Project != w.project {
			continue
		}
		if selectedOnly && !w.selected[v.ID] || !selectedOnly && w.favorites && !v.Favorite {
			continue
		}
		out = append(out, v)
	}
	return out
}

func (w *webChat) saveClip(l *liveState, v researchClip, remove bool) error {
	if l.Config.ActiveHost != w.host || l.Research.ClipsInvalid {
		return errors.New("无法写入当前项目摘录，已保留原文件")
	}
	v.Text = strings.TrimSpace(v.Text)
	if v.Text == "" || len(v.Text) > 1<<20 {
		return errors.New("请先复制一段不超过 1 MiB 的文本")
	}
	var next []researchClip
	for _, old := range l.Research.Clips {
		if old.ID == v.ID && old.Project == w.project && old.Host == w.host {
			if !remove {
				old.Favorite = v.Favorite
				next = append(next, old)
			}
			continue
		}
		next = append(next, old)
	}
	if v.ID == "" && !remove {
		v.ID = requestID()
		v.Host, v.Project = w.host, w.project
		next = append(next, v)
	}
	if err := atomicJSON(filepath.Join(l.Dir, clipsFile), next); err != nil {
		return err
	}
	l.Research.Clips = next
	if remove {
		delete(w.selected, v.ID)
	}
	return nil
}

func (w *webChat) contextText(l *liveState) string {
	var parts []string
	for _, c := range w.clips(l, true) {
		parts = append(parts, c.Text)
	}
	return strings.Join(parts, "\n\n---\n\n")
}

func (w *webChat) exportContext(a *preview) {
	body := w.contextText(a.Live)
	if body == "" {
		return
	}
	a.run("research-export", func(_ context.Context, _ *backendClient) (any, error) {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "导出选中摘录", DefaultPath: "网页调研.md"})
		if path == "" || err != nil {
			return nil, err
		}
		return path, os.WriteFile(path, []byte(body+"\n"), 0600)
	}, func(v any) {
		if str(v) != "" {
			a.Live.Notice = "已导出调研摘录"
		}
	})
}
