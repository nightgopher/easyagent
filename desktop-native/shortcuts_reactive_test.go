package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestShortcutBindingFollowsChangesAndCapture(t *testing.T) {
	original := nativeShortcuts
	t.Cleanup(func() { nativeShortcuts = original })
	calls := 0
	nativeShortcuts = []nativeShortcut{
		{ID: "one", Label: "One", Keys: "⌘ N", match: func(a *preview) bool { return !a.Settings.Open }, run: func(*preview) { calls++ }},
		{ID: "two", Label: "Two", Keys: "⌘ M"},
	}
	a := &preview{}
	tester := ui.NewTester(func() {
		a.dispatchNativeShortcuts()
		ui.Button("Change").OnClick(tap(func() { nativeShortcuts[0].Keys = "⌘ M" }))
		ui.Button("Capture").OnClick(tap(func() { a.Settings.CapturingShortcutID = "one" }))
	}, 400, 200)
	tester.Key(ui.Cmd, ui.KeyN)
	if calls != 1 {
		t.Fatalf("initial shortcut ran %d times, want 1", calls)
	}
	if err := tester.Click("Change"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyN)
	tester.Key(ui.Cmd, ui.KeyM)
	if calls != 2 {
		t.Fatalf("updated shortcut ran %d times, want 2", calls)
	}
	if err := tester.Click("Capture"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyM)
	if calls != 2 {
		t.Fatal("ordinary shortcut ran while capturing")
	}
	// The other shortcut owns Cmd-M; capture must report the conflict.
	if a.Settings.ShortcutConflict == "" || a.Settings.CapturingShortcutID != "one" {
		t.Fatalf("capture conflict = %q, capturing = %q", a.Settings.ShortcutConflict, a.Settings.CapturingShortcutID)
	}
	tester.Key(0, ui.KeyEscape)
	if a.Settings.CapturingShortcutID != "" {
		t.Fatal("Escape did not cancel capture")
	}
}
