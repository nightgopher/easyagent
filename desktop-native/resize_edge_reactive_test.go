package main

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestResizeEdgeKeyboardUsesCurrentValue(t *testing.T) {
	a := &preview{}
	value := float32(500)
	tester := ui.NewTester(func() {
		ui.Column().Style(style.Width(600), style.Height(300)).Children(func() {
			a.resizeEdge("调整工作台宽度", false, value, 340, 900, func(next float32) { value = next })
		})
	}, 700, 400)
	if err := tester.Focus("调整工作台宽度"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyLeft)
	tester.Key(0, ui.KeyLeft)
	if value != 520 {
		t.Fatalf("width after two left keys = %v, want 520", value)
	}
	tester.Key(0, ui.KeyRight)
	if value != 510 {
		t.Fatalf("width after right key = %v, want 510", value)
	}
}
