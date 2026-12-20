package main

import (
	_ "embed"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed wallpapers/rice_preview.webp
var riceThumbnail []byte

var ricePreview = packagedWallpaper(riceThumbnail)

func (a *preview) wallpaperSettings() {
	w := &a.Wallpaper
	p := derived(func() wallpaperPreferences { return a.Settings.Preferences.Background })
	a.heading("背景壁纸")
	a.note("为工作区添加一张安静的背景。配色主题与壁纸可以独立选择。")
	ui.Row().Label("壁纸选项").Style(s.Gap(10), s.Wrap(true), s.Align(s.Stretch)).Children(func() {
		ui.For(indexedItems(live(func() []struct {
			ID    string
			Label string
			Image *ui.Bitmap
		} {
			return wallpaperPresets
		})), func(entry indexed[struct {
			ID    string
			Label string
			Image *ui.Bitmap
		}]) int {
			return entry.Index
		}, func(entry indexed[struct {
			ID    string
			Label string
			Image *ui.Bitmap
		}]) {
			_, preset := entry.Index, entry.Item
			a.wallpaperChoice(preset.ID, preset.Label, preset.Image, false)
		})
		remountOn(live(func() *ui.Bitmap { return w.Custom }), func() {
			a.wallpaperChoice("custom", "本地图片", w.Custom, w.Custom == nil)
		})
	})
	ui.Show(live(func() bool { return p.Get().Source == riceSource }), func() {
		a.note("点击聊天区的小肥鱼喂她一口。她会跟着当前任务思考、加速吃饭，空闲三分钟后打盹。")
	})
	ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
		label := live(func() string {
			if p.Get().CustomFile != "" {
				return "更换图片"
			}
			return "选择图片"
		})
		a.action(label).Disabled(live(func() bool { return w.pending != nil })).OnClick(tap(a.pickWallpaper))
		ui.Show(live(func() bool { return w.pending != nil }), func() {

			a.text("正在读取图片…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Role(ui.RoleStatus)

		}, func() {
			ui.Show(live(func() bool { return p.Get().CustomFile != "" }), func() {
				ui.Text(live(func() string { return p.Get().CustomName })).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Tooltip(live(func() string { return p.Get().CustomName }))
				a.action("移除图片").OnClick(tap(func() {
					next := a.Settings.Preferences.Background
					next.CustomFile, next.CustomName = "", ""
					if next.Source == "custom" {
						next.Source = ""
					}
					if a.setWallpaperPreferences(next) {
						w.generation++
						w.Error = ""
					}
				}))
			})
		})
	})
	a.note("支持 PNG、JPEG、WebP，最大 20 MB / 2400 万像素。图片会复制到本机应用目录，移动原图不影响背景。")
	ui.Show(live(func() bool { return w.Error != "" }), func() {

		a.text(live(func() string { return w.Error })).Label("壁纸错误").Role(ui.RoleStatus).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))

	})
	ui.Show(live(func() bool { return !(a.wallpaperImage() == nil) }), func() {
		ui.Row().Style(s.Gap(24), s.Wrap(true)).Children(func() {
			a.wallpaperSlider("背景强度", func() float64 { return p.Get().Strength }, 100, func(value float64) {
				next := a.Settings.Preferences.Background
				next.Strength = value
				a.setWallpaperPreferences(next)
			})
			a.wallpaperSlider("背景模糊", func() float64 { return p.Get().Blur }, 16, func(value float64) {
				next := a.Settings.Preferences.Background
				next.Blur = value
				a.setWallpaperPreferences(next)
			})
		})
		a.note("强度越高，背景越明显。界面始终保留阅读遮罩，模糊只作用于图片。")
	}, func() {

		return

	})
}

func (a *preview) wallpaperChoice(id, label string, bitmap *ui.Bitmap, choose bool) {
	selected := derived(func() bool { return a.Settings.Preferences.Background.Source == id })
	e := ui.ButtonBase().Key("wallpaper/"+id).Label(live(func() string { return a.tr(label) })).Style(s.Basis(100), s.Grow(1), s.MinWidth(0), s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(8), s.Padding(6), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Checked(selected.Get).Disabled(live(func() bool { return a.Wallpaper.pending != nil })).OnClick(tap(func() {
		if choose {
			a.pickWallpaper()
			return
		}
		next := a.Settings.Preferences.Background
		next.Source = id
		a.setWallpaperPreferences(next)
	}))
	e.Style(s.When(selected, s.BorderColor(s.Palette.Accent)), s.When(live(func() bool { return !selected.Get() }), s.Hover(s.BorderColor(s.Palette.TextMuted))))
	e.Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(76), s.Radius(4), s.Overflow(s.Clip), s.Background(s.Palette.Background)).PassThrough(true).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if id == riceSource {
				bitmap = ricePreview
			}
			if bitmap != nil {
				ui.Image(bitmap).Fit(ui.Cover).Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill)).PassThrough(true)
			} else if id == "custom" {
				ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { icon("plus") })
			}
		})
		ui.Row().Style(s.Padding(0, 4, 2, 4), s.Gap(4)).Children(func() {
			a.text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true), s.MinWidth(0))
			ui.Spacer()
			ui.Show(selected, func() {
				ui.Icon(icons["circle-check"]).Style(s.FontSize(15), s.TextColor(s.Palette.Accent))
			})
		})
	})
}

func (a *preview) wallpaperSlider(label string, value func() float64, maximum float64, update func(float64)) {
	current := ui.NewSignal(float64(0))
	ui.Watch(live(value), func(value, _ float64) { current.Set(value) })
	ui.Column().Style(s.Basis(210), s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
		ui.Row().Children(func() {
			a.text(label).Style(s.FontSize(12))
			ui.Spacer()
			ui.Text(func() string { return fmt.Sprintf("%.0f", current.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.StepSlider(current, 0, maximum, 1).Key(label).Label(live(func() string { return a.tr("调节" + label) })).Style(s.Width(s.Fill)).OnChange(tap(func() {
			update(current.Peek())
			current.Set(value())
		}))
	})
}
