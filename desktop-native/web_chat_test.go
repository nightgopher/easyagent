package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWebChatContext(t *testing.T) {
	a := alignmentPreview(t)
	l := a.Live
	s := a.current()
	s.Draft = "保留问题"
	tt := ui.NewTester(a.View, 900, 640)
	click(t, tt, "添加与工具")
	click(t, tt, "网页调研")
	w := l.Research.Chat
	tt.SetClipboard("第一段 **原文**")
	click(t, tt, "从剪贴板保存摘录")
	click(t, tt, "选入")
	click(t, tt, "收藏")
	if !tt.HasText("取消收藏") || !tt.HasText("复制上下文") {
		t.Fatal("selection lost")
	}
	tt.SetClipboard("第二段")
	click(t, tt, "从剪贴板保存摘录")
	click(t, tt, "选入")
	click(t, tt, "仅收藏")
	if tt.HasText("第二段") || w.contextText(l) != "第一段 **原文**\n\n---\n\n第二段" {
		t.Fatal("filter changed the selected context")
	}
	click(t, tt, "复制上下文")
	click(t, tt, "整理成果")
	if a.hasWebChat() || !strings.Contains(a.researchForm().Notes, "第二段") || s.Draft != "保留问题" || s.Sending {
		t.Fatal("unexpected handoff")
	}
	var r researchState
	r.load(l.Dir)
	if len(r.Clips) != 2 || !r.Clips[0].Favorite || r.Clips[1].Favorite {
		t.Fatal("lost clips")
	}
}

func TestWebChatProjectBoundary(t *testing.T) {
	a := alignmentPreview(t)
	l := a.Live
	l.Config.ActiveHost = "one"
	a.startWebChat("a", chatHome+"c/example", "标题", "")
	w := l.Research.Chat
	if err := w.associate(l); err != nil || len(l.Research.list("one", "a", "", false)) != 1 {
		t.Fatal(err)
	}
	if err := w.saveClip(l, researchClip{Text: "a"}, false); err != nil {
		t.Fatal(err)
	}
	item := l.Research.Clips[0]
	w.selected[item.ID] = true
	for _, other := range []*webChat{{host: "two", project: "a"}, {host: "one", project: "b"}} {
		if len(other.clips(l, false)) != 0 {
			t.Fatal("cross project clips")
		}
	}
	if err := w.saveClip(l, item, true); err != nil || len(l.Research.Clips) != 0 || len(w.selected) != 0 {
		t.Fatal("stale selection")
	}
	a.leaveWebChat()
	a.startWebChat("a", chatHome, "", "")
	if l.Research.Chat.associate(l) == nil {
		t.Fatal("home is not a conversation")
	}
	if err := os.WriteFile(filepath.Join(l.Dir, clipsFile), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	l.Research.load(l.Dir)
	if l.Research.Chat.saveClip(l, researchClip{Text: "note"}, false) == nil {
		t.Fatal("corrupt file overwritten")
	}
}

func TestWebChatNavigation(t *testing.T) {
	for _, v := range []string{chatHome, "https://auth.openai.com/"} {
		if !allowedChatNavigation(v) {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"http://chatgpt.com/", "https://chatgpt.com.example.org/", "https://user@chatgpt.com/", "file:///tmp/a"} {
		if allowedChatNavigation(v) {
			t.Fatal(v)
		}
	}
}

func TestWebChatPickerAndHandoff(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	s := a.current()
	s.Draft = "原始问题"
	model := s.Model
	var web, ego nativeModelChoice
	for _, option := range a.pickerChoices("chatgpt") {
		if option.ID != "" {
			continue
		}
		if option.Name == egoChatName {
			ego = option
		} else {
			web = option
		}
	}
	if web.Name == "" || ego.Name == "" || web.listKey() == ego.listKey() {
		t.Fatal("missing destinations")
	}
	a.chooseModel(web)
	w := a.Live.Research.Chat
	if w == nil || w.egoTarget() != chatHome || s.Model != model || w.question != s.Draft {
		t.Fatal("wrong model or destination")
	}
	w.target = chatHome + "c/example"
	if w.egoTarget() != w.target {
		t.Fatal("lost conversation")
	}
	w.outline = true
	if err := w.addSelection(a.Live, "已选摘录"); err != nil {
		t.Fatal(err)
	}
	if err := w.saveClip(a.Live, researchClip{Text: "未选摘录"}, false); err != nil {
		t.Fatal(err)
	}
	body := w.prompt(a.Live)
	if !strings.Contains(body, "一手来源") || !strings.Contains(body, s.Draft) || !strings.Contains(body, "已选摘录") || strings.Contains(body, "未选摘录") {
		t.Fatal(body)
	}
	tt := ui.NewTester(a.View, 900, 640)
	click(t, tt, "交给专家")
	if a.hasWebChat() || !s.ExpertPicker || s.Sending || !strings.HasPrefix(s.Draft, "原始问题") || !strings.Contains(s.Draft, "已选摘录") {
		t.Fatalf("web=%v expert=%v sending=%v draft=%q connected=%v", a.hasWebChat(), s.ExpertPicker, s.Sending, s.Draft, a.Live.Connected)
	}
}

func TestWebChatEgoDraftRequiresConfirmation(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	s.Draft = "保留草稿"
	model := s.Model
	a.chooseModel(nativeModelChoice{Name: egoChatName})
	if a.Live.Confirm == nil || a.Live.Loading["research-open"] || a.hasWebChat() || s.Model != model || s.Draft != "保留草稿" {
		t.Fatal("handed off without user review")
	}
}
