package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestResearchHistoryIsolation(t *testing.T) {
	a := alignmentPreview(t)
	l := a.Live
	l.Config.ActiveHost = "mac"
	v := researchLink{Host: "mac", Project: "a", Title: "旧标题", URL: chatHome + "c/test/?ref=private#foo"}
	save := func(v researchLink) {
		t.Helper()
		if err := l.changeResearch(v, false); err != nil {
			t.Fatal(err)
		}
	}
	save(v)
	v.Pinned = true
	v.Title = "新标题"
	save(v)
	save(researchLink{Host: "mac", Project: "a", Title: "two", URL: chatHome + "g/g-demo/c/other"})
	v.Project = "b"
	save(v)
	var r researchState
	r.load(l.Dir)
	if len(r.Links) != 3 || len(r.list("linux", "a", "", false)) != 0 || len(r.list("mac", "b", "新", false)) != 1 {
		t.Fatal(r.Links)
	}
	got := r.list("mac", "a", "", false)
	if len(got) != 2 || got[0].URL != chatHome+"c/test" || got[0].Title != "新标题" {
		t.Fatal(got)
	}
	v.Archived = true
	save(v)
	if len(l.Research.list("mac", "b", "", false)) != 0 || len(l.Research.list("mac", "b", "", true)) != 1 {
		t.Fatal("archive")
	}
	if err := l.changeResearch(v, true); err != nil || len(l.Research.Links) != 2 {
		t.Fatal(err)
	}
	for _, raw := range []string{"", chatHome, chatHome + "share/test", "https://chatgpt.com.example.com/c/xyz", "https://user@chatgpt.com/c/id", "http://chatgpt.com/c/id", chatHome + "c/%2f", chatHome + "c/.."} {
		if chatURL(raw) != "" {
			t.Fatal(raw)
		}
	}
	if err := os.WriteFile(filepath.Join(l.Dir, researchFile), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	l.Research.load(l.Dir)
	if l.changeResearch(v, false) == nil {
		t.Fatal("corrupt history overwritten")
	}
}

func TestResearchPanel(t *testing.T) {
	a := alignmentPreview(t)
	s := a.current()
	a.Live.Connected = true
	s.Draft = "调研问题草稿"
	if settingsNavTarget("connectors", "ChatGPT") != "web-ai" {
		t.Fatal("missing search")
	}
	tt := ui.NewTester(a.View, 900, 680)
	click(t, tt, "添加与工具")
	click(t, tt, "网页调研")
	if !a.hasWebChat() || a.Live.Research.Chat.question != s.Draft || s.Sending {
		t.Fatal("chat must preserve draft")
	}
	click(t, tt, "调研管理")
	f := a.researchForm()
	if f.Question != s.Draft || s.Sending || !a.Settings.CapabilityHub {
		t.Fatal("handoff")
	}
	f.Title = "产品调研"
	f.URL = chatHome + "c/test"
	f.Notes = "选取的摘要"
	if err := a.Live.changeResearch(researchLink{Host: a.Live.Config.ActiveHost, Project: s.Workspace, Title: f.Title, URL: f.URL}, false); err != nil {
		t.Fatal(err)
	}
	touch()
	tt.Frame()
	for _, label := range []string{"网页 AI", "填入 ChatGPT", "关联到项目", "继续对话", "导入知识库", "交给专家"} {
		if !tt.HasText(label) {
			t.Fatal("missing " + label)
		}
	}
	body, err := f.material()
	if err != nil || !strings.Contains(body, f.URL) {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 550, Y: 310}, 0, 780)
	tt.Frame()
	click(t, tt, "交给专家")
	if a.Settings.Open || !strings.Contains(s.Draft, f.Notes) {
		t.Fatal("failed to transfer to draft")
	}
	s.addResearch(body)
	if !s.ExpertPicker || s.Sending || !strings.HasPrefix(s.Draft, "调研问题草稿") || strings.Count(s.Draft, f.Notes) != 1 {
		t.Fatal("unexpected draft")
	}
	s.Workspace = "other"
	if a.researchForm().Notes != "" {
		t.Fatal("project leak")
	}
}

func TestResearchCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a POSIX stub")
	}
	dir := t.TempDir()
	stub := "#!/bin/sh\n[ \"$#\" = 1 ] && [ \"$1\" = nodejs ] || exit 1\n/bin/cat > \"$SCRIPT\"\n"
	if err := os.WriteFile(filepath.Join(dir, "ego-browser"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("SCRIPT", filepath.Join(dir, "input"))
	question := "含引号\"\nhello`$()"
	if err := openChat(context.Background(), chatHome, question); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(os.Getenv("SCRIPT"))
	encoded, _ := json.Marshal(question)
	if err != nil || !strings.Contains(string(data), string(encoded)) || !strings.Contains(string(data), "page.fill") || !strings.Contains(string(data), "task.finish") || strings.Contains(string(data), "page.click") || strings.Contains(string(data), "press(") {
		t.Fatal("unexpected browser handoff")
	}
}

func TestResearchKnowledgeImport(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "web-research")
	created, indexed := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /knowledge/sources":
			if created == 0 {
				fmt.Fprint(w, `{"sources":[]}`)
			} else {
				fmt.Fprintf(w, `{"sources":[{"id":"test","path":%q}]}`, folder)
			}
		case "POST /knowledge/sources":
			created++
			var source struct{ Path string }
			if json.NewDecoder(r.Body).Decode(&source) != nil || source.Path != folder {
				t.Error("bad path")
			}
			fmt.Fprint(w, `{"id":"test"}`)
		case "POST /knowledge/sources/test/reindex":
			indexed++
			fmt.Fprint(w, `{"ok":true}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	b, err := newBackendClient(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := importResearch(context.Background(), b, dir, "# hello\nnotes"); err != nil {
			t.Fatal(err)
		}
	}
	files, err := os.ReadDir(folder)
	if err != nil || len(files) != 1 || created != 1 || indexed != 2 {
		t.Fatal(err, len(files), created, indexed)
	}
}
