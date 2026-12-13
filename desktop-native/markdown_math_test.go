package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
	"testing"
)

func TestMarkdownMathVisual(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(18), style.Gap(8), style.Background(style.Palette.Background)).Children(func() {
			renderMarkdown("### 变上限积分求导\n\n1. **题目**：已知 F(x)=∫₀^(x³)(1+t²)dt 求 F′(1)。")
			renderMarkdown("2. **泰勒展开**：$\\ln(1+x)=x-\\frac{x^2}{2}+\\frac{x^3}{3}-\\cdots$，收敛区间为 $(-1,1]$。\n\n区分 $\\arcsin x$ 和 $\\sec x=\\frac{1}{\\cos x}$。")
			renderMarkdown("$$\nF(x)=\\int_{0}^{x^3}(1+t^2)\\,dt\n$$\n\n$$\n\\int \\frac{1}{\\sqrt{4-x^2}}\\,dx=\\arcsin\\frac{x}{2}+C\n$$")
		})
	}, 680, 318)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		if got := strings.Join(tt.Texts(), " "); strings.Count(got, "\ufffc") != 5 || strings.Contains(got, "^(x³)") {
			t.Fatal(got)
		}
		if tt.Image() == nil {
			t.Fatal("missing rendered frame")
		}
	}
}

func TestMarkdownMathLiteral(t *testing.T) {
	input := "F(x)=∫₀^(x³)(1+t²)dt"
	if got := integralMarkdown(input); got != "$F(x)=\\int_{0}^{x^{3}}(1+t²)\\,dt$" {
		t.Fatal(got)
	}
	for _, v := range []string{"价格 $5 和 $10", "\\frac{a}{b}", "\x60" + input + "\x60", "~~~\n" + input + "\n~~~", "∫₀^(foo)dt"} {
		if integralMarkdown(v) != v {
			t.Fatal(v)
		}
	}
	tt := ui.NewTester(func() { renderMarkdown("价格 $5 和 $10，代码 \x60$x^2$\x60。") }, 320, 200)
	if strings.Contains(strings.Join(tt.Texts(), ""), "\ufffc") {
		t.Fatal(tt.Texts())
	}
}

func TestMathLayout(t *testing.T) {
	for _, v := range []string{"x^2", "\\frac{1}{\\sqrt{4-x^2}}", "\\int_{0}^{x^3}(1+t^2)\\,dt", "\\ln(1+x)", "\\sec x=\\frac{1}{\\cos x}"} {
		b, ok := nativeFormula(v, 16)
		if !ok || b.Width <= 0 || b.Height <= 0 || b.Draw == nil {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"x^{", "x^", "\\frac{1}", "\\unknown{a}", "x^2^3", strings.Repeat("{", 40) + "x" + strings.Repeat("}", 40)} {
		if _, ok := nativeFormula(v, 16); ok {
			t.Fatal(v)
		}
	}
}
