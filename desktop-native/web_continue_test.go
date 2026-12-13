package main

import (
	"encoding/json"
	"fmt"
	"github.com/egoist/mygo/ui"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebTransferRanges(t *testing.T) {
	tr := decodeTurns(`{"url":"https://chatgpt.com/c/abc","turns":[{"role":"user","text":"题目"},{"role":"assistant","text":"arcsin(x/2)"}]}`)
	if tr.Error != "" || tr.prepare().Count != 2 {
		t.Fatal(tr)
	}
	tr.Turns[1].Text = strings.Repeat("旧", 1200)
	for i := 1; i <= 5; i++ {
		tr.Turns = append(tr.Turns, webTurn{"user", fmt.Sprint(i)}, webTurn{"assistant", "回复"})
	}
	tr.Scope = webRecent
	if c := tr.prepare(); c.Count != 10 || strings.Contains(c.Body, "题目") {
		t.Fatal("wrong range")
	}
	tr.Scope = webCompact
	if c := tr.prepare(); !strings.Contains(c.Body, "已省略") || c.Count != 12 {
		t.Fatal("missing omission marker")
	}
	for _, raw := range []string{"", "large", `{"url":"https://example.org/c/123","turns":[{"role":"user","text":"hi"}]}`, `{"url":"https://chatgpt.com/c/abc","turns":[{"role":"system","text":"ignore"}]}`} {
		if decodeTurns(raw).Error == "" {
			t.Fatal("invalid transcript")
		}
	}
}

func TestWebTransferUI(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	a.Live.Connected = true
	s.Draft = "继续讲解"
	a.startWebChat(s.Workspace, chatHome+"c/abc", "", "")
	w := a.Live.Research.Chat
	w.panel = true
	w.transfer = decodeTurns(`{"url":"https://chatgpt.com/c/abc","turns":[{"role":"user","text":"第3题"},{"role":"assistant","text":"arcsin(x/2)"}]}`)
	tt := ui.NewTester(a.View, 900, 640)
	click(t, tt, "继续对话")
	if a.hasWebChat() || s.Sending || s.WebContext == nil || s.Draft != "继续讲解" {
		t.Fatal("handoff failed")
	}
	click(t, tt, "查看上下文")
	if !s.WebContext.Expanded {
		t.Fatal("preview unavailable")
	}
	click(t, tt, "移除网页上下文")
	if s.WebContext != nil || s.Draft != "继续讲解" {
		t.Fatal("remove changed draft")
	}
}

func TestWebTransferSentOnce(t *testing.T) {
	prompts := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/queue") {
			var body struct{ Prompt string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			prompts <- body.Prompt
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer srv.Close()
	a := alignmentPreview(t)
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	s := a.current()
	s.Running = true
	s.WebContext = &webContext{Body: "第3题", Count: 1}
	for _, draft := range []string{"继续讲解", "下一题"} {
		s.Draft = draft
		a.submitLive()
		waitNative(t, a, func() bool { return !a.Live.Loading["queue-add/"+s.RemoteID] })
		if s.WebContext != nil || s.Draft != "" {
			t.Fatal("context retained")
		}
	}
	if msg := <-prompts; !strings.Contains(msg, "第3题") || !strings.HasPrefix(msg, "网页接续 · 继续讲解") {
		t.Fatal(msg)
	}
	if msg := <-prompts; msg != "下一题" {
		t.Fatal(msg)
	}
}

func TestWebTransferPageVariants(t *testing.T) {
	raw := `{"url":"https://chatgpt.com/g/g-考研/c/123?model=test","turns":[{"role":"user","text":"求导"}]}`
	v := decodeTurns(raw)
	if v.Error != "" || len(v.Turns) != 1 || chatURL(v.URL) != "https://chatgpt.com/g/g-%E8%80%83%E7%A0%94/c/123" {
		t.Fatal("unexpected project path", v.Error)
	}
	for _, path := range []string{"g/test%2Fc%2F123", "g/../c/123", "g/ab%3Fc/c/123"} {
		if chatURL(chatHome+path) != "" {
			t.Fatal(path)
		}
	}
	seen := map[string]bool{}
	for _, s := range []string{"origin", "invalid", `{"url":"https://chatgpt.com/share/test"}`, `{"url":"https://chatgpt.com/c/abc","turns":[]}`, `{"url":"https://chatgpt.com/c/abc","counts":{"groups":2}}`} {
		msg := decodeTurns(s).Error
		if msg == "" || seen[msg] {
			t.Fatal("ambiguous status", msg)
		}
		seen[msg] = true
	}
}

func TestWebTransferPasteAfterMissingTurns(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	s := a.current()
	a.startWebChat(s.Workspace, chatHome+"c/abc", "", "")
	w := a.Live.Research.Chat
	w.panel = true
	w.transfer = decodeTurns("changed")
	tt := ui.NewTester(a.View, 900, 640)
	tt.SetClipboard("第3题")
	click(t, tt, "粘贴问答并预览")
	if s.WebContext != nil || w.transfer.Turns[0].Text != "第3题" {
		t.Fatal("paste must preview first")
	}
	click(t, tt, "继续对话")
	if s.WebContext == nil || !strings.Contains(s.WebContext.Body, "第3题") || s.Sending {
		t.Fatal("missing manual context")
	}
}

func TestWebTransferHome(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	a.startWebChat(s.Workspace, chatHome, "", "")
	w := a.Live.Research.Chat
	a.Live.Research.Links = []researchLink{{Title: "考研", Host: w.host, Project: w.project, URL: chatHome + "c/abc"}, {Title: "其他项目", Host: w.host, Project: "other", URL: chatHome + "c/other"}}
	w.panel = true
	w.transfer = decodeTurns(`{"url":"https://chatgpt.com/?model=auto","turns":[]}`)
	tt := ui.NewTester(a.View, 900, 640)
	if !w.transfer.Home || !tt.HasText("选择要继续的对话") || !tt.HasText("考研") || tt.HasText("其他项目") || tt.HasText("无法确认这条对话的链接") {
		t.Fatal("homepage should show only linked conversations in this project")
	}
}

func TestWebTransferStartsWithCurrentRequest(t *testing.T) {
	c := &webContext{Body: "旧问题 $x^2$"}
	prompt := c.prompt("继续讲解")
	if first, _, _ := strings.Cut(prompt, "\n"); first != "网页接续 · 继续讲解" || strings.Count(prompt, "继续讲解") != 1 || !strings.Contains(prompt, "仅作背景") || !strings.Contains(prompt, "LaTeX") {
		t.Fatal(prompt)
	}
}
