package main

import (
	_ "embed"
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const riceSource = "chibi_rice"

//go:embed wallpapers/rice.webp
var riceSheet []byte

var riceHeart = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="currentColor"><path d="M12 22C9 19 1 14 1 8A6 6 0 0 1 12 5A6 6 0 0 1 23 8C23 14 15 19 12 22Z"/></svg>`))

type riceMode int

const (
	riceIdle riceMode = iota
	riceThink
	riceWork
	riceSmile
	riceSleep
	riceFeed
)

type riceAnimation struct {
	sheet                            *ui.Bitmap
	loading                          <-chan *ui.Bitmap
	owner                            *session
	activeRun                        string
	mode                             riceMode
	since, lastInput, fed, completed time.Time
	scroll                           float32
	frame                            int
	target                           ui.Rect
	down                             ui.Point
	pressed                          bool
}

func riceActivity(s *session) riceMode {
	if s.Pending || (s.Run != nil && s.Run.State == "waiting_confirmation") {
		return riceThink
	}
	if s.Running {
		for i := len(s.Messages) - 1; i >= 0; i-- {
			m := s.Messages[i]
			if m.User {
				break
			}
			if m.RunID == s.runID() && m.Kind == "tool" && m.Status == "执行中" {
				return riceWork
			}
		}
		return riceThink
	}
	if s.Sending {
		return riceThink
	}
	return riceIdle
}

func (r *riceAnimation) advance(s *session, now time.Time) {
	if r.owner != s {
		*r = riceAnimation{sheet: r.sheet, loading: r.loading, target: r.target, owner: s, since: now, lastInput: now}
	}
	mode := riceActivity(s)
	if mode != riceIdle || s.Scroll.Y() != r.scroll {
		r.lastInput = now
		r.scroll = s.Scroll.Y()
	}
	if s.Running {
		r.activeRun = s.runID()
		r.completed = time.Time{}
	} else if r.activeRun != "" {
		if s.runID() == r.activeRun && s.Run.State == "completed" && s.Run.Error == "" {
			r.completed = now
			r.lastInput = now
		}
		r.activeRun = ""
	}
	switch {
	case now.Sub(r.fed) < 3200*time.Millisecond:
		mode = riceFeed
	case mode == riceIdle && now.Sub(r.completed) < 2200*time.Millisecond:
		mode = riceSmile
	case mode == riceIdle && now.Sub(r.lastInput) >= 3*time.Minute:
		mode = riceSleep
	}
	if mode != r.mode {
		r.mode, r.since = mode, now
		if mode == riceFeed {
			r.since = r.fed
		}
	}
	t := now.Sub(r.since).Seconds()
	// Rows are packed in playback order. Hold the spoon still during thought,
	// and reverse the last few poses to breathe instead of reopening the eyes.
	switch mode {
	case riceThink:
		r.frame = 64 + min(11, int(t*13))
	case riceSleep:
		r.frame = 76 + min(11, int(t*7))
		if t > 1.6 {
			r.frame = 84 + int(math.Round(3*math.Cos((t-1.6)*2)))
		}
	case riceSmile:
		r.frame = 88 + min(11, int(t*10), int((2.2-t)*10))
	case riceFeed:
		r.frame = min(54, 5+int(t*16))
	case riceWork:
		r.frame = int(t*16) % 55
	default:
		r.frame = int(t*8) % 64
	}
}

// Use the existing UI tick. Only repaint changed frames, without invalidating
// the transcript's reactive bindings. Release the sheet on deselection.
func (a *preview) riceTick() { a.riceTickAt(time.Now()) }

func (a *preview) riceTickAt(now time.Time) {
	r := &a.Wallpaper.rice
	p := a.Settings.Preferences.Background
	if p.Source != riceSource || p.Strength == 0 {
		if r.owner != nil {
			*r = riceAnimation{}
		}
		return
	}
	if a.Window != nil && (!a.Window.IsVisible() || a.Window.IsMinimized()) {
		return
	}
	previous := r.frame
	r.advance(a.current(), now)
	if r.sheet == nil {
		if r.loading == nil {
			ch := make(chan *ui.Bitmap, 1)
			r.loading = ch
			go func() { ch <- packagedWallpaper(riceSheet) }()
		}
		select {
		case r.sheet = <-r.loading:
			r.loading = nil
			previous = -1
		default:
			return
		}
	}
	if previous != r.frame {
		a.Wallpaper.riceLayer.Repaint()
		if a.Window != nil {
			a.Window.Invalidate()
		}
	}
}

func (a *preview) riceInput(ev ui.InputEvent) {
	if a.Settings.Preferences.Background.Source != riceSource {
		return
	}
	r := &a.Wallpaper.rice
	r.lastInput = time.Now()
	if ev.Kind == ui.InputPointerDown {
		r.pressed = false
	}
}

// Observe only the transcript, leaving its selection, scroll and controls in
// charge of input. Never mount a transparent button over the conversation.
func (a *preview) riceClick(frame ui.Element, ev ui.InputEvent) {
	r := &a.Wallpaper.rice
	if r.owner == nil || a.Settings.Open || ev.Button != 0 || ev.Mods != 0 || (ev.Kind != ui.InputPointerDown && ev.Kind != ui.InputPointerUp) {
		return
	}
	x, y := frame.LocalToWindow(ev.X, ev.Y)
	pt := ui.Point{X: x, Y: y}
	if ev.Kind == ui.InputPointerDown {
		r.down, r.pressed = pt, r.target.Contains(pt)
		return
	}
	pressed := r.pressed
	r.pressed = false
	if pressed && !ev.Canceled && r.target.Contains(pt) && math.Hypot(float64(x-r.down.X), float64(y-r.down.Y)) <= 5 && time.Since(r.fed) >= 3200*time.Millisecond {
		r.fed = time.Now()
	}
}

func (a *preview) drawRice(p *ui.Painter, box ui.Rect) {
	r := &a.Wallpaper.rice
	// Anchor to the right on narrow windows. Stretch only the empty ocean on
	// wide displays and leave room below the bowl for the composer.
	scale := min(box.H/1760, box.W/1040)
	right := box.X + box.W
	split := right - 1152*scale
	h := 1512 * scale
	base := a.wallpaperImage()
	if split > box.X {
		p.ImageRegion(base, ui.Rect{W: 1536, H: 1512}, ui.Rect{X: box.X, Y: box.Y, W: split - box.X, H: h})
	}
	p.ImageRegion(base, ui.Rect{X: 1536, W: 1152, H: 1512}, ui.Rect{X: split, Y: box.Y, W: 1152 * scale, H: h})
	water := ui.Rect{X: box.X, Y: box.Y + h, W: box.W, H: box.H - h}
	p.ImageRegion(base, ui.Rect{Y: 1460, W: 2688, H: 52}, water, ui.ImageOptions{FlipY: true})
	p.FillGradient(water, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: style.Transparent, At: 0}, {Color: style.Hex("#091421"), At: 1}}}, 0)
	dst := ui.Rect{X: right - 848*scale, Y: box.Y + 460*scale, W: 660 * scale, H: 792 * scale}
	r.target = ui.Rect{X: dst.X + 100*scale, Y: dst.Y + 100*scale, W: 440 * scale, H: 645 * scale}
	i := r.frame
	p.ImageRegion(r.sheet, ui.Rect{X: float32(i%10) * 320, Y: float32(i/10) * 384, W: 320, H: 384}, dst)
	if r.mode == riceFeed {
		t := float32(i-5) / 49
		size := (48 + 22*float32(math.Sin(float64(t)*math.Pi))) * scale
		p.Icon(riceHeart, ui.Rect{X: dst.X + 510*scale, Y: dst.Y + (250-180*t)*scale, W: size, H: size}, style.Hex("#ff879c").Alpha(min(1, 8*(1-t))))
	}
}
