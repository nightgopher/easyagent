package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCompanionsQuietImportAndCuratedKnowledgeExpert(t *testing.T) {
	imported := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" && r.URL.Path == "/knowledge/sources" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			imported <- body
			fmt.Fprint(w, `{"id":"src-1","name":"Quiet.md","path":"/Users/test/Notes","directories":["."],"version":1}`)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()

	a := businessFixture(t)
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	a.Live.Data["companions"] = map[string]any{
		"companions": []nativeCompanionStatus{
			{ID: "quiet-md", Name: "Quiet.md", Role: "本地知识库与多维表", Description: "本地知识库", Status: "ready", Version: "quiet 0.2.1"},
			{ID: "ego-browser", Name: "ego-lite", Role: "人机协同浏览器", Description: "人机浏览器", Status: "not_installed", InstallHint: "安装 ego-lite"},
		},
		"quiet_folders": []nativeQuietFolder{
			{Name: "Quiet.md", Path: "/Users/test/Notes", Default: true, Available: true, AlreadyAdded: false},
			{Name: "agent-lessons", Path: "/srv/knowledge/agent-lessons", Available: true, AlreadyAdded: true},
		},
	}

	// 1. Knowledge sources tab renders Quiet.md import panel, NOT the cross-capability companions strip.
	a.Settings.Open = true
	a.Settings.Tab = "memory-knowledge"
	tt := ui.NewTester(a.View, 1100, 900)
	for _, want := range []string{"从 Quiet.md 导入知识来源", "导入 Quiet.md 目录：Quiet.md"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q in knowledge sources view", want)
		}
	}
	if _, ok := tt.Find("推荐本地搭档"); ok {
		t.Fatal("expected 推荐本地搭档 to live under Skills page, not Memory & Knowledge")
	}
	a.importQuietFolder(a.quietFoldersList()[0])
	select {
	case got := <-imported:
		if got["name"] != "Quiet.md" || got["path"] != "/Users/test/Notes" {
			t.Fatalf("unexpected import payload: %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Quiet.md folder import request")
	}

	// 2. Skills (capabilities) page renders 推荐本地搭档.
	a.Settings.Tab = "capabilities"
	a.Settings.CapabilityTab = "mine"
	tt = ui.NewTester(a.View, 1100, 900)
	if _, ok := tt.Find("推荐本地搭档"); !ok {
		t.Fatal("expected 推荐本地搭档 on Skills page")
	}

	// 3. Curated knowledge assistant is bundled in expert market catalog.
	a.Settings.Tab = "agents"
	a.Settings.Business.ExpertTab = "market"
	tt = ui.NewTester(a.View, 1100, 900)
	if _, ok := tt.Find("知识库助手"); !ok {
		t.Fatal("expected curated 知识库助手 in bundled expert market catalog")
	}
}
