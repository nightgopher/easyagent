package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTasksWorkbenchUpdatesWhileOpen(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Workbench.Tab = "tasks"
	s := a.current()
	s.Messages = nil
	tt := ui.NewTester(a.tasksWorkbench, 500, 600)
	tt.Frame()
	if !tt.HasText("还没有执行步骤。") {
		t.Fatal("empty tool list missing")
	}
	m := &message{Kind: "tool", CallID: "one", Tool: "read", Status: "执行中"}
	s.Messages = append(s.Messages, m)
	touch()
	tt.Frame()
	if !tt.HasText("执行中 1 · 共 1 项") || !tt.HasText("read") || tt.HasText("还没有执行步骤。") {
		t.Fatal("new tool task did not appear")
	}
	m.Status = "完成"
	touch()
	tt.Frame()
	if !tt.HasText("执行中 0 · 共 1 项") || !tt.HasText("完成") {
		t.Fatal("completed tool task did not update")
	}
}
