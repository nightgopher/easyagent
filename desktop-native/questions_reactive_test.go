package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQuestionFormFollowsSelections(t *testing.T) {
	a := newPreview()
	a.Live = &liveState{Loading: map[string]bool{}}
	s := a.current()
	s.RemoteID = "test"
	item := confirmation{ID: "confirm", Args: map[string]any{"questions": []userQuestion{
		{Question: "选择一项", Options: []questionOption{{Label: "甲"}, {Label: "乙"}}},
		{Question: "可多选", Multi: true, Options: []questionOption{{Label: "一"}, {Label: "二"}}},
	}}}
	s.Confirmations = []confirmation{item}
	tester := ui.NewTester(func() { a.questionFields(s, item) }, 600, 800)
	checkSubmit := func(wantDisabled bool) {
		t.Helper()
		info, ok := tester.AccessNamed("提交回答")
		if !ok || info.Disabled != wantDisabled {
			t.Fatalf("submit exists=%v disabled=%v, want %v", ok, info.Disabled, wantDisabled)
		}
	}
	checkSubmit(true)
	if err := tester.Click("甲"); err != nil {
		t.Fatal(err)
	}
	checkSubmit(true)
	if err := tester.Click("一"); err != nil {
		t.Fatal(err)
	}
	checkSubmit(false)
	if err := tester.Click("甲"); err != nil {
		t.Fatal(err)
	}
	checkSubmit(false)
	if err := tester.Click("一"); err != nil {
		t.Fatal(err)
	}
	checkSubmit(true)
	if reads := tester.Untracked(); len(reads) != 0 {
		t.Fatalf("untracked reads: %v", reads)
	}
	if writes := tester.OwnedWrites(); len(writes) != 0 {
		t.Fatalf("writes in owned scopes: %v", writes)
	}
}
