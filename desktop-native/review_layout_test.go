package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestReviewLayoutFixedUntilClosed(t *testing.T) {
	a := alignmentPreview(t)
	a.Workbench, a.Sidebar = true, false
	a.Live.Config.ActiveHost = "fixture-remote"
	a.bindWorkbench()
	w := &a.Live.Workbench
	w.Tab, w.SelectedRun = "review", "run-1"
	var old, next strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&old, "old line %d %s\n", i, strings.Repeat("abcdefghij", 10))
		fmt.Fprintf(&next, "new line %d %s\n", i, strings.Repeat("abcdefghij", 10))
	}
	file := map[string]any{"path": "sample.go", "kind": "modified", "before": old.String(), "after": next.String()}
	run := map[string]any{"run_id": w.SelectedRun, "files": []any{file}}
	a.Live.Data["review"], a.Live.Data["run-files"] = []any{run}, run
	a.Settings.Preferences.WorkbenchWidth = 900
	tt := ui.NewTester(a.View, 1400, 800)
	tt.Frame()
	tt.Frame()
	if w.Diff == nil || w.Diff.Layout != editor.DiffSplit {
		t.Fatal("wide opening should select split layout")
	}
	tt.Scroll(1100, 400, 0, 600)
	tt.Frame()
	before := w.Diff.ScrollY()
	if before < 500 {
		t.Fatalf("diff did not scroll: %v", before)
	}
	a.Settings.Preferences.WorkbenchWidth = 340
	tt.SetSize(900, 800)
	tt.Frame()
	tt.Frame()
	if w.Diff.Layout != editor.DiffSplit || w.Diff.ScrollY() < before-50 {
		t.Fatalf("resize changed layout or lost scroll: layout=%v before=%v after=%v", w.Diff.Layout, before, w.Diff.ScrollY())
	}
	oldRect, oldOK := tt.Find("Old text")
	newRect, newOK := tt.Find("New text")
	if !oldOK || !newOK || oldRect.W < 280 || oldRect.H < 400 {
		t.Fatalf("narrow split did not show its old side: old=%+v new=%+v", oldRect, newRect)
	}
	tt.Scroll(700, 400, 400, 0)
	tt.Frame()
	newAfter, _ := tt.Find("New text")
	if newAfter.X >= newRect.X-100 || newAfter.W < 250 {
		t.Fatalf("narrow split cannot scroll horizontally: before=%+v after=%+v", newRect, newAfter)
	}
	// Closing and reopening at the narrow width chooses unified anew.
	a.Workbench = false
	tt.Frame()
	a.openResource("review")
	tt.Frame()
	if w.Diff.Layout != editor.DiffUnified {
		t.Fatalf("narrow reopening should select unified, got %v", w.Diff.Layout)
	}
	tt.Frame()
	tt.Scroll(700, 400, 0, 600)
	tt.Frame()
	before = w.Diff.ScrollY()
	if before < 500 {
		t.Fatalf("unified diff did not scroll: %v", before)
	}
	a.Settings.Preferences.WorkbenchWidth = 900
	tt.SetSize(1400, 800)
	tt.Frame()
	tt.Frame()
	if w.Diff.Layout != editor.DiffUnified || w.Diff.ScrollY() < before-50 {
		t.Fatalf("widening changed unified layout or lost scroll: layout=%v before=%v after=%v", w.Diff.Layout, before, w.Diff.ScrollY())
	}
	// Selecting another file keeps the panel's chosen layout too.
	a.selectReviewFile(file)
	tt.Frame()
	if w.Diff.Layout != editor.DiffUnified {
		t.Fatal("selecting a file changed the panel layout")
	}
	// Leaving the review tab also starts a new lifecycle.
	a.openResource("files")
	a.Settings.Preferences.WorkbenchWidth = 900
	a.openResource("review")
	tt.Frame()
	if w.Diff.Layout != editor.DiffSplit {
		t.Fatalf("wide reopening should select split, got %v", w.Diff.Layout)
	}
}

func TestReviewLayout(t *testing.T) {
	a := alignmentPreview(t)
	a.Workbench, a.Sidebar = true, false
	a.Live.Config.ActiveHost = "fixture-remote"
	a.bindWorkbench()
	w := &a.Live.Workbench
	w.Tab = "review"
	prefix := "run-" + strings.Repeat("0123456789abcdef", 8)
	first, second := prefix+"-first", prefix+"-second"
	file := map[string]any{"path": "sample.go", "kind": "modified", "before": "return oldValue\n", "after": "return newValue\n"}
	run := func(id string) map[string]any { return map[string]any{"run_id": id, "files": []any{file}} }
	a.Live.Data["review"] = []any{run(first), run(second)}
	a.Live.Data["run-files"] = run(first)
	w.SelectedRun = first
	tt := ui.NewTester(a.View, 1400, 800)
	tt.SetLocale("en")
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}
	// A workbench opened narrow keeps unified layout while it is resized.
	for _, tc := range []struct {
		window          int
		preferred, pane float32
	}{{1400, 340, 340}, {1400, 440, 440}, {1400, 900, 900}, {900, 900, 580}} {
		a.Settings.Preferences.WorkbenchWidth = tc.preferred
		tt.SetSize(tc.window, 800)
		tt.Frame()
		trigger, code := bounds("选择任务快照"), bounds("New text")
		old, split := tt.Find("Old text")
		t.Logf("window %d, pane %.0f: snapshot=%+v old=%+v new=%+v", tc.window, tc.pane, trigger, old, code)
		left, right := float32(tc.window)-tc.pane, float32(tc.window)-44
		if trigger.W <= 0 || trigger.Y+trigger.H > code.Y || trigger.X < left || trigger.X+trigger.W > right || code.X < left || code.X+code.W > right+1 || code.H < 400 {
			t.Errorf("pane %.0f: snapshot or code outside reading area", tc.pane)
		}
		if split || code.W < tc.pane-52 {
			t.Errorf("pane %.0f: expected full-width unified diff", tc.pane)
		}
	}
	click(t, tt, "选择任务快照")
	if option := bounds(second); option.X < 0 || option.X+option.W > 900 {
		t.Fatalf("long ID option outside window: %+v", option)
	}
	click(t, tt, second)
	if w.SelectedRun != second {
		t.Fatal("selecting a long run ID did not preserve its full value")
	}
}
