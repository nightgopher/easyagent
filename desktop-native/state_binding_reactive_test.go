package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTextInputNotifiesLiveBindings(t *testing.T) {
	var value string
	var seen string
	tester := ui.NewTester(func() {
		textInput(&value).Label("Input").OnChange(func() { seen = value })
		ui.Text(live(func() string { return "Value: " + value }))
	}, 400, 200)
	if err := tester.Focus("Input"); err != nil {
		t.Fatal(err)
	}
	tester.Type("abc")
	tester.Frame()
	if value != "abc" || seen != "abc" {
		t.Fatalf("field = %q, OnChange saw %q; want abc", value, seen)
	}
	if _, ok := tester.Find("Value: abc"); !ok {
		t.Fatalf("binding did not update: %v", tester.Texts())
	}
	if writes := tester.OwnedWrites(); len(writes) != 0 {
		t.Fatalf("writes in owned scopes: %v", writes)
	}
}

func TestCheckboxNotifiesLiveBindings(t *testing.T) {
	var value bool
	var seen bool
	tester := ui.NewTester(func() {
		checkbox(&value, "Enabled").OnChange(func() { seen = value })
		ui.Text(live(func() string {
			if value {
				return "Enabled now"
			}
			return "Disabled now"
		}))
	}, 400, 200)
	if err := tester.Click("Enabled"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !value || !seen {
		t.Fatalf("field = %v, OnChange saw %v; want true", value, seen)
	}
	if _, ok := tester.Find("Enabled now"); !ok {
		t.Fatalf("binding did not update: %v", tester.Texts())
	}
}

func TestBusyDialogStaysOpenOnDismiss(t *testing.T) {
	busy := true
	open := ui.NewSignal(true)
	tester := ui.NewTester(func() {
		ui.Watch(open.Get, func(shown, _ bool) {
			if !shown && busy {
				open.Set(true)
			}
		})
		ui.DialogBase(open, func(backdrop, panel ui.Element) { ui.Text("Busy dialog") })
	}, 400, 200)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if !open.Peek() {
		t.Fatal("busy dialog closed on Escape")
	}
	if _, ok := tester.Find("Busy dialog"); !ok {
		t.Fatal("busy dialog is no longer visible")
	}
	busy = false
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if open.Peek() {
		t.Fatal("idle dialog did not close on Escape")
	}
}

func TestModalForDismissesField(t *testing.T) {
	var requested string
	show := true
	tester := ui.NewTester(func() {
		ui.Button("Open").OnClick(tap(func() { requested = "item" }))
		ui.DialogFor(modalFor(&requested, func() bool { return show }), func(item string, panel ui.Element) {
			ui.Text("Confirm " + item)
		})
	}, 400, 200)
	if err := tester.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, ok := tester.Find("Confirm item"); !ok {
		t.Fatal("dialog did not open")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if requested != "" {
		t.Fatalf("dismissed dialog left request %q", requested)
	}
}
