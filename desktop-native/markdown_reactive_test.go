package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMarkdownFollowsStreamingText(t *testing.T) {
	text := "First paragraph."
	var doc markdownDocument
	tester := ui.NewTester(func() {
		ui.Button("Append").OnClick(tap(func() { text = "First paragraph.\n\nSecond paragraph." }))
		doc.render(live(func() string { return text }), true)
	}, 600, 400)
	if _, ok := tester.Find("First paragraph."); !ok {
		t.Fatalf("initial text missing: %v", tester.Texts())
	}
	if err := tester.Click("Append"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, ok := tester.Find("Second paragraph."); !ok {
		t.Fatalf("updated text missing: %v", tester.Texts())
	}
	if reads := tester.Untracked(); len(reads) != 0 {
		t.Fatalf("untracked reads: %v", reads)
	}
	if writes := tester.OwnedWrites(); len(writes) != 0 {
		t.Fatalf("writes in owned scopes: %v", writes)
	}
}

func TestMarkdownLargeSourceFollowsText(t *testing.T) {
	text := strings.Repeat("a", 65<<10)
	var doc markdownDocument
	tester := ui.NewTester(func() {
		ui.Button("Append").OnClick(tap(func() { text += "end" }))
		doc.render(live(func() string { return text }), true)
	}, 600, 400)
	if doc.source == nil || doc.source.Buffer.String() != text {
		t.Fatal("large source was not initialized")
	}
	if err := tester.Click("Append"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if got := doc.source.Buffer.String(); got != text {
		t.Fatalf("large source length = %d, want %d", len(got), len(text))
	}
	if writes := tester.OwnedWrites(); len(writes) != 0 {
		t.Fatalf("writes in owned scopes: %v", writes)
	}
}
