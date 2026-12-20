package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestRiceSession(t *testing.T) {
	now := time.Unix(100, 0)
	s := &session{}
	var r riceAnimation
	check := func(want riceMode) {
		t.Helper()
		r.advance(s, now)
		if r.mode != want {
			t.Fatalf("mode %v, want %v", r.mode, want)
		}
	}
	check(riceIdle)
	now = now.Add(3 * time.Minute)
	check(riceSleep)
	s.Running = true
	s.Run = &runInfo{ID: "a", State: "running"}
	check(riceThink)
	s.Messages = []*message{{Kind: "tool", RunID: "old", Status: "执行中"}}
	check(riceThink)
	s.Messages = append(s.Messages, &message{Kind: "tool", RunID: "a", Status: "执行中"})
	check(riceWork)
	s.Pending = true
	check(riceThink)
	s.Pending = false
	s.Running = false
	s.Run.State = "completed"
	check(riceSmile)
	now = now.Add(3 * time.Second)
	check(riceIdle)
	for _, state := range []string{"failed", "cancelled", "stopped"} {
		s.Running = true
		s.Run.State = "running"
		check(riceWork)
		s.Running = false
		s.Run.State = state
		check(riceIdle)
	}
	s.Running = true
	check(riceWork)
	s = &session{Run: &runInfo{ID: "a", State: "completed"}}
	check(riceIdle)
}

func TestRiceClick(t *testing.T) {
	a := wallpaperPreview(t)
	a.Settings.Preferences.Background = wallpaperPreferences{Source: riceSource, Strength: 90}
	a.newSession()
	r := &a.Wallpaper.rice
	r.sheet = packagedWallpaper(riceSheet)
	a.wallpaperTick()
	tt := ui.NewTester(a.View, 1240, 820)
	p := r.target.Center()
	tt.ClickAt(ui.Point{X: 430, Y: 390})
	tt.Drag(p, ui.Point{X: p.X - 50, Y: p.Y})
	if !r.fed.IsZero() {
		t.Fatal("off-target click or drag fed the fish")
	}
	tt.ClickAt(p)
	if r.fed.IsZero() {
		t.Fatalf("missed hit at %+v", p)
	}
	before := tt.Image()
	a.riceTickAt(r.fed.Add(time.Second))
	tt.Frame()
	after := tt.Image()
	if bytes.Equal(before.Pix, after.Pix) {
		t.Fatal("feeding did not repaint the wallpaper")
	}
	if r.mode != riceFeed {
		t.Fatal("no reaction")
	}
	r.advance(a.current(), r.fed.Add(4*time.Second))
	if r.mode != riceIdle {
		t.Fatal("did not resume")
	}
	a.Settings.Preferences.Background.Source = "mist"
	a.wallpaperTick()
	if a.Wallpaper.rice.owner != nil {
		t.Fatal("animation retained after deselection")
	}
}
