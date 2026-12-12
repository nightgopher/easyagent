package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestModelPickerWheelAndKeyboard(t *testing.T) {
	for _, width := range []int{900, 1240} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := alignmentPreview(t)
			a.ModelMenu = true
			a.Live.Models = nil
			for i := 0; i < 137; i++ {
				a.Live.Models = append(a.Live.Models, fmt.Sprintf("model-%03d", i))
			}
			tt := ui.NewTester(a.View, float32(width), 640)
			click(t, tt, "搜索模型")
			viewport, ok := tt.Find("模型列表")
			if !ok {
				t.Fatal("missing list")
			}
			before, _ := tt.Find("选择模型：model-000")
			tt.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}, 0, 400)
			for i := 0; i < 5; i++ {
				tt.Frame()
			}
			after, _ := tt.Find("选择模型：model-000")
			if after.H > 0 && after.Y >= before.Y-100 {
				t.Fatalf("wheel snapped back: before=%+v after=%+v", before, after)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			row, _ := tt.Find("选择模型：model-001")
			if row.Y < viewport.Y || row.Y+row.H > viewport.Y+viewport.H+1 {
				t.Fatalf("keyboard row not visible: %+v in %+v", row, viewport)
			}
			tt.Type("136")
			tt.Frame()
			if !tt.HasText("model-136") || a.Live.ModelIndex != 0 {
				t.Fatal("search failed to reset navigation")
			}
			tt.Key(0, ui.KeyEscape)
			if a.ModelMenu {
				t.Fatal("escape did not dismiss")
			}
		})
	}
}

func TestSmallModelPickerShowsAllRows(t *testing.T) {
	a := alignmentPreview(t)
	a.ModelMenu = true
	a.Live.Models = []string{"coding", "glm-5.3-flash", "deepseek-flash"}
	tt := ui.NewTester(a.View, 1240, 820)
	viewport, ok := tt.Find("模型列表")
	if !ok {
		t.Fatal("missing model list")
	}
	for _, name := range a.Live.Models {
		row, ok := tt.AccessNamed("选择模型：" + name)
		if !ok || row.Bounds.H < 25 || row.Bounds.Y+row.Bounds.H > viewport.Y+viewport.H+1 {
			t.Fatalf("model row %s clipped: %+v in %+v", name, row.Bounds, viewport)
		}
	}
}

func TestLargeModelPickerVirtualizesAndRevealsKeyboardChoice(t *testing.T) {
	a := alignmentPreview(t)
	a.ModelMenu = true
	a.Live.Models = nil
	for i := range 1200 {
		a.Live.Models = append(a.Live.Models, fmt.Sprintf("model-%04d", i))
	}
	tt := ui.NewTester(a.View, 900, 640)
	click(t, tt, "搜索模型")
	if len(tt.Texts()) > 200 {
		t.Fatalf("built the entire model catalog: %d texts", len(tt.Texts()))
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	viewport, _ := tt.Find("模型列表")
	last, ok := tt.Find("选择模型：model-1199")
	if !ok || last.H == 0 || last.Y < viewport.Y || last.Y+last.H > viewport.Y+viewport.H+1 {
		t.Fatalf("wrapped keyboard selection invisible: %+v in %+v", last, viewport)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	first, ok := tt.Find("选择模型：model-0000")
	if !ok || first.H == 0 || first.Y < viewport.Y || first.Y+first.H > viewport.Y+viewport.H+1 {
		t.Fatalf("keyboard did not return to first model: %+v", first)
	}
	tt.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}, 0, 100000)
	for range 3 {
		tt.Frame()
	}
	if _, ok := tt.Find("选择模型：model-1199"); !ok {
		t.Fatal("wheel cannot reach last model")
	}
	tt.Type("0050")
	tt.Frame()
	if !tt.HasText("model-0050") || a.Live.ModelIndex != 0 || len(tt.Texts()) > 200 {
		t.Fatal("search did not reset the virtualized catalog")
	}
}

func TestCompletionMenusKeepKeyboardSelectionVisible(t *testing.T) {
	for _, kind := range []string{"commands", "mentions"} {
		t.Run(kind, func(t *testing.T) {
			a := alignmentPreview(t)
			s := a.current()
			label := "命令列表"
			if kind == "commands" {
				a.SlashMenu = true
			} else {
				label = "文件引用列表"
				s.Draft = "#"
				files := []any{}
				for i := 0; i < 40; i++ {
					files = append(files, fmt.Sprintf("file-%02d.go", i))
				}
				a.Live.Data["mention/"+s.RemoteID] = files
			}
			tt := ui.NewTester(a.View, 900, 640)
			click(t, tt, "消息输入")
			for i := 0; i < 9; i++ {
				tt.Key(0, ui.KeyDown)
			}
			tt.Frame()
			rowLabel := "file-09.go"
			if kind == "commands" {
				m := a.commandMatches(s.Draft)
				rowLabel = m[9].Name + " · " + m[9].Description
			}
			viewport, ok := tt.Find(label)
			if !ok {
				t.Fatal("missing scroll list")
			}
			row, ok := tt.Find(rowLabel)
			if !ok || row.H == 0 || row.Y < viewport.Y || row.Y+row.H > viewport.Y+viewport.H+1 {
				t.Fatalf("keyboard selection invisible: %s %+v in %+v", rowLabel, row, viewport)
			}
			tt.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}, 0, -400)
			for i := 0; i < 3; i++ {
				tt.Frame()
			}
			row, _ = tt.Find(rowLabel)
			if row.H > 0 && row.Y+row.H <= viewport.Y+viewport.H {
				t.Fatal("wheel forced back to keyboard selection")
			}
		})
	}
}

func TestFilesShortcutSelectsFiles(t *testing.T) {
	a := alignmentPreview(t)
	a.Workbench = true
	a.Live.Workbench.Tab = "context"
	tt := ui.NewTester(a.View, 900, 640)
	tt.Key(ui.Cmd, ui.KeyP)
	if !a.Workbench || a.Live.Workbench.Tab != "files" {
		t.Fatal("file shortcut opened another panel")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	if a.Workbench {
		t.Fatal("file shortcut failed to close files")
	}
}
