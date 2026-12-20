package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

var wallpaperShaderStart = time.Now()

// oceanGlowShader renders subtle animated underwater light shafts and gentle
// drifting bioluminescent motes on the GPU (Metal/D3D11/OpenGL) over the
// wallpaper layer. Output is premultiplied RGBA.
var oceanGlowShader = shader.MustCompile(`package main

var Time float
var Intensity float

func hash(n float) float {
	return fract(sin(n*127.1+311.7)*43758.5453)
}

func Fragment(dst vec4, pos vec2) vec4 {
	size := rectSize()
	if size.x <= 1 || size.y <= 1 || Intensity <= 0.001 {
		return vec4(0)
	}
	uv := pos / size

	// Subtle diagonal underwater light shafts descending from upper-right.
	rayCoord := uv.x*6.5 - uv.y*2.4
	ray1 := 0.5 + 0.5*sin(rayCoord*2.1 + Time*0.35)
	ray2 := 0.5 + 0.5*sin(rayCoord*3.7 - Time*0.24 + 1.4)
	rays := pow(ray1*0.6 + ray2*0.4, 3.0)
	rayMask := smoothstep(0.18, 0.92, uv.x) * smoothstep(0.95, 0.05, uv.y)
	rayAlpha := rays * rayMask * 0.11 * Intensity

	col := vec3(0.22, 0.74, 0.98) * rayAlpha
	alpha := rayAlpha

	// Soft rising bioluminescent motes / stardust concentrated on the right half.
	for i := 0; i < 18; i++ {
		fi := float(i)
		seed := fi*1.37 + 0.5
		speed := 0.018 + hash(seed+2.0)*0.024
		baseX := 0.25 + hash(seed)*0.72
		x := baseX + sin(Time*(0.35+hash(seed+5.0)*0.4)+fi*2.1)*0.028
		y := fract(hash(seed+1.0) - Time*speed)

		d := (uv - vec2(x, y)) * vec2(size.x/size.y, 1.0)
		dist := length(d)
		radius := 0.0022 + hash(seed+3.0)*0.0042
		twinkle := 0.45 + 0.55*sin(Time*(1.1+hash(seed+4.0)*1.4)+fi*3.3)
		glow := exp(-dist*dist/(radius*radius)) * twinkle * 0.34 * Intensity

		// Fade smoothly near top/bottom edges.
		edgeFade := smoothstep(0.0, 0.14, y) * smoothstep(1.0, 0.86, y)
		moteAlpha := glow * edgeFade
		moteCol := mix(vec3(0.35, 0.82, 1.0), vec3(0.88, 0.96, 1.0), hash(seed+6.0))
		col += moteCol * moteAlpha
		alpha += moteAlpha
	}

	if alpha > 0.6 {
		alpha = 0.6
	}
	return vec4(col, alpha)
}
`)

func (a *preview) drawWallpaperAmbientShader(painter *ui.Painter, r ui.Rect, dark bool, p wallpaperPreferences) {
	if !dark || (p.Source != "deepseek_fish" && p.Source != "deepseek_fish_chibi") || p.Strength <= 0 {
		return
	}
	intensity := float32(normalizeWallpaper(p).Strength) / 100.0
	t := float32(time.Since(wallpaperShaderStart).Seconds())
	oceanGlowShader.Draw(painter, r, shader.Options{
		Uniforms: map[string]any{
			"Time":      t,
			"Intensity": intensity,
		},
	})
	if a.Window != nil {
		a.Window.Invalidate()
	}
}
