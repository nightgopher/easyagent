package main

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/skip2/go-qrcode"
)

type nativeRemoteAccess struct {
	Generation        uint64
	Payload           string
	Bitmap            *ui.Bitmap
	Expires, NextPoll time.Time
}

func (a *preview) clearRemotePair() {
	l := a.Live
	if l == nil {
		return
	}
	a.cancelDirectPair()
	r := &l.RemoteAccess
	payload := r.Payload
	r.Generation++
	r.Payload, r.Bitmap = "", nil
	a.cancelRemotePairPayload(payload)
}

func (a *preview) cancelRemotePairPayload(payload string) {
	var code map[string]any
	if json.Unmarshal([]byte(payload), &code) != nil || str(code["pair_token"]) == "" {
		return
	}
	l := a.Live
	if l.Client != nil {
		client := l.Client
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = client.request(ctx, "DELETE", "/remote-access/pair", map[string]any{"pair_token": code["pair_token"]}, nil)
		}()
	}
}

func (a *preview) beginRemotePair() {
	l := a.Live
	if !a.Settings.host().Local || !boolean(object(l.Data["remote-access"])["enabled"]) || !boolean(object(l.Data["remote-access"])["online"]) || l.Loading["remote-save"] || l.Loading["remote-pair"] || l.Loading["remote-revoke"] {
		return
	}
	a.clearRemotePair()
	l.Versions["remote-access"]++
	l.Loading["remote-access"] = false
	generation := l.RemoteAccess.Generation
	l.RemoteAccess.Payload, l.RemoteAccess.Bitmap = "", nil
	a.operation("remote-pair", "POST", "/remote-access/pair", nil, func(v any) {
		if generation != l.RemoteAccess.Generation {
			data, _ := json.Marshal(v)
			a.cancelRemotePairPayload(string(data))
			return
		}
		data, err := json.Marshal(v)
		if err != nil {
			return
		}
		bitmap, err := qrcode.Encode(string(data), qrcode.Medium, 480)
		if err != nil {
			a.cancelRemotePairPayload(string(data))
			l.Error = "无法生成配对二维码"
			return
		}
		l.RemoteAccess.Bitmap, err = ui.DecodeBitmap(bitmap)
		if err != nil {
			a.cancelRemotePairPayload(string(data))
			l.Error = "无法显示配对二维码"
			return
		}
		l.RemoteAccess.Payload = string(data)
		l.RemoteAccess.Expires, _ = time.Parse(time.RFC3339, str(object(v)["expires_at"]))
	})
}

func (a *preview) liveRemoteAccessSettings() {
	c := ui.Current()
	s, l := &a.Settings, a.Live
	ui.Show(live(func() bool { return !(!s.host().Local) }), func() {
		a.liveDirectAccessSettings()
		m := derived(func() map[string]any { return object(l.Data["remote-access"]) })
		if s.RelayURL == "" {
			s.RelayURL = str(m.Peek()["relay_url"])
			if s.RelayURL == "" {
				s.RelayURL = "https://150.5.143.32"
			}
		}
		enabled := derived(func() bool { return boolean(m.Get()["enabled"]) })
		online := derived(func() bool { return boolean(m.Get()["online"]) })
		busy := derived(func() bool { return l.Loading["remote-save"] || l.Loading["remote-pair"] || l.Loading["remote-revoke"] })
		label := derived(func() string {
			if online.Get() {
				return "已连接 · 可从手机访问"
			}
			if enabled.Get() {
				return "正在连接中继…"
			}
			return "跨网络访问"
		})
		// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key("remote-access-status-card").Style(style.Padding(16), style.Gap(10), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(func() style.Color {
			if online.Get() {
				return style.Palette.Accent.Alpha(.30)
			}
			return style.Palette.Border
		})).Children(func() {
			ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
				a.expertIconTile("globe")
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(live(func() string { return a.tr(label.Get()) })).Style(style.FontSize(15), style.FontWeight(600))
						ui.Show(live(func() bool { return online.Get() }), func() {

							a.accentBadge("在线")

						}, func() {
							ui.Show(live(func() bool { return enabled.Get() }), func() {

								a.businessBadge("连接中")

							}, func() {

								a.businessBadge("未开启")

							})
						})
					})
					a.note("手机不在同一网络时，可通过加密中继查看会话和发送消息。电脑需要保持开机并运行 EasyAgent。")
				})
			})
			ui.Show(live(func() bool { return str(m.Get()["error"]) != "" }), func() {
				a.note(live(func() string { return str(m.Get()["error"]) }))
			})
			ui.Show(live(func() bool { return l.ResourceErrors["remote-access"] != "" }), func() {
				a.text(live(func() string { return l.ResourceErrors["remote-access"] })).Style(style.TextColor(style.Palette.Danger))
			})
			ui.Show(live(func() bool { return !enabled.Get() }), func() {

				custom := ui.NewSignal(s.RelayURL != "https://150.5.143.32")
				ui.Show(custom.Get, func() { a.input("中继地址", &s.RelayURL, "https://中继地址", false) }, func() {
					flatButton("settings", "自定义中继地址").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { custom.Set(true) }))
				})
				a.input("接入码（首次连接时填写）", &s.RelayRegistrationKey, "由中继管理员提供", true)
				a.note("首次使用默认中继需要管理员提供的接入码。同一网络直连无需接入码。")

			})
			a.action(live(func() string {
				if enabled.Get() {
					return "关闭远程访问"
				}
				return "开启远程访问"
			})).Disabled(busy.Get).Style(style.AlignSelf(style.Start)).OnClick(tap(func() {
				if !s.host().Local || busy.Get() {
					return
				}
				payload := map[string]any{"enabled": !boolean(object(l.Data["remote-access"])["enabled"]), "relay_url": s.RelayURL, "registration_key": s.RelayRegistrationKey}
				s.RelayRegistrationKey = ""
				a.clearRemotePair()
				l.Versions["remote-access"]++
				l.Loading["remote-access"] = false
				a.operation("remote-save", "POST", "/remote-access", payload, func(v any) { l.Data["remote-access"] = v })
			}))
		})
		ui.Show(live(func() bool { return enabled.Get() }), func() {

			// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Key("remote-access-pair-card").Style(style.Padding(16), style.Gap(10), style.Margin(8, 0, 0, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
				a.settingsTitle("配对手机")
				a.action("生成配对二维码").Disabled(live(func() bool { return !online.Get() || busy.Get() })).Style(style.AlignSelf(style.Start)).OnClick(tap(a.beginRemotePair))
				r := &l.RemoteAccess
				ui.Show(live(func() bool { return r.Bitmap != nil && time.Now().Before(r.Expires) }), func() {

					ui.Image(live(func() ui.ImageSource { return r.Bitmap })).Style(style.Width(240), style.Height(240)).Style(style.AlignSelf(style.Start)).Label("手机配对二维码")
					a.note("在手机 EasyAgent 中选择“扫码配对电脑”。二维码 5 分钟内有效，只能使用一次，请勿分享给他人。")
					ui.Row().Style(style.Gap(8)).Children(func() {
						a.action("复制配对码").OnClick(tap(func() {
							if !s.host().Local || !boolean(object(l.Data["remote-access"])["enabled"]) || r.Bitmap == nil || r.Payload == "" || !time.Now().Before(r.Expires) {
								return
							}
							c.WriteClipboard(r.Payload)
							c.Toast("已复制，请在手机配对页面粘贴")
						}))
						a.action("取消配对").OnClick(tap(a.clearRemotePair))
					})

				}, func() {
					ui.Show(live(func() bool { return r.Bitmap != nil }), func() {

						a.note("配对码已过期，请重新生成。")

					})
				})
			})

		})
		// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key("remote-access-devices-card").Style(style.Padding(16), style.Gap(8), style.Margin(8, 0, 0, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
			a.settingsTitle("通过中继配对的设备")
			devices := derived(func() []any { return list(m.Get()["devices"]) })
			ui.Show(live(func() bool { return len(devices.Get()) == 0 }), func() {
				a.note("还没有配对设备。")
			})
			ui.For(indexedItems(func() []any { return devices.Get() }), func(entry indexed[any]) int { return entry.Index }, func(entry indexed[any]) {
				_, value := entry.Index, entry.Item

				d := derived(func() map[string]any { return object(value) })
				id, name := str(d.Peek()["id"]), str(d.Peek()["name"])
				ui.Row().Key(id).Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					ui.Text(name).Style(style.Grow(1), style.MinWidth(0))
					a.action("撤销").Disabled(busy.Get).Style(style.TextColor(style.Palette.Danger)).OnClick(tap(func() {
						if !s.host().Local || busy.Get() || id == "" {
							return
						}
						l.Confirm = &nativeConfirmation{"撤销“" + name + "”？", "此手机将立即断开连接，再次访问需要重新扫码配对。", func() {
							found := false
							for _, item := range list(object(l.Data["remote-access"])["devices"]) {
								device := object(item)
								if str(device["id"]) == id && str(device["name"]) == name {
									found = true
									break
								}
							}
							if !s.host().Local || busy.Get() || !found {
								l.Error = "设备状态已变化，请重新确认。"
								return
							}
							l.Versions["remote-access"]++
							l.Loading["remote-access"] = false
							a.operation("remote-revoke", "DELETE", "/remote-access/devices/"+url.PathEscape(id), nil, func(v any) { l.Data["remote-access"] = v })
						}}
					}))
				})

			})
		})
	}, func() {

		a.note("请在运行 EasyAgent 的那台电脑上打开此设置，生成手机配对二维码。")
		return

	})
}

// liveDirectAccessSettings 渲染直连卡片：让同一可信网络里的其他设备用
// 「服务地址 + 令牌」直接连接这台电脑的本地核心。
func (a *preview) liveDirectAccessSettings() {
	c := ui.Current()
	s, l := &a.Settings, a.Live
	busy := derived(func() bool { return l.Loading[directAccessLoading] })
	// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("direct-access-card").Style(style.Padding(16), style.Gap(10), style.Margin(8, 0, 0, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
		a.settingsTitle("同一网络直连")
		ui.Show(live(func() bool { return l.Direct.Error != "" }), func() {
			a.text(live(func() string { return l.Direct.Error })).Style(style.TextColor(style.Palette.Danger))
		})
		ui.Show(live(func() bool { return l.Config.DirectAccess == nil || !l.Config.DirectAccess.Enabled }), func() {
			selected := derived(func() string { return l.Direct.selectedIP(s.DirectAddress) })
			expanded := ui.NewSignal(false)
			a.note(live(func() string {
				switch {
				case !l.Direct.Loaded:
					return "正在检查网络…"
				case len(l.Direct.Addresses) == 0:
					return "没有可用网络。请连接 Wi-Fi 或网线后刷新。"
				case s.DirectAddress != "" && selected.Get() == "":
					return "之前选择的地址已失效，请重新选择。"
				case s.DirectAddress != "":
					return "已手动选择 " + s.DirectAddress + "。请确认手机也能访问这个网络。"
				case selected.Get() == "":
					return "无法确定手机所在的网络。请手动选择地址，或使用上方的跨网络访问。"
				default:
					return "手机和电脑连接同一个家庭 Wi-Fi 后，开启直连，再用手机 EasyAgent 扫码。"
				}
			}))
			ui.Show(live(func() bool { return len(l.Direct.Addresses) > 0 }), func() {
				ui.Show(expanded.Get, func() {
					a.note("使用 Tailscale 等组网工具时，请对照该工具显示的本机地址选择。")
					ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
						ui.For(indexedItems(live(func() []directAddress { return l.Direct.Addresses })), func(entry indexed[directAddress]) string { return entry.Item.Name + "/" + entry.Item.IP }, func(entry indexed[directAddress]) {
							c := entry.Item
							selectedButton(a.action(c.IP+" · "+c.Name), live(func() bool { return c.IP == selected.Get() })).Disabled(busy.Get).OnClick(tap(func() { s.DirectAddress = c.IP }))
						})
					})
				})
			})
			a.note("直连使用明文 HTTP。请仅在可信网络中开启，公共 Wi-Fi 下请保持关闭。")
			ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
				a.action("开启直连").Disabled(live(func() bool { return busy.Get() || !l.Direct.Loaded || selected.Get() == "" })).OnClick(tap(a.enableDirectAccess))
				ui.Show(live(func() bool { return len(l.Direct.Addresses) > 0 }), func() {
					flatButton("settings", live(func() string {
						if expanded.Get() {
							return "收起地址"
						}
						return "手动选择地址"
					})).OnClick(tap(func() { expanded.Set(!expanded.Get()) }))
				})
				ui.Show(live(func() bool { return s.DirectAddress != "" }), func() {
					a.action("恢复自动选择").Disabled(busy.Get).OnClick(tap(func() { s.DirectAddress = "" }))
				})
			})
		}, func() {

			address := derived(func() string {
				if direct := l.Config.DirectAccess; direct != nil && direct.Enabled {
					return "http://" + direct.listen()
				}
				return ""
			})
			a.note("仅在可信网络使用。直连通过明文 HTTP 传输，已连接的设备可以用你的身份执行任务。")
			ui.Show(live(func() bool { return l.DirectPair == nil }), func() {
				a.primary("生成直连二维码").Style(style.AlignSelf(style.Start)).Disabled(live(func() bool {
					return !l.Connected || busy.Get() || l.Direct.Token == "" || l.Core != nil && l.Core.DirectStatus() != ""
				})).OnClick(tap(a.beginDirectPair))
			}, func() {
				a.note("打开手机 EasyAgent，选择「扫码配对电脑」。二维码 5 分钟内可用一次，请勿分享。")
				ui.Image(live(func() ui.ImageSource {
					if l.DirectPair == nil {
						return nil
					}
					return l.DirectPair.bitmap
				})).Style(style.Width(240), style.Height(240), style.AlignSelf(style.Start)).Label("直连配对二维码")
				a.action("取消扫码配对").Style(style.AlignSelf(style.Start)).OnClick(tap(a.cancelDirectPair))
			})
			ui.Show(live(func() bool { return l.DirectPairNote != "" }), func() { a.note(live(func() string { return l.DirectPairNote })) })
			manual := ui.NewSignal(false)
			flatButton("settings", live(func() string {
				if manual.Get() {
					return "收起手动连接"
				}
				return "手动连接"
			})).Style(style.AlignSelf(style.Start)).OnClick(tap(func() { manual.Set(!manual.Get()) }))
			ui.Show(manual.Get, func() {
				a.note("无法扫码？在手机上选择「填写主机地址」，填入下方地址和直连令牌。")
				ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
					a.text(address.Get).Style(style.Grow(1), style.MinWidth(0))
					a.action("复制地址").Disabled(busy.Get).OnClick(tap(func() { c.WriteClipboard(address.Get()); c.Toast("已复制地址") }))
				})
				a.action("复制地址和令牌").Style(style.AlignSelf(style.Start)).Disabled(live(func() bool { return busy.Get() || l.Direct.Token == "" || address.Get() == "" })).OnClick(tap(func() {
					c.WriteClipboard("地址：" + address.Get() + "\n令牌：" + l.Direct.Token)
					c.Toast("已复制。令牌等同于这台电脑的登录权限，请勿转发")
				}))
			})
			ui.Show(live(func() bool { return l.Core != nil && l.Core.DirectStatus() != "" }), func() {
				a.text(live(func() string {
					if l.Core == nil {
						return ""
					}
					return l.Core.DirectStatus()
				})).Style(style.TextColor(style.Palette.Danger))
			})
			ui.Show(live(func() bool { return l.Direct.TokenErr != "" }), func() {
				a.text(live(func() string { return "直连令牌无法读取：" + l.Direct.TokenErr })).Style(style.TextColor(style.Palette.Danger))
			})
			ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
				a.action("重新生成令牌").Disabled(busy.Get).OnClick(tap(func() {
					if l.Config.DirectAccess == nil || !l.Config.DirectAccess.Enabled {
						return
					}
					config := *l.Config.DirectAccess
					l.Confirm = &nativeConfirmation{"重新生成直连令牌？", "之前分享的令牌立即失效，已连接的设备需要改用新令牌。", func() {
						if l.Config.DirectAccess == nil || *l.Config.DirectAccess != config {
							l.Error = "直连配置已变化，请重新确认。"
							return
						}
						a.applyDirectAccess(&config, true)
					}}
				}))
			})
			a.note("所有直连设备共用一个令牌。重新生成令牌后，所有设备都需要重新配对直连。")
			a.danger("关闭直连").Disabled(busy.Get).Style(style.AlignSelf(style.Start)).OnClick(tap(func() {
				l.Confirm = &nativeConfirmation{"关闭直连？", "之前分享的地址和令牌立即失效，其他设备将无法再连接这台电脑。", func() { a.applyDirectAccess(nil, false) }}
			}))
			return

		})
	})
}
