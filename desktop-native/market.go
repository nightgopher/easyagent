package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type nativeMarketState struct {
	Section, ConfirmName, Error string
	Page                        int
	Jobs                        map[string]map[string]any
	Images                      map[string]*ui.Bitmap
	ImageErrors                 map[string]string
	Lightbox                    bool
	PreviewIndex                int
	CopiedUntil                 time.Time
}

func (a *preview) marketState() *nativeMarketState {
	m := &a.Live.Market
	if m.Jobs == nil {
		m.Jobs = map[string]map[string]any{}
	}
	if m.Images == nil {
		m.Images = map[string]*ui.Bitmap{}
		m.ImageErrors = map[string]string{}
	}
	return m
}

// Keep marketplace failures in the panel and ignore superseded searches/details.
func (a *preview) marketRead(key, path string, done func(any)) {
	l := a.Live
	l.Versions[key]++
	version, epoch, ctx, b := l.Versions[key], l.epoch, l.hostCtx, l.Client
	l.Loading[key] = true
	a.marketState().Error = ""
	go func() {
		var value any
		var err error
		if b == nil {
			err = errors.New("尚未连接运行主机")
		} else {
			err = b.request(ctx, "GET", path, nil, &value)
		}
		a.post(epoch, func() {
			if l.Versions[key] != version {
				return
			}
			l.Loading[key] = false
			if err != nil {
				l.Market.Error = err.Error()
				return
			}
			if done == nil {
				l.Data[key] = value
			} else {
				done(value)
			}
		})
	}()
}

func (a *preview) marketSearchPath(page int) string {
	s, m := &a.Settings, a.marketState()
	sort := "featured"
	if s.SkillFilter == "热门" {
		sort = "installs"
	}
	if s.SkillFilter == "名称" {
		sort = "name"
	}
	return "/skills/market/search" + query(map[string]string{"q": strings.TrimSpace(s.SkillQuery), "sort": sort, "section": m.Section, "page": strconv.Itoa(page), "locale": map[bool]string{true: "en", false: "zh"}[s.Preferences.Language == "English"]})
}

func (a *preview) searchMarket() { a.searchMarketPage(1) }
func (a *preview) searchMarketPage(page int) {
	l, m := a.Live, a.marketState()
	if page > 1 && l.Loading["market"] {
		return
	}
	a.marketRead("market", a.marketSearchPath(page), func(v any) {
		res := object(v)
		if page > 1 {
			items := append([]any{}, list(object(l.Data["market"])["skills"])...)
			seen := map[string]bool{}
			for _, item := range items {
				seen[idString(object(item)["id"])] = true
			}
			for _, item := range list(res["skills"]) {
				id := idString(object(item)["id"])
				if !seen[id] {
					items = append(items, item)
					seen[id] = true
				}
			}
			res["skills"] = items
		}
		l.Data["market"], m.Page = res, page
	})
}

func marketName(m map[string]any) string {
	if name := str(m["display_name"]); name != "" {
		return name
	}
	return str(m["name"])
}
func marketBytes(v any) string {
	n := number(v)
	if n <= 0 {
		return ""
	}
	if n < 1024 {
		return fmt.Sprintf("%.0f B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", n/1024)
	}
	return fmt.Sprintf("%.1f MB", n/(1024*1024))
}
func marketInitials(name string) string {
	chars := []rune(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, name))
	if len(chars) == 0 {
		return "?"
	}
	if chars[0] >= 0x3000 && chars[0] <= 0x9fff {
		return string(chars[:min(2, len(chars))])
	}
	var latin []rune
	for _, r := range chars {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			latin = append(latin, r)
		}
	}
	if len(latin) > 0 {
		return string(latin[:min(2, len(latin))])
	}
	return string(chars[:1])
}
func marketHue(name string) int {
	h := 0
	for _, r := range name {
		h = (h*31 + int(r)) % 360
	}
	return h
}
func marketHSL(h int, s, l float64) style.Color {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(float64(h)/60, 2)-1))
	var r, g, b float64
	switch h / 60 {
	case 0:
		r, g = c, x
	case 1:
		r, g = x, c
	case 2:
		g, b = c, x
	case 3:
		g, b = x, c
	case 4:
		r, b = x, c
	default:
		r, b = c, x
	}
	m := l - c/2
	return style.RGB(uint8((r+m)*255), uint8((g+m)*255), uint8((b+m)*255))
}

// Public marketplace assets never receive the gateway's bearer token.
func fetchMarketImage(ctx context.Context, src string) (*ui.Bitmap, error) {
	u, err := url.Parse(src)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return nil, errors.New("图片地址无效")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", src, nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("图片请求失败（HTTP %d）", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 16<<20 {
		return nil, errors.New("图片超过 16 MiB")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if int64(cfg.Width)*int64(cfg.Height) > 24_000_000 {
		return nil, errors.New("图片尺寸过大")
	}
	return ui.DecodeBitmap(data)
}
func (a *preview) marketImage(src string) *ui.Bitmap {
	m := a.marketState()
	if src == "" {
		return nil
	}
	if img, known := m.Images[src]; known {
		return img
	}
	m.Images[src] = nil
	l := a.Live
	epoch, ctx := l.epoch, l.hostCtx
	go func() {
		img, err := fetchMarketImage(ctx, src)
		a.post(epoch, func() {
			if err != nil {
				m.ImageErrors[src] = "图片加载失败"
			} else {
				m.Images[src] = img
			}
		})
	}()
	return nil
}
func (a *preview) marketTile(skill map[string]any, large bool) {
	size, radius, font := float32(38), float32(9), float32(12.5)
	if large {
		size, radius, font = 52, 12, 17
	}
	name := derived(func() string { return marketName(skill) })
	src := live(func() string { return str(skill["icon_url"]) })
	m := a.marketState()
	ui.Watch(src, func(value, _ string) {
		if value != "" {
			a.marketImage(value)
		}
	})
	ui.Box().Style(style.Width(size), style.Height(size)).Style(style.Radius(radius), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Show(live(func() bool { return m.Images[src()] != nil }), func() {
			ui.Image(live(func() ui.ImageSource {
				if image := m.Images[src()]; image != nil {
					return image
				}
				return nil
			})).Fit(ui.Cover).Style(style.Width(size), style.Height(size))
		}, func() {
			h := marketHue(name.Peek())
			ui.Box().Style(style.Width(size), style.Height(size)).Style(ui.GradientFill(ui.LinearGradient{From: marketHSL(h, .46, .52), To: marketHSL((h+42)%360, .52, .38), Angle: 135}), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(live(func() string { return marketInitials(name.Get()) })).Style(style.FontSize(font), style.FontWeight(700), style.TextColor(style.RGB(255, 255, 255)))
			})
		})
	})
}
func marketButton(label string, selected any) ui.Element {
	on := live(func() bool { return flagOf(selected) })
	return flatButton("", label).Style(style.Padding(6, 12), style.FontSize(12.5), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.TextColor(style.Palette.Text), style.When(on, style.Background(style.Palette.Accent), style.BorderColor(style.Palette.Accent), style.TextColor(style.Palette.AccentText))).Checked(on)
}
func (a *preview) marketInstalled(name string) bool {
	for _, raw := range list(object(a.Live.Data["installed"])["installed"]) {
		if str(object(raw)["name"]) == name {
			return true
		}
	}
	return false
}

func (a *preview) liveMarketSettings() {
	c := ui.Current()
	l, s, m := a.Live, &a.Settings, a.marketState()
	ui.Show(live(func() bool { return s.SkillDetail == "" }), func() {
		ui.Row().Children(func() {
			a.note("技能安装到主机的个人技能目录；文件变更后新建会话加载。")
			ui.Spacer()
			a.action("我的技能").OnClick(tap(func() { s.CapabilityTab = "mine"; a.openSettings("capabilities") }))
		})
		size := c.Size()
		columns := derived(func() int {
			width := size.Get().Width
			if width <= 640 {
				return 1
			}
			available := min(float32(780), width-240-64)
			return max(1, int((available+12)/272))
		})
		ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(220), style.Gap(10), style.Align(style.Center)).Children(func() {
				icon("search")
				textInput(&s.SkillQuery).Placeholder("搜索技能名称或描述…").OnSubmit(tap(func() {
					if s.SkillFilter == "已安装" {
						s.SkillFilter = "推荐"
					}
					a.searchMarket()
				})).Label("搜索技能").Style(style.Grow(1), style.MinWidth(0), style.FontSize(13), style.Padding(8, 12), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
			})
			ui.Row().Style(style.Gap(4)).Children(func() {
				for _, filter := range []string{"推荐", "热门", "名称", "已安装"} {
					marketButton(filter, live(func() bool { return s.SkillFilter == filter || filter == "推荐" && s.SkillFilter == "精选" })).OnClick(tap(func() {
						s.SkillFilter, m.ConfirmName = filter, ""
						if filter == "已安装" {
							a.marketRead("installed", "/skills/market/installed", nil)
						} else {
							a.searchMarket()
						}
					}))
				}
			})
		})
		ui.Show(live(func() bool { return s.SkillFilter != "已安装" }), func() {
			sections := derived(func() []any { return list(object(l.Data["sections"])["sections"]) })
			ui.Show(live(func() bool { return len(sections.Get()) > 0 }), func() {
				ui.Row().Style(style.Wrap(true), style.Gap(4), style.Margin(0, 0, 4, 0)).Children(func() {
					marketButton("全部", live(func() bool { return m.Section == "" })).OnClick(tap(func() { m.Section = ""; a.searchMarket() }))
					ui.For(indexedItems(sections.Get), func(item indexed[any]) int { return item.Index }, func(item indexed[any]) {
						section := object(item.Item)
						id := idString(section["id"])
						marketButton(str(section["name"]), live(func() bool { return m.Section == id })).OnClick(tap(func() { m.Section = id; a.searchMarket() }))
					})
				})
			})
		})
		a.marketError()
		renderGrid := func(installed bool) {
			items := derived(func() []any {
				if installed {
					return list(object(l.Data["installed"])["installed"])
				}
				return list(object(l.Data["market"])["skills"])
			})
			loading := live(func() bool {
				if installed {
					return l.Loading["installed"]
				}
				return l.Loading["market"]
			})
			ui.Show(live(func() bool { return len(items.Get()) == 0 && loading() }), func() {
				remountOn(columns.Get, func() { a.marketSkeleton(columns.Peek()) })
			}, func() {
				ui.Box().Style(style.Dynamic(func() style.Attr { return style.Columns(style.Repeat(columns.Get(), style.Fr(1))) }), style.Gap(12), style.Align(style.Stretch)).Children(func() {
					ui.For(indexedItems(items.Get), func(item indexed[any]) int { return item.Index }, func(item indexed[any]) { a.marketCard(object(item.Item), installed, loading) })
				})
				ui.Show(live(func() bool { return len(items.Get()) == 0 && !loading() && m.Error == "" }), func() {
					text := "没有匹配的技能，换个关键词试试。"
					if installed {
						text = "还没有已安装的技能，去市场逛逛吧。"
					}
					ui.Text(text).Style(style.Width(style.Fill), style.Padding(48, 0), style.TextAlign(style.Center), style.TextColor(style.Palette.TextMuted), style.FontSize(13))
				})
				if !installed {
					ui.Show(live(func() bool {
						return len(items.Get()) > 0 && float64(len(items.Get())) < number(object(l.Data["market"])["total"])
					}), func() {
						ui.Row().Style(style.Justify(style.Center), style.Margin(8, 0, 0, 0)).Children(func() {
							a.action(live(func() string {
								if loading() {
									return "加载中…"
								}
								return "加载更多"
							})).Style(style.Padding(8, 24)).Disabled(loading).OnClick(tap(func() { a.searchMarketPage(max(1, m.Page) + 1) }))
						})
					})
				}
			})
		}
		ui.Show(live(func() bool { return s.SkillFilter == "已安装" }), func() { renderGrid(true) }, func() { renderGrid(false) })
	}, func() {
		remountOn(live(func() string {
			encoded, _ := json.Marshal(l.Data["skill-detail"])
			return s.SkillDetail + "\x00" + string(encoded)
		}), func() {
			a.marketDetail(object(l.Data["skill-detail"]))
		})
	})
}
func (a *preview) marketError() {
	m := a.marketState()
	ui.Show(live(func() bool { return !(m.Error == "") }), func() {
		ui.Row().Style(style.Gap(10), style.Padding(12), style.Background(style.Palette.Danger.Alpha(.1)), style.Radius(6)).Children(func() {
			icon("alert")
			ui.Text(live(func() string { return m.Error })).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
			flatButton("x", "关闭市场错误").OnClick(tap(func() { m.Error = "" }))
		})
	}, func() {

		return

	})
}
func (a *preview) marketSkeleton(columns int) {
	ui.Box().Style(style.Columns(style.Repeat(columns, style.Fr(1))), style.Gap(12)).Children(func() {
		for i := 0; i < 8; i++ {
			ui.Column().Key(i).Style(style.Padding(14), style.Gap(10), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface), style.Radius(8)).Children(func() {
				ui.Row().Style(style.Gap(10)).Children(func() {
					ui.Box().Style(style.Width(38), style.Height(38)).Style(style.Radius(9), style.Background(style.Palette.SurfaceHover))
					ui.Column().Style(style.Grow(1), style.Gap(6)).Children(func() {
						ui.Box().Style(style.Height(12), style.Width(style.Fill), style.Background(style.Palette.SurfaceHover), style.Radius(4))
						ui.Box().Style(style.Width(70), style.Height(11)).Style(style.Background(style.Palette.SurfaceHover), style.Radius(4))
					})
				})
				ui.Box().Style(style.Height(38), style.Width(style.Fill), style.Background(style.Palette.SurfaceHover), style.Radius(4))
				ui.Box().Style(style.Height(28), style.Width(72), style.AlignSelf(style.End), style.Background(style.Palette.SurfaceHover), style.Radius(14))
			})
		}
	})
}
func (a *preview) marketCard(skill map[string]any, installedView bool, refreshing any) {
	c := ui.Current()
	name := derived(func() string { return str(skill["name"]) })
	card := ui.Column().Key(name.Peek()).Label("技能卡片："+name.Peek()).Style(style.MinWidth(0), style.Padding(14), style.Gap(8), style.Background(live(func() style.Color {
		if boolean(skill["featured"]) {
			theme := c.Theme()
			return theme.Accent.Mix(theme.Surface, .95)
		}
		return style.Palette.Surface
	})), style.BorderWidth(1), style.BorderColor(live(func() style.Color {
		if boolean(skill["featured"]) {
			return style.Palette.Accent.Alpha(.45)
		}
		return style.Palette.Border
	})), style.Radius(8), style.Hover(style.BorderColor(style.Palette.Accent.Alpha(.55))), style.FocusVisible(style.BorderColor(style.Palette.Accent.Alpha(.55))))
	if !installedView {
		card.Role(ui.RoleGroup).Focusable().OnClick(tap(func() {
			if !flagOf(refreshing) {
				a.openMarketDetail(skill)
			}
		})).OnKey(func(event ui.KeyEvent) bool {
			if card.Focused() && !event.Repeat && (event.Key == ui.KeyEnter || event.Key == ui.KeySpace) {
				if !flagOf(refreshing) {
					a.openMarketDetail(skill)
					touch()
				}
				return true
			}
			return false
		})
	}

	card.Children(func() {
		ui.Show(live(func() bool { return boolean(skill["featured"]) }), func() {

			// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("★ 精选").Style(style.Position(style.Absolute), style.ZIndex(1), style.Top(8), style.Right(8), style.Padding(2, 8), style.Radius(20), style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent), style.FontSize(10.5))

		})
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			a.marketTile(skill, false)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				ui.Text(live(func() string { return marketName(skill) })).Style(style.FontSize(13.5), style.FontWeight(600), style.SingleLine(true)).Tooltip(live(func() string { return marketName(skill) }))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if v := str(skill["version"]); v != "" {
					ui.Text("v"+v).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				}
			})

		})
		if !installedView {
			ui.Text(live(func() string { return str(skill["description"]) })).Style(style.FontSize(12), style.LineHeight(1.55), style.TextColor(style.Palette.TextMuted), style.MaxLines(2)).Tooltip(live(func() string { return str(skill["description"]) }))
			a.marketTags(skill, 3)
		}
		job := live(func() map[string]any { return a.marketState().Jobs[idString(skill["id"])] })
		ui.Show(live(func() bool { return str(job()["state"]) == "failed" }), func() {
			ui.Text(live(func() string { return str(job()["error"]) })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		})
		ui.Show(live(func() bool { return str(job()["state"]) == "succeeded" && !installedView }), func() {

			ui.Text("已安装，新会话即可使用。").Style(style.FontSize(12), style.TextColor(style.Palette.Accent))

		})
		ui.Spacer()
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.MinHeight(30), style.Align(style.Center)).Children(func() {
			if installedView {
				a.marketBadge()
			} else {
				ui.Row().Style(style.Gap(10), style.TextColor(style.Palette.TextMuted), style.FontSize(11.5)).Children(func() {
					ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
						icon("download")
						ui.Text(live(func() string { return fmt.Sprintf("%.0f", number(skill["install_count"])) })).Label(live(func() string { return fmt.Sprintf("%.0f 次安装", number(skill["install_count"])) }))
					})
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if size := marketBytes(skill["size_bytes"]); size != "" {
						ui.Text(size).Style(style.SingleLine(true))
					}
				})
			}
			ui.Spacer()
			a.marketActions(skill, installedView, refreshing)
		})
	})
}
func (a *preview) marketBadge() {
	ui.Row().Style(style.Gap(5), style.FontSize(12.5), style.TextColor(style.Palette.Accent), style.Align(style.Center)).Children(func() { icon("check"); ui.Text("已安装") })
}
func (a *preview) marketTags(skill map[string]any, limit int) {
	tags := derived(func() []any { return list(skill["tags"]) })
	if len(tags.Peek()) == 0 {
		return
	}
	ui.Row().Style(style.Wrap(true), style.Gap(4)).Children(func() {
		ui.For(indexedItems(func() []any { return tags.Peek()[:min(limit, len(tags.Peek()))] }), func(entry indexed[any]) int { return entry.Index }, func(entry indexed[any]) {
			_, tag := entry.Index, entry.Item

			ui.Text(live(func() string { return "#" + str(tag) })).Style(style.FontSize(10.5), style.Padding(1, 7), style.Radius(20), style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.TextMuted))

		})
	})
}

func (a *preview) openMarketDetail(skill map[string]any) {
	a.Settings.SkillDetail = idString(skill["id"])
	m := a.marketState()
	m.ConfirmName = ""
	m.CopiedUntil = time.Time{}
	a.Live.Data["skill-detail"] = skill
	id := a.Settings.SkillDetail
	a.marketRead("skill-detail", "/skills/market/skills/"+pathSegment(id), func(v any) {
		if a.Settings.SkillDetail != id {
			return
		}
		merged := map[string]any{}
		for k, v := range skill {
			merged[k] = v
		}
		for k, v := range object(v) {
			merged[k] = v
		}
		a.Live.Data["skill-detail"] = merged
	})
}
func (a *preview) marketActions(skill map[string]any, installedView bool, disabled any) {
	m := a.marketState()
	id, name := idString(skill["id"]), str(skill["name"])
	job := derived(func() map[string]any { return m.Jobs[id] })
	ui.Show(live(func() bool { return !(str(job.Get()["state"]) == "running") }), func() {
		ui.Show(live(func() bool { return !(m.ConfirmName == name) }), func() {
			ui.Show(live(func() bool { return !(a.marketInstalled(name) || str(job.Get()["state"]) == "succeeded") }), func() {
				flatButton("download", "安装").Style(style.Padding(6, 14), style.Radius(30), style.FontSize(12.5), style.FontWeight(600), style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)).Disabled(live(func() bool { return flagOf(disabled) })).OnClick(tap(func() { a.installSkill(skill) }))
			}, func() {

				if !installedView {
					a.marketBadge()
				}
				label := derived(func() string {
					label := "卸载：" + name
					if installedView {
						label = "卸载"
					}
					return label
				})
				if installedView {
					a.danger("卸载").Label("卸载：" + name).Style(style.FontSize(12.5)).Disabled(live(func() bool { return flagOf(disabled) })).OnClick(tap(func() { m.ConfirmName = name }))
				} else {
					iconButton("delete", label.Get).Style(style.TextColor(style.Palette.TextMuted)).Disabled(live(func() bool { return flagOf(disabled) })).OnClick(tap(func() { m.ConfirmName = name }))
				}
				return

			})
		}, func() {

			ui.Row().Style(style.Gap(6)).Children(func() {
				marketButton("确认卸载", false).Style(style.TextColor(style.Palette.Danger)).Disabled(a.Live.Loading["uninstall/"+name]).OnClick(tap(func() { a.uninstallMarketSkill(name, id) }))
				marketButton("取消", false).OnClick(tap(func() { m.ConfirmName = "" }))
			})
			return

		})
	}, func() {

		a.marketProgress(id, job.Get)
		return

	})
}
func (a *preview) marketProgress(id string, job func() map[string]any) {
	percent := live(func() float64 {
		current := job()
		if total := number(current["bytes_total"]); total > 0 {
			return min(1, number(current["bytes_done"])/total)
		}
		return .4
	})
	phase := live(func() string {
		current := job()
		label := map[string]string{"resolving": "获取信息", "downloading": "下载中", "verifying": "校验中", "extracting": "解压安装", "done": "完成"}[str(current["phase"])]
		if label == "" {
			label = "安装中…"
		}
		if number(current["bytes_total"]) > 0 {
			label += fmt.Sprintf(" %.0f%%", percent()*100)
		}
		return label
	})
	ui.Column().Style(style.MinWidth(100), style.MaxWidth(220), style.Grow(1), style.Gap(4)).Children(func() {
		ui.ProgressBar(percent).Style(style.Width(style.Fill), style.Height(6))
		ui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
			ui.Text(phase).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			ui.Spacer()
			iconButton("x", "取消安装："+id).Style(style.Width(20), style.Height(20)).Disabled(live(func() bool { return str(job()["job_id"]) == "" })).OnClick(tap(func() { a.cancelMarketInstall(id, str(job()["job_id"])) }))
		})
	})
}
func (a *preview) marketDetail(skill map[string]any) {
	c := ui.Current()
	m := a.marketState()
	flatButton("arrow-left", "返回").Style(style.AlignSelf(style.Start), style.Padding(6, 0)).OnClick(tap(func() { a.Settings.SkillDetail = ""; m.ConfirmName = "" }))
	a.marketError()
	ui.Row().Style(style.Wrap(true), style.Gap(14), style.Align(style.Center)).Children(func() {
		a.marketTile(skill, true)
		ui.Row().Style(style.Wrap(true), style.Gap(10), style.Grow(1), style.MinWidth(100), style.Align(style.Center)).Children(func() {
			ui.Text(live(func() string { return marketName(skill) })).Style(style.FontSize(20), style.FontWeight(700))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if v := str(skill["version"]); v != "" {
				ui.Text("v"+v).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
			}
			ui.Show(live(func() bool { return boolean(skill["featured"]) }), func() {

				ui.Text("★ 精选").Style(style.FontSize(11), style.TextColor(style.Palette.Accent))

			})
		})
		ui.Show(live(func() bool {
			return (a.marketInstalled(str(skill["name"])) || str(m.Jobs[idString(skill["id"])]["state"]) == "succeeded") && m.ConfirmName != str(skill["name"])
		}), func() {

			a.marketBadge()

		}, func() {

			a.marketActions(skill, false, false)

		})
	})
	ui.Show(live(func() bool { return a.Live.Loading["skill-detail"] }), func() {

		ui.Text("正在加载详情…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))

	})
	ui.Show(live(func() bool { return str(m.Jobs[idString(skill["id"])]["state"]) == "failed" }), func() {
		ui.Text(live(func() string { return str(m.Jobs[idString(skill["id"])]["error"]) })).Style(style.TextColor(style.Palette.Danger), style.FontSize(12))
	})
	ui.Text(live(func() string { return str(skill["description"]) })).Selectable().Style(style.FontSize(14), style.LineHeight(1.75))
	a.marketTags(skill, len(list(skill["tags"])))
	ui.Row().Style(style.Wrap(true), style.Gap(16), style.TextColor(style.Palette.TextMuted), style.FontSize(12.5)).Children(func() {
		ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
			icon("download")
			ui.Text(live(func() string { return fmt.Sprintf("%.0f 次安装", number(skill["install_count"])) }))
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if size := marketBytes(skill["size_bytes"]); size != "" {
			ui.Text(size).Style(style.SingleLine(true))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if section := str(skill["section_name"]); section != "" {
			ui.Text(section)
		}
		ui.Show(live(func() bool { return a.marketInstalled(str(skill["name"])) && m.ConfirmName != str(skill["name"]) }), func() {

			ui.Spacer()
			flatButton("delete", "卸载").Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted)).OnClick(tap(func() { m.ConfirmName = str(skill["name"]) }))

		})
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if example := strings.TrimSpace(str(skill["usage_example"])); example != "" {
		a.marketDetailSection("copy", "使用示例", "复制这段提示词，直接开始使用这个技能", func() {
			label := "复制提示词"
			if time.Now().Before(m.CopiedUntil) {
				label = "已复制"
			}
			flatButton("copy", label).Style(style.Padding(6, 12), style.FontSize(12.5)).OnClick(tap(func() { c.WriteClipboard(example); m.CopiedUntil = time.Now().Add(1600 * time.Millisecond) }))
		}, func() {
			ui.Text(example).Selectable().Style(style.FontSize(13), style.LineHeight(1.65), style.Width(style.Fill), style.Padding(12, 14), style.Background(searchSurface()), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6))
		})
	}
	previews := derived(func() []any { return list(skill["preview_images"]) })
	ui.Show(live(func() bool { return len(previews.Get()) > 0 }), func() {
		a.marketDetailSection("image", "产出效果", "查看这个技能的实际产出效果", func() {
			ui.Text(live(func() string { return fmt.Sprintf("%d 张预览图", len(previews.Get())) })).Style(style.FontSize(11), style.Padding(2, 10), style.Radius(20), style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.TextMuted))
		}, func() {
			ui.Box().Style(style.Dynamic(func() style.Attr {
				return style.Columns(style.Repeat(max(1, min(3, len(previews.Get()))), style.Fr(1)))
			}), style.Gap(10)).Children(func() {
				ui.For(indexedItems(previews.Get), func(item indexed[any]) int { return item.Index }, func(item indexed[any]) {
					i, src := item.Index, str(item.Item)
					ui.Watch(func() string { return src }, func(value, _ string) {
						if value != "" {
							a.marketImage(value)
						}
					})
					height := live(func() float32 {
						if len(previews.Get()) == 1 {
							return 280
						}
						return 190
					})
					ui.ButtonBase().Key(src).Label(fmt.Sprintf("查看产出预览 %d", i+1)).Style(style.Padding(0), style.MinWidth(0), style.Height(height), style.Radius(6), style.Overflow(style.Clip), style.Background(searchSurface())).OnClick(tap(func() { m.PreviewIndex = i; m.Lightbox = true })).Children(func() {
						ui.Show(live(func() bool { return m.Images[src] != nil }), func() {
							image := live(func() ui.ImageSource {
								if bitmap := m.Images[src]; bitmap != nil {
									return bitmap
								}
								return nil
							})
							ui.Show(live(func() bool { return len(previews.Get()) == 1 }), func() {
								ui.Image(image).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(height))
							}, func() {
								ui.Image(image).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(height))
							})
						}, func() {
							ui.Text(live(func() string {
								if m.ImageErrors[src] != "" {
									return m.ImageErrors[src]
								}
								return "图片加载中…"
							})).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						})
					})
				})
			})
		})
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if files := list(skill["example_files"]); len(files) > 0 {
		a.marketDetailSection("file", "示例文件", "这个技能附带的示例产物", nil, func() {
			ui.Column().Style(style.Gap(8)).Children(func() {
				for _, raw := range files {
					f := derived(func() map[string]any { return object(raw) })
					ui.ButtonBase().Label(live(func() string { return "下载示例：" + str(f.Peek()["name"]) })).Style(style.Gap(10), style.Padding(10, 12), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).OnClick(tap(func() {
						if u, err := url.Parse(str(f.Get()["url"])); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
							go mygo.Shell.OpenExternal(u.String())
						}
					})).Children(func() {
						icon("file")
						ui.Text(live(func() string { return str(f.Peek()["name"]) })).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						ui.Text(live(func() string { return marketBytes(f.Peek()["size"]) })).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Gap(4), style.FontSize(12.5), style.TextColor(style.Palette.Accent)).Children(func() { icon("download"); ui.Text("下载") })
					})
				}
			})
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if body := strings.TrimSpace(str(skill["rich_description"])); body != "" {
		ui.Text(body).Selectable().Style(style.FontSize(13), style.LineHeight(1.75), style.TextColor(style.Palette.TextMuted), style.Padding(4, 0))
	}
}
func (a *preview) marketDetailSection(glyph, title, subtitle string, action, body func()) {
	ui.Column().Style(style.Gap(12), style.Padding(14), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8), style.Background(style.Palette.Surface)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Start)).Children(func() {
			// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(30), style.Height(30)).Style(style.Radius(7), style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent), style.Align(style.Center), style.Justify(style.Center)).Children(func() { icon(glyph) })
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(title).Style(style.FontSize(14), style.FontWeight(600))
				ui.Text(subtitle).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
			if action != nil {
				action()
			}
		})
		body()
	})
}
func (a *preview) marketLightbox() {
	c := ui.Current()
	m := a.marketState()
	ui.Watch(live(func() bool { return !a.Settings.Open || a.Settings.SkillDetail == "" }), func(close, _ bool) {
		if close && m.Lightbox {
			m.Lightbox = false
			touch()
		}
	})
	ui.Dialog(mirror(&m.Lightbox), func(panel ui.Element) {
		size := c.Size()
		panel.Style(style.Width(func() float32 { return min(1000, max(0, size.Get().Width-80)) }), style.Gap(12))
		previews := derived(func() []any { return list(object(a.Live.Data["skill-detail"])["preview_images"]) })
		index := live(func() int {
			n := len(previews.Get())
			if n == 0 {
				return 0
			}
			return (m.PreviewIndex%n + n) % n
		})
		step := func(delta int) {
			n := len(previews.Get())
			if n > 0 {
				m.PreviewIndex = (index() + delta + n) % n
			}
		}
		panel.OverlayShortcut(0, ui.KeyLeft, tap(func() { step(-1) }))
		panel.OverlayShortcut(0, ui.KeyRight, tap(func() { step(1) }))
		ui.Show(live(func() bool { return len(previews.Get()) > 0 }), func() {
			ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Text(live(func() string { return fmt.Sprintf("产出预览 %d / %d", index()+1, len(previews.Get())) })).Style(style.FontSize(13))
				ui.Spacer()
				flatButton("x", "关闭预览").OnClick(tap(func() { m.Lightbox = false }))
			})
			src := live(func() string {
				items := previews.Get()
				if len(items) == 0 {
					return ""
				}
				return str(items[index()])
			})
			ui.Watch(src, func(value, _ string) {
				if value != "" {
					a.marketImage(value)
				}
			})
			ui.Show(live(func() bool { return m.Images[src()] != nil }), func() {
				ui.Image(live(func() ui.ImageSource {
					if image := m.Images[src()]; image != nil {
						return image
					}
					return nil
				})).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(func() float32 { return max(100, size.Get().Height-220) }))
			}, func() {
				ui.Text(live(func() string {
					if m.ImageErrors[src()] != "" {
						return m.ImageErrors[src()]
					}
					return "图片加载中…"
				})).Style(style.Padding(48))
			})
			ui.Show(live(func() bool { return len(previews.Get()) > 1 }), func() {
				ui.Row().Style(style.Justify(style.Center), style.Gap(12)).Children(func() {
					flatButton("arrow-left", "上一张").OnClick(tap(func() { step(-1) }))
					flatButton("chevron-right", "下一张").OnClick(tap(func() { step(1) }))
				})
			})
		}, func() {
			a.note("暂无产出预览。")
			flatButton("x", "关闭预览").OnClick(tap(func() { m.Lightbox = false }))
		})
	})
}

func (a *preview) installSkill(skill map[string]any) {
	l, m := a.Live, a.marketState()
	id := idString(skill["id"])
	if str(m.Jobs[id]["state"]) == "running" {
		return
	}
	m.Jobs[id] = map[string]any{"state": "running", "phase": "resolving"}
	epoch, ctx, b := l.epoch, l.hostCtx, l.Client
	go func() {
		var res map[string]any
		var err error
		if b == nil {
			err = errors.New("尚未连接运行主机")
		} else {
			err = b.request(ctx, "POST", "/skills/market/install", map[string]any{"id": number(skill["id"])}, &res)
		}
		a.post(epoch, func() {
			if err != nil {
				m.Jobs[id] = map[string]any{"state": "failed", "error": err.Error()}
				return
			}
			jobID := str(res["job_id"])
			if jobID == "" {
				m.Jobs[id] = map[string]any{"state": "failed", "error": "安装任务未返回编号"}
				return
			}
			m.Jobs[id]["job_id"] = jobID
			a.observeMarketJob(id, jobID)
		})
	}()
}
func (a *preview) observeMarketJob(skillID, jobID string) {
	l, m := a.Live, a.marketState()
	epoch, ctx, b := l.epoch, l.hostCtx, l.Client
	go func() {
		for {
			var v map[string]any
			err := b.request(ctx, "GET", "/skills/market/jobs/"+pathSegment(jobID), nil, &v)
			terminal := err != nil || str(v["state"]) != "running"
			a.post(epoch, func() {
				if str(m.Jobs[skillID]["job_id"]) != jobID {
					return
				}
				if err != nil {
					m.Jobs[skillID] = map[string]any{"state": "failed", "error": err.Error()}
					return
				}
				v["job_id"] = jobID
				m.Jobs[skillID] = v
				if str(v["state"]) != "running" {
					a.refreshSkillLists()
				}
			})
			if terminal {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}()
}
func (a *preview) cancelMarketInstall(skillID, jobID string) {
	a.operation("cancel-install/"+skillID, "POST", "/skills/market/jobs/"+pathSegment(jobID)+"/cancel", map[string]any{}, nil)
}
func (a *preview) uninstallMarketSkill(name, id string) {
	a.operation("uninstall/"+name, "DELETE", "/skills/market/installed/"+pathSegment(name), nil, func(any) {
		m := a.marketState()
		m.ConfirmName = ""
		delete(m.Jobs, id)
		a.refreshSkillLists()
	})
}
