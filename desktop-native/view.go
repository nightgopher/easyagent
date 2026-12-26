package main

import (
	"fmt"
	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

var (
	bg       = mygostyle.Hex("#131718")
	elevated = mygostyle.Hex("#181d1f")
	raised   = mygostyle.Hex("#1e2426")
	sunken   = mygostyle.Hex("#0e1112")
	ink      = mygostyle.Hex("#edf2f0")
	muted    = mygostyle.Hex("#9aa8a3")
	accent   = mygostyle.Hex("#4ecdc4")
	line     = mygostyle.Hex("#ffffff").Alpha(.08)
)

func icon(name string) {
	if svg := icons[name]; svg != nil {
		ui.Icon(svg).Style(mygostyle.FontSize(16))
	}
}
func flatButton[V ~string | func() string](name string, label V) ui.Element {
	e := ui.ButtonBase().Label(label).Style(mygostyle.Gap(6), mygostyle.Padding(5, 7), mygostyle.Radius(6), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.FontSize(12), mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover), mygostyle.TextColor(mygostyle.Palette.Text)))
	e.Children(func() {
		if name != "" {
			icon(name)
		}
		ui.Show(live(func() bool { return textOf(label) != "" }), func() {
			ui.Text(label).Style(mygostyle.SingleLine(true))
		})
	})
	return e
}
func iconButton[V ~string | func() string](name string, label V) ui.Element {
	size := float32(30)
	if phoneClient {
		size = 44
	}
	e := ui.ButtonBase().Label(label).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover), mygostyle.TextColor(mygostyle.Palette.Text)))
	e.Children(func() { icon(name) })
	return e.Tooltip(label)
}

// menuPanel is the menu that opens from anchor: below it, at its start, a
// 6 DIP gap between them. Escape closes it and gives the keys back to the
// composer. body may style the panel further; place says where else it opens.
func (a *preview) menuPanel(anchor ui.Element, open *bool, body func(panel ui.Element), place ...ui.Placement) {
	if len(place) == 0 {
		place = []ui.Placement{{Offset: 6}}
	}
	shown := mirror(open)
	ui.PopoverBase(anchor, shown, func(panel ui.Element) {
		panel.OverlayShortcut(0, ui.KeyEscape, tap(func() {
			shown.Set(false)
			if !a.current().Archived {
				a.ReturnToComposer = true
			}
		}))
		panel.Style(mygostyle.Width(240), mygostyle.Padding(6), mygostyle.Gap(4), mygostyle.Radius(8), mygostyle.Background(mygostyle.Palette.SurfaceHover), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Border))
		body(panel)
	}, place...)
}

// Menu rows have a full-width hit target and share selection/focus treatment.
func menuOption[L ~string | func() string, B ~bool | func() bool](name string, label L, selected B) ui.Element {
	is := live(func() bool { return flagOf(any(selected)) })
	e := ui.ButtonBase().Label(label).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(34), mygostyle.Justify(mygostyle.Start), mygostyle.Gap(8), mygostyle.Padding(6, 8), mygostyle.Radius(5), mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.Text), mygostyle.Focused(mygostyle.Background(mygostyle.Palette.SurfaceHover)), mygostyle.When(is, mygostyle.Background(mygostyle.Palette.Accent.Alpha(.1)), mygostyle.TextColor(mygostyle.Palette.Accent)), mygostyle.When(live(func() bool { return !is() }), mygostyle.Hover(mygostyle.Background(mygostyle.Palette.Text.Alpha(.06))))).Checked(selected)
	e.Children(func() {
		if name != "" {
			icon(name)
		}
		ui.Text(label).Style(mygostyle.SingleLine(true), mygostyle.MinWidth(0))
		ui.Spacer()
		ui.Show(is, func() { icon("check") })
	})
	return e
}
func menuCaption(label string) {
	ui.Text(label).Style(mygostyle.Padding(5, 8), mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted))
}

// themeChoice is what the window's theme is made of: the look chosen and the
// wallpaper behind the content.
type themeChoice struct {
	look      string
	wallpaper wallpaperPreferences
}

// The toolbar, transcript and composer capture a session pointer. Creating a
// remote session replaces the local draft but reuses its numeric sidebar ID,
// so key the pane by the object the controls actually bind to.
type paneKey struct {
	live    bool
	session *session
}

func paneKeyOf(a *preview) paneKey { return paneKey{a.Live != nil, a.current()} }

// focusComposer gives the composer the keyboard focus, if it is shown.
func (a *preview) focusComposer() {
	if a.Composer.Valid() {
		a.Composer.Focus()
	}
}

func (a *preview) View() {
	c := ui.Current()
	// The theme follows the preference, and with "system" the desktop's own
	// appearance. A view's body runs once, so a watch keeps the theme current.
	ui.Watch(live(func() themeChoice {
		p := a.Settings.Preferences
		return themeChoice{p.Theme, p.Background}
	}), func(_, _ themeChoice) {
		prefs := a.Settings.Preferences
		switch prefs.Theme {
		case "dark":
			theme := previewTheme(ui.DarkTheme(), prefs)
			c.SetTheme(&theme)
		case "system":
			light, dark := previewTheme(ui.LightTheme(), prefs), previewTheme(ui.DarkTheme(), prefs)
			c.SetThemes(&light, &dark)
		default:
			theme := previewTheme(ui.LightTheme(), prefs)
			c.SetTheme(&theme)
		}
	})
	if phoneClient {
		ui.Watch(live(func() bool { return c.Theme().Dark }), func(dark, _ bool) {
			bar := mygo.BarStyleDark
			if dark {
				bar = mygo.BarStyleLight
			}
			mygo.SystemBars.SetStyle(bar)
		})
	}
	insets, size := c.SafeArea(), c.Size()
	landscapeChat := live(func() bool {
		w, h := size.Get().Width, size.Get().Height
		return phoneClient && w > h && !a.Settings.Open && !a.Sidebar && a.Live != nil && !a.Live.Work.Open
	})
	keyboardCompact := live(func() bool { return landscapeChat() && insets.Get().Bottom > 80 })
	a.dispatchNativeShortcuts()
	// The layout a review set is dropped with the workbench, so the next one
	// opening is laid out anew.
	ui.Watch(live(func() bool { return a.Live != nil && !a.Workbench }), func(closed, _ bool) {
		if closed {
			a.Live.Workbench.ReviewLayoutSet = false
		}
	})
	ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Background(mygostyle.Palette.Background)).ObserveInput(a.riceInput).Children(func() {
		a.wallpaperLayer()
		// MyGo paints absolute siblings last, in declaration order. Keep both
		// layers absolute so the image stays behind opaque content surfaces.
		content := ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.TextColor(mygostyle.Palette.Text), mygostyle.FontSize(14))
		// A keyboard covering the bottom of a landscape phone leaves the composer above it.
		content.Style(mygostyle.Dynamic(func() mygostyle.Attr {
			if keyboardCompact() {
				return mygostyle.Padding(0, 0, insets.Get().Bottom, 0)
			}
			return mygostyle.Attr{}
		}))
		content.Children(func() {
			chrome := ui.Column()
			chrome.Style(mygostyle.Dynamic(func() mygostyle.Attr {
				if landscapeChat() {
					return mygostyle.Of(mygostyle.Height(0), mygostyle.Overflow(mygostyle.Clip))
				}
				return mygostyle.Attr{}
			}))
			chrome.Children(func() { a.chrome() })
			if !phoneClient {
				setZoom := func(next float64) {
					z := normalizeZoom(next)
					a.Settings.Preferences.Zoom = z
					c.SetZoom(float32(z))
					a.Settings.savePreferences()
					c.Toast(fmt.Sprintf("%s %.0f%%", a.tr("界面缩放"), z*100))
				}
				if z := normalizeZoom(a.Settings.Preferences.Zoom); z != 1 {
					c.SetZoom(float32(z))
				}
				ui.Shortcut(ui.Cmd, ui.KeyEqual, tap(func() { setZoom(normalizeZoom(a.Settings.Preferences.Zoom) + 0.1) }))
				ui.Shortcut(ui.Cmd, ui.KeyMinus, tap(func() { setZoom(normalizeZoom(a.Settings.Preferences.Zoom) - 0.1) }))
				ui.Shortcut(ui.Cmd, ui.Key0, tap(func() { setZoom(1) }))
			}
			ui.Show(live(func() bool { return a.Live != nil }), func() { a.liveNotices() })
			ui.Show(live(func() bool { return a.Settings.Open || a.hasWebChat() }), func() {
				ui.Show(live(a.hasWebChat), a.webChatView, a.settingsView)
			}, func() {
				ui.Show(live(func() bool { return a.Live != nil }), func() {
					ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyF, tap(func() {
						a.Sidebar, a.Workbench, a.Live.SessionSearch.Focus = true, false, true
					}))
				})
				ui.Row().Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Align(mygostyle.Stretch)).Children(func() {
					ui.Show(live(func() bool { return a.Sidebar && (!a.Workbench || size.Get().Width >= 1100) }), func() {
						ui.Show(live(func() bool { return phoneClient && a.Live != nil }), func() {
							a.phoneSessions()
						}, func() {
							a.sidebar()
						})
					})
					ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
						ui.Show(live(func() bool { return a.Live != nil && a.Live.Work.Open }), func() {
							a.workItemsView()
						}, func() {
							toolbar := ui.Column()
							toolbar.Style(mygostyle.Dynamic(func() mygostyle.Attr {
								if keyboardCompact() {
									return mygostyle.Of(mygostyle.Height(0), mygostyle.Overflow(mygostyle.Clip))
								}
								return mygostyle.Attr{}
							}))
							toolbar.Children(func() { a.toolbar() })
							ui.Show(live(func() bool { return a.Live != nil && a.current().AgentID == desktopStewardID }), func() {
								a.stewardAttentionStrip()
								ui.Show(live(func() bool { return len(a.current().Messages) > 0 }), func() {
									ui.Row().Style(mygostyle.Padding(4, 20)).Children(func() {
										flatButton("activity", "任务概览").OnClick(tap(func() { a.current().StewardOverview = true; a.refreshOverview() }))
										flatButton("sparkle", "管家对话").OnClick(tap(func() { a.current().StewardOverview = false }))
									})
								})
							})
							remountOn(live(func() paneKey { return paneKeyOf(a) }), func() { a.transcript() })
							a.composer()
							ui.Show(live(func() bool { return a.Live != nil }), func() {
								a.liveTerminal()
							})
						})
					})
					ui.Show(live(func() bool { return a.Workbench && !phoneClient && (a.Live == nil || !a.Live.Work.Open) }), func() {
						a.workbench()
					})
				})
			})
		})
	})
	ui.Show(live(func() bool { return a.Live != nil }), func() {
		a.liveModals()
	})
	// A closed menu or a switched session asks for the composer's focus, which
	// is given until it has it.
	ui.Watch(live(func() bool { return a.ReturnToComposer && !a.Settings.Open }), func(want, _ bool) {
		if want {
			a.focusComposer()
		}
	})
	ui.Watch(live(func() bool { return a.Composer.Valid() && a.Composer.Focused() }), func(has, _ bool) {
		if has && a.ReturnToComposer {
			a.ReturnToComposer = false
			touch()
		}
	})
}
func (a *preview) chrome() {
	remountOn(live(func() bool { return a.Live != nil }), func() {
		if a.Live != nil {
			a.liveChrome()
			return
		}
		c := ui.Current()
		bar := c.TitleBar()
		ui.Row().Style(mygostyle.Height(48), mygostyle.Dynamic(func() mygostyle.Attr {
			b := bar.Get()
			return mygostyle.Padding(1, max(b.Right, 14)+6, 0, max(b.Left, 76)+6)
		}), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center), mygostyle.BorderColor(mygostyle.Palette.Border), mygostyle.BorderWidth(0, 0, 1, 0)).DragWindow().Children(func() {
			ui.Show(live(func() bool { return !a.Settings.Open }), func() {
				iconButton("panel", live(func() string { return a.tr("切换会话侧栏") })).OnClick(tap(func() {
					width := c.Size().Peek().Width
					if a.Workbench && width < 1100 {
						a.Workbench = false
						a.Sidebar = true
					} else {
						a.Sidebar = !a.Sidebar
					}
				}))
			})
			ui.Text("ea·").Label("品牌标记").Style(mygostyle.FontSize(24), mygostyle.FontWeight(600), mygostyle.LineHeight(1), mygostyle.TextColor(mygostyle.Palette.Accent))
			ui.Text("EasyAgent").Label("应用名称").Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.LineHeight(1))
			ui.Box().Label("标题栏分隔线").Style(mygostyle.Height(18), mygostyle.Width(1), mygostyle.Background(mygostyle.Palette.Border), mygostyle.Margin(0, 4))
			host := flatButton("laptop", live(func() string { return a.Settings.host().Name })).OnClick(tap(func() { a.toggleMenu(&a.HostMenu) }))
			a.menuPanel(host, &a.HostMenu, func(ui.Element) {
				a.text("本机演示环境").Style(mygostyle.FontWeight(mygostyle.Bold))
				a.text("预览未连接 EasyAgent 服务").Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.TextMuted))
			})
			a.text("原生预览 · 演示数据").Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.TextMuted))
			ui.Spacer()
			ui.Show(live(func() bool { return !a.Settings.Open }), func() {
				iconButton("terminal", live(func() string { return a.tr("终端尚未接入此预览") })).Disabled(true)
				iconButton("columns", live(func() string { return a.tr("切换工作台") })).OnClick(tap(func() { a.Workbench = !a.Workbench }))
			})
		})
	})
}
func (a *preview) sidebar() {
	remountOn(live(func() bool { return a.Live != nil }), func() {
		if a.Live != nil {
			a.liveSidebar()
			return
		}
		// The demo groups its sessions by project, and hides a project without a match.
		projects := derived(func() []string {
			var shown []string
			for _, project := range []string{"easyagent", "hwj"} {
				if len(demoSessionsOf(a, project).Get()) > 0 {
					shown = append(shown, project)
				}
			}
			return shown
		})
		matches := derived(func() int {
			n := 0
			for _, project := range []string{"easyagent", "hwj"} {
				n += len(demoSessionsOf(a, project).Get())
			}
			return n
		})
		ui.Column().Style(mygostyle.Width(250), mygostyle.MinHeight(0), mygostyle.Height(mygostyle.Fill), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(mygostyle.Palette.Surface), mygostyle.BorderColor(mygostyle.Palette.Border), mygostyle.BorderWidth(0, 1, 0, 0)).Children(func() {
			ui.Column().Style(mygostyle.Shrink(0), mygostyle.Padding(12), mygostyle.Gap(10)).Children(func() {
				a.text("对话").Style(mygostyle.FontSize(14), mygostyle.FontWeight(mygostyle.Bold))
				ui.Row().Style(mygostyle.Gap(6)).Children(func() {
					flatButton("plus", live(func() string { return a.tr("新建会话") })).Style(mygostyle.Grow(1), mygostyle.Padding(8, 10), mygostyle.TextColor(mygostyle.Palette.Accent), mygostyle.Background(mygostyle.Palette.Accent.Alpha(.07)), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Accent.Alpha(.28))).OnClick(tap(a.newSession))
					iconButton("folder", live(func() string { return a.tr("项目目录仅使用演示数据") })).Disabled(true)
				})
				ui.Row().Style(mygostyle.Gap(7), mygostyle.Padding(7, 9), mygostyle.Radius(6), mygostyle.Background(mygostyle.Palette.Surface), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Border)).Children(func() {
					icon("search")
					textInputBase(&a.Search).Placeholder("搜索会话…").Key("search").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(12)).Label("搜索会话")
				})
				ui.Row().Style(mygostyle.Gap(14)).Children(func() {
					flatButton("", live(func() string { return a.tr("最近") })).Style(mygostyle.When(live(func() bool { return !a.Archived }), mygostyle.TextColor(mygostyle.Palette.Accent))).OnClick(tap(func() { a.Archived = false }))
					flatButton("", live(func() string { return a.tr("已归档") })).Style(mygostyle.When(live(func() bool { return a.Archived }), mygostyle.TextColor(mygostyle.Palette.Accent))).OnClick(tap(func() { a.Archived = true }))
				})
			})
			ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.MinHeight(0), mygostyle.Padding(0, 10)).Children(func() {
				ui.For(projects, func(project string) string { return project }, func(project string) {
					sessions := derived(func() []*session { return demoSessionsOf(a, project).Get() })
					ui.Row().Style(mygostyle.Gap(6), mygostyle.Padding(12, 7, 7, 7), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.FontSize(12)).Children(func() {
						icon("chevron-down")
						icon("folder")
						ui.Text(project)
						ui.Spacer()
						ui.Textf("%d", derived(func() int { return len(sessions.Get()) }))
					})
					// A pointer item is its own key: the row stays while the session does.
					ui.For(sessions, func(s *session) *session { return s }, func(s *session) {
						active := live(func() bool { return a.Active == s.ID })
						item := ui.ButtonBase().Key(s.ID).Label(live(func() string { return s.Title })).Style(mygostyle.Padding(9, 9), mygostyle.Gap(7), mygostyle.Radius(6), mygostyle.MinWidth(0), mygostyle.When(active, mygostyle.Background(mygostyle.Palette.Accent.Alpha(.12)), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Accent.Alpha(.26))), mygostyle.When(live(func() bool { return !active() }), mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover), mygostyle.TextColor(mygostyle.Palette.Text)))).OnClick(tap(func() { a.selectSession(s.ID) }))
						item.Children(func() {
							ui.Text(live(func() string { return s.Title })).Style(mygostyle.FontSize(13), mygostyle.MaxLines(1), mygostyle.Grow(1), mygostyle.MinWidth(0))
							ui.Show(live(func() bool { return s.Running }), func() {
								ui.Text("●").Style(mygostyle.TextColor(mygostyle.Palette.Accent))
							}, func() {
								ui.Show(live(func() bool { return s.Pending }), func() {
									ui.Text("●").Style(mygostyle.TextColor(mygostyle.Hex("#fbbf24")))
								})
							})
						})
					})
				})
				ui.Show(live(func() bool { return matches.Get() == 0 }), func() {
					a.text("没有匹配的会话").Style(mygostyle.Padding(12, 8), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.FontSize(12))
				})
			})
			ui.Column().Style(mygostyle.Padding(12), mygostyle.Gap(6), mygostyle.BorderColor(mygostyle.Palette.Border), mygostyle.BorderWidth(1, 0, 0, 0)).Children(func() {
				flatButton("settings", live(func() string { return a.tr("设置") })).Style(mygostyle.Justify(mygostyle.Start)).OnClick(tap(func() { a.openSettings("general") }))
				a.feishuShortcut()
				a.text(live(func() string { return mygoLabel() + " · Go 原生" })).Style(mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.Padding(4, 7))
			})
		})
	})
}

// demoSessionsOf lists the demo sessions of a project as the sidebar shows
// them: archived with the archived, matching the search.
func demoSessionsOf(a *preview, project string) *ui.Memo[[]*session] {
	return derived(func() []*session {
		var sessions []*session
		for _, s := range a.Sessions {
			if s.Project == project && s.Archived == a.Archived && strings.Contains(strings.ToLower(s.Title), strings.ToLower(a.Search)) {
				sessions = append(sessions, s)
			}
		}
		return sessions
	})
}

// mygoLabel reports the linked MyGo module version, so the label follows go.mod.
func mygoLabel() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/egoist/mygo" {
				return "MyGo " + strings.TrimPrefix(dep.Version, "v")
			}
		}
	}
	return "MyGo"
}

func (a *preview) toolbar() {
	remountOn(live(func() paneKey { return paneKeyOf(a) }), func() {
		if a.Live != nil {
			a.liveToolbar()
			return
		}
		s := a.current()
		c := ui.Current()
		ui.Row().Style(mygostyle.Height(52), mygostyle.Padding(0, 20), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Text(live(func() string { return s.Title })).Style(mygostyle.FontSize(14), mygostyle.FontWeight(mygostyle.Bold), mygostyle.MaxLines(1), mygostyle.Grow(1), mygostyle.MinWidth(0))
			ui.Row().Style(mygostyle.Gap(5), mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted)).Children(func() {
				icon("folder")
				ui.Text(live(func() string { return s.Project })).Style(mygostyle.SingleLine(true))
			})
			status := derived(func() string {
				switch {
				case s.Running:
					return "生成中"
				case s.Pending:
					return "等待审批"
				case s.Archived:
					return "已归档"
				}
				return "就绪"
			})
			color := derived(func() mygostyle.Color {
				switch {
				case s.Running:
					return mygostyle.Palette.Accent
				case s.Pending:
					return mygostyle.Hex("#fbbf24")
				}
				return mygostyle.Palette.TextMuted
			})
			ui.Text(live(func() string { return "● " + status.Get() })).Style(mygostyle.FontSize(11), mygostyle.TextColor(color.Get), mygostyle.SingleLine(true))
			more := iconButton("menu", live(func() string { return a.tr("会话操作") })).OnClick(tap(func() { a.toggleMenu(&a.MoreMenu) }))
			a.menuPanel(more, &a.MoreMenu, func(ui.Element) {
				menuOption("archive", live(func() string {
					if s.Archived {
						return "恢复会话"
					}
					return "归档会话"
				}), false).Disabled(live(func() bool { return s.Running || s.Pending })).OnClick(tap(func() { s.Archived = !s.Archived; a.Archived = s.Archived; a.MoreMenu = false }))
				menuOption("shield", "演示工具审批", false).Disabled(live(func() bool { return s.Running || s.Pending || s.Archived })).OnClick(tap(func() { a.requestApproval(); a.MoreMenu = false }))
				menuOption("copy", "复制会话文本", false).OnClick(tap(func() {
					var b strings.Builder
					for _, m := range s.Messages {
						b.WriteString(m.Text + "\n\n")
					}
					c.WriteClipboard(b.String())
					a.MoreMenu = false
					c.Toast("已复制会话文本")
				}))
			})
		})
	})
}

// disconnectedHint explains why new sessions and sending are unavailable and
// offers the ways out, instead of only dimming the buttons.
func (a *preview) disconnectedHint() {
	l := a.Live
	ui.Column().Label("未连接提示").Style(mygostyle.Gap(10), mygostyle.Margin(18, 0, 0, 0), mygostyle.Padding(14, 16), mygostyle.Radius(8), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Border), mygostyle.Background(mygostyle.Palette.Surface)).Children(func() {
		a.text(live(func() string {
			if l.Connecting {
				return "正在连接运行主机…"
			}
			return "尚未连接运行主机"
		})).Style(mygostyle.FontWeight(500))
		a.text("连接后才能新建会话和发送消息；已输入的草稿会保留。").Style(mygostyle.FontSize(13), mygostyle.TextColor(mygostyle.Palette.TextMuted))
		ui.Row().Style(mygostyle.Gap(8)).Children(func() {
			a.action("重新连接").Disabled(live(func() bool { return l.Connecting })).OnClick(tap(a.connectLive))
			a.action("管理运行主机").OnClick(tap(func() { a.openSettings("connections") }))
			ui.Show(live(func() bool { return a.Settings.host().Local }), func() {
				a.action("飞书登录 EasyCode").Disabled(live(func() bool { return l.Connecting })).OnClick(tap(func() {
					a.openSettings("models")
					if a.Settings.Open && a.Settings.Tab == "models" {
						a.Settings.ModelShowChatGPT = false
						a.Settings.Mode = SettingCopyEasyCodeMode
						a.refreshEasyCodeStatus()
					}
				}))
			})
		})
	})
}

func (a *preview) transcript() {
	s := a.current()
	c := ui.Current()
	size, insets := c.Size(), c.SafeArea()
	// Search results of the conversation history take the transcript's place.
	ui.Show(live(func() bool { return a.Live != nil && a.Live.SessionSearch.History != nil }), func() {
		a.searchHistoryTranscript()
	}, func() {
		if a.Live != nil {
			a.conversationFind(s)
		}
		// The frame holds the scroll view and, over its foot, the way back to the latest.
		frame := ui.Column().Style(mygostyle.Grow(1), mygostyle.MinHeight(0))
		frame.ObserveInput(func(ev ui.InputEvent) { a.riceClick(frame, ev) }).Children(func() {
			ui.ScrollView().Key(s.ID).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.MinHeight(0)).TrackScroll(s.Scroll.get()).Children(func() {
				ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxWidth(816), mygostyle.MinWidth(0), mygostyle.Margin(0, mygostyle.AutoMargin), mygostyle.Padding(28, 20, 12, 20), mygostyle.Gap(24)).Selectable().Children(func() {
					ui.Show(live(func() bool {
						return a.Live != nil && s.AgentID == desktopStewardID && (s.StewardOverview || len(s.Messages) == 0)
					}), func() { a.stewardHome(s) }, func() {
						a.teamRoster(s)
						ui.Show(live(func() bool { return len(s.Messages) == 0 }), func() {
							landscape := live(func() bool { return phoneClient && size.Get().Width > size.Get().Height })
							narrow := live(func() bool {
								width, _, _ := a.desktopWidths(size.Get().Width)
								return !phoneClient && a.Live != nil && width < 450
							})
							empty := ui.Column().Style(mygostyle.Padding(80, 0), mygostyle.Gap(12), mygostyle.Dynamic(func() mygostyle.Attr {
								if landscape() {
									return mygostyle.Of(mygostyle.Padding(8, 0), mygostyle.Gap(4))
								}
								if narrow() {
									return mygostyle.Of(mygostyle.Padding(20, 0), mygostyle.Gap(8))
								}
								return mygostyle.Attr{}
							}))
							empty.Children(func() {
								logoSize, title := float32(38), "开始一段新对话"
								if a.Live != nil {
									logoSize = 58
									if phoneClient {
										logoSize = 42
									}
									title = "今天，想一起完成什么？"
								}
								ui.Text("ea·").Style(mygostyle.FontSize(logoSize), mygostyle.When(narrow, mygostyle.FontSize(42)), mygostyle.FontWeight(600), mygostyle.TextColor(mygostyle.Palette.Accent))
								titleSize := float32(29)
								if phoneClient {
									titleSize = 23
								}
								a.text(title).Style(mygostyle.FontSize(titleSize), mygostyle.When(narrow, mygostyle.FontSize(22)), mygostyle.FontWeight(500), mygostyle.Margin(20, 0, 4, 0), mygostyle.Dynamic(func() mygostyle.Attr {
									if landscape() || narrow() {
										return mygostyle.Margin(2, 0, 2, 0)
									}
									return mygostyle.Attr{}
								}))
								if a.Live == nil {
									a.text("在下方输入消息，或用 /approval 体验工具审批。").Style(mygostyle.TextColor(mygostyle.Palette.TextMuted))
									a.text("此预览只使用演示数据。").Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.TextMuted))
								} else {
									ui.Show(live(func() bool { return a.Live.Connected }), func() {
										if !phoneClient {
											ui.Show(live(func() bool { return a.needsConversationSetup(s) }), func() {
												a.note(unconfiguredModelNotice)
												a.primary("选择对话方式").Style(mygostyle.AlignSelf(mygostyle.Start)).OnClick(tap(a.openConversationSetup))
											}, func() {
												suggestions := ui.Row().Style(mygostyle.Wrap(true), mygostyle.Gap(12), mygostyle.Margin(18, 0, 0, 0))
												suggestions.Children(func() {
													for _, suggestion := range []struct{ label, draft string }{
														{"整理会议记录", "把下面的会议记录整理成行动清单，列出负责人和截止日期。没说清楚的地方请标注「待确认」。\n\n"},
														{"润色一段文字", "请保留原意，把下面这段文字改得简洁、自然，适合发给同事。\n\n"},
														{"一起看看代码", "请帮我检查下面的代码，解释最可能出错的地方，并给出修改建议。\n\n"},
													} {
														ui.ButtonBase().Label(live(func() string { return a.tr(suggestion.label) })).Style(mygostyle.Gap(8), mygostyle.Radius(8), mygostyle.TextColor(mygostyle.Palette.Text), mygostyle.Padding(8, 13), mygostyle.Background(mygostyle.Palette.Surface.Alpha(.62)), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Border)).Children(func() { a.text(suggestion.label); icon("arrow-right") }).OnClick(tap(func() {
															if s.Draft == "" {
																s.Draft = a.tr(suggestion.draft)
															}
															a.ReturnToComposer = true
														}))
													}
												})
											})
										}
									}, func() {
										a.disconnectedHint()
									})
								}
							})
						})
						a.conversationMessages(s)
						if a.Live != nil {
							a.reviewPanel(s)
							a.stewardNextSteps(s)
						}
						if a.Live != nil {
							a.runResults(s)
							a.recoveryView(s)
						}
					})
				})
			})
			// Shown while the transcript is scrolled away from its end, unless a
			// keyboard takes the foot of a landscape phone.
			flatButton("chevron-down", "回到最新").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Attach(mygostyle.AnchorBottom, mygostyle.AnchorBottom), mygostyle.Margin(0, 0, 12, 0), mygostyle.Background(mygostyle.Palette.Surface), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Border)).Hidden(live(func() bool {
				return len(s.Messages) == 0 || phoneClient && insets.Get().Bottom > 80 && size.Get().Width > size.Get().Height || s.Scroll.MaxY() <= 0 || s.Scroll.Y() >= s.Scroll.MaxY()-48
			})).OnClick(tap(func() { follow(s) }))
		})
	})
}
func (a *preview) tool(m *message) {
	if a.Live != nil {
		a.nativeTool(m)
		return
	}
	ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Gap(8)).Children(func() {
		e := ui.ButtonBase().Label(live(func() string {
			if m.Expanded {
				return "收起工具结果"
			}
			return "展开工具结果"
		})).Style(mygostyle.Justify(mygostyle.Start), mygostyle.Gap(7), mygostyle.Padding(7, 9), mygostyle.Radius(6), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.Background(mygostyle.Palette.Surface), mygostyle.FontSize(12)).OnClick(tap(func() { m.Expanded = !m.Expanded }))
		e.Children(func() {
			ui.Show(live(func() bool { return m.Expanded }), func() {
				icon("chevron-down")
			}, func() {
				icon("chevron-right")
			})
			state := ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.When(live(func() bool { return m.Status == "失败" }), mygostyle.TextColor(mygostyle.Palette.Danger)))
			state.Children(func() {
				// The state of the tool run: failed, running or done.
				ui.Icon(live(func() *ui.SVG {
					switch {
					case m.Status == "失败":
						return icons["x"]
					case m.Kind == "thought" || m.Status == "执行中":
						return icons["activity"]
					}
					return icons["check"]
				})).Style(mygostyle.FontSize(16))
			})
			// A tool with a status shows it after its name.
			tool := derived(func() string {
				if m.Status != "" {
					return m.Tool + " · " + m.Status
				}
				return m.Tool
			})
			ui.Text(tool.Get).Style(mygostyle.MaxLines(1), mygostyle.MinWidth(0))
		})
		ui.Show(live(func() bool { return m.Expanded }), func() {
			ui.ScrollView().Style(mygostyle.MaxHeight(360), mygostyle.Padding(10), mygostyle.Background(mygostyle.Palette.Surface), mygostyle.Radius(6)).Children(func() {
				ui.Text(live(func() string { return m.Text + "\n" + m.Result })).Style(mygostyle.Font("monospace"), mygostyle.FontSize(12), mygostyle.LineHeight(1.7)).Selectable()
			})
		})
	})
}
func (a *preview) composer() {
	remountOn(live(func() paneKey { return paneKeyOf(a) }), func() {
		// Search results of the conversation history have no composer.
		ui.Show(live(func() bool { return a.Live == nil || a.Live.SessionSearch.History == nil }), func() {
			if a.Live != nil {
				a.liveComposer()
				return
			}
			s := a.current()
			ui.Column().Style(mygostyle.Padding(8, 20, 14, 20)).Children(func() {
				ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxWidth(776), mygostyle.MinWidth(0), mygostyle.Margin(0, mygostyle.AutoMargin), mygostyle.Gap(9)).Children(func() {
					ui.Show(live(func() bool { return s.Pending }), func() {
						ui.Column().Style(mygostyle.Padding(12, 14), mygostyle.Gap(9), mygostyle.Background(mygostyle.Palette.Surface), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Hex("#fbbf24").Alpha(.3)), mygostyle.Radius(8)).Children(func() {
							ui.Row().Style(mygostyle.Gap(7)).Children(func() {
								icon("shield")
								a.text("工具需要你的批准 · 演示").Style(mygostyle.FontWeight(mygostyle.Bold), mygostyle.FontSize(13))
							})
							a.text("go test ./...  ·  不会执行真实命令").Style(mygostyle.Font("monospace"), mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.TextMuted))
							ui.Row().Style(mygostyle.Gap(8)).Children(func() {
								flatButton("check", live(func() string { return a.tr("允许一次") })).Style(mygostyle.Background(mygostyle.Palette.Accent), mygostyle.TextColor(mygostyle.Palette.AccentText)).OnClick(tap(func() { a.approve(true) }))
								flatButton("x", live(func() string { return a.tr("拒绝") })).Style(mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Border)).OnClick(tap(func() { a.approve(false) }))
							})
						})
					})
					composerBox := ui.Column().Label("输入面板").Style(mygostyle.Padding(13, 14, 10, 14), mygostyle.Gap(6), mygostyle.Radius(12), mygostyle.Background(live(func() mygostyle.Color { return a.composerSurface() })), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Accent.Alpha(.24)))
					composerBox.Children(func() {
						area := textAreaBase(&s.Draft).Lines(2, 6)
						// Enter sends and Tab completes, unless an input method is composing.
						area.OnKey(tapB1(func(ev ui.KeyEvent) bool {
							if a.SlashMenu && ev.Key == ui.KeyTab && !area.Composing() {
								a.completeCommand(s)
								return true
							}
							if ev.Key == ui.KeyEnter && ev.Mods&ui.Shift == 0 && !area.Composing() {
								if a.SlashMenu && strings.HasPrefix(s.Draft, "/") && !strings.Contains(s.Draft, " ") {
									a.completeCommand(s)
									return true
								}
								a.submit()
								return true
							}
							return false
						}))
						// The composer takes the focus a closed menu or a new
						// session asked for before it was made.
						input := area.Placeholder("发送消息，输入 / 查看命令…").Key(fmt.Sprintf("draft-%d", s.ID)).Ref(&a.Composer).Style(mygostyle.MinWidth(0), mygostyle.FontSize(14), mygostyle.LineHeight(1.75)).Label("消息输入").Disabled(live(func() bool { return s.Archived }))
						if a.ReturnToComposer && !a.Settings.Open {
							input.AutoFocus()
						}
						// A slash at the start of the draft opens command discovery.
						input.OnChange(tap(func() {
							if !area.Composing() {
								a.SlashMenu = strings.HasPrefix(s.Draft, "/") && !strings.ContainsAny(s.Draft, " \n") && strings.HasPrefix("/approval", s.Draft)
							}
						}))
						ui.Row().Style(mygostyle.Gap(3), mygostyle.Align(mygostyle.Center)).Children(func() {
							iconButton("plus", live(func() string { return a.tr("附件尚未接入此预览") })).Disabled(true)
							permission := flatButton("shield", live(func() string { return a.Permission })).OnClick(tap(func() { a.toggleMenu(&a.PermissionMenu) }))
							a.menuPanel(permission, &a.PermissionMenu, func(ui.Element) {
								menuCaption("权限模式 · 演示")
								ui.Column().FocusGroup(ui.Vertical).Style(mygostyle.Gap(2)).Children(func() {
									for _, mode := range []string{"每次询问", "完全权限"} {
										// The panel is made as the menu opens: the mode chosen then is focused.
										picked := a.Permission == mode
										option := menuOption("shield", mode, live(func() bool { return a.Permission == mode })).Label("权限：" + mode)
										if picked {
											autoFocus(option)
										}
										option.OnClick(tap(func() { a.Permission = mode; a.PermissionMenu = false; a.focusComposer() }))
									}
								})
								ui.Divider().Style(mygostyle.Margin(3, 8))
								menuCaption("仅切换界面，工具仍需审批")
							})
							flatButton("activity", "10.1%").Disabled(true).Tooltip("演示上下文占用")
							model := flatButton("cpu", live(func() string { return s.Model })).OnClick(tap(func() { a.toggleMenu(&a.ModelMenu); a.ModelSearch = "" }))
							a.menuPanel(model, &a.ModelMenu, func(ui.Element) {
								menuCaption("选择模型 · 演示")
								textInput(&a.ModelSearch).Placeholder("搜索模型…").Key("model-search").Label("搜索模型").AutoFocus().Style(mygostyle.Background(mygostyle.Palette.Surface), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Border), mygostyle.Padding(7, 8), mygostyle.FontSize(12))
								models := derived(func() []string {
									var matches []string
									for _, name := range []string{"coding", "glm-5.3-flash", "deepseek-flash"} {
										if strings.Contains(name, strings.ToLower(a.ModelSearch)) {
											matches = append(matches, name)
										}
									}
									return matches
								})
								ui.Column().FocusGroup(ui.Vertical).Style(mygostyle.Gap(2)).Children(func() {
									ui.For(models, func(name string) string { return name }, func(name string) {
										menuOption("cpu", name, live(func() bool { return s.Model == name })).OnClick(tap(func() { s.Model = name; a.ModelMenu = false; a.focusComposer() }))
									})
									ui.Show(live(func() bool { return len(models.Get()) == 0 }), func() { menuCaption("没有匹配的模型") })
								})
							})
							flatButton("", "/ 命令").Label("斜杠命令").Tooltip("打开命令菜单（在输入框开头输入 / 也可以）").OnClick(tap(func() { a.toggleMenu(&a.SlashMenu) }))
							ui.Spacer()
							iconButton("mic", live(func() string { return a.tr("语音输入尚未接入此预览") })).Disabled(true)
							ui.Show(live(func() bool { return s.Running }), func() {
								iconButton("stop", live(func() string { return a.tr("停止输出") })).Style(mygostyle.Width(36), mygostyle.Height(36), mygostyle.Background(mygostyle.Palette.Accent), mygostyle.TextColor(mygostyle.Palette.AccentText)).OnClick(tap(a.stop))
							}, func() {
								iconButton("send", live(func() string { return a.tr("发送消息") })).Style(mygostyle.Width(36), mygostyle.Height(36), mygostyle.Background(mygostyle.Palette.Accent), mygostyle.TextColor(mygostyle.Palette.AccentText)).Disabled(live(func() bool { return strings.TrimSpace(s.Draft) == "" || s.Pending || s.Archived || a.SlashMenu })).OnClick(tap(a.submit))
							})
						})
					})
					// Command discovery belongs to the input panel, not the toolbar icon.
					a.menuPanel(composerBox, &a.SlashMenu, func(panel ui.Element) {
						panel.Label("命令菜单").Style(mygostyle.Width(360))
						ui.Row().Style(mygostyle.Padding(5, 8)).Children(func() {
							a.text("命令").Style(mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted))
							ui.Spacer()
							a.text("Tab 补全 · Esc 关闭").Style(mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted))
						})
						choice := ui.ButtonBase().Label("/approval  演示工具审批").Checked(true).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10, 10), mygostyle.Gap(10), mygostyle.Justify(mygostyle.Start), mygostyle.Radius(5), mygostyle.Background(mygostyle.Palette.Accent.Alpha(.1)), mygostyle.TextColor(mygostyle.Palette.Accent))
						choice.Children(func() {
							icon("shield")
							ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(4)).Children(func() {
								ui.Text("/approval").Style(mygostyle.Font("monospace"), mygostyle.FontSize(13), mygostyle.SingleLine(true))
								a.text("演示工具审批").Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.SingleLine(true))
							})
							ui.Text("Tab").Style(mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted))
						})
						choice.OnClick(tap(func() { a.completeCommand(s); a.focusComposer() }))
					}, ui.Placement{Side: ui.SideTop, Align: mygostyle.Start, Offset: 8})
					footer := derived(func() string {
						if s.Archived {
							return "会话已归档 · 在会话操作中恢复后继续"
						}
						return "Enter 发送 · Shift+Enter 换行"
					})
					ui.Row().Children(func() {
						ui.Text(footer.Get).Style(mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted))
						ui.Spacer()
						newSessionShortcut := derived(func() string {
							if label := a.shortcutLabel("新会话"); label != "" {
								return label
							}
							return "⌘ N"
						})
						a.text(live(func() string { return newSessionShortcut.Get() + " " + a.tr("新会话") })).Style(mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted))
					})
				})
			})
		})
	})
}
func (a *preview) workbench() {
	remountOn(live(func() bool { return a.Live != nil }), func() {
		if a.Live != nil {
			a.liveWorkbench()
			return
		}
		ui.Column().Style(mygostyle.Width(270), mygostyle.Background(mygostyle.Palette.Surface), mygostyle.BorderColor(mygostyle.Palette.Border), mygostyle.BorderWidth(0, 0, 0, 1)).Children(func() {
			ui.Row().Style(mygostyle.Height(52), mygostyle.Padding(0, 14), mygostyle.Align(mygostyle.Center)).Children(func() {
				a.text("工作台").Style(mygostyle.FontWeight(mygostyle.Bold), mygostyle.FontSize(13))
				ui.Spacer()
				iconButton("x", live(func() string { return a.tr("关闭工作台") })).OnClick(tap(func() { a.Workbench = false }))
			})
			ui.Column().Style(mygostyle.Padding(14), mygostyle.Gap(13)).Children(func() {
				a.text("文件 · 演示目录").Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.TextMuted))
				ui.Row().Style(mygostyle.Gap(6)).Children(func() { icon("chevron-down"); icon("folder"); ui.Text("desktop-native").Style(mygostyle.FontSize(12)) })
				for _, name := range []string{"main.go", "view.go", "state.go", "markdown.go"} {
					ui.Row().Style(mygostyle.Padding(0, 20), mygostyle.Gap(7)).Children(func() { icon("file"); ui.Text(name).Style(mygostyle.FontSize(12)) })
				}
				ui.Divider()
				a.text("此页先验证会话体验。").Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.TextMuted))
				a.text("文件编辑、终端和真实服务连接留待确认迁移后接入。").Style(mygostyle.FontSize(12), mygostyle.LineHeight(1.6), mygostyle.TextColor(mygostyle.Palette.TextMuted))
			})
		})
	})
}

func latestReply(s *session) int {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		if m := s.Messages[i]; !m.User && m.Tool == "" && m.Kind == "" {
			return i
		}
	}
	return -1
}

// messageActions keeps its space when hidden so revealing it never shifts text.
func messageActions[B ~bool | func() bool](shown B, body func()) {
	shownNow := live(func() bool { return flagOf(any(shown)) })
	ui.Row().Style(mygostyle.Gap(3), ui.LiveOpacity(live(func() float32 {
		if shownNow() {
			return 1
		}
		return 0
	}))).Children(body)
}

// conversationMessage shows one message of a session. reveal tells whether
// its actions show: the row is hovered or holds the focus.
func (a *preview) conversationMessage(s *session, i int, m *message, reveal func() bool) {
	c := ui.Current()
	latest := live(func() bool { return s.Running && i == len(s.Messages)-1 })
	// The kind of a message decides how it is shown; the pane is made anew if it changes.
	remountOn(live(func() string {
		kind := m.Kind
		if m.User {
			kind = "user"
		}
		if m.Tool != "" {
			kind = "tool"
		}
		return kind
	}), func() {
		if m.User {
			ui.Row().Children(func() {
				ui.Spacer()
				ui.Column().Style(mygostyle.MaxWidth(mygostyle.Percent(85)), mygostyle.MinWidth(0), mygostyle.Gap(6)).Children(func() {
					ui.Text(live(func() string { return m.Text })).Style(mygostyle.Padding(12, 18), mygostyle.Background(mygostyle.Palette.Accent.Alpha(.12)), mygostyle.Radius(12), mygostyle.LineHeight(1.75))
					if a.Live != nil {
						a.messageImages(m)
						messageActions(reveal, func() {
							iconButton("plus", "选择此消息整理").OnClick(tap(func() { a.collectMaterial(m.Text, "session:"+s.RemoteID+"/entry:"+m.EntryID) }))
							iconButton("copy", "复制用户消息").OnClick(tap(func() { c.WriteClipboard(m.Text); c.Toast("已复制消息") }))
							iconButton("git-branch", "编辑并创建分支").Disabled(live(func() bool { return !s.canForkMessage(m) })).Tooltip("历史消息可随时分叉；当前轮次请等待完成").OnClick(tap(func() { a.forkUserMessage(i) }))
						})
					}
				})
			})
		} else if m.Kind == "error" {
			ui.Text(live(func() string { return m.Text })).Style(mygostyle.TextColor(mygostyle.Palette.Danger), mygostyle.FontSize(13)).Role(ui.RoleStatus)
		} else if m.Kind == "thought" {
			a.nativeThought(s, i, m)
		} else if m.Kind == "broadcast" {
			ui.Column().Style(mygostyle.Gap(6), mygostyle.MinWidth(0)).Children(func() {
				ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
					icon("comment")
					ui.Text("Agent 播报").Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(mygostyle.Palette.Accent))
				})
				ui.Column().Style(mygostyle.Padding(10, 14), mygostyle.Gap(4), mygostyle.MinWidth(0), mygostyle.Background(mygostyle.Palette.Accent.Alpha(.06)), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Accent.Alpha(.25)), mygostyle.Radius(10)).Children(func() {
					a.renderSessionMarkdown(&m.Markdown, live(func() string { return m.Text }), s, "", false)
				})
				messageActions(reveal, func() {
					iconButton("copy", "复制播报").OnClick(tap(func() { c.WriteClipboard(m.Text); c.Toast("已复制播报") }))
				})
			})
		} else if m.Kind == "file" {
			// A delivered file is described by its details, which do not change.
			details := object(m.Details)
			path := str(details["path"])
			name := str(details["name"])
			if name == "" {
				name = filepath.Base(path)
			}
			sizeLabel := humanFileSize(details["size"])
			if sizeLabel != "" {
				sizeLabel = " · " + sizeLabel
			}
			caption := str(details["caption"])
			ui.Column().Style(mygostyle.Gap(6), mygostyle.MinWidth(0)).Children(func() {
				ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
					icon("file")
					ui.Text("交付文件").Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(mygostyle.Palette.Accent))
				})
				ui.Column().Style(mygostyle.Padding(10, 14), mygostyle.Gap(4), mygostyle.MinWidth(0), mygostyle.Background(mygostyle.Palette.Surface), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Accent.Alpha(.25)), mygostyle.Radius(10)).Children(func() {
					ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
						icon("file")
						ui.Column().Style(mygostyle.Gap(2), mygostyle.MinWidth(0)).Children(func() {
							ui.Text(name).Style(mygostyle.FontSize(13), mygostyle.FontWeight(500))
							meta := path + sizeLabel
							if caption != "" {
								meta += " — " + caption
							}
							ui.Text(meta).Style(mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.MaxLines(2))
						})
					})
					// Keep the existing workspace viewer on mobile.
					if phoneClient {
						return
					}
					ui.Text("文件在运行主机的工作区中").Style(mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted))
					ui.Row().Style(mygostyle.Gap(8)).Children(func() {
						if previewableDelivery(path) {
							a.action(live(func() string {
								if m.Expanded {
									return "收起预览"
								}
								return "预览文本"
							})).Disabled(live(func() bool { return a.Live == nil || a.Live.Loading["delivery-preview"] })).OnClick(tap(func() { a.previewDeliveredFile(s, m) }))
						}
						switch strings.ToLower(filepath.Ext(path)) {
						case ".txt", ".md", ".markdown", ".csv", ".json", ".pdf", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
							a.action("打开文件").Disabled(live(func() bool { return a.Live == nil || a.Live.Client == nil })).OnClick(tap(func() {
								if a.deliveryEndpoint(s, m) != "" {
									a.openResource("files")
									a.openNativeFile(path)
								}
							}))
						}
						a.action("另存到本机…").Disabled(live(func() bool { return a.Live == nil || a.Live.Loading["delivery-save"] })).OnClick(tap(func() { a.saveDeliveredFile(s, m, mygo.Dialog.Save) }))
					})
					// The preview is of the file as delivered by the run the session still shows.
					ui.Show(live(func() bool { return m.Expanded && a.Live != nil && m.deliverySource.epoch == a.Live.epoch }), func() {
						ui.ScrollView().Style(mygostyle.MaxHeight(180)).Children(func() { ui.Text(live(func() string { return m.Text })).Style(mygostyle.FontSize(12)).Selectable() })
					})
				})
				messageActions(reveal, func() {
					if phoneClient {
						iconButton("plus", "打开文件").OnClick(tap(func() { a.openResource("files"); a.openNativeFile(path) }))
					}
					iconButton("copy", "复制路径").OnClick(tap(func() { c.WriteClipboard(path); c.Toast("已复制路径") }))
				})
			})
		} else if m.Tool != "" {
			a.tool(m)
		} else {
			ui.Column().Style(mygostyle.Gap(10), mygostyle.MinWidth(0)).Children(func() {
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					ui.Text("ea·").Label("回复作者").Style(mygostyle.TextColor(mygostyle.Palette.Accent), mygostyle.FontSize(19), mygostyle.FontWeight(600))
					ui.Text(live(func() string { return a.sessionSpeakerName(s) })).Style(mygostyle.FontSize(11), mygostyle.TextColor(mygostyle.Palette.TextMuted))
				})
				ui.Show(live(func() bool { return m.Text == "" }), func() {
					a.text(live(func() string {
						if !m.WaitingSince.IsZero() {
							return fmt.Sprintf("正在生成… · 已等待 %d 秒", int(time.Since(m.WaitingSince).Seconds()))
						}
						return "正在生成…"
					})).Style(mygostyle.TextColor(mygostyle.Palette.TextMuted))
				}, func() {
					ui.Show(latest, func() {
						a.renderSessionMarkdown(&m.Markdown, live(func() string { return stewardReplyText(s, m) }), s, "", true)
					}, func() {
						if formatted, summary, isJSON := prettyJSONMessage(m.Text); isJSON {
							a.renderStructuredJSONCard(fmt.Sprintf("msg-json-%d", i), formatted, summary)
						} else {
							a.renderSessionMarkdown(&m.Markdown, live(func() string { return stewardReplyText(s, m) }), s, "", false)
						}
					})
					ui.Show(live(func() bool { return !latest() }), func() {
						// The latest reply keeps its actions visible: copying or forking the
						// answer just given is the common case.
						ui.Row().Style(mygostyle.Gap(3)).Children(func() {
							if phoneClient {
								a.speechButton(live(func() string { return m.Text }), fmt.Sprintf("朗读回复 %d", i))
							}
							messageActions(live(func() bool { return reveal() || i == latestReply(s) }), func() {
								if a.Live != nil {
									iconButton("plus", fmt.Sprintf("选择回复 %d 整理", i)).OnClick(tap(func() { a.collectMaterial(m.Text, "session:"+s.RemoteID+"/entry:"+m.EntryID) }))
									iconButton("file", fmt.Sprintf("保存回复 %d 为成果", i)).OnClick(tap(func() { a.prepareArtifact(s, m) }))
									iconButton("external-link", fmt.Sprintf("将回复 %d 接力到其他主机", i)).Tooltip("接力到其他主机或新会话").OnClick(tap(func() { a.openHandoffModal(m.Text) }))
								}
								iconButton("copy", fmt.Sprintf("复制回复 %d", i)).OnClick(tap(func() { c.WriteClipboard(m.Text); c.Toast("已复制回复") }))
								iconButton("git-branch", fmt.Sprintf("从回复 %d 创建分支", i)).Tooltip("从此回复创建分支（包含完整工具结果）；当前轮次请等待完成").Disabled(live(func() bool { return a.Live != nil && !s.canForkMessage(m) })).OnClick(tap(func() { a.fork(i) }))
							})
						})
					})
				})
			})
		}
	})
}

// selectedButton marks the chosen tab, as the tab list reads which it is now,
// and paints the choice itself, a tint of the accent.
//
// A control that paints its own selection marks it with Checked, as here, not
// with Selected. MyGo 1.0's Selected paints the accent over the element's own
// style, while before 1.0 its look was a base that the calls made after it
// replaced: Selected here made the chosen sidebar row and theme card solid
// accent. Both tell assistive technology the same and bring Tab to the chosen
// one, so Selected is for a control that wants the accent, as on the phone.
func selectedButton[B ~bool | func() bool](el ui.Element, selected B) ui.Element {
	return el.Style(mygostyle.When(live(func() bool { return flagOf(any(selected)) }), mygostyle.Background(mygostyle.Palette.Accent.Alpha(.12)), mygostyle.TextColor(mygostyle.Palette.Accent))).Checked(selected)
}
func tabButton[B ~bool | func() bool](label string, selected B) ui.Element {
	return selectedButton(flatButton("", label), selected)
}
