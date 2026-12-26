package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"
)

func newModelRequest(ctx context.Context, b *backendClient, key string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", b.URL+modelCatalogPath(b.URL), nil)
	if err == nil {
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	return req, err
}
func (a *preview) liveMCPSettings() {
	a.renderResourceFeedback("mcp", a.loadSettingsPage)
	ui.Show(live(func() bool { return !(a.resourceFeedback("mcp", a.loadSettingsPage)) }), func() {
		s := &a.Settings
		l := a.Live
		m := derived(func() map[string]any { return object(l.Data["mcp"]) })
		workspace := derived(func() string { return s.Workspace })
		apply := func(v any) {
			a.applyMCPStatus(workspace.Get(), v)
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			a.text("已配置服务").Style(style.FontSize(14), style.FontWeight(600))
			a.note(live(func() string { return mcpHealth(m.Get()) }))
			ui.Spacer()
			a.action("工具加载设置").OnClick(tap(func() { a.openSettings("permissions") }))
			a.action("刷新").Disabled(live(func() bool { return l.Loading["mcp"] })).OnClick(tap(a.loadSettingsPage))
			a.primary(live(func() string {
				if a.settingsFormDirty() {
					return "继续编辑"
				}
				return "添加服务"
			})).OnClick(tap(func() { a.beginMCPEditor(nil) }))
		})
		ui.For(indexedItems(live(func() []any { return list(m.Peek()["issues"]) })), func(entry indexed[any]) int { return entry.Index }, func(entry indexed[any]) {
			_, raw := entry.Index, entry.Item

			a.note(str(object(raw)["message"]))

		})
		ui.Show(live(func() bool { return len(list(m.Get()["servers"])) == 0 }), func() {

			a.note("还没有 MCP 服务。选择「添加服务」，填写本机工具的启动命令或远程服务地址。")

		})
		ui.Show(live(func() bool { return len(list(m.Get()["servers"])) > 0 }), func() {
			remountOn(live(func() string { return l.Config.ActiveHost + "\x00" + workspace.Get() }), func() {
				type rowState struct {
					expanded, toolsOpen *ui.Signal[bool]
					toolFilter          *ui.Signal[string]
				}
				states := map[string]*rowState{}
				ui.Column().Label("MCP 服务列表").Style(style.Gap(0), style.MinWidth(0), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8)).Children(func() {
					ui.For(indexedItems(live(func() []any { return list(m.Peek()["servers"]) })), func(slot indexed[any]) int { return slot.Index }, func(slot indexed[any]) {
						index, raw := slot.Index, slot.Item

						ui.Show(live(func() bool { return index > 0 }), func() {

							ui.Box().Style(style.Height(1), style.Background(style.Palette.Border))

						})
						server := derived(func() map[string]any { return object(raw) })
						name, scope := str(server.Peek()["name"]), str(server.Peek()["scope"])
						params := derived(func() string { return query(map[string]string{"workspace": s.Workspace, "scope": scope}) })
						path := derived(func() string { return "/mcp/servers/" + pathSegment(name) })
						rowKey := l.Config.ActiveHost + "\x00" + workspace.Peek() + "\x00" + scope + "\x00" + name
						state := states[rowKey]
						if state == nil {
							state = &rowState{ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal("")}
							states[rowKey] = state
						}
						expanded, toolsOpen, toolFilter := state.expanded, state.toolsOpen, state.toolFilter
						row := ui.Column().Key(rowKey).Label("MCP 服务："+name).Style(style.Padding(12, 14), style.Gap(10), style.MinWidth(0)).Disabled(live(func() bool { return l.Loading["mcp"] }))
						row.Children(func() {
							ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
								scopeLabel := "个人"
								if scope == "project" {
									scopeLabel = "项目"
								}
								ui.ButtonBase().Label("服务详情："+name).Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(10), style.Padding(2, 0), style.Radius(4), style.Justify(style.Start)).Expanded(expanded.Get).OnClick(func() { expanded.Update(func(value bool) bool { return !value }) }).Children(func() {
									ui.Icon(func() *ui.SVG {
										if expanded.Get() {
											return icons["chevron-down"]
										}
										return icons["chevron-right"]
									}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
									ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
										ui.Text(name).Style(style.FontSize(13.5), style.FontWeight(600), style.SingleLine(true))
										if description := str(server.Peek()["description"]); description != "" {
											ui.Text(description).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(description)
										}
										ui.Text(live(func() string {
											return scopeLabel + " · " + strings.ToUpper(str(server.Peek()["transport"])) + " · " + formatCount(server.Peek()["tool_count"]) + " 个工具"
										})).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
									})
								})
								state := str(server.Peek()["state"])
								color := style.Palette.TextMuted
								switch state {
								case "connected", "ready":
									state, color = "已连接", style.Palette.Accent
								case "connecting":
									state = "连接中"
								case "error", "failed":
									state, color = "连接失败", style.Palette.Danger
								case "disconnected":
									state = "未连接"
								case "needs_auth":
									state = "需要授权"
								case "disabled":
									state = "已停用"
								}
								if !boolean(server.Peek()["enabled"]) {
									state, color = "已停用", style.Palette.TextMuted
								} else if !boolean(server.Peek()["trusted"]) {
									state, color = "待信任", style.Palette.TextMuted
								}
								if state == "" {
									state = "未连接"
								}
								ui.Text(state).Style(style.FontSize(11), style.TextColor(color), style.NoShrink(true))
								confirmed := boolean(server.Peek()["enabled"])
								if confirmed && boolean(server.Peek()["trusted"]) && (state == "连接失败" || state == "未连接") {
									ui.Show(func() bool { return !expanded.Get() }, func() {
										a.action("重新连接").Disabled(live(func() bool { return a.mcpStatusBusy() })).OnClick(tap(func() {
											a.operation("mcp-action", "POST", path.Get()+"/reconnect"+params.Get(), map[string]any{}, apply)
										}))
									})
								}
								enabled := ui.NewSignal(confirmed)
								ui.Switch(enabled, "").Label("启用 MCP 服务：" + name).Style(style.NoShrink(true)).Disabled(live(func() bool { return l.Loading["mcp-action"] })).OnChange(tap(func() {
									action := "disable"
									if enabled.Peek() {
										action = "enable"
									}
									a.operation("mcp-action", "POST", path.Get()+"/"+action+params.Get(), map[string]any{}, apply)
									enabled.Set(confirmed)
								}))
							})
							if err := str(server.Peek()["error"]); err != "" {
								a.failureDetails(rowKey, func() string { return err })
							}
							ui.Show(expanded, func() {
								ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
									a.action("修改配置").OnClick(tap(func() { a.beginMCPEditor(server.Get()) }))
									ui.Show(live(func() bool { return boolean(server.Get()["trusted"]) }), func() {

										a.action("重新连接").Disabled(live(func() bool { return l.Loading["mcp-action"] || !boolean(server.Peek()["enabled"]) })).OnClick(tap(func() {
											a.operation("mcp-action", "POST", path.Get()+"/reconnect"+params.Get(), map[string]any{}, apply)
										}))

									}, func() {

										a.primary("信任服务").Disabled(live(func() bool { return l.Loading["mcp-action"] })).OnClick(tap(func() { a.operation("mcp-action", "POST", path.Get()+"/trust"+params.Get(), map[string]any{}, apply) }))

									})
									ui.Show(live(func() bool { return str(server.Get()["state"]) == "needs_auth" }), func() {

										a.primary("授权登录").Disabled(live(func() bool { return l.Loading["mcp-login"] })).OnClick(tap(func() { a.startMCPLogin(name, scope, workspace.Get()) }))

									})
								})
								nativeDisclosure("server-actions", "更多操作", func() {
									ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
										if boolean(server.Peek()["trusted"]) {
											a.action("撤销信任").Disabled(live(func() bool { return l.Loading["mcp-action"] })).OnClick(tap(func() { a.operation("mcp-action", "POST", path.Get()+"/untrust"+params.Get(), map[string]any{}, apply) }))
										}
										if str(server.Peek()["transport"]) != "stdio" {
											if str(server.Peek()["state"]) != "needs_auth" {
												a.action("授权登录").Disabled(live(func() bool { return l.Loading["mcp-login"] })).OnClick(tap(func() { a.startMCPLogin(name, scope, workspace.Get()) }))
											}
											a.action("退出授权").Disabled(live(func() bool { return l.Loading["mcp-action"] })).OnClick(tap(func() { a.operation("mcp-action", "POST", path.Get()+"/logout"+params.Get(), map[string]any{}, apply) }))
										}
										a.danger("删除").Disabled(live(func() bool { return l.Loading["mcp-action"] })).OnClick(tap(func() {
											l.Confirm = &nativeConfirmation{"删除 MCP 服务？", name + " · " + scope + " · " + workspace.Get(), func() { a.operation("mcp-action", "DELETE", path.Get()+params.Get(), nil, apply) }}
										}))
									})
								})
								a.action(live(func() string {
									label := "查看工具"
									if toolsOpen.Get() {
										label = "收起工具"
									}
									return label + " · " + formatCount(server.Get()["tool_count"])
								})).Label("工具列表：" + name).Style(style.AlignSelf(style.Start)).OnClick(func() { toolsOpen.Update(func(value bool) bool { return !value }) })
								ui.Show(toolsOpen, func() {
									ui.Show(live(func() bool { return len(list(server.Get()["tools"])) == 0 }), func() {

										a.note("暂无工具，连接服务后可刷新工具列表。")

									})
									ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
										ui.TextInput(toolFilter).Placeholder("搜索工具名称或说明").Label("搜索工具："+name).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12), style.Padding(8), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
										a.action("刷新工具").Disabled(live(func() bool { return l.Loading["mcp-action"] })).OnClick(tap(func() { a.operation("mcp-action", "POST", path.Get()+"/refresh"+params.Get(), map[string]any{}, apply) }))
									})
									ui.ScrollView().Label("服务工具："+name).Style(style.MaxHeight(280), style.NoShrink(true), style.Gap(10)).Children(func() {
										matches := derived(func() []map[string]any {
											var result []map[string]any
											query := strings.ToLower(strings.TrimSpace(toolFilter.Get()))
											for _, raw := range list(server.Get()["tools"]) {
												tool := object(raw)
												if query == "" || strings.Contains(strings.ToLower(str(tool["name"])+" "+str(tool["description"])), query) {
													result = append(result, tool)
												}
											}
											return result
										})
										ui.For(indexedItems(matches.Get), func(entry indexed[map[string]any]) int { return entry.Index }, func(entry indexed[map[string]any]) {
											tool := entry.Item
											toolName := str(tool["name"])
											confirmed := boolean(tool["enabled"])
											enabled := ui.NewSignal(confirmed)
											ui.Row().Style(style.Gap(8)).Children(func() {
												ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
													ui.Text(toolName).Style(style.FontSize(12))
													a.note(str(tool["description"]))
												})
												ui.Checkbox(enabled, "启用").Key(toolName).Label("启用工具：" + toolName).Disabled(live(func() bool { return l.Loading["mcp-tool"] })).OnChange(tap(func() {
													next := enabled.Peek()
													a.operation("mcp-tool", "POST", path.Get()+"/tools/"+pathSegment(toolName)+params.Get(), map[string]any{"enabled": next}, apply)
													enabled.Set(confirmed)
												}))
											})
										})
										ui.Show(live(func() bool { return len(matches.Get()) == 0 && strings.TrimSpace(toolFilter.Get()) != "" }), func() { a.note("没有匹配的工具，试试其他名称或关键词。") })
									})
								}, func() {

									return

								})
							}, func() {

								return

							})
						})

					})
				})
			})
		})
		nativeDisclosure("mcp-project-settings", "项目配置", func() {
			remountOn(workspace.Get, func() {
				draft := workspace.Peek()
				ui.Column().Key(draft).Style(style.Gap(8)).Children(func() {
					ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() { a.input("项目工作区", &draft, "当前主机上的绝对路径", false) })
						a.action("读取").Disabled(live(func() bool { return l.Loading["mcp"] })).OnClick(tap(func() {
							next := strings.TrimSpace(draft)
							read := func() { a.resetMCPEditor(); s.Workspace = next; l.SavedMCPForm.Workspace = next; a.loadSettingsPage() }
							if a.settingsFormDirty() {
								a.requestConfirmation("放弃尚未保存的 MCP 配置？", "切换工作区会清除尚未保存的服务配置。", read)
							} else {
								read()
							}
						}))
					})
					trusted := derived(func() bool { return boolean(m.Peek()["project_trusted"]) })
					label := live(func() string {
						if trusted.Get() {
							return "撤销信任"
						}
						return "信任此项目"
					})
					ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
						a.note("项目服务仅在信任此项目后启用。")
						ui.Spacer()
						a.action(label).Disabled(live(func() bool { return l.Loading["mcp-trust"] || l.Loading["mcp"] || workspace.Get() == "" })).OnClick(tap(func() {
							a.operation("mcp-trust", "PUT", "/mcp/project-trust", map[string]any{"workspace": workspace.Get(), "trusted": !trusted.Get()}, apply)
						}))
					})
				})
			})
		})
		ui.Show(live(func() bool { return l.LoginURL != "" }), func() {

			a.note("正在等待 MCP 授权回调…")
			ui.Row().Style(style.Gap(8)).Children(func() {
				a.action("打开授权页面").OnClick(tap(func() { go mygo.Shell.OpenExternal(l.LoginURL) }))
				a.action("取消授权").OnClick(tap(a.cancelMCPLogin))
			})

		})
	}, func() {

		return

	})
}

func (a *preview) startMCPLogin(name, scope, workspace string) {
	l := a.Live
	if l.Loading["mcp-login"] {
		return
	}
	epoch, b := l.epoch, l.Client
	a.cancelMCPLogin()
	ctx, cancel := context.WithCancel(l.hostCtx)
	l.LoginCancel = cancel
	generation := l.LoginGeneration
	if b == nil {
		return
	}
	if l.Loading["mcp-login"] {
		return
	}
	l.Loading["mcp-login"] = true
	post := func(fn func()) {
		a.post(epoch, func() {
			if generation == l.LoginGeneration {
				fn()
			}
		})
	}
	go func() {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			post(func() { l.Loading["mcp-login"] = false; l.Error = err.Error() })
			return
		}
		defer listener.Close()
		redirect := "http://" + listener.Addr().String() + "/callback"
		path := "/mcp/servers/" + pathSegment(name)
		params := query(map[string]string{"workspace": workspace, "scope": scope})
		var info map[string]any
		err = b.request(ctx, "POST", path+"/login"+params, map[string]any{"redirect_url": redirect}, &info)
		if err != nil {
			post(func() { l.Loading["mcp-login"] = false; l.Error = err.Error() })
			return
		}
		state := str(info["state"])
		authURL := str(info["authorization_url"])
		u, parseErr := url.Parse(authURL)
		if parseErr != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
			post(func() { l.Loading["mcp-login"] = false; l.Error = "服务返回了无效的授权地址" })
			return
		}
		codes := make(chan string, 1)
		server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/callback" || r.URL.Query().Get("state") != state || state == "" || r.URL.Query().Get("code") == "" {
				http.Error(w, "Invalid authorization callback", 400)
				return
			}
			select {
			case codes <- r.URL.Query().Get("code"):
				fmt.Fprint(w, "授权已收到，可以返回 EasyAgent。")
			default:
				http.Error(w, "Already received", 409)
			}
		})}
		go server.Serve(listener)
		defer server.Close()
		post(func() {
			if generation != l.LoginGeneration {
				return
			}
			l.LoginURL = authURL
			l.Notice = "请在浏览器完成 MCP 授权。"
		})
		if ctx.Err() != nil {
			return
		}
		_ = mygo.Shell.OpenExternal(authURL)
		select {
		case code := <-codes:
			err = b.request(ctx, "POST", path+"/login/complete"+params, map[string]any{"state": state, "code": code}, nil)
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
			err = errors.New("MCP 授权等待超时，请重试")
		}
		post(func() {
			if generation != l.LoginGeneration {
				return
			}
			l.Loading["mcp-login"] = false
			l.LoginURL = ""
			if err != nil {
				l.Error = err.Error()
				return
			}
			l.Notice = "MCP 授权完成。"
			a.loadSettingsPage()
		})
	}()
}
func renderMarkdown(text any) { var doc markdownDocument; doc.render(text) }
func (a *preview) liveFeishuSettings() {
	c := ui.Current()
	l := a.Live
	s := &a.Settings
	a.renderResourceFeedback("feishu", a.loadSettingsPage)
	ui.Show(live(func() bool { return !(a.resourceFeedback("feishu", a.loadSettingsPage)) }), func() {
		ui.Show(live(func() bool { return !(l.Data["feishu"] == nil) }), func() {
			m := derived(func() map[string]any { return object(l.Data["feishu"]) })
			managed := derived(func() bool { return boolean(m.Peek()["managed"]) })
			bridge := derived(func() map[string]any { return object(m.Peek()["bridge"]) })
			secretConfigured := derived(func() bool { return boolean(m.Peek()["secret_configured"]) })
			ui.Watch(live(func() string {
				if managed.Get() {
					return str(m.Get()["app_id"])
				}
				return ""
			}), func(id, _ string) {
				if id != "" && s.AppID != id {
					s.AppID = id
					touch()
				}
			})
			renderCredentialsForm := func() {
				ui.Show(live(func() bool { return !managed.Get() }), func() {
					a.note("用飞书扫描二维码完成授权，再回到这里确认保存。已有自建应用时，也可以手动填写凭据。")
					ui.Show(live(func() bool { return len(l.QRImage) > 0 }), func() {
						ui.Image(live(func() ui.ImageSource {
							if l.QRBitmap != nil {
								return l.QRBitmap
							}
							return nil
						})).Style(style.Width(200), style.Height(200))
						ui.Show(live(func() bool { return !time.Now().Before(l.QRExpires) }), func() {
							ui.Text("二维码已过期，请重新生成").Style(style.TextColor(style.Palette.Warning), style.FontSize(12))
						}, func() {
							a.note(live(func() string { return "有效期至 " + l.QRExpires.Local().Format("15:04:05") }))
						})
						a.note(live(func() string { return l.QRUserCode }))
					})
					ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
						a.primary("生成飞书授权二维码").Disabled(live(func() bool { return l.Loading["qr-begin"] })).OnClick(tap(a.beginQR))
						ui.Show(live(func() bool { return l.QRURL != "" }), func() {
							a.action("打开授权页面").OnClick(tap(func() {
								if safeMarkdownLink(l.QRURL) {
									go mygo.Shell.OpenExternal(l.QRURL)
								}
							}))
							a.action("复制链接").OnClick(tap(func() { c.WriteClipboard(l.QRURL); c.Toast("已复制链接") }))
						})
						ui.Show(live(func() bool { return l.QRCode != "" }), func() { a.action("取消扫码").OnClick(tap(a.cancelQR)) })
						ui.Show(live(func() bool { return l.QRAuthorized }), func() {
							a.primary("确认保存授权").Disabled(live(func() bool { return l.Loading["qr-confirm"] || !time.Now().Before(l.QRExpires) })).OnClick(tap(func() {
								if !time.Now().Before(l.QRExpires) {
									return
								}
								code, generation := l.QRCode, l.QRGeneration
								a.operation("qr-confirm", "POST", "/settings/feishu/qr/confirm", map[string]any{"device_code": code}, func(any) {
									if generation != l.QRGeneration {
										return
									}
									l.QRCode, l.QRImage, l.QRAuthorized = "", nil, false
									a.loadSettingsPage()
									l.Notice = "飞书凭据已保存。"
								})
							}))
						})
					})
				})
				manual := func() {
					a.input("App ID", &s.AppID, live(func() string { return str(m.Get()["app_id"]) }), false).Disabled(live(func() bool { return managed.Get() && str(m.Get()["app_id"]) != "" }))
					a.input("App Secret", &s.AppSecret, "填写后保存；留空保留服务端凭据", true)
					ui.Row().Style(style.Gap(8)).Children(func() {
						a.action("保存凭据并重启机器人").Disabled(live(func() bool { return l.Loading["feishu-save"] })).OnClick(tap(func() {
							id := s.AppID
							if id == "" || managed.Get() && str(m.Get()["app_id"]) != "" {
								id = str(m.Get()["app_id"])
							}
							if managed.Get() {
								a.operation("feishu-save", "PUT", "/settings/feishu", map[string]any{"app_id": id, "app_secret": s.AppSecret}, func(v any) { s.AppSecret = ""; l.Data["feishu"] = v })
							} else {
								a.saveLocalFeishu(id, s.AppSecret)
							}
						}))
						ui.Show(live(func() bool { return a.settingsFormDirty() }), func() { a.action("放弃修改").OnClick(tap(a.discardSettingsForms)) })
					})
				}
				ui.Show(managed.Get, manual, func() {
					nativeDisclosure("feishu-manual", live(func() string { return "手动填写应用凭据" + a.dirtySuffix() }), manual)
				})
			}
			credentialsOpen := ui.NewSignal(a.settingsFormDirty() || len(l.QRImage) > 0 || l.QRCode != "")
			a.settingsCard("feishu-bridge-card", func() {
				ui.Show(live(func() bool { return secretConfigured.Get() || managed.Get() }), func() {
					status := derived(func() string {
						if managed.Get() {
							return "由运行主机管理"
						}
						if boolean(bridge.Get()["running"]) {
							return "进程运行中"
						}
						return "已停止"
					})
					ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
						a.settingsTitle("飞书机器人与桥接")
						ui.Spacer()
						remountOn(status.Get, func() {
							if managed.Peek() || boolean(bridge.Peek()["running"]) {
								a.accentBadge(status.Peek())
							} else {
								a.businessBadge(status.Peek())
							}
						})
					})
					a.note(live(func() string {
						appLabel := str(m.Get()["app_id"])
						if appLabel == "" {
							appLabel = "未配置"
						}
						secretLabel := "未配置"
						if secretConfigured.Get() {
							secretLabel = "已配置"
						}
						pairLabel := "尚未完成用户配对"
						if boolean(m.Get()["paired"]) {
							pairLabel = "已完成用户配对"
						} else if boolean(m.Get()["pairing_unavailable"]) {
							pairLabel = "当前运行主机无法生成配对码"
						}
						return "当前应用：" + appLabel + " · 应用密钥：" + secretLabel + " · " + pairLabel
					}))
					a.note(live(func() string {
						if started := str(bridge.Get()["started_at"]); started != "" {
							return "启动时间：" + started
						}
						return ""
					}))
					services := derived(func() []string { return sortedKeys(object(m.Get()["services"])) })
					ui.For(services, func(name string) string { return name }, func(name string) {
						a.preferenceRow(name, live(func() string {
							service := object(object(m.Get()["services"])[name])
							return feishuServiceState(str(service["state"])) + " · " + feishuAutostart(str(service["autostart"]))
						}), func() {})
					})
					a.note(live(func() string {
						if linger := str(m.Get()["linger"]); linger != "" {
							return "用户常驻服务：" + linger
						}
						return ""
					}))
					ui.Show(live(func() bool { return str(bridge.Get()["error"]) != "" }), func() {
						ui.Text(live(func() string { return str(bridge.Get()["error"]) })).Style(style.TextColor(style.Palette.Danger))
					})
					ui.Show(live(func() bool { return !managed.Get() }), func() {
						a.primary("启动 / 重启机器人").Style(style.AlignSelf(style.Start)).Disabled(live(func() bool { return l.Loading["bridge"] || !secretConfigured.Get() })).OnClick(tap(func() {
							a.operation("bridge", "POST", "/settings/feishu/bridge/restart", map[string]any{}, func(v any) { l.Data["feishu"] = v })
						}))
					})
					ui.Show(managed.Get, func() {
						a.action("获取配对码").Style(style.AlignSelf(style.Start)).Disabled(live(func() bool {
							return l.Loading["pairing"] || boolean(m.Get()["paired"]) || boolean(m.Get()["pairing_unavailable"])
						})).OnClick(tap(func() { a.resource("pairing", "/settings/feishu/pairing") }))
						ui.Show(live(func() bool { return str(object(l.Data["pairing"])["command"]) != "" }), func() {
							a.note(live(func() string { return str(object(l.Data["pairing"])["command"]) }))
							a.note(live(func() string {
								expiry, err := time.Parse(time.RFC3339, str(object(l.Data["pairing"])["expires"]))
								if err != nil {
									return ""
								}
								return "有效期至 " + expiry.Local().Format("01-02 15:04:05")
							}))
							valid := live(func() bool { return validFeishuPairing(object(l.Data["pairing"]), time.Now()) })
							ui.Show(live(func() bool { return !valid() }), func() {
								ui.Text("配对码已过期，请重新获取").Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
							})
							ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
								a.action("复制配对命令").Disabled(live(func() bool { return !valid() })).OnClick(tap(func() {
									if validFeishuPairing(object(l.Data["pairing"]), time.Now()) {
										c.WriteClipboard(str(object(l.Data["pairing"])["command"]))
									}
								}))
								a.action("隐藏配对码").OnClick(tap(func() { delete(l.Data, "pairing") }))
							})
						})
					})

				}, func() {
					a.settingsTitle("绑定飞书机器人")
					a.note(live(func() string {
						switch str(object(l.Data["permissions"])["feishu_mode"]) {
						case "full":
							return "当前飞书新会话拥有完全权限，普通工具操作会自动批准。可在下方调整。"
						case "ask":
							return "当前飞书新会话会在执行工具前向你询问。"
						}
						return "绑定前请确认下方的飞书工具权限。"
					}))
				})
				ui.Show(live(func() bool { return secretConfigured.Get() && !credentialsOpen.Get() }), func() {
					nativeDisclosure("feishu-credentials-disclosure", "修改 / 重新绑定飞书凭据", renderCredentialsForm)
				}, func() {
					ui.Show(live(func() bool { return managed.Get() || secretConfigured.Get() }), func() { a.heading(live(func() string { return "配置飞书凭据" + a.dirtySuffix() })) })
					renderCredentialsForm()
				})
			})
			a.livePermissionSettings()
			ui.Show(live(func() bool { return !phoneClient && a.Settings.host().Local }), func() {

				a.settingsCard("feishu-watch-card", func() {
					watch := derived(func() struct {
						on, running    bool
						status, detail string
					} {
						state := struct {
							on, running    bool
							status, detail string
						}{on: a.Settings.Preferences.LarkWatch, status: "已关闭"}
						if l.Core != nil {
							_, state.running, state.detail = l.Core.LarkWatchStatus()
						}
						if state.on {
							state.status = "未运行"
							if state.running {
								state.status = "运行中"
							}
						}
						return state
					})
					ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
						a.settingsTitle("收件箱看门狗（本机）")
						ui.Spacer()
						ui.Show(live(func() bool { return watch.Get().running && watch.Get().on }), func() {
							a.accentBadge("运行中")
						}, func() {
							ui.Show(live(func() bool { return watch.Get().on }), func() {
								a.businessBadge("未运行")
							}, func() {
								a.businessBadge("已关闭")
							})
						})
					})
					a.note("用 lark-cli 用户身份低频巡查主人单聊及指定群，发现新消息自动唤醒当前主机的会话处理并转达；没事不叫醒 Agent。前提：lark-cli 已 auth login 且用户身份授权 im:chat:read、im:message:readonly。")
					a.input("巡查间隔（秒）", &a.Settings.Preferences.LarkWatchSeconds, "30", false)
					a.note("默认每 30 秒巡查一次，最短 10 秒。保存后重新启动已开启的看门狗。")
					a.note("私聊需要回复时，机器人会发来草稿卡片。点「确认发送」后才以你的飞书身份发送，需在核心主机登录 lark-cli 并授权发消息。")
					a.input("指定巡查的群会话 ID", &a.Settings.Preferences.LarkWatchGroups, "例如 oc_xxx，多个用英文逗号分隔", false)
					a.note("支持多个群 ID（用英文逗号分隔）；仅巡查填写的群，首次启用或重启时以现有消息为基线。群消息会要求管家只汇报，不向群内回复。")
					a.note(live(func() string { return "当前状态：" + watch.Get().status }))
					ui.Show(live(func() bool { return watch.Get().detail != "" }), func() {
						ui.Text(live(func() string { return watch.Get().detail })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
					})
					ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
						a.action("保存巡查设置").Disabled(live(func() bool { return l.Loading["larkwatch"] })).OnClick(tap(func() { a.toggleLarkWatch(a.Settings.Preferences.LarkWatch) }))
						ui.Show(live(func() bool { return l.Loading["larkwatch"] }), func() {
							a.note("正在应用…")
						}, func() {
							ui.Show(live(func() bool { return watch.Get().on }), func() {
								a.action("关闭看门狗").OnClick(tap(func() { a.toggleLarkWatch(false) }))
							}, func() {
								a.primary("开启看门狗").OnClick(tap(func() { a.toggleLarkWatch(true) }))
							})
						})
					})
				})
				a.settingsCard("feishu-observe-card", func() {
					a.settingsTitle("判断观察记录（本机）")
					a.note("仅显示本机桌面托管看门狗的脱敏判断结果，不改变消息转发；记录仅在当前进程内存中滚动保留，不持久化到磁盘，停止或重启看门狗后清空。无记录不代表没有消息。")
					a.action("刷新观察记录").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { s.Notice = "已刷新本机观察记录。" }))
					observations := indexedItems(func() []string {
						if l.Core == nil {
							return nil
						}
						return l.Core.LarkWatchObservations()
					})
					ui.Show(live(func() bool { return len(observations.Get()) == 0 }), func() {
						a.note("暂无可显示的观察记录。")
					})
					ui.For(observations, func(item indexed[string]) int { return item.Index }, func(item indexed[string]) {
						a.note(item.Item)
					})
				})

			}, func() {

				a.note("判断观察记录仅可在托管看门狗的本机桌面查看，手机及远程主机不可在此查看。")

			})
		}, func() {

			a.note("飞书配置暂不可用。")
			a.action("重试").OnClick(tap(a.loadSettingsPage))
			return

		})
	}, func() {

		return

	})
}
func (a *preview) beginQR() {
	l := a.Live
	a.cancelQR()
	generation := l.QRGeneration
	a.operation("qr-begin", "POST", "/settings/feishu/qr/begin", map[string]any{}, func(v any) {
		if generation != l.QRGeneration {
			return
		}
		m := object(v)
		l.QRCode = str(m["device_code"])
		l.QRURL = str(m["qr_url"])
		l.QRUserCode = str(m["user_code"])
		l.QRInterval = time.Duration(max(3, number(m["interval"]))) * time.Second
		l.QRNext = time.Now().Add(l.QRInterval)
		l.QRExpires = time.Now().Add(time.Duration(number(m["expire_in"])) * time.Second)
		data, err := qrcode.Encode(l.QRURL, qrcode.Medium, 400)
		if err != nil {
			l.Error = err.Error()
		} else {
			l.QRImage = data
			l.QRBitmap, _ = ui.DecodeBitmap(data)
		}
	})
}
func (a *preview) pollQR() {
	l := a.Live
	code, generation := l.QRCode, l.QRGeneration
	a.operation("qr-poll", "POST", "/settings/feishu/qr/poll", map[string]any{"device_code": code}, func(v any) {
		if generation == l.QRGeneration && code == l.QRCode && time.Now().Before(l.QRExpires) {
			l.QRAuthorized = boolean(object(v)["authorized"])
		}
	})
}
func (a *preview) saveLocalFeishu(id, secret string) {
	l := a.Live
	if !a.Settings.host().Local {
		l.Error = "此远程核心未开放手动凭据保存，请使用该主机提供的扫码流程"
		return
	}
	if id == "" {
		l.Error = "请输入 App ID"
		return
	}
	if strings.ContainsAny(id+secret, "\r\n") {
		l.Error = "凭据格式无效"
		return
	}
	// This is the same core credential schema, scoped by this app's EA_HOME.
	path := filepath.Join(l.Dir, "core-home", "feishu-credentials.json")
	a.run("feishu-save", func(context.Context, *backendClient) (any, error) {
		var old map[string]any
		if data, err := os.ReadFile(path); err == nil {
			if json.Unmarshal(data, &old) != nil {
				return nil, errors.New("已有飞书凭据无法读取，未覆盖")
			}
		}
		if old == nil {
			old = map[string]any{}
		}
		if oldID := str(old["app_id"]); oldID != "" && oldID != id {
			return nil, errors.New("更换 App ID 需要重新扫码绑定；原授权已保留")
		}
		if secret == "" {
			secret = str(old["app_secret"])
		}
		if secret == "" {
			return nil, errors.New("首次配置需要 App Secret")
		}
		old["app_id"] = id
		old["app_secret"] = secret
		if str(old["platform"]) == "" {
			old["platform"] = "feishu"
		}
		return nil, atomicJSON(path, old)
	}, func(any) {
		a.Settings.AppSecret = ""
		a.Live.Notice = "飞书凭据已保存，正在重启机器人。"
		a.operation("bridge", "POST", "/settings/feishu/bridge/restart", map[string]any{}, func(v any) { l.Data["feishu"] = v })
	})
}

var versionedModelBase = regexp.MustCompile(`/v[1-9]$`)

func modelCatalogPath(base string) string {
	if versionedModelBase.MatchString(strings.TrimRight(base, "/")) {
		return "/models"
	}
	return "/v1/models"
}

var feishuPairingCommand = regexp.MustCompile(`^/pair [A-Za-z0-9_-]+$`)

func validFeishuPairing(pairing map[string]any, now time.Time) bool {
	expiry, err := time.Parse(time.RFC3339, str(pairing["expires"]))
	return err == nil && now.Before(expiry) && feishuPairingCommand.MatchString(str(pairing["command"]))
}
func feishuServiceState(value string) string {
	if s := map[string]string{"active": "进程运行中", "activating": "正在启动", "inactive": "已停止", "failed": "启动失败", "deactivating": "正在停止"}[value]; s != "" {
		return s
	}
	return "状态未知"
}
func feishuAutostart(value string) string {
	if s := map[string]string{"enabled": "已启用", "disabled": "未启用", "masked": "已禁用", "static": "由其他服务启动", "enabled-runtime": "仅本次运行启用"}[value]; s != "" {
		return s
	}
	return "状态未知"
}
func (a *preview) cancelQR() {
	l := a.Live
	l.QRGeneration++
	l.QRCode = ""
	l.QRImage = nil
	l.QRBitmap = nil
	l.QRURL = ""
	l.QRUserCode = ""
	l.QRAuthorized = false
}
func (a *preview) cancelMCPLogin() {
	l := a.Live
	l.LoginGeneration++
	if l.LoginCancel != nil {
		l.LoginCancel()
		l.LoginCancel = nil
	}
	l.LoginURL = ""
	l.Loading["mcp-login"] = false
}
func (a *preview) cancelSettingsTransient() {
	a.clearRemotePair()
	a.Live.Direct.Token = ""
	a.Settings.RelayURL, a.Settings.RelayRegistrationKey = "", ""
	a.cancelMCPStatus()
	if a.Settings.Tab == "models" {
		a.clearModelCheck()
		if a.Live.Loading["easycode-login"] {
			a.cancelEasyCodeLogin()
		}
	}
	a.cancelQR()
	a.cancelMCPLogin()
	delete(a.Live.Data, "pairing")
	a.discardSettingsForms()
}

// settingsFormDirty reports whether the current page's form has edits that no
// save button has committed yet. Host and Feishu compare against the host
// entry and server state directly; model and MCP compare against snapshots
// taken at load, edit and save time.
func (a *preview) settingsFormDirty() bool {
	if a.Settings.Business.dirty() {
		return true
	}
	if a.Settings.Teams.dirty() {
		return true
	}
	if a.Settings.ModelServicesLoaded && a.Settings.ModelServices != a.Settings.SavedModelServices {
		return true
	}
	s, l := &a.Settings, a.Live
	switch s.Tab {
	case "steward":
		return s.DelegationDirty
	case "hooks":
		return s.hooksDirty()
	case "models":
		want, form := l.SavedModelForm, s.modelForm
		return form.Mode != want.Mode || form.Provider != want.Provider || form.BaseURL != want.BaseURL || form.Model != want.Model ||
			form.Thinking != want.Thinking || form.ReasoningEffort != want.ReasoningEffort || form.ThinkingBudget != want.ThinkingBudget ||
			form.StreamIdleTimeout != want.StreamIdleTimeout || form.APIKey != ""
	case "connections":
		if s.HostToken != "" {
			return true
		}
		if s.EditHost == "" {
			return s.HostName != "" || s.HostURL != ""
		}
		for _, h := range l.Config.Hosts {
			if h.ID == s.EditHost && !h.Local {
				return s.HostName != h.Name || s.HostURL != h.URL
			}
		}
		return s.HostName != "" || s.HostURL != ""
	case "mcp":
		want, form := l.SavedMCPForm, s.mcpForm
		return form.Scope != want.Scope || form.MCPName != want.MCPName || form.Transport != want.Transport ||
			form.Command != want.Command || form.Args != want.Args || form.Variables != want.Variables || form.URL != want.URL ||
			form.Timeout != want.Timeout || form.JSON != want.JSON || form.Advanced != want.Advanced || form.Trust != want.Trust ||
			form.Cwd != want.Cwd || form.Description != want.Description
	case "feishu":
		m := object(l.Data["feishu"])
		if s.AppSecret != "" {
			return true
		}
		// Saving a blank ID preserves the saved value; managed hosts only
		// accept an ID while setting up an app for the first time.
		editableID := !boolean(m["managed"]) || str(m["app_id"]) == ""
		return editableID && s.AppID != "" && s.AppID != str(m["app_id"])
	}
	return false
}

// discardSettingsForms returns every settings form to its saved baseline and
// clears secret inputs, so abandoned half-filled forms never survive a page
// switch or a reopened settings window.
func (a *preview) discardSettingsForms() {
	s, l := &a.Settings, a.Live
	s.DelegationDirty = false
	s.Business.closeEditors()
	s.Teams.closeEditors()
	s.ModelServices = modelServicesForm{}
	s.SavedModelServices = modelServicesForm{}
	s.ModelServicesLoaded = false
	if s.Tab == "hooks" {
		s.HookDraft = s.HookSaved
		s.HookFormOpen = false
	}
	if s.Tab == "models" && (s.modelForm != l.SavedModelForm || s.APIKey != "") {
		a.clearModelCheck()
	}
	s.modelForm = l.SavedModelForm
	s.APIKey = ""
	s.mcpForm = l.SavedMCPForm
	s.MCPEditorOpen = false
	s.MCPEditError, s.MCPEditName, s.MCPImportName = "", "", ""
	s.HostName, s.HostURL, s.HostToken = "", "", ""
	s.RepairCredential = false
	for _, h := range l.Config.Hosts {
		if h.ID == s.EditHost && !h.Local {
			s.HostName, s.HostURL = h.Name, h.URL
			break
		}
	}
	m := object(l.Data["feishu"])
	s.AppSecret = ""
	if !boolean(m["managed"]) || str(m["app_id"]) == "" {
		s.AppID = str(m["app_id"])
	}
}

// toggleLarkWatch 应用收件箱看门狗开关：偏好先落盘，随后进程级生效并刷新。
func (a *preview) toggleLarkWatch(on bool) {
	l := a.Live
	if l == nil || l.Loading["larkwatch"] {
		return
	}
	p := &a.Settings.Preferences
	seconds, ok := watchSeconds(p.LarkWatchSeconds)
	if !ok && (on || !p.LarkWatch) {
		a.Settings.Error = "巡查间隔请输入不小于 10 的整数秒数"
		return
	}
	old := *p
	p.LarkWatch = on
	p.LarkWatchSeconds = seconds
	if !a.Settings.savePreferences() {
		*p = old
		return
	}
	l.Loading["larkwatch"] = true
	epoch := l.epoch
	groups := a.Settings.Preferences.LarkWatchGroups
	go func() {
		l.Core.ApplyLarkWatch(on, groups, seconds)
		a.post(epoch, func() {
			l.Loading["larkwatch"] = false
		})
	}()
}
