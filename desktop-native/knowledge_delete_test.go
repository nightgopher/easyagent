package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDeleteKnowledgeSourceUIAndEndpoint(t *testing.T) {
	var deletedID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodDelete && r.URL.Path == "/knowledge/sources/legacy-agent-lessons":
			deletedID = "legacy-agent-lessons"
			fmt.Fprint(w, `{"deleted":true,"id":"legacy-agent-lessons"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/knowledge/sources":
			fmt.Fprint(w, `{"sources":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/agents":
			fmt.Fprint(w, `{"agents":[]}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()

	a := alignmentPreview(t)
	client, err := newBackendClient(srv.URL, "")
	if err != nil {
		t.Fatalf("newBackendClient: %v", err)
	}
	a.Live.Client = client
	a.Live.Connected = true
	a.Settings.Open = true
	a.Settings.Tab = "memory-knowledge"
	a.Live.Data["knowledge-sources"] = map[string]any{
		"sources": []any{
			map[string]any{
				"id":          "legacy-agent-lessons",
				"name":        "agent-lessons",
				"path":        "/tmp/missing-agent-lessons",
				"directories": []any{"knowledge"},
				"disabled":    true,
				"available":   false,
				"problem":     "当前主机无法读取此目录",
			},
		},
	}

	tt := ui.NewTester(a.View, 1240, 820)
	if !tt.HasText("移除") {
		t.Fatal("expected 移除 button on knowledge source card")
	}

	a.deleteKnowledgeSource("legacy-agent-lessons")
	waitNative(t, a, func() bool { return !a.Live.Loading["business-delete-source"] })
	if deletedID != "legacy-agent-lessons" {
		t.Fatalf("expected DELETE /knowledge/sources/legacy-agent-lessons, got %q", deletedID)
	}
}
