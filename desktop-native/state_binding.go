package main

import (
	"reflect"

	"github.com/egoist/mygo/ui"
)

// The app keeps its state in plain struct fields, written by handlers on the
// UI thread and by liveTick, as it did on MyGo before 1.0, whose engine built
// the view again on every change. MyGo 1.0 builds a view once and updates
// only what reads signals, so stateRev stands in for that rebuild: a binding
// reads app state inside live, and touch wakes every such binding at once.
// Elements are made once and keep their focus, scroll and open popups.

// stateRev counts changes to app state; its value is never read.
var stateRev = ui.NewSignal(0)

// touch marks app state as changed: bindings made with live run again before
// the next frame. Call it after writing state that a view reads.
func touch() { stateRev.Update(func(n int) int { return n + 1 }) }

// live returns fn as a binding that runs again whenever touch is called.
func live[T any](fn func() T) func() T {
	return func() T {
		stateRev.Get()
		return fn()
	}
}

// derived is a value a view computes from app state: a memo, computed again
// when touch is called and only once for all that read it, where a local of
// a view's body would keep the value it had as the view was made. Read it
// with Get in a binding or a handler, and Peek where a body reads it once.
func derived[T any](fn func() T) *ui.Memo[T] { return ui.NewMemoFunc(live(fn), nil) }

// indexed is an item of a slice at its place. ui.For makes a row anew when
// the item at its key is not the one it was, so rows keyed by place follow a
// slice that has no key of its own.
type indexed[T any] struct {
	Index int
	Item  T
}

// indexedItems is items, each with its place, for ui.For over a slice.
func indexedItems[T any](items func() []T) *ui.Memo[[]indexed[T]] {
	return derived(func() []indexed[T] {
		src := items()
		out := make([]indexed[T], len(src))
		for i, item := range src {
			out[i] = indexed[T]{Index: i, Item: item}
		}
		return out
	})
}

// mirror is what binds a widget to a plain field: sig follows the field when
// touch is called, and the field follows sig, whoever sets it.
func mirror[T comparable](p *T) *ui.Signal[T] {
	sig := ui.NewSignal(*p)
	ui.Watch(live(func() T { return *p }), func(v, _ T) {
		if sig.Peek() != v {
			sig.Set(v)
		}
	})
	ui.Watch(sig.Get, func(v, _ T) {
		if *p != v {
			*p = v
			touch()
		}
	})
	return sig
}

// textInput is ui.TextInput bound to a plain string field. Typing writes the
// field at once, in the handler of the edit, as the pointer binding did
// before 1.0.
func textInput(p *string) *ui.TextInputElement {
	sig := mirror(p)
	return ui.TextInput(sig).OnChange(func() { *p = sig.Peek(); touch() })
}

// textInputBase is ui.TextInputBase bound to a plain string field.
func textInputBase(p *string) *ui.TextInputElement {
	sig := mirror(p)
	return ui.TextInputBase(sig).OnChange(func() { *p = sig.Peek(); touch() })
}

// textArea is ui.TextArea bound to a plain string field.
func textArea(p *string) *ui.TextAreaElement {
	sig := mirror(p)
	return ui.TextArea(sig).OnChange(func() { *p = sig.Peek(); touch() })
}

// textAreaBase is ui.TextAreaBase bound to a plain string field.
func textAreaBase(p *string) *ui.TextAreaElement {
	sig := mirror(p)
	return ui.TextAreaBase(sig).OnChange(func() { *p = sig.Peek(); touch() })
}

// checkbox is ui.Checkbox bound to a plain bool field.
func checkbox(p *bool, label string) ui.Element {
	sig := mirror(p)
	return ui.Checkbox(sig, label).OnChange(func() { *p = sig.Peek(); touch() })
}

// switchControl is ui.Switch bound to a plain bool field.
func switchControl(p *bool, label string) ui.Element {
	sig := mirror(p)
	return ui.Switch(sig, label).OnChange(func() { *p = sig.Peek(); touch() })
}

// radio is ui.Radio bound to a plain string field.
func radio(p *string, value, label string) ui.Element {
	sig := mirror(p)
	return ui.Radio(sig, value, label).OnChange(func() { *p = sig.Peek(); touch() })
}

// slider is ui.Slider bound to a plain float64 field.
func slider(p *float64, lo, hi float64) ui.Element {
	sig := mirror(p)
	return ui.Slider(sig, lo, hi).OnChange(func() { *p = sig.Peek(); touch() })
}

// textOf reads text given directly or as a function of state. A named string
// type reads as the string it holds.
func textOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case func() string:
		return x()
	}
	if v != nil && reflect.TypeOf(v).Kind() == reflect.String {
		return reflect.ValueOf(v).String()
	}
	return ""
}

// flagOf reads a flag given directly or as a function of state.
func flagOf(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case func() bool:
		return x()
	}
	return false
}

// remountOn makes body anew whenever key changes: for a part of the view
// made for one thing the app shows, as a session, which it holds on to, as
// the view was made again for each before 1.0.
func remountOn[K comparable](key func() K, body func()) {
	ui.DynamicOn(live(key), func(K) { body() })
}

// modalFor is the signal of a ui.DialogFor for a plain field that holds
// something while its dialog shows, as a request to confirm: it follows the
// field while show says so, and as the dialog is dismissed, by a press
// outside or Escape, it clears the field.
func modalFor[T comparable](p *T, show func() bool) *ui.Signal[T] {
	var zero T
	sig := ui.NewSignal(zero)
	ui.Watch(live(func() T {
		if !show() {
			return zero
		}
		return *p
	}), func(v, _ T) {
		if sig.Peek() != v {
			sig.Set(v)
		}
	})
	ui.Watch(sig.Get, func(v, _ T) {
		if v == zero && show() && *p != zero {
			*p = zero
			touch()
		}
	})
	return sig
}

// withoutRing keeps MyGo from ringing el for the focus it has. Before 1.0 the
// engine rang an element only once the keyboard had moved the focus, so the
// heading a page focuses as it opens, the option a menu starts on and the
// button a closed dialog gives the focus back to showed no ring, whoever
// opened them; 1.0 rings every focus but one the pointer gives. The ring
// comes back as el loses the focus, so Tab, the arrows and assistive
// technology ring it as they do any control. Make it in the view that makes
// el, where ui.Watch ends with el.
func withoutRing(el ui.Element) ui.Element {
	ui.Watch(el.Focused, func(focused, _ bool) {
		if !focused {
			el.FocusRing(true)
		}
	})
	return el
}

// autoFocus gives el the keyboard focus as the frame that first shows it
// lays out, as AutoFocus does, without the ring: see withoutRing.
func autoFocus(el ui.Element) ui.Element { return withoutRing(el).FocusRing(false).AutoFocus() }

// focus gives el the keyboard focus without the ring, as Focus did before
// 1.0, from a handler: for an element withoutRing made in its view.
func focus(el ui.Element, options ...ui.FocusOptions) {
	el.Focus(options...)
	el.FocusRing(false)
}

// tap returns fn followed by touch. Handlers run on the UI thread, where a
// signal may be written: a handler that changes app state needs nothing else
// for the views reading it to run again.
func tap(fn func()) func() {
	return func() {
		fn()
		touch()
	}
}

func tapB(fn func() bool) func() bool {
	return func() bool {
		v := fn()
		touch()
		return v
	}
}

func tap1[A any](fn func(A)) func(A) {
	return func(a A) {
		fn(a)
		touch()
	}
}

func tapB1[A any](fn func(A) bool) func(A) bool {
	return func(a A) bool {
		v := fn(a)
		touch()
		return v
	}
}

func tap2[A, B any](fn func(A, B)) func(A, B) {
	return func(a A, b B) {
		fn(a, b)
		touch()
	}
}

func tapB2[A, B any](fn func(A, B) bool) func(A, B) bool {
	return func(a A, b B) bool {
		v := fn(a, b)
		touch()
		return v
	}
}

// scrollState is where a scroll container shows its content. MyGo's state is
// made when a view or the app first asks, so a session restored from storage
// has one without storing it.
type scrollState struct {
	st *ui.ScrollState
}

func (s *scrollState) get() *ui.ScrollState {
	if s.st == nil {
		s.st = ui.NewScrollState()
	}
	return s.st
}

// Y is how far the content is scrolled down from its top, and MaxY how far it goes.
func (s *scrollState) Y() float32         { return s.get().Y() }
func (s *scrollState) MaxY() float32      { return s.get().MaxY() }
func (s *scrollState) ScrollTo(y float32) { s.get().ScrollTo(0, y) }
