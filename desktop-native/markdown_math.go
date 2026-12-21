package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"regexp"
	"strings"
	"unicode"
)

// Baseline-relative boxes are shaped once at layout time.
type mathBox struct {
	w, up, down float32
	paint       func(*ui.Painter, float32, float32)
}

func (b mathBox) draw(p *ui.Painter, x, y float32) {
	if b.paint != nil {
		b.paint(p, x, y)
	}
}

func glyphBox(text string, size float32, italic bool) mathBox {
	l := ui.ShapeText(text, s.Of(s.Font("Times New Roman"), s.FontSize(size), s.Italic(italic)), 0)
	if len(l.Lines) == 0 {
		return mathBox{}
	}
	y := l.Lines[0].Baseline
	return mathBox{l.Width, y, l.Height - y, func(p *ui.Painter, x, base float32) { p.Text(l, x, base-y, s.Palette.Text) }}
}

func scriptBox(base, hi, lo mathBox, size float32) mathBox {
	rise, drop := max(size*.45, base.up*.6), max(size*.25, base.down*.88)
	if hi.w > 0 && lo.w > 0 {
		drop = max(drop, hi.down+lo.up+size*.06-rise)
	}
	b := base
	b.w += max(hi.w, lo.w) + size*.05
	if hi.w > 0 {
		b.up = max(base.up, rise+hi.up)
	}
	if lo.w > 0 {
		b.down = max(base.down, drop+lo.down)
	}
	b.paint = func(p *ui.Painter, x, y float32) {
		base.draw(p, x, y)
		hi.draw(p, x+base.w, y-rise)
		lo.draw(p, x+base.w, y+drop)
	}
	return b
}

func fractionBox(num, den mathBox, size float32) mathBox {
	w, gap, axis := max(num.w, den.w)+size*.32, size*.1, size*.26
	return mathBox{w, axis + gap + num.up + num.down, gap + den.up + den.down - axis, func(p *ui.Painter, x, y float32) {
		y -= axis
		num.draw(p, x+(w-num.w)/2, y-gap-num.down)
		den.draw(p, x+(w-den.w)/2, y+gap+den.up)
		p.Line(x+1, y, x+w-1, y, max(1, size*.055), s.Palette.Text)
	}}
}

func rootBox(arg mathBox, size float32) mathBox {
	prefix, up := size*.8, arg.up+size*.13
	return mathBox{prefix + arg.w + 2, up + 1, arg.down, func(p *ui.Painter, x, y float32) {
		top, bottom := y-up, y+arg.down-1
		line := func(a, b, c, d float32) { p.Line(a, b, c, d, max(1, size*.06), s.Palette.Text) }
		line(x+1, y-size*.17, x+prefix*.25, y-size*.26)
		line(x+prefix*.25, y-size*.26, x+prefix*.48, bottom)
		line(x+prefix*.48, bottom, x+prefix*.9, top)
		line(x+prefix*.9, top, x+prefix+arg.w+1, top)
		arg.draw(p, x+prefix, y)
	}}
}

var mathSymbols = map[string]string{
	"int": "∫", "iint": "∬", "oint": "∮", "sum": "∑", "prod": "∏", "infty": "∞", "partial": "∂", "nabla": "∇",
	"cdot": "·", "times": "×", "div": "÷", "pm": "±", "approx": "≈", "equiv": "≡", "ne": "≠", "neq": "≠", "le": "≤", "leq": "≤", "ge": "≥", "geq": "≥", "to": "→", "rightarrow": "→", "Rightarrow": "⇒", "in": "∈", "notin": "∉", "cup": "∪", "cap": "∩",
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "Delta": "Δ", "theta": "θ", "lambda": "λ", "mu": "μ", "sigma": "σ", "pi": "π", "omega": "ω", "phi": "φ", "epsilon": "ε", "varepsilon": "ε", "rho": "ρ", "tau": "τ", "eta": "η", "xi": "ξ", "Sigma": "Σ", "Omega": "Ω", "prime": "′", "ldots": "…", "dots": "…", "cdots": "⋯", "lvert": "|", "rvert": "|", "vert": "|", "{": "{", "}": "}", "%": "%",
}

type formulaReader struct {
	r   []rune
	pos int
}

func (f *formulaReader) peek() rune {
	if f.pos >= len(f.r) {
		return 0
	}
	return f.r[f.pos]
}

func (f *formulaReader) spaces() {
	for unicode.IsSpace(f.peek()) {
		f.pos++
	}
}

func (f *formulaReader) atom(size float32, depth int) (mathBox, bool) {
	f.spaces()
	c := f.peek()
	if depth > 16 || c == 0 || strings.ContainsRune("}^_&$#%~", c) {
		return mathBox{}, false
	}
	f.pos++
	if c == '{' {
		return f.row(size, depth+1)
	}
	text := string(c)
	italic := unicode.IsLetter(c) && c < 128
	if c == '\\' {
		start := f.pos
		for unicode.IsLetter(f.peek()) && f.peek() < 128 {
			f.pos++
		}
		if f.pos == start && f.peek() != 0 {
			f.pos++
		}
		cmd := string(f.r[start:f.pos])
		switch cmd {
		case "frac", "dfrac", "tfrac":
			sub := max(9, size*.86)
			num, ok := f.atom(sub, depth+1)
			if !ok {
				return mathBox{}, false
			}
			den, ok := f.atom(sub, depth+1)
			if !ok {
				return mathBox{}, false
			}
			return fractionBox(num, den, size), true
		case "sqrt":
			f.spaces()
			if f.peek() == '[' {
				return mathBox{}, false
			}
			arg, ok := f.atom(size, depth+1)
			if !ok {
				return mathBox{}, false
			}
			return rootBox(arg, size), true
		case "left", "right":
			return f.atom(size, depth+1)
		case "text", "mathrm", "operatorname":
			f.spaces()
			if f.peek() != '{' {
				return mathBox{}, false
			}
			f.pos++
			start = f.pos
			for f.peek() != 0 && f.peek() != '}' && f.peek() != '{' && f.peek() != '\\' {
				f.pos++
			}
			if f.peek() != '}' {
				return mathBox{}, false
			}
			text = string(f.r[start:f.pos])
			f.pos++
		case "sin", "cos", "tan", "cot", "sec", "csc", "arcsin", "arccos", "arctan", "ln", "log", "exp", "lim", "max", "min", "det":
			fn := glyphBox(cmd, size, false)
			fn.w += size * .15
			return fn, true
		case ",", ";", ":", " ", "quad", "qquad", "!":
			return mathBox{w: size * map[string]float32{",": .16, ";": .27, ":": .22, " ": .3, "quad": 1, "qquad": 2, "!": -.12}[cmd]}, true
		default:
			var ok bool
			text, ok = mathSymbols[cmd]
			if !ok {
				return mathBox{}, false
			}
		}
	}
	if text == "-" {
		text = "−"
	}
	if strings.Contains("=+−×÷±∓≈≡≠≤≥<>→⇒∈", text) {
		op := glyphBox(text, size, false)
		pad := size * .15
		return mathBox{op.w + 2*pad, op.up, op.down, func(p *ui.Painter, x, y float32) { op.draw(p, x+pad, y) }}, true
	}
	if text == "'" {
		text = "′"
	}
	if strings.Contains("∫∬∮∑∏", text) {
		size *= 1.45
	}
	g := glyphBox(text, size, italic)
	if italic {
		g.w += size * .03
	}
	return g, true
}

func (f *formulaReader) row(size float32, depth int) (mathBox, bool) {
	var items []mathBox
	var b mathBox
	for {
		f.spaces()
		if f.peek() == 0 || f.peek() == '}' {
			break
		}
		base, ok := f.atom(size, depth)
		if !ok {
			return mathBox{}, false
		}
		var hi, lo mathBox
		f.spaces()
		for f.peek() == '^' || f.peek() == '_' {
			high := f.peek() == '^'
			f.pos++
			script, ok := f.atom(max(9, size*.72), depth+1)
			if !ok || script.w <= 0 {
				return mathBox{}, false
			}
			if high {
				if hi.w > 0 {
					return mathBox{}, false
				}
				hi = script
			} else {
				if lo.w > 0 {
					return mathBox{}, false
				}
				lo = script
			}
			f.spaces()
		}
		if hi.w > 0 || lo.w > 0 {
			base = scriptBox(base, hi, lo, size)
		}
		items = append(items, base)
		b.w += base.w
		b.up = max(b.up, base.up)
		b.down = max(b.down, base.down)
	}
	if depth > 0 {
		if f.peek() != '}' {
			return mathBox{}, false
		}
		f.pos++
	}
	b.paint = func(p *ui.Painter, x, y float32) {
		for _, item := range items {
			item.draw(p, x, y)
			x += item.w
		}
	}
	return b, len(items) > 0
}

func nativeFormula(tex string, size float32) (markdown.InlineObject, bool) {
	if len(tex) > 1024 || strings.ContainsAny(tex, "\x00\x60") {
		return markdown.InlineObject{}, false
	}
	f := formulaReader{r: []rune(tex)}
	b, ok := f.row(size, 0)
	if !ok || f.pos != len(f.r) || b.w <= 0 || b.up+b.down > size*10 {
		return markdown.InlineObject{}, false
	}
	return markdown.InlineObject{Width: b.w, Height: b.up, Depth: b.down, Draw: func(p *ui.Painter, r ui.Rect) { b.draw(p, r.X, r.Y+b.up) }}, true
}

func formulaBlock(tex string) {
	b, ok := nativeFormula(tex, 19)
	if !ok {
		ui.Text(tex).Style(s.MinWidth(0))
		return
	}
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.MinWidth(0), s.Width(s.Fill), s.Height(b.Height+b.Depth+14)).Children(func() {
		ui.Box().Style(s.Width(b.Width), s.Height(b.Height+b.Depth), s.NoShrink(true), s.Margin(5, s.AutoMargin)).Label(tex).Draw(b.Draw)
	})
}

// Normalize mixed caret/Unicode limits only in unmarked prose.
var plainIntegral = regexp.MustCompile("([A-Za-z]\\([A-Za-z]\\)=)?∫([₀₁₂₃₄₅₆₇₈₉]+)\\^\\(([a-zA-Z][⁰¹²³⁴⁵⁶⁷⁸⁹]*)\\)(\\([0-9a-zA-Z+−⁰¹²³⁴⁵⁶⁷⁸⁹ -]+\\)) ?d([a-zA-Z])")

var prosePrice = regexp.MustCompile("\\$[0-9]+(?:[.,][0-9]+)*[，。；！？、]")

func mathMarkdown(text string) string {
	if strings.Contains(text, "$") && strings.Contains(text, "\x60") && !strings.Contains(text, "\x60\x60") && !strings.Contains(text, "~~~") {
		parts := strings.Split(text, "\x60")
		for i := 0; i < len(parts); i += 2 {
			if !strings.Contains(parts[i], "\\$") {
				parts[i] = prosePrice.ReplaceAllString(parts[i], "\\$0")
			}
		}
		text = strings.Join(parts, "\x60")
	}
	return integralMarkdown(text)
}

func integralMarkdown(text string) string {
	if !strings.Contains(text, "∫") || strings.ContainsAny(text, "$\x60\\") || strings.Contains(text, "~~~") || largeRichText(text) {
		return text
	}
	return plainIntegral.ReplaceAllStringFunc(text, func(v string) string {
		m := plainIntegral.FindStringSubmatch(v)
		lhs := m[1]
		m = m[1:]
		lower := strings.Map(func(c rune) rune { return '0' + c - '₀' }, m[1])
		upper := m[2][:1]
		if len(m[2]) > 1 {
			upper += "^{" + strings.Map(func(c rune) rune {
				for i, r := range []rune("⁰¹²³⁴⁵⁶⁷⁸⁹") {
					if r == c {
						return '0' + rune(i)
					}
				}
				return c
			}, m[2][1:]) + "}"
		}
		return "$" + lhs + "\\int_{" + lower + "}^{" + upper + "}" + m[3] + "\\,d" + m[4] + "$"
	})
}
