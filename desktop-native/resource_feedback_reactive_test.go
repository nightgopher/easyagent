package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestResourceFeedbackTransitions(t *testing.T) {
	a := newPreview()
	a.Live = &liveState{Loading: map[string]bool{"sample": true}, Data: map[string]any{}, ResourceErrors: map[string]string{}}
	retries := 0
	tester := ui.NewTester(func() {
		a.renderResourceFeedback("sample", func() { retries++ })
		ui.Show(live(func() bool { return !a.resourceFeedback("sample") }), func() { ui.Text("Resource ready") })
	}, 400, 250)
	if _, ok := tester.Find("正在读取…"); !ok {
		t.Fatal("loading notice missing")
	}
	a.Live.Loading["sample"] = false
	a.Live.ResourceErrors["sample"] = "Load failed"
	touch()
	tester.Frame()
	if _, ok := tester.Find("Load failed"); !ok {
		t.Fatal("error notice missing")
	}
	if err := tester.Click("重试"); err != nil {
		t.Fatal(err)
	}
	if retries != 1 {
		t.Fatalf("retry calls = %d, want 1", retries)
	}
	delete(a.Live.ResourceErrors, "sample")
	a.Live.Data["sample"] = map[string]any{"ok": true}
	touch()
	tester.Frame()
	if _, ok := tester.Find("Resource ready"); !ok {
		t.Fatal("resource content missing")
	}
	if reads := tester.Untracked(); len(reads) != 0 {
		t.Fatalf("untracked reads: %v", reads)
	}
	if writes := tester.OwnedWrites(); len(writes) != 0 {
		t.Fatalf("writes in owned scopes: %v", writes)
	}
}
