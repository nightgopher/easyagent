package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared desktop translations retain the existing wording (Apache-2.0).
//
//go:embed locale.json
var localeJSON []byte

//go:embed locale_preview.txt
var previewLocale string

var english = func() map[string]string {
	var m map[string]string
	_ = json.Unmarshal(localeJSON, &m)
	for _, line := range strings.Split(previewLocale, "\n") {
		if zh, en, ok := strings.Cut(line, "|"); ok {
			m[zh] = en
		}
	}
	return m
}()

func (a *preview) tr(text string) string {
	if a.Settings.Preferences.Language == "English" {
		if en := english[text]; en != "" {
			return en
		}
	}
	return text
}

// The text helpers take a string, or a function of state (live(func() string
// { ... })) for text that changes while the view is shown.
func (a *preview) text(text any) ui.Element {
	return ui.Text(live(func() string { return a.tr(textOf(text)) }))
}
func (a *preview) action(label any) ui.Element {
	return flatButton("", live(func() string { return a.tr(textOf(label)) })).Style(style.Padding(6, 10), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.TextColor(style.Palette.Text))
}
func (a *preview) primary(label any) ui.Element {
	return a.action(label).Style(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText), style.BorderWidth(0), style.BorderColor(style.Palette.Accent))
}

// danger marks a destructive action (uninstall, remove, delete) so it reads
// as one before the confirmation dialog opens.
func (a *preview) danger(label any) ui.Element {
	return a.action(label).Style(style.TextColor(style.Palette.Danger))
}
func (a *preview) note(text any) {
	ui.Show(live(func() bool { return strings.TrimSpace(a.tr(textOf(text))) != "" }), func() {
		a.text(text).Style(style.FontSize(12), style.LineHeight(1.6), style.TextColor(style.Palette.TextMuted))
	})
}

// Rows and cards provide their own spacing. Only standalone sections
// need additional space above the title.
func (a *preview) settingsTitle(text any) ui.Element {
	return a.text(text).Style(style.FontSize(14), style.FontWeight(600))
}
func (a *preview) heading(text any) ui.Element {
	return a.settingsTitle(text).Style(style.Margin(12, 0, 2, 0))
}
func (a *preview) input(label string, value *string, placeholder any, secret bool) ui.Element {
	var e ui.Element
	ui.Column().Style(style.MinWidth(0), style.Gap(6)).Children(func() {
		a.text(label).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		e = textInput(value).Placeholder(live(func() string { return a.tr(textOf(placeholder)) })).Password(secret).Key(label).Label(live(func() string { return a.tr(label) })).Style(style.FontSize(13), style.Padding(11, 13), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	})
	return e
}
func (a *preview) multiline(label string, value *string, min, max int) {
	ui.Column().Style(style.MinWidth(0), style.Gap(6)).Children(func() {
		a.text(label).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		textArea(value).Lines(min, max).Key(label).Label(live(func() string { return a.tr(label) })).Style(style.Font("monospace"), style.FontSize(12), style.Padding(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	})
}
func (a *preview) dropdown(label string, value *string, choices []string) ui.Element {
	var e ui.Element
	ui.Column().Style(style.MinWidth(0), style.Gap(6)).Children(func() {
		a.text(label).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		e = a.selectControl(label, value, choices).Style(style.Height(42))
	})
	return e
}
func (a *preview) selectControl(label string, value *string, choices []string) ui.Element {
	return a.selectControlWithText(label, value, choices, a.text)
}
func (a *preview) selectControlWithText(label string, value *string, choices []string, text func(any) ui.Element) ui.Element {
	c := ui.Current()
	sig := mirror(value)
	sel := ui.SelectBase(sig)
	sel.Trigger.OnChange(func() { *value = sig.Peek(); touch() }).Label(live(func() string { return a.tr(label) })).Style(style.Gap(8), style.Padding(6, 8), style.Radius(6), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.FontSize(12), style.TextColor(style.Palette.Text)).Children(func() {
		// The trigger shows the field's choice, which code may assign as well as the user.
		ui.DynamicOn(live(func() string { return *value }), func(choice string) { text(choice).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)) })
		icon("chevron-down")
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(style.Padding(4), style.Gap(2), style.Radius(6), style.MinWidth(live(func() float64 { return max(180, float64(sel.Trigger.Bounds().W)) })), style.MaxWidth(480), style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Margin(4, 0, 0, 0))
		size := c.Size()
		// SelectBase reveals keyboard highlights once; keep wheel scrolling independent.
		var pointer ui.Point
		var pointerKnown bool
		ui.ScrollView().Label(live(func() string { return a.tr(label) + "选项列表" })).Style(style.MaxHeight(live(func() float64 { return min(260, float64(size.Get().Height-24)) })), style.NoShrink(true), style.Gap(2)).Children(func() {
			for _, choice := range choices {
				item := withoutRing(sel.Item(choice))
				// Replace SelectBase's hover handler: scrolling can put an item
				// under a stationary pointer and steal the keyboard focus. Pointer
				// tracking also runs for modifier changes, so compare coordinates.
				// The pointer gives an item the focus without the ring, as the
				// menus of MyGo do.
				item.OnHover(func(bool) {}).OnPointerMove(func(x, y float32) {
					bounds := item.Bounds()
					at := ui.Point{X: bounds.X + x, Y: bounds.Y + y}
					if pointerKnown && pointer == at {
						return
					}
					pointer, pointerKnown = at, true
					focus(item, ui.FocusOptions{PreventScroll: true})
				}).Label(live(func() string { return a.tr(choice) })).Style(style.Justify(style.Start), style.Padding(7, 8), style.Gap(8), style.Radius(4), style.FontSize(12), style.TextColor(style.Palette.Text), style.Focused(style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent))).Children(func() {
					text(choice).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					ui.Show(live(func() bool { return *value == choice }), func() { icon("check") })
				})
			}
		})
	})
	return sel.Trigger
}

// preferenceRow is a setting under label, explained by detail, with its
// control to the right; label and detail may be functions of state.
func (a *preview) preferenceRow(label, detail any, control func()) ui.Element {
	return ui.Row().Label(live(func() string { return "设置项：" + textOf(label) })).Style(style.Gap(12), style.Wrap(true), style.Align(style.Center), style.Padding(10, 0), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Column().Style(style.Basis(220), style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() { a.text(label).Style(style.FontSize(13), style.FontWeight(500)); a.note(detail) })
		control()
	})
}

// cliInstall is what the command line's target holds: its status, and
// whether it could be read at all.
type cliInstall struct {
	status cliInstallStatus
	detail string
	ok     bool
}

// commandLineRow 渲染「命令行」设置行：把应用内嵌的 CLI 安装到 ~/.easyagent/bin
// （VS Code「Install 'code' command」模式），终端即可使用 easyagent 命令。
func (a *preview) commandLineRow() {
	c := ui.Current()
	exe, err := os.Executable()
	if err != nil {
		return
	}
	corePath, err := coreBinaryAt(exe)
	if err != nil {
		return // 无内嵌核心（如经 PATH 部署的形态），无可安装
	}
	target, err := cliInstallTarget()
	if err != nil {
		return
	}
	readInstall := func() cliInstall {
		status, _, err := inspectCLIInstall(corePath)
		return cliInstall{status: status, detail: cliManagementDetail(status, target, cachedCLIBuildVersion(target)), ok: err == nil}
	}
	install := ui.NewSignal(readInstall())
	refresh := func() { install.Set(readInstall()) }
	detail := func() string { return install.Get().detail }
	of := func(status cliInstallStatus) func() bool {
		return live(func() bool { current := install.Get(); return current.ok && current.status == status })
	}
	ui.Show(of(cliNotInstalled), func() {
		a.preferenceRow("命令行", detail, func() {
			a.action("安装命令行").OnClick(tap(func() {
				installed, rcPath, err := installCLI(corePath)
				refresh()
				if err != nil {
					c.Toast("安装失败：" + err.Error())
					return
				}
				if installed == cliInstallConflict {
					c.Toast("检测到独立的 easyagent 命令，未改动")
					return
				}
				if installed == cliInstalledHere {
					c.Toast("命令行已安装")
					return
				}
				if rcPath != "" {
					c.Toast("已安装命令行；PATH 已写入 " + rcPath + "，重启终端生效")
					return
				}
				c.Toast("已安装命令行，终端可直接使用 easyagent")
			}))
		})
	})
	ui.Show(of(cliInstalledHere), func() {
		a.preferenceRow("命令行", detail, func() {
			a.action("卸载命令行").OnClick(tap(func() {
				removed, message, err := uninstallCLI(corePath)
				refresh()
				if err != nil {
					c.Toast("卸载失败：" + err.Error())
					return
				}
				if !removed {
					c.Toast(message)
					return
				}
				c.Toast("已卸载命令行")
			}))
		})
	})
	ui.Show(of(cliInstallConflict), func() {
		a.preferenceRow("命令行", detail, func() {})
	})
}

// dirtySuffix marks form headings on pages with uncommitted edits; the save
// and discard controls beside them make the state actionable.
func (a *preview) dirtySuffix() string {
	if a.Live != nil && a.settingsFormDirty() {
		return " · 未保存"
	}
	return ""
}

// The first page of each section is its landing page. Search always links
// straight to the matching page, including the capability hub.
type settingsNavEntry struct {
	Page            settingsPage
	Section, Nested bool
}

func (e settingsNavEntry) key() string {
	if e.Section {
		return "group:" + e.Page.Group
	}
	if e.Nested {
		return "child:" + e.Page.ID
	}
	return "page:" + e.Page.ID
}

func settingsNav(search, activeGroup string) []settingsNavEntry {
	var entries []settingsNavEntry
	var previous string
	for _, p := range settingsPages {
		if strings.TrimSpace(search) != "" {
			if settingsPageMatches(p, search) {
				entries = append(entries, settingsNavEntry{Page: p})
			}
			continue
		}
		if p.Group == workspaceSearchGroup {
			continue
		}
		if p.Group != previous {
			entries = append(entries, settingsNavEntry{Page: p, Section: true})
			previous = p.Group
		}
		if p.Group == activeGroup && p.Group != p.Label {
			entries = append(entries, settingsNavEntry{Page: p, Nested: true})
		}
	}
	return entries
}

func (a *preview) settingsView() {
	s := &a.Settings
	c := ui.Current()
	size := c.Size()
	ui.Watch(live(func() uint64 { return s.NoticeVersion }), func(next, prev uint64) {
		if next != prev && s.Notice != "" && s.Error == "" && len([]rune(s.Notice)) <= 35 {
			c.Toast(s.Notice)
		}
	})
	page := derived(func() settingsPage {
		p := s.page()
		if phoneClient && p.ID == "connections" {
			p.Label = "连接电脑"
			p.Description = "扫码配对、切换或管理已连接的电脑。"
		}
		return p
	})
	compactNav := live(func() bool { return size.Get().Height < 740 })
	nav := derived(func() []settingsNavEntry { return settingsNav(s.Search, page.Get().Group) })
	ui.Show(live(func() bool { return !(phoneClient && a.MobileSettingsMenu) }), func() {
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			if !phoneClient {
				ui.Show(live(func() bool { return !s.CapabilityHub }), func() {
					ui.Column().Style(style.Width(240), style.Gap(8), style.Background(style.Palette.Surface), style.BorderColor(style.Palette.Border), style.Padding(16, 12, 14, 12), style.BorderWidth(0, 1, 0, 0)).Children(func() {
						flatButton("arrow-left", live(func() string { return a.tr("返回工作区") })).Style(style.NoShrink(true), style.Justify(style.Start), style.Padding(6, 10), style.Height(32), style.TextColor(style.Palette.Text)).OnClick(tap(a.closeSettings))
						textInput(&s.Search).Placeholder(live(func() string { return a.tr("搜索设置…") })).Style(style.NoShrink(true), style.FontSize(12), style.Padding(7, 9), style.Background(searchSurface()), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Label(live(func() string { return a.tr("搜索设置") }))
						ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 0, 14, 0)).Children(func() {
							ui.For(nav, settingsNavEntry.key, func(entry settingsNavEntry) {
								p := entry.Page
								label := p.Label
								if entry.Section {
									label = p.Group
								}
								selected := live(func() bool {
									if entry.Section {
										return page.Get().Group == p.Group
									}
									return s.Tab == p.ID || capabilityPage(s.Tab) == "connectors" && p.ID == "connectors"
								})
								ui.ButtonBase().Key(entry.key()).Label(live(func() string { return a.tr(label) })).Style(style.Height(36), style.When(compactNav, style.Height(32)),
									style.Justify(style.Start), style.Gap(9), style.Padding(6, 10), style.Radius(6),
									style.TextColor(style.Palette.TextMuted), style.FontSize(14),
									style.When(entry.Nested, style.Margin(0, 0, 0, 24), style.FontSize(13)),
									style.When(selected, style.TextColor(style.Palette.Accent)),
									style.When(func() bool { return !entry.Nested && selected() }, style.Background(style.Palette.Accent.Alpha(.12))),
									style.When(func() bool { return !selected() }, style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text))),
								).Checked(selected).OnClick(tap(func() {
									target := settingsNavTarget(p.ID, s.Search)
									if s.Tab != target {
										a.openSettings(target)
									}
								})).Children(func() {
									if !entry.Nested {
										icon(p.Icon)
									}
									a.text(label).Style(style.SingleLine(true))
									if entry.Section && p.Label != p.Group {
										ui.Spacer()
										ui.Show(selected, func() { icon("chevron-down") }, func() { icon("chevron-right") })
									}
								})
							})
							ui.Show(live(func() bool { return len(nav.Get()) == 0 }), func() { a.note("没有匹配的设置分区。") })
						})

					})
				})
			}
			padding := float32(32)
			if phoneClient {
				padding = 16
			}
			// A page is made anew as the tab changes, as one keyed by the tab
			// was, from the top; its heading takes the focus.
			remountOn(live(func() string { return s.Tab }), func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
					ui.Show(live(func() bool { return s.CapabilityHub }), a.capabilityNavigation)
					ui.ScrollView().Key(s.Tab).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Padding(24, padding, 40, padding)).Children(func() {

						if phoneClient {
							if s.Tab == "feishu" {
								flatButton("arrow-left", "返回连接器").OnClick(tap(func() { a.openSettings("connectors") }))
							}
							flatButton("arrow-left", "设置目录").OnClick(tap(func() { a.MobileSettingsMenu = true }))
						}
						ui.Column().Style(style.Width(style.Fill), style.MaxWidth(live(func() float64 {
							if phoneClient && size.Get().Width > size.Get().Height {
								return 560
							}
							return 780
						})), style.MinWidth(0), style.Margin(0, style.AutoMargin), style.Gap(12)).Children(func() {
							ui.Column().Style(style.Gap(6), style.Margin(0, 0, 12, 0)).Children(func() {
								ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
									if s.Tab == "feishu" && !phoneClient {
										flatButton("arrow-left", "返回连接器").OnClick(tap(func() { a.openSettings("connectors") }))
									}
									autoFocus(a.text(live(func() string { return page.Get().Label })).Ref(&s.Heading).Focusable().Role(ui.RoleHeading)).Style(style.FontSize(22), style.FontWeight(600))
									if page.Peek().Effect != "" {
										ui.Text(live(func() string { return page.Get().Effect })).Style(style.FontSize(10), style.Padding(2, 7), style.Radius(8), style.Background(style.Palette.Accent.Alpha(.1)), style.TextColor(style.Palette.Accent)).Label("生效时机")
									}
									ui.Spacer()
									if a.Live != nil {
										ui.Show(live(func() bool { return a.settingProgress() != "" }), func() { ui.Spinner(); a.note(live(a.settingProgress)) })
										switch s.Tab {
										case "usage", "experiments", "remote-access", "workflows", "feishu", "skillMarket":
											a.action("刷新").OnClick(tap(a.loadSettingsPage))
										}
									}
									if (s.Tab == "steward" || s.Tab == "connectors") && a.Live != nil {
										a.note(live(func() string {
											if a.Live.Loading["policy-write"] {
												return "正在保存…"
											}
											return s.Notice
										}))
									}
									ui.Show(live(func() bool { return a.canResetPageDefaults(page.Get().ID) }), func() {
										a.action("恢复默认").OnClick(tap(func() { a.resetPageDefaults(page.Get().ID) }))
									})
								})
								a.note(live(func() string { return page.Get().Description }))
								switch page.Peek().ID {
								case "steward", "agents", "teams", "memory-knowledge", "models", "permissions", "connections", "mcp", "connectors", "feishu", "capabilities", "hooks", "workflows":
									// The page configures the host it names.
									ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Padding(6, 0), style.TextColor(style.Palette.TextMuted)).Children(func() {
										ui.Show(live(func() bool { return s.host().Local }), func() { icon("laptop") }, func() { icon("globe") })
										ui.Text(live(func() string { return s.host().Name })).Style(style.FontSize(12))
										ui.Show(live(func() bool { return a.Live == nil }), func() {
											a.text("演示环境").Style(style.FontSize(12))
										}, func() {
											ui.Text(live(func() string { return a.connectionLabel() })).Style(style.FontSize(12))
										})
									})
								}
								ui.Show(live(func() bool { return a.Live == nil }), func() {
									a.text("语言与外观保存在此设备；连接与能力设置仅为演示。").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
								}, func() {
									switch id := page.Peek().ID; {
									case id == "web-ai" || id == "steward" || id == "shortcuts" || id == "feishu" || id == "usage":
									case id == "general" || id == "appearance":
										a.note("语言与外观保存在此设备，修改后立即保存。")
									case id == "models" && !phoneClient:
										ui.Show(live(func() bool { return !a.shouldShowModelOnboarding() }), func() {
											a.note("对话、识别和向量模型属于运行主机；朗读由当前设备提供。各项生效方式以对应说明为准。")
										})
									case id == "permissions":
										a.note("权限配置应用于当前主机，选择后自动保存。")
									case id != "connectors" && id != "capabilities" && id != "mcp" && id != "remote-access" && id != "workflows" && !(phoneClient && id == "connections"):
										a.note("配置应用于当前主机；编辑后请保存。")
									}
								})
							})
							if s.Tab == "connectors" || s.Tab == "mcp" || s.Tab == "web-ai" {
								a.connectorNavigation()
							}
							ui.Show(live(func() bool { return a.Live != nil }), func() {
								a.liveSettingsPage()
							}, func() {
								switch page.Peek().ID {
								case "workflows":
									a.note("连接运行主机后可查看动态工作流。")
								case "hooks":
									a.note("连接运行主机后可配置工具执行 hooks。")
								case "remote-access":
									a.note("连接此 Mac 的本地核心后，可生成手机配对二维码并管理设备。")
								case "agents":
									a.businessSettings()
								case "teams":
									a.teamSettings()
								case "memory-knowledge":
									a.memoryKnowledgeSettings()
								case "shortcuts":
									a.shortcutSettings()
								case "steward":
									a.stewardSettings()
								case "general":
									a.generalSettings()
								case "appearance":
									a.appearanceSettings()
								case "speech":
									a.speechSettings()
								case "models":
									a.modelSettings()
								case "usage":
									a.usageSettings()
								case "experiments":
									a.experimentSettings()
								case "connections":
									a.connectionSettings()
								case "mcp":
									a.mcpSettings()
								case "capabilities":
									a.capabilitySettings()
								case "skillMarket":
									a.skillSettings()
								case "connectors":
									a.connectorSettings()
								case "external-agents":
									a.externalAgentsSettings()
								case "feishu":
									a.feishuSettings()
								}
							})
							ui.Show(live(func() bool { return s.Error != "" }), func() {
								a.failureDetails("settings", func() string { return s.Error })
							})
							ui.Show(live(func() bool { return s.Notice != "" && (a.Live == nil || s.Tab != "steward" && s.Tab != "connectors") }), func() {
								a.text(live(func() string { return s.Notice })).Style(style.FontSize(12), style.TextColor(style.Palette.Accent)).Role(ui.RoleStatus)
							})
						})
					})
					if s.Tab == "models" && a.Live != nil {
						ui.Show(live(func() bool {
							return (s.ModelTab == "" || s.ModelTab == "chat") && s.host().Local && !s.ModelShowChatGPT && !a.shouldShowModelOnboarding()
						}), a.modelActionBar)
					}
				})
			})
		})
		// A dialog dismissed, as by a press outside, is a request withdrawn.
		ui.DialogFor(modalFor(&s.Confirm, func() bool { return a.Live == nil }), func(value *nativeConfirmation, panel ui.Element) {
			a.text(live(func() string { return value.Title })).Style(style.FontSize(14), style.FontWeight(600))
			a.text(live(func() string { return value.Description })).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			ui.Row().Style(style.Gap(10), style.Margin(12, 0, 0, 0)).Children(func() {
				a.action("取消").OnClick(tap(func() { s.Confirm = nil }))
				a.primary("确认").OnClick(tap(func() {
					action := value.Action
					s.Confirm = nil
					if action != nil {
						action()
					}
				}))
			})
		})
	}, func() {
		a.phoneSettingsMenu()
	})
}

// The *Settings functions below (generalSettings through feishuSettings) render
// the demo pages used by tests and the unconnected preview only; the connected
// app always takes the live* implementations in live_settings.go and
// live_services.go. Their wording and behaviour are fixtures, not a spec —
// change the live page first and only mirror a fixture when a test needs it.
func (a *preview) settingsCard(key string, body func()) {
	// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key(key).Style(style.Padding(14, 16), style.Gap(8), style.Margin(4, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(body)
}
func (a *preview) generalSettings() {
	c := ui.Current()
	s := &a.Settings
	// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Label("常规设置").Style(style.Padding(0, 16), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(10)).Children(func() {
		a.preferenceRow("界面语言", "选择应用的显示语言；默认中文。", func() {
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			a.selectControl("界面语言", &s.Preferences.Language, []string{"中文", "English"}).Style(style.Width(180)).Label(live(func() string { return a.tr("语言选择") })).OnChange(tap(func() {
				saved := s.savePreferences()
				a.syncNativeLocale()
				if saved {
					c.Toast(a.tr("已保存"))
				}
			}))
			a.action("恢复默认语言").Disabled(live(func() bool { return s.Preferences.Language == "中文" })).OnClick(tap(func() {
				s.Preferences.Language = "中文"
				saved := s.savePreferences()
				a.syncNativeLocale()
				if saved {
					c.Toast(a.tr("已保存"))
				}
			}))
		})
		version := "EasyAgent " + nativeAppVersion()
		if phoneClient {
			a.preferenceRow("应用版本", version, func() {})
			return
		}
		a.preferenceRow("桌面版本", version, func() {
			a.action("检查更新").Disabled(live(func() bool { return !a.UpdaterReady })).OnClick(tap(updater.CheckForUpdates))
		})
		if runtime.GOOS != "windows" {
			a.commandLineRow()
		}
	})
	if phoneClient {
		return
	}
	ui.Show(live(func() bool { return a.UpdaterReady }), func() {

		a.settingsCard("general-updates-card", func() {
			a.settingsTitle("自动更新与代理")
			checks := updater.AutomaticChecks()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			checkbox(&checks, "自动检查更新").OnChange(tap(func() {
				updater.SetAutomaticChecks(checks)
			}))
			downloads := updater.AutomaticDownloads()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			checkbox(&downloads, "自动下载并安装更新，下次启动生效").OnChange(tap(func() {
				updater.SetAutomaticDownloads(downloads)
			}))
			a.preferenceRow("更新代理", "更新检查与安装包下载使用的网络代理；默认跟随系统。", func() {
				mode := s.Preferences.UpdateProxyMode
				if mode == "" {
					mode = updateProxyDefault
				}
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				a.selectControl("更新代理", &mode, []string{updateProxySystem, updateProxyDirect, updateProxyCustom}).Style(style.Width(160)).Label(live(func() string { return a.tr("更新代理") })).OnChange(tap(func() {
					s.Preferences.UpdateProxyMode = mode
					if saved := s.savePreferences(); saved {
						a.applyUpdateProxy()
						c.Toast(a.tr("已保存"))
					}
				}))
			})
			ui.Show(live(func() bool { return s.Preferences.UpdateProxyMode == updateProxyCustom }), func() {
				a.preferenceRow("代理地址", "支持 http、https、socks5；例如 http://127.0.0.1:7890。", func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						textInput(&s.Preferences.UpdateProxyURL).Placeholder(live(func() string { return a.tr("例如 http://127.0.0.1:7890") })).Key("更新代理地址").Label(live(func() string { return a.tr("代理地址") })).Style(style.FontSize(13), style.Padding(11, 13), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Width(280))
						a.action("应用").OnClick(tap(func() {
							if _, err := updaterTransport(updateProxyCustom, s.Preferences.UpdateProxyURL); err != nil {
								c.Toast(a.tr("代理地址无效"))
								return
							}
							if saved := s.savePreferences(); saved {
								a.applyUpdateProxy()
								c.Toast(a.tr("已保存"))
							}
						}))
					})
				})
			})
			if last := updater.LastCheck(); !last.IsZero() {
				a.note("上次成功检查：" + last.Local().Format("2006-01-02 15:04"))
			}
			a.note("仅安装经过签名验证的原生更新包；运行中的任务或未保存文件会阻止重启。")
		})

	}, func() {

		a.note("仅安装经过签名验证的原生更新包；运行中的任务或未保存文件会阻止重启。")

	})
	if phoneClient {
		a.shortcutSettings()
	} else {
		flatButton("arrow-right", live(func() string { return a.tr("自定义快捷键") })).OnClick(tap(func() { a.openSettings("shortcuts") }))
	}
}
func (a *preview) shortcutSettings() {
	s := &a.Settings
	a.heading("常用快捷键")
	a.note("点击条目即可按下键盘自定义按键组合；冲突时自动提示。")
	// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(10)).Children(func() {
		ui.For(indexedItems(live(func() []nativeShortcut { return nativeShortcuts })), func(entry indexed[nativeShortcut]) int { return entry.Index }, func(entry indexed[nativeShortcut]) {
			_, sc := entry.Index, entry.Item

			shortcut := derived(func() nativeShortcut { return sc })
			ui.Row().Key(shortcut.Peek().ID).Style(style.Padding(10, 16), style.BorderColor(style.Palette.Border), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					a.text(live(func() string { return shortcut.Get().Label })).Style(style.FontSize(12))
					ui.Show(live(func() bool { return s.CapturingShortcutID == shortcut.Get().ID && s.ShortcutConflict != "" }), func() {

						ui.Text(live(func() string { return s.ShortcutConflict })).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))

					})
				})
				ui.Spacer()
				ui.Show(live(func() bool { return s.CapturingShortcutID == shortcut.Get().ID }), func() {

					// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("按下新按键… (Esc 取消)").Style(style.FontSize(11), style.TextColor(style.Palette.Accent), style.Padding(3, 7), style.Radius(4), style.Background(style.Palette.Accent.Alpha(.1)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent))
					a.action("取消").OnClick(tap(func() {
						s.CapturingShortcutID = ""
						s.ShortcutConflict = ""
					}))

				}, func() {

					ui.ButtonBase().Label(live(func() string { return "改键：" + shortcut.Get().Label })).Style(style.Padding(3, 7), style.Radius(4), style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).OnClick(tap(func() {
						s.CapturingShortcutID = shortcut.Get().ID
						s.ShortcutConflict = ""
					})).Children(func() {
						ui.Text(live(func() string { return shortcut.Get().Keys })).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.Text))
					})
					if shortcut.Peek().Keys != shortcut.Peek().DefaultKeys {
						a.action("重置").OnClick(tap(func() {
							a.resetSingleShortcut(shortcut.Get().ID)
						}))
					}

				})
			})

		})
	})
	ui.Show(live(func() bool { return a.Live == nil }), func() {

		a.note("文件工作台仅展示演示目录，代码审查尚未接入。")

	})
}

// themeOptions are the color themes the appearance page offers.
var themeOptions = []struct{ id, label, detail string }{
	{"dark", "青夜", "深青背景 · 柔和浅青"},
	{"light", "浅色", "明亮表面 · 清晰文字"},
	{"system", "跟随系统", "随系统外观自动切换"},
}

func (a *preview) appearanceSettings() {
	c := ui.Current()
	s := &a.Settings
	a.settingsCard("appearance-theme-card", func() {
		a.settingsTitle("配色主题")
		a.note("立即应用到当前界面，选择保留在此设备；默认「青夜」。")
		ui.Row().Style(style.Align(style.Stretch), style.Gap(12)).Children(func() {
			for _, option := range themeOptions {
				selected := derived(func() bool { return s.Preferences.Theme == option.id })
				ui.ButtonBase().Key(option.id).Label(live(func() string { return a.tr(option.label) })).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start), style.TextColor(style.Palette.Text), style.Padding(10, 12), style.Gap(10), style.Radius(10), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.When(selected, style.BorderColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.08)))).Checked(selected).OnClick(tap(func() {
					s.Preferences.Theme = option.id
					if s.savePreferences() {
						c.Toast(a.tr("已保存"))
					}
				})).Children(func() {
					dark := option.id != "light"
					previewBg := live(func() style.Color {
						mono := normalizeAccent(s.Preferences.Accent) == "mono"
						if dark {
							if mono {
								return style.Hex("#0e1014")
							}
							return bg
						}
						if mono {
							return style.Hex("#fafafa")
						}
						return style.Hex("#f8fbfa")
					})
					previewSide := live(func() style.Color {
						mono := normalizeAccent(s.Preferences.Accent) == "mono"
						if dark {
							if mono {
								return style.Hex("#14171c")
							}
							return elevated
						}
						if mono {
							return style.Hex("#f2f3f5")
						}
						return style.Hex("#eef5f2")
					})
					previewAccent := live(func() style.Color {
						mono := normalizeAccent(s.Preferences.Accent) == "mono"
						if dark {
							if mono {
								return style.Hex("#e4eaf2")
							}
							return accent
						}
						if mono {
							return style.Hex("#1f242d")
						}
						return style.Hex("#087f78")
					})
					previewLightHalf := live(func() style.Color {
						if normalizeAccent(s.Preferences.Accent) == "mono" {
							return style.Hex("#fafafa")
						}
						return style.Hex("#f8fbfa")
					})
					ui.Row().Style(style.Width(style.Fill), style.Height(64), style.Radius(6), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(previewBg), style.Align(style.Stretch)).Children(func() {
						if option.id == "system" {
							ui.Box().Style(style.Position(style.Absolute), style.ZIndex(1), style.Right(0), style.Top(0), style.Bottom(0), style.Width(style.Percent(50)), style.Background(previewLightHalf))
						}
						ui.Box().Style(style.Width(style.Percent(28)), style.Background(previewSide))
						ui.Column().Style(style.Grow(1), style.Padding(12, 10), style.Gap(8)).Children(func() {
							ui.Box().Style(style.Height(4), style.Width(style.Percent(78)), style.Radius(2), style.Background(muted))
							ui.Box().Style(style.Height(4), style.Width(style.Percent(50)), style.Radius(2), style.Background(previewAccent))
						})
					})
					ui.Row().Children(func() {
						a.text(option.label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text))
						ui.Spacer()
						ui.Show(selected, func() {
							ui.Icon(icons["circle-check"]).Style(style.FontSize(17), style.TextColor(style.Palette.Accent))
						})
					})
					a.text(option.detail).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				})
			}
		})
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
			a.text("主题色系").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			for _, option := range []struct {
				id, label string
				swatch    style.Color
			}{
				{"", "青绿", accent},
				{"mono", "月白", style.Hex("#e4eaf2")},
			} {
				opt := option
				selected := derived(func() bool { return normalizeAccent(s.Preferences.Accent) == opt.id })
				ui.ButtonBase().Key("accent/"+opt.id).Label(live(func() string { return a.tr(opt.label) })).Style(style.Gap(7), style.Padding(5, 10), style.Radius(6), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.When(selected, style.BorderColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.12)))).Checked(selected).OnClick(tap(func() {
					s.Preferences.Accent = opt.id
					if s.savePreferences() {
						c.Toast(a.tr("已保存"))
					}
				})).Children(func() {
					ui.Box().Style(style.Width(10), style.Height(10), style.Radius(5), style.Background(opt.swatch))
					a.text(opt.label).Style(style.FontSize(12), style.TextColor(style.Palette.Text))
				})
			}
			ui.Spacer()
			a.action("恢复默认主题").Disabled(live(func() bool { return s.Preferences.Theme == "dark" && normalizeAccent(s.Preferences.Accent) == "" })).OnClick(tap(func() {
				s.Preferences.Theme = "dark"
				s.Preferences.Accent = ""
				if s.savePreferences() {
					c.Toast(a.tr("已保存"))
				}
			}))
		})
	})
	a.wallpaperSettings()
}
func (a *preview) modelSettings() {
	s := &a.Settings
	ui.Row().Style(style.Align(style.Center)).Children(func() {
		a.settingsTitle(SettingCopyGlobalModelConfig)
		ui.Spacer()
		a.action(SettingCopyRefreshModels).OnClick(tap(func() { s.message("示例模型目录已刷新。") }))
	})
	ui.Text(live(func() string { return s.host().Name + " · " + a.tr("当前模型") + "：" + a.current().Model })).Style(style.FontSize(13))
	ui.Show(live(func() bool { return s.host().Local }), func() {
		a.heading(SettingCopyLocalSource)
		ui.RadioGroup(func() {
			ui.Row().Style(style.Gap(24), style.Wrap(true)).Children(func() {
				for _, mode := range []string{SettingCopyCmdlineMode, SettingCopyDesktopMode} {
					radio(&s.Mode, mode, a.tr(mode)).OnChange(tap(func() {
						s.Checked = false
						s.Error = ""
					}))
				}
			})
		})
		ui.Show(live(func() bool { return s.Mode == SettingCopyCmdlineMode }), func() {
			a.note(SettingCopyCmdlineNote)
		}, func() {
			a.dropdown("模型服务", &s.Provider, []string{"OpenAI 兼容服务 / 网关", "Anthropic", SettingCopyZhipuProvider}).OnChange(tap(func() {
				s.APIKey = ""
				s.Checked = false
			}))
			a.input("服务地址", &s.BaseURL, live(func() string {
				switch s.Provider {
				case "Anthropic":
					return "https://api.anthropic.com"
				case SettingCopyZhipuProvider:
					return SettingCopyZhipuBaseURL
				}
				return "http://localhost:4001"
			}), false).OnChange(tap(func() {
				s.Checked = false
				s.Notice = ""
				s.Error = ""
			}))
			a.input("默认模型", &s.Model, "填写服务中的模型 ID", false).OnChange(tap(func() {
				s.Checked = false
				s.Notice = ""
			}))
			a.input("API Key", &s.APIKey, "演示输入（不保存）", true).OnChange(tap(func() {
				s.Checked = false
				s.Notice = ""
			}))
			a.note("此预览不会请求模型服务，密钥只在当前页面内存中暂存。")
		})
		missingHint := derived(func() string { return modelIncompleteHint(s.Mode, s.BaseURL, s.Model, true) })
		running := derived(func() bool {
			for _, session := range a.Sessions {
				if session.Running {
					return true
				}
			}
			return false
		})
		ui.Row().Style(style.Gap(12), style.Wrap(true)).Children(func() {
			a.action("检测连接").Disabled(live(func() bool { return missingHint.Get() != "" })).OnClick(tap(s.checkModel))
			a.primary("应用并重新连接").Disabled(live(func() bool { return missingHint.Get() != "" || running.Get() })).OnClick(tap(func() {
				s.checkModel()
				if !s.Checked {
					return
				}
				s.HasKey = s.APIKey != "" || s.HasKey
				s.APIKey = ""
				if s.Mode == "在桌面客户端配置" {
					a.current().Model = strings.TrimSpace(s.Model)
				}
				s.message("演示模型配置已应用，未重启或连接真实 Agent。")
			}))
		})
		a.note(live(func() string { return missingHint.Get() }))
		ui.Show(live(func() bool { return s.Checked }), func() {
			a.note("示例模型目录 · 不代表真实推理验证")
			ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
				for _, name := range []string{"coding", "glm-5.3-flash", "deepseek-flash"} {
					a.action(name).Disabled(live(func() bool { return s.Mode != "在桌面客户端配置" })).OnClick(tap(func() { s.Model = name }))
				}
			})
		})
	}, func() {
		a.heading("模型配置属于服务主机")
		a.note(SettingCopyRemoteModelNote)
		a.action("选择运行主机").OnClick(tap(func() { a.openSettings("connections") }))
	})
}
func (a *preview) connectionSettings() {
	s := &a.Settings
	a.heading("运行主机")
	a.note("文件路径、工具和 MCP 均属于所选服务主机。")
	ui.Column().Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8), style.Background(style.Palette.Surface)).Children(func() {
		ui.For(indexedItems(live(func() []demoHost { return s.Hosts })), func(entry indexed[demoHost]) int { return entry.Index }, func(entry indexed[demoHost]) {
			index, h := entry.Index, entry.Item
			ui.ButtonBase().Key(h.ID).Label(live(func() string { return "连接：" + h.Name })).Style(style.Justify(style.Start), style.Padding(12, 16), style.Gap(16), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0), style.When(live(func() bool { return index == s.Host }), style.Background(style.Palette.Accent.Alpha(.1)))).OnClick(tap(func() { s.selectHost(index) })).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					ui.Text(h.Name).Style(style.FontSize(13))
					detail := h.URL
					if h.Local {
						detail = a.tr("应用管理的本地 Agent")
					}
					ui.Text(detail).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxLines(1))
				})
				a.text(live(func() string {
					if index == s.Host {
						return "当前连接"
					}
					return "连接"
				})).Style(style.FontSize(12), style.TextColor(style.Palette.Accent))
				icon("arrow-right")
			})
		})
	})
	a.heading("远程连接配置")
	choices := derived(func() []string {
		choices := []string{}
		for _, h := range s.Hosts {
			if !h.Local {
				choices = append(choices, h.Name)
			}
		}
		return append(choices, "新增连接")
	})
	// The select is made anew as its choices change, as it offers them as
	// they are when it is made.
	remountOn(live(func() string { return strings.Join(choices.Get(), "\x00") }), func() {
		a.dropdown("选择配置", &s.EditHost, choices.Peek()).OnChange(tap(func() {
			s.HostToken = ""
			if s.EditHost == "新增连接" {
				s.HostName = ""
				s.HostURL = ""
				return
			}
			for _, h := range s.Hosts {
				if h.Name == s.EditHost {
					s.HostName = h.Name
					s.HostURL = h.URL
				}
			}
		}))
	})
	a.input("名称", &s.HostName, "连接名称", false)
	a.input("Agent 服务地址", &s.HostURL, "http://192.0.2.10:8080", false)
	a.input("API 令牌", &s.HostToken, "演示输入（不保存）", true)
	a.note("预览模式仅保存当前窗口的演示配置，令牌不会写入偏好文件。")
	a.primary("保存并连接").Disabled(live(func() bool { return strings.TrimSpace(s.HostURL) == "" })).OnClick(tap(s.saveHost))
}
func (a *preview) usageSettings() {
	s := &a.Settings
	ui.Row().Style(style.Align(style.Center)).Children(func() {
		a.settingsTitle("近 30 天用量概览")
		ui.Spacer()
		a.action("刷新").OnClick(tap(func() { s.message("演示用量已刷新。") }))
	})
	a.note("以下为演示执行收据统计，未读取真实会话用量。")
	ui.Box().Style(style.Columns(style.Repeat(4, style.Fr(1))), style.Gap(12)).Children(func() {
		for _, value := range []struct{ label, number string }{{"总 Tokens", "60.2K"}, {"输入 Tokens", "42.0K"}, {"输出 Tokens", "18.2K"}, {"总任务数 (Runs)", "17"}} {
			ui.Column().Style(style.Padding(12), style.Gap(4), style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.MinWidth(0)).Children(func() {
				a.text(value.label).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				ui.Text(value.number).Style(style.FontSize(20), style.FontWeight(600))
			})
		}
	})
	a.heading("会话消耗排行")
	ui.Column().Style(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8)).Children(func() {
		ui.Row().Style(style.Padding(8, 12), style.Gap(8)).Children(func() {
			a.text("会话").Style(style.Grow(1), style.FontSize(12))
			for _, label := range []string{"Runs", "输入", "输出", "合计"} {
				a.text(label).Style(style.Width(60), style.TextAlign(style.End), style.FontSize(12))
			}
		})
		top := derived(func() []indexed[*session] {
			var top []indexed[*session]
			for i, item := range a.Sessions {
				if i > 2 {
					break
				}
				top = append(top, indexed[*session]{Index: i, Item: item})
			}
			return top
		})
		ui.For(top, func(entry indexed[*session]) int { return entry.Item.ID }, func(entry indexed[*session]) {
			i, session := entry.Index, entry.Item
			ui.ButtonBase().Key(session.ID).Label(live(func() string { return "查看用量会话：" + session.Title })).Style(style.Justify(style.Start), style.Padding(10, 12), style.Gap(8), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).OnClick(tap(func() { a.selectSession(session.ID); a.closeSettings() })).Children(func() {
				ui.Text(live(func() string { return session.Title })).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0), style.MaxLines(1))
				for _, value := range []string{fmt.Sprint(8 - i*2), "14.0K", "6.1K", "20.1K"} {
					ui.Text(value).Style(style.FontSize(12), style.Width(60), style.TextAlign(style.End), style.TextColor(style.Palette.TextMuted))
				}
			})
		})
	})
}
func (a *preview) experimentSettings() {
	s := &a.Settings
	a.action("刷新状态").OnClick(tap(func() { s.message("电脑控制演示状态已刷新。") }))
	a.note("电脑控制可以读取屏幕与操作应用。此预览仅切换界面状态，不会请求系统权限或操作应用。")
	ui.Column().Style(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(10)).Children(func() {
		a.preferenceRow("启用电脑控制", "默认关闭。关闭时新会话不会暴露电脑控制工具。", func() {
			switchControl(&s.ComputerEnabled, "").Label(live(func() string { return a.tr("启用电脑控制") }))
		})
		a.preferenceRow("审批策略", "普通操作可自动执行；退出、注销、锁屏等操作仍会询问。", func() {
			ui.Row().Style(style.Gap(6)).Children(func() {
				for _, mode := range []string{"逐批询问", "自动执行"} {
					a.action(mode).Style(style.When(live(func() bool { return mode == s.Approval }), style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))).OnClick(tap(func() { s.Approval = mode }))
				}
			})
		})
		a.preferenceRow("Provider", "", func() { ui.Text("native-preview").Style(style.Font("monospace"), style.FontSize(12)) })
		a.preferenceRow("可用性", "", func() { a.text("演示组件").Style(style.FontSize(12)) })
		a.preferenceRow("请求系统权限", "辅助功能与屏幕录制是两项独立授权。", func() {
			a.action("请求系统权限").OnClick(tap(func() { s.message("预览不请求系统权限。正式客户端的授权流程保持原样。") }))
		})
		a.preferenceRow("系统权限", "", func() { a.text("未请求").Style(style.FontSize(12)) })
		a.preferenceRow("已控制应用（审计）", "实际被模型执行过操作的应用。", func() { a.text("暂无").Style(style.FontSize(12)) })
		a.preferenceRow("当前占用", "", func() { a.text("空闲").Style(style.FontSize(12)) })
	})
}
func (a *preview) skillSettings() {
	c := ui.Current()
	s := &a.Settings
	shown := derived(func() *demoSkill {
		for _, skill := range s.Skills {
			if skill.Name == s.SkillDetail {
				return skill
			}
		}
		return nil
	})
	ui.Show(live(func() bool { return shown.Get() != nil }), func() {
		// The page is made for the skill it shows, anew for another one.
		remountOn(live(func() string { return s.SkillDetail }), func() {
			skill := shown.Peek()
			if skill == nil {
				return
			}
			a.action("返回技能列表").OnClick(tap(func() { s.SkillDetail = "" }))
			a.text(skill.Title).Style(style.FontSize(20), style.FontWeight(600))
			ui.Text(skill.Name).Style(style.Font("monospace"), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			a.note(skill.Description)
			ui.Row().Style(style.Gap(10)).Children(func() {
				ui.Show(live(func() bool { return skill.Installed }), func() {
					a.action("卸载").OnClick(tap(func() { s.ConfirmSkill = skill.Name }))
				}, func() {
					a.primary("安装技能").OnClick(tap(func() { skill.Installed = true; s.message("示例技能已标记安装，未下载或写入文件。") }))
				})
				a.action("复制使用方式").OnClick(tap(func() { c.WriteClipboard("$" + skill.Name); s.message("使用方式已复制。") }))
			})
			a.heading("使用方式")
			ui.Text("$"+skill.Name).Style(style.Font("monospace"), style.Padding(10), style.Background(style.Palette.Surface), style.Radius(6))
			doc := markdownDocument{}
			doc.render(skill.Content)
			a.heading("技能文件")
			ui.Text("SKILL.md  ·  演示预览").Style(style.Font("monospace"), style.FontSize(12))
		})
	}, func() {
		textInput(&s.SkillQuery).Placeholder(live(func() string { return a.tr("搜索技能…") })).Label(live(func() string { return a.tr("搜索技能") })).Style(style.Padding(8, 10), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
		ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
			for _, filter := range []string{"精选", "热门", "名称", "已安装"} {
				a.action(filter).Style(style.When(live(func() bool { return filter == s.SkillFilter }), style.TextColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.1)))).OnClick(tap(func() { s.SkillFilter = filter }))
			}
			ui.Spacer()
			a.action("刷新").OnClick(tap(func() { s.message("示例技能目录已刷新。") }))
		})
		ui.Row().Style(style.Gap(8)).Children(func() {
			for _, category := range []string{"全部", "开发", "效率"} {
				a.action(category).Style(style.When(live(func() bool { return category == s.SkillCategory }), style.TextColor(style.Palette.Accent))).OnClick(tap(func() { s.SkillCategory = category }))
			}
		})
		a.note("以下为本地示例目录，未连接真实技能市场。")
		matches := derived(func() []*demoSkill {
			skills := append([]*demoSkill(nil), s.Skills...)
			if s.SkillFilter == "名称" {
				sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
			}
			var matched []*demoSkill
			for _, skill := range skills {
				if s.SkillFilter == "已安装" && !skill.Installed || s.SkillCategory != "全部" && s.SkillCategory != skill.Category || !strings.Contains(strings.ToLower(skill.Name+skill.Title+skill.Description), strings.ToLower(s.SkillQuery)) {
					continue
				}
				matched = append(matched, skill)
			}
			return matched
		})
		ui.For(matches, func(skill *demoSkill) string { return skill.Name }, func(skill *demoSkill) {
			ui.Column().Key(skill.Name).Style(style.Padding(14, 0), style.Gap(8), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Row().Style(style.Gap(10)).Children(func() {
					ui.ButtonBase().Label(live(func() string { return "查看技能：" + skill.Name })).Style(style.Justify(style.Start), style.Grow(1)).OnClick(tap(func() { s.SkillDetail = skill.Name })).Children(func() {
						a.text(skill.Title).Style(style.FontSize(14), style.FontWeight(600))
					})
					ui.Show(live(func() bool { return skill.Installed }), func() {
						a.action("已安装").OnClick(tap(func() { s.SkillDetail = skill.Name }))
					}, func() {
						a.action("安装").OnClick(tap(func() { skill.Installed = true; s.message("示例技能已标记安装，未下载或写入文件。") }))
					})
				})
				ui.Text(skill.Name).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				a.note(skill.Description)
			})
		})
		ui.Show(live(func() bool { return len(matches.Get()) == 0 }), func() { a.note("没有匹配的技能。") })
	})
	// Uninstalling asks first; a dialog dismissed withdraws the request.
	ui.DialogFor(modalFor(&s.ConfirmSkill, func() bool { return true }), func(name string, panel ui.Element) {
		a.text("卸载示例技能？").Style(style.FontSize(18), style.FontWeight(600))
		a.note("仅移除当前预览中的安装标记，不会删除文件。")
		ui.Row().Style(style.Gap(10)).Children(func() {
			a.action("取消").OnClick(tap(func() { s.ConfirmSkill = "" }))
			a.primary("确认卸载").OnClick(tap(func() {
				for _, skill := range s.Skills {
					if skill.Name == name {
						skill.Installed = false
					}
				}
				s.ConfirmSkill = ""
				s.message("示例技能已卸载。")
			}))
		})
	})
}

func (a *preview) syncNativeLocale() {
	if a.Window == nil {
		return
	}
	tag := "zh-Hans"
	if a.Settings.Preferences.Language == "English" {
		tag = "en"
	}
	mygo.App.SetLocale(tag)
}

func nativeAppVersion() string {
	if version := mygo.App.Version(); version != "" {
		return version
	}
	return "开发版"
}
