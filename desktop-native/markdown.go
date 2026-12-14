package main

import (
	"net/url"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// MyGo keeps the parsed document, selection and syntax tokens on the view.
// Image loading uses the active core and its workspace access checks.
type markdownDocument struct {
	MediaScope      string
	Anchor          string
	referenceSource string
	referenceText   string
	referenceReady  bool
	options         *markdown.Options
	ready           bool
	source          *editor.State
}

// fileReferences avoids rescanning unchanged history on every scroll frame.
func (d *markdownDocument) fileReferences(text string) string {
	if !d.referenceReady || d.referenceSource != text {
		d.referenceSource = text
		d.referenceText = markdownFileReferences(text)
		d.referenceReady = true
	}
	return d.referenceText
}

func (d *markdownDocument) render(reply any, streaming ...bool) {
	if d.options == nil {
		d.options = &markdown.Options{}
	}
	if !d.ready {
		d.ready = true
		d.options.Extensions = parser.Default | parser.ExtDollarMath
		d.options.InlineMath = func(tex string, size float32) (markdown.InlineObject, bool) {
			b, ok := nativeFormula(tex, size*1.12)
			return b, ok && b.Width <= size*22
		}
		d.options.Math = formulaBlock
		d.options.Theme = &markdown.Theme{FontSize: 14, LineHeight: 1.75, BlockSpacing: .85}
		d.options.Code = map[string]func(*markdown.CodeBlockView){"mermaid": nativeDiagram}
		d.options.Reveal = &markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}
		d.options.CodeBlock = func(b *markdown.CodeBlockView) {
			ui.Column().Style(s.Gap(4), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.AlignSelf(s.Stretch), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Padding(4, 6, 0, 12)).Children(func() {
					ui.Text(b.Language).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Unselectable()
					ui.Spacer()
					copyCodeButton(func() string { return strings.TrimSuffix(b.Code(), "\n") }, b.Open)
				})
				b.Body().Style(s.MinWidth(0))
			})
		}
	}
	options := d.options
	text := live(func() string { return mathMarkdown(textOf(reply)) })
	// Bound rich layout work; the editor virtualizes the complete source.
	ui.Show(live(func() bool { return !largeRichText(text()) }), func() {
		if len(streaming) > 0 && streaming[0] {
			markdown.Stream(text, false, options).Style(s.MinWidth(0))
		} else {
			markdown.View(text, options).Style(s.MinWidth(0))
		}
	}, func() {
		ui.Text("内容较长，已切换到可滚动源码视图；完整内容可选择、搜索和复制。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		d.source = nativeSource(text, 400, "大文本源码")
	})
}

// copyCodeButton is a small icon button that shows a check for two seconds
// after copying, so repeated clicks are not needed to confirm it worked.
func copyCodeButton(code func() string, open func() bool) ui.Element {
	c := ui.Current()
	copied := ui.NewSignal(false)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	tip := func() string {
		if copied.Get() {
			return "已复制"
		}
		return "复制代码"
	}
	return ui.ButtonBase().Label(tip).Tooltip(tip).Disabled(open).Style(
		s.Width(26), s.Height(26), s.Align(s.Center), s.Justify(s.Center), s.Radius(5),
		s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.When(copied, s.TextColor(s.Palette.Accent)),
	).OnClick(func() {
		c.WriteClipboard(code())
		copied.Set(true)
		if cancel != nil {
			cancel()
		}
		cancel = c.After(2*time.Second, func() { copied.Set(false) })
	}).Children(func() {
		ui.Show(copied, func() { icon("check") }, func() { icon("copy") })
	})
}

func safeMarkdownLink(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || strings.ContainsAny(raw, "\r\n") {
		return false
	}
	return ((u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "") || (u.Scheme == "mailto" && u.Opaque != "")
}

func largeRichText(text string) bool { return len(text) > 64<<10 || strings.Count(text, "\n") > 400 }

func nativeSource(text any, height float32, label string) *editor.State {
	state := &editor.State{Buffer: editor.NewBuffer(""), ReadOnly: true, NoScrollPastEnd: true}
	ui.Watch(live(func() string { return textOf(text) }), func(value, _ string) {
		state.Buffer.Reset(value)
	})
	ui.Column().Style(s.MinWidth(0)).Children(func() {
		editor.View(state).Style(s.Height(height), s.Width(s.Fill)).Label(label)
	})
	return state
}
