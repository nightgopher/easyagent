package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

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
	// Resize the same populated workbench; even a wide preference must
	// switch back to unified when the containing window constrains it.
	for _, tc := range []struct {
		window          int
		preferred, pane float32
		wantSplit       bool
	}{{1400, 340, 340, false}, {1400, 440, 440, false}, {1400, 900, 900, true}, {900, 900, 580, false}} {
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
		if tc.wantSplit {
			if !split || old.W < 380 || code.W < 380 {
				t.Error("wide comparison should show two readable sides")
			}
		} else if split || code.W < tc.pane-52 {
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
