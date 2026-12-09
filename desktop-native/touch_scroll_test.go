package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"testing"
	"time"
)

func TestReproConsecutiveSwipes(t *testing.T) {
	scroll := ui.NewScrollState()
	tt := ui.NewTester(func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(scroll).Children(func() { ui.Box().Style(s.Height(3000), s.NoShrink(true)) })
	}, 200, 200)
	tt.FingerDown(ui.Point{X: 100, Y: 170})
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 100, Y: 130})
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 100, Y: 90})
	tt.Advance(16 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 100, Y: 50})
	tt.Advance(16 * time.Millisecond)
	tt.FingerDown(ui.Point{X: 100, Y: 170})
	before := scroll.Y()
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 100, Y: 130})
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 100, Y: 80})
	after := scroll.Y()
	tt.FingerUp(ui.Point{X: 100, Y: 80})
	if after <= before {
		t.Fatalf("second swipe did not move content: before %.1f, after %.1f", before, after)
	}
}
