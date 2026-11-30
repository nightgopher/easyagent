//go:build !android && !ios

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDesktopExportCompletion(t *testing.T) {
	a := alignmentPreview(t)
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "消息输入")
	tt.Type("/e")
	if !tt.HasText("/export · 导出会话（Markdown）") {
		t.Fatal("missing export completion")
	}
	tt.Key(0, ui.KeyTab)
	if got := a.current().Draft; got != "/export " {
		t.Fatalf("completed draft = %q", got)
	}
}

func TestDesktopExportSubmitsToCurrentSession(t *testing.T) {
	a := alignmentPreview(t)
	requests := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.URL.RequestURI()
		w.WriteHeader(http.StatusServiceUnavailable) // Do not open a native save dialog in tests.
	}))
	defer srv.Close()
	a.Live.Client, _ = newBackendClient(srv.URL, "")
	a.Live.Connected = true
	s := a.current()
	s.SelectedExpertID = "other-expert"
	s.Draft = "/export "
	a.submit()
	select {
	case got := <-requests:
		if want := "GET " + sessionPath(s.RemoteID) + "/export?format=md"; got != want {
			t.Fatalf("request = %s, want %s", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no export request")
	}
	if s.Draft != "" || a.SlashMenu {
		t.Fatal("submitted command remained in the composer")
	}
}

func TestDesktopExportAlreadyInProgress(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	s := a.current()
	s.Draft = "/export"
	a.Live.Loading["export/"+s.RemoteID] = true
	a.submit()
	if s.Draft != "/export" || a.Live.Error != "会话导出正在进行，请等待完成" {
		t.Fatalf("expected feedback and unchanged draft, error=%q draft=%q", a.Live.Error, s.Draft)
	}
}

func TestDesktopExportGuards(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*session)
	}{
		{"empty session", func(s *session) { s.RemoteID = "" }},
		{"busy session", func(s *session) { s.Running = true }},
		{"unexpected argument", func(s *session) { s.Draft = "/export json" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := alignmentPreview(t)
			a.Live.Connected = true
			s := a.current()
			s.Draft = "/export"
			tc.prepare(s)
			original := s.Draft
			a.submit()
			if a.Live.Error == "" || s.Draft != original {
				t.Fatalf("expected feedback and unchanged draft, error=%q draft=%q", a.Live.Error, s.Draft)
			}
		})
	}
}
