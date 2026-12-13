package main

import "testing"

func TestPaneRebindsWhenDraftBecomesSession(t *testing.T) {
	draft := &session{ID: 1, Title: "新会话", Draft: "hello"}
	a := &preview{Sessions: []*session{draft}, Active: draft.ID}
	before := paneKeyOf(a)
	// createBoundSession preserves the sidebar ID but replaces the draft.
	bound := &session{ID: draft.ID, RemoteID: "sess_1", Draft: draft.Draft}
	a.Sessions[0] = bound
	after := paneKeyOf(a)
	if after == before {
		t.Fatal("toolbar, transcript and composer still bound to the local draft")
	}
	bound.Title, bound.Draft, bound.Running = "hello", "", true
	if paneKeyOf(a) != after {
		t.Fatal("ordinary session updates must preserve the mounted composer")
	}
}
