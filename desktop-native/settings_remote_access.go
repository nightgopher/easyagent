package main

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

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
	l.RemoteAccess.Generation++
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
			l.Error = "无法生成配对二维码"
			return
		}
		l.RemoteAccess.Bitmap, err = ui.DecodeBitmap(bitmap)
		if err != nil {
			l.Error = "无法显示配对二维码"
			return
		}
		l.RemoteAccess.Payload = string(data)
		l.RemoteAccess.Expires, _ = time.Parse(time.RFC3339, str(object(v)["expires_at"]))
	})
}

func (a *preview) liveRemoteAccessSettings(c *ui.Context) {
	s, l := &a.Settings, a.Live
	if !s.host().Local {
		a.note(c, "请在运行 EasyAgent 的那台电脑上打开此设置，生成手机配对二维码。")
		return
	}
	m := object(l.Data["remote-access"])
	if s.RelayURL == "" {
		s.RelayURL = str(m["relay_url"])
		if s.RelayURL == "" {
			s.RelayURL = "https://150.5.143.32"
		}
	}
	enabled, online := boolean(m["enabled"]), boolean(m["online"])
	busy := l.Loading["remote-save"] || l.Loading["remote-pair"] || l.Loading["remote-revoke"]
	label := "未开启"
	if enabled {
		label = "正在连接中继…"
	}
	if online {
		label = "已连接 · 可从手机访问"
	}
	statusBorder := c.Theme().Border
	if online {
		statusBorder = c.Theme().Accent.Alpha(.30)
	}
	ui.Column(c.Key("remote-access-status-card")).Padding(16).Gap(10).Radius(10).Background(c.Theme().Surface.Alpha(.88)).Border(1, statusBorder).Children(func() {
		ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
			a.expertIconTile(c, "globe")
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.tr(label)).FontSize(15).FontWeight(600)
					if online {
						a.accentBadge(c, "在线")
					} else if enabled {
						a.businessBadge(c, "连接中")
					} else {
						a.businessBadge(c, "未开启")
					}
				})
				a.note(c, "手机与电脑之间端到端加密。中继转发加密流量；配对后手机可以查看会话和发送消息。电脑需要保持开机并运行 EasyAgent。")
			})
		})
		if message := str(m["error"]); message != "" {
			a.note(c, message)
		}
		if message := l.ResourceErrors["remote-access"]; message != "" {
			a.text(c, message).TextColor(c.Theme().Danger)
		}
		if !enabled {
			a.input(c, "中继地址", &s.RelayURL, "https://中继地址", false)
			a.input(c, "接入码（首次连接时填写）", &s.RelayRegistrationKey, "由中继管理员提供", true)
			a.note(c, "默认中继当前为灰度开放，接入码由管理员发放。暂无接入码时，可在同一局域网或 Tailscale 下使用手机「填写主机地址」直连，或自托管中继后填写自建地址与接入码。")
		}
		button := "开启远程访问"
		if enabled {
			button = "关闭远程访问"
		}
		a.action(c, button).Disabled(busy).AlignSelf(ui.Start).OnClick(func() {
			payload := map[string]any{"enabled": !enabled, "relay_url": s.RelayURL, "registration_key": s.RelayRegistrationKey}
			s.RelayRegistrationKey = ""
			a.clearRemotePair()
			l.Versions["remote-access"]++
			l.Loading["remote-access"] = false
			a.operation("remote-save", "POST", "/remote-access", payload, func(v any) { l.Data["remote-access"] = v })
		})
	})
	if enabled {
		ui.Column(c.Key("remote-access-pair-card")).Padding(16).Gap(10).Margin(8, 0, 0, 0).Radius(10).Background(c.Theme().Surface.Alpha(.88)).Border(1, c.Theme().Border).Children(func() {
			a.heading(c, "配对手机")
			a.action(c, "生成配对二维码").Disabled(!online || busy).AlignSelf(ui.Start).OnClick(a.beginRemotePair)
			r := &l.RemoteAccess
			if r.Bitmap != nil && time.Now().Before(r.Expires) {
				ui.Image(c, r.Bitmap).Size(240, 240).AlignSelf(ui.Start).Label("手机配对二维码")
				a.note(c, "在手机 EasyAgent 中选择“扫码配对电脑”。二维码 5 分钟内有效，只能使用一次，请勿分享给他人。")
				ui.Row(c).Gap(8).Children(func() {
					a.action(c, "复制配对码").OnClick(func() { c.WriteClipboard(r.Payload); c.Toast("已复制，请在手机配对页面粘贴") })
					a.action(c, "取消配对").OnClick(a.clearRemotePair)
				})
			} else if r.Bitmap != nil {
				a.note(c, "配对码已过期，请重新生成。")
			}
		})
	}
	ui.Column(c.Key("remote-access-devices-card")).Padding(16).Gap(8).Margin(8, 0, 0, 0).Radius(10).Background(c.Theme().Surface.Alpha(.88)).Border(1, c.Theme().Border).Children(func() {
		a.heading(c, "已配对设备")
		devices := list(m["devices"])
		if len(devices) == 0 {
			a.note(c, "还没有配对设备。")
		}
		for _, value := range devices {
			d := object(value)
			id, name := str(d["id"]), str(d["name"])
			ui.Row(c.Key(id)).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, name).Grow(1).MinWidth(0)
				a.action(c, "撤销").Disabled(busy).TextColor(c.Theme().Danger).OnClick(func() {
					l.Confirm = &nativeConfirmation{"撤销“" + name + "”？", "此手机将立即断开连接，再次访问需要重新扫码配对。", func() {
						l.Versions["remote-access"]++
						l.Loading["remote-access"] = false
						a.operation("remote-revoke", "DELETE", "/remote-access/devices/"+url.PathEscape(id), nil, func(v any) { l.Data["remote-access"] = v })
					}}
				})
			})
		}
	})
	a.liveDirectAccessSettings(c)
}

// liveDirectAccessSettings 渲染直连卡片：让同一可信网络里的其他设备用
// 「服务地址 + 令牌」直接连接这台电脑的本地核心。
func (a *preview) liveDirectAccessSettings(c *ui.Context) {
	s, l := &a.Settings, a.Live
	busy := l.Loading[directAccessLoading]
	direct := l.Config.DirectAccess
	ui.Column(c.Key("direct-access-card")).Padding(16).Gap(10).Margin(8, 0, 0, 0).Radius(10).Background(c.Theme().Surface.Alpha(.88)).Border(1, c.Theme().Border).Children(func() {
		a.heading(c, "直连")
		if message := l.Direct.Error; message != "" {
			a.text(c, message).TextColor(c.Theme().Danger)
		}
		if direct != nil && direct.Enabled {
			address := "http://" + direct.listen()
			config := *direct
			a.note(c, "其他设备在「运行主机」中填写下面的地址和令牌即可连接这台电脑。任务以你的登录用户身份在这台电脑上执行，等同于本人在此使用 EasyAgent。")
			ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				a.text(c, address).Grow(1).MinWidth(0)
				a.action(c, "复制地址").Disabled(busy).OnClick(func() { c.WriteClipboard(address); c.Toast("已复制地址") })
			})
			if status := l.Core.DirectStatus(); status != "" {
				a.text(c, status).TextColor(c.Theme().Danger)
			}
			if message := l.Direct.TokenErr; message != "" {
				a.text(c, "直连令牌无法读取："+message).TextColor(c.Theme().Danger)
			}
			ui.Row(c).Wrap().Gap(8).Children(func() {
				a.action(c, "复制地址和令牌").Disabled(busy || l.Direct.Token == "").OnClick(func() {
					c.WriteClipboard("地址：" + address + "\n令牌：" + l.Direct.Token)
					c.Toast("已复制。令牌等同于这台电脑的登录权限，请勿转发")
				})
				a.action(c, "重新生成令牌").Disabled(busy).OnClick(func() {
					l.Confirm = &nativeConfirmation{"重新生成直连令牌？", "之前分享的令牌立即失效，已连接的设备需要改用新令牌。", func() { a.applyDirectAccess(&config, true) }}
				})
			})
			a.danger(c, "关闭直连").Disabled(busy).AlignSelf(ui.Start).OnClick(func() {
				l.Confirm = &nativeConfirmation{"关闭直连？", "之前分享的地址和令牌立即失效，其他设备将无法再连接这台电脑。", func() { a.applyDirectAccess(nil, false) }}
			})
			return
		}
		a.note(c, "让同一网络里的其他电脑或手机直接连接这台电脑。核心会额外监听你选的网卡地址，本机使用不受影响。")
		if !l.Direct.Loaded {
			a.note(c, "正在读取本机网卡地址…")
		} else if len(l.Direct.Addresses) == 0 {
			a.note(c, "未找到可用的网卡地址，请连接网络后重新打开此页。")
		}
		selected := s.DirectAddress
		if selected == "" && len(l.Direct.Addresses) > 0 {
			selected = l.Direct.Addresses[0].IP
		}
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for _, candidate := range l.Direct.Addresses {
				label := candidate.IP
				if candidate.Tailnet {
					label += " · Tailscale"
				}
				ip := candidate.IP
				selectedButton(c, a.action(c, label), ip == selected).OnClick(func() { s.DirectAddress = ip })
			}
		})
		a.note(c, "连接使用明文 HTTP，只应在可信网络（如 Tailscale）中开启；在公共网络下请保持关闭。")
		a.action(c, "开启直连").Disabled(busy || len(l.Direct.Addresses) == 0).AlignSelf(ui.Start).OnClick(a.enableDirectAccess)
	})
}
