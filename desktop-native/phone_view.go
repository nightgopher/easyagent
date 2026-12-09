package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
)

// The phone uses one full-width destination at a time, instead of desktop panes.
func (a *preview) phoneChrome() {
	ui.Row().Style(style.Height(52), style.Padding(0, 12), style.Gap(8), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Show(live(func() bool { return a.Settings.Open }), func() {

			iconButton("arrow-left", "返回对话").OnClick(tap(a.closeSettings))
			ui.Text("设置").Style(style.FontSize(17), style.FontWeight(600))

		}, func() {

			iconButton("panel", "会话列表").OnClick(tap(func() { a.Sidebar = !a.Sidebar; a.Workbench = false }))
			label := "EasyAgent"
			if a.Sidebar {
				label = "对话"
			}
			ui.Text(label).Style(style.FontSize(17), style.FontWeight(600))

		})
		ui.Spacer()
		ui.Show(live(func() bool { return a.Live != nil }), func() {

			a.phoneStewardButton()

		})
		ui.Show(live(func() bool { return !a.Settings.Open }), func() {

			ui.Text(live(func() string { return a.connectionLabel() })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			ui.Show(live(func() bool { return !a.Sidebar }), func() {

				a.autoSpeechButton()

			})
			iconButton("settings", "设置").OnClick(tap(func() {
				a.openSettings("connections")
				if a.Settings.Open {
					a.MobileSettingsMenu = true
				}
			}))

		})
	})
}

// phoneStewardButton is present on each phone destination; it stays usable
// offline so that a tap can explain why the conversation cannot open.
func (a *preview) phoneStewardButton() {
	// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	iconButton("user", "打开管家").Style(style.Radius(22), style.Background(style.Palette.Accent.Alpha(.14)), style.TextColor(style.Palette.Accent)).Disabled(live(func() bool { return a.Live.Loading["steward"] })).OnClick(tap(a.openPhoneSteward))
}

func (a *preview) openPhoneSteward() {
	if a.Live == nil {
		return
	}
	if !a.Live.Connected {
		a.Live.Error = "主机未连接，连接恢复后即可打开管家"
		return
	}
	if a.Settings.Open {
		if a.Live.Loading["host-save"] || a.Live.Loading["business-save"] || a.PhonePair.Pending != nil {
			return
		}
		if a.settingsFormDirty() {
			a.Live.Confirm = &nativeConfirmation{"放弃未保存的修改？", "打开管家前，当前表单中未保存的修改将被放弃。", func() { a.discardSettingsForms(); a.openPhoneSteward() }}
			return
		}
		a.closeSettings()
		if a.Settings.Open {
			return
		}
	}
	a.openSteward()
}

// Phone settings focus on the device, its host connection, and run visibility.
// Host administration remains on the computer instead of duplicating its UI.
func phoneSettingsPages() []settingsPage {
	ids := []string{"connections", "appearance", "speech", "general", "usage", "workflows"}
	pages := make([]settingsPage, 0, len(ids))
	for _, id := range ids {
		if id == phoneSpeechSettingsPage.ID {
			pages = append(pages, phoneSpeechSettingsPage)
			continue
		}
		for _, page := range settingsPages {
			if page.ID == id {
				if id == "connections" {
					page.Label = "连接电脑"
					page.Description = "扫码配对、切换或管理已连接的电脑。"
				}
				pages = append(pages, page)
				break
			}
		}
	}
	return pages
}

func (a *preview) phoneSettingsMenu() {
	s := &a.Settings
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(16)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(560), style.MinWidth(0), style.Margin(0, style.AutoMargin), style.Gap(8)).Children(func() {
			ui.Text("手机设置").Style(style.FontSize(22), style.FontWeight(600))
			a.note("连接电脑，调整手机外观，查看运行情况。")
			ui.For(indexedItems(live(func() []settingsPage { return phoneSettingsPages() })), func(entry indexed[settingsPage]) int { return entry.Index }, func(entry indexed[settingsPage]) {
				_, page := entry.Index, entry.Item

				p := derived(func() settingsPage { return page })
				ui.ButtonBase().Key(p.Peek().ID).Label(live(func() string { return a.tr(p.Get().Label) })).Style(style.Width(style.Fill), style.MinHeight(52), style.Padding(10, 12), style.Gap(10), style.Justify(style.Start), style.Radius(8)).Selected(live(func() bool { return p.Get().ID == s.Tab })).OnClick(tap(func() { a.openSettings(p.Get().ID) })).Children(func() {
					icon(p.Peek().Icon)
					a.text(live(func() string { return p.Get().Label }))
					ui.Spacer()
					icon("chevron-right")
				})

			})
		})
	})
}

func (a *preview) phoneSearchInput(attrs ...style.Attr) {
	l := a.Live
	search := textInputBase(&a.Search).Placeholder("搜索会话内容…")
	search.Label("搜索会话").Style(attrs...)
	search.OnChange(tap(func() {
		if !search.Composing() {
			a.queueSessionSearch()
		}
	}))
	ui.Watch(search.Composing, func(composing, previous bool) {
		l.SessionSearch.Composing = composing
		if previous && !composing {
			a.queueSessionSearch()
		}
		if previous != composing {
			touch()
		}
	})
	search.OnSubmit(tap(func() {
		a.queueSessionSearch()
		a.searchSessionPage(0)
	}))
}

func (a *preview) phoneSessionRows() {
	items := derived(func() []*session {
		var result []*session
		for _, session := range a.Sessions {
			if session.Archived == a.Archived {
				result = append(result, session)
			}
		}
		return result
	})
	ui.For(items, func(session *session) int { return session.ID }, func(session *session) { a.sessionRow(session) })
	ui.Show(live(func() bool { return len(items.Get()) == 0 }), func() { a.note("还没有会话") })
}

// phoneSessions is the phone's home screen; opening a conversation replaces it.
func (a *preview) phoneSessions() {
	size := ui.Current().Size()
	ui.Show(func() bool { return size.Get().Width > size.Get().Height }, a.phoneLandscapeSessions, a.phonePortraitSessions)
}

func (a *preview) phonePortraitSessions() {
	l := a.Live
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(16), style.Gap(12)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			host := flatButton("laptop", live(func() string { return a.Settings.host().Name })).Label("切换运行主机").Style(style.Grow(1), style.MinWidth(0), style.Justify(style.Start)).OnClick(tap(func() { a.toggleMenu(&a.HostMenu) }))
			a.menuPanel(host, &a.HostMenu, func(panel ui.Element) {
				menuCaption("运行主机")
				for i, h := range l.Config.Hosts {
					index := i
					menuOption("laptop", live(func() string { return h.Name }), live(func() bool { return h.ID == l.Config.ActiveHost })).OnClick(tap(func() { a.HostMenu = false; a.selectLiveHost(index) }))
				}
				menuOption("settings", "管理运行主机", false).OnClick(tap(func() { a.HostMenu = false; a.openSettings("connections") }))
			})
			iconButton("refresh", "刷新会话").Disabled(live(func() bool { return !l.Connected })).OnClick(tap(func() { a.refreshLiveSessions("") }))
		})
		ui.Row().Style(style.Gap(8)).Children(func() {
			flatButton("user", "管家").Style(style.Grow(1), style.Height(44)).Disabled(live(func() bool { return !l.Connected || l.Loading["steward"] })).OnClick(tap(a.openSteward))
			flatButton("activity", "任务跟进").Style(style.Grow(1), style.Height(44)).OnClick(tap(func() { a.openWork(); a.Sidebar = false }))
		})
		a.phoneSearchInput(style.Width(style.Fill), style.Height(44), style.Padding(8, 12), style.Background(searchSurface()), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
		ui.Show(live(func() bool { return strings.TrimSpace(a.Search) != "" }), func() {

			a.sessionSearchControls()

		}, func() {

			ui.Row().Style(style.Gap(10)).Children(func() {
				flatButton("", "最近").Selected(live(func() bool { return !a.Archived })).OnClick(tap(func() { a.Archived = false }))
				flatButton("", "已归档").Selected(live(func() bool { return a.Archived })).OnClick(tap(func() { a.Archived = true }))
			})

		})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Show(live(func() bool { return !(strings.TrimSpace(a.Search) != "") }), func() {
				a.phoneSessionRows()
			}, func() {

				a.sessionSearchResults()
				return

			})
		})
		flatButton("plus", "新建会话").Style(style.Width(style.Fill), style.Height(48), style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)).Disabled(live(func() bool { return !l.Connected || l.Loading["create-session"] })).OnClick(tap(a.newSession))
	})
}

// In landscape the navigation stays beside the session list, leaving the
// vertical space for conversations rather than a full-width bottom button.
func (a *preview) phoneLandscapeSessions() {
	l := a.Live
	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		ui.Column().Style(style.Width(190), style.Padding(12), style.Gap(8), style.Background(style.Palette.Surface), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 1, 0, 0)).Children(func() {
			flatButton("plus", "新建会话").Style(style.Width(style.Fill), style.Height(48), style.Justify(style.Start), style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)).Disabled(live(func() bool { return !l.Connected || l.Loading["create-session"] })).OnClick(tap(a.newSession))
			flatButton("user", "管家").Style(style.Width(style.Fill), style.Height(44), style.Justify(style.Start)).Disabled(live(func() bool { return !l.Connected || l.Loading["steward"] })).OnClick(tap(a.openSteward))
			flatButton("activity", "任务跟进").Style(style.Width(style.Fill), style.Height(44), style.Justify(style.Start)).OnClick(tap(func() { a.openWork(); a.Sidebar = false }))
			ui.Spacer()
			host := flatButton("laptop", live(func() string { return a.Settings.host().Name })).Label("切换运行主机").Style(style.Width(style.Fill), style.Height(44), style.MinWidth(0), style.Overflow(style.Clip), style.Justify(style.Start)).OnClick(tap(func() { a.toggleMenu(&a.HostMenu) }))
			a.menuPanel(host, &a.HostMenu, func(panel ui.Element) {
				menuCaption("运行主机")
				for i, h := range l.Config.Hosts {
					index := i
					menuOption("laptop", live(func() string { return h.Name }), live(func() bool { return h.ID == l.Config.ActiveHost })).OnClick(tap(func() { a.HostMenu = false; a.selectLiveHost(index) }))
				}
				menuOption("settings", "管理运行主机", false).OnClick(tap(func() { a.HostMenu = false; a.openSettings("connections") }))
			})
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(12, 16), style.Gap(8)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				a.phoneSearchInput(style.Grow(1), style.MinWidth(0), style.Height(44), style.Padding(8, 12), style.Background(searchSurface()), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
				iconButton("refresh", "刷新会话").Disabled(live(func() bool { return !l.Connected })).OnClick(tap(func() { a.refreshLiveSessions("") }))
			})
			ui.Show(live(func() bool { return strings.TrimSpace(a.Search) != "" }), func() {

				a.sessionSearchControls()

			}, func() {

				ui.Row().Style(style.Gap(10)).Children(func() {
					flatButton("", "最近").Style(style.Height(44)).Selected(live(func() bool { return !a.Archived })).OnClick(tap(func() { a.Archived = false }))
					flatButton("", "已归档").Style(style.Height(44)).Selected(live(func() bool { return a.Archived })).OnClick(tap(func() { a.Archived = true }))
				})

			})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Show(live(func() bool { return !(strings.TrimSpace(a.Search) != "") }), func() {
					a.phoneSessionRows()
				}, func() {

					a.sessionSearchResults()
					return

				})
			})
		})
	})
}
