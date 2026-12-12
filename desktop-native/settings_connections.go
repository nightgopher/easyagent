package main

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) mcpSettings() {
	s := &a.Settings
	projectKey := derived(func() string { return s.host().ID + "\x00" + s.Workspace })
	s.ProjectTrust = s.ProjectTrustByWorkspace[projectKey.Peek()]
	ui.Row().Style(style.Align(style.Center)).Children(func() {
		a.settingsTitle("MCP 工具连接")
		ui.Spacer()
		a.action("刷新").OnClick(tap(func() { s.message("演示工具目录已刷新。") }))
	})
	a.note("连接配置属于当前服务主机。项目配置需显式信任后才可执行。")
	ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() { a.input("项目工作区", &s.Workspace, "服务主机上的绝对路径", false) })
		a.action("读取").OnClick(tap(func() { s.message("已读取演示工作区，没有访问文件系统。") }))
	})
	ui.Row().Style(style.Padding(10, 0), style.Gap(12)).Children(func() {
		label := "项目配置 · 未信任"
		if s.ProjectTrust {
			label = "项目配置 · 已信任"
		}
		a.text(label).Style(style.FontSize(12), style.Grow(1))
		button := "信任此项目"
		if s.ProjectTrust {
			button = "撤销信任"
		}
		a.action(button).Disabled(live(func() bool { return strings.TrimSpace(s.Workspace) == "" })).OnClick(tap(func() {
			s.ProjectTrust = !s.ProjectTrust
			s.ProjectTrustByWorkspace[projectKey.Get()] = s.ProjectTrust
			s.message("仅更新演示项目的信任状态。")
		}))
	})
	count := 0
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, server := range s.Servers {
		if server.Host != s.host().ID || (server.Scope == "项目" && server.Workspace != s.Workspace) {
			continue
		}
		count++
		ui.Column().Key(server.Scope+server.Name).Style(style.Gap(10), style.Padding(12), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8)).Children(func() {
			e := ui.ButtonBase().Label(live(func() string { return "工具服务：" + server.Name })).Style(style.Justify(style.Start), style.Gap(8)).OnClick(tap(func() { server.Expanded = !server.Expanded }))
			e.Children(func() {
				name := "chevron-right"
				if server.Expanded {
					name = "chevron-down"
				}
				icon(name)
				ui.Text(live(func() string { return server.Name })).Style(style.FontSize(13), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.MaxLines(1))
				ui.Text(live(func() string { return server.Scope + " · " + server.Transport })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				state := "已停用"
				if server.Enabled {
					state = "演示就绪"
				}
				a.text(state).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
			})
			ui.Show(live(func() bool { return server.Expanded }), func() {

				ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
					a.action("修改配置").OnClick(tap(func() {
						s.loadServer(server)
						s.message("已载入演示配置。")
					}))
					ui.For(indexedItems(func() []string { return []string{"重新连接", "刷新工具"} }), func(entry indexed[string]) int { return entry.Index }, func(entry indexed[string]) {
						_, label := entry.Index, entry.Item

						a.action(label).OnClick(tap(func() { s.message("演示工具状态已更新，未执行真实连接。") }))

					})
					enabled := "启用"
					if server.Enabled {
						enabled = "停用"
					}
					a.action(enabled).OnClick(tap(func() { server.Enabled = !server.Enabled }))
					trusted := "信任服务"
					if server.Trusted {
						trusted = "撤销信任"
					}
					a.action(trusted).OnClick(tap(func() { server.Trusted = !server.Trusted }))
					ui.Show(live(func() bool { return server.Transport != "stdio" }), func() {

						authorized := "授权登录"
						if server.Authorized {
							authorized = "退出授权"
						}
						a.action(authorized).OnClick(tap(func() {
							server.Authorized = !server.Authorized
							s.message("仅切换演示授权状态，没有发起真实登录。")
						}))

					})
					a.action("删除").Style(style.TextColor(style.Palette.Danger)).OnClick(tap(func() { s.confirmServerDelete(server) }))
				})
				ui.Row().Children(func() {
					ui.Text("demo_read").Style(style.Font("monospace"), style.FontSize(12), style.Grow(1))
					checkbox(&server.Tool, a.tr("启用工具"))
				})
				a.note("示例只读工具，用于检查工具开关和配置交互。")

			})
		})
	}
	if count == 0 {
		a.heading("接入你的第一个工具服务")
		a.note("下方填写名称与标准 MCP 配置，可使用本机命令或远程服务。")
	}
	a.heading("添加或修改 MCP 服务")
	a.dropdown("配置范围", &s.Scope, []string{"个人", "项目"})
	a.input("服务名称", &s.MCPName, "例如 filesystem", false)
	ui.Row().Children(func() {
		title := "工具连接配置"
		button := "高级 JSON"
		if s.Advanced {
			title = "高级 JSON"
			button = "返回表单"
		}
		a.text(title).Style(style.FontSize(13), style.FontWeight(600))
		ui.Spacer()
		a.action(button).OnClick(tap(s.toggleAdvanced))
	})
	ui.Show(live(func() bool { return s.Advanced }), func() {

		a.multiline("标准 MCP 配置", &s.JSON, 6, 12)

	}, func() {

		a.dropdown("连接方式", &s.Transport, []string{"stdio", "http"})
		ui.Show(live(func() bool { return s.Transport == "stdio" }), func() {

			a.input("启动命令", &s.Command, "npx", false)
			a.multiline("命令参数 · 每行一个", &s.Args, 3, 6)

		}, func() {

			a.input("工具服务地址", &s.URL, "https://example.com/mcp", false)

		})
		flatButton("chevron-right", live(func() string { return a.tr("环境变量 / 请求头与超时") })).Style(style.Justify(style.Start), style.When(live(func() bool { return s.MCPExtra }), style.TextColor(style.Palette.Accent))).OnClick(tap(func() { s.MCPExtra = !s.MCPExtra }))
		ui.Show(live(func() bool { return s.MCPExtra }), func() {
			a.multiline("每行 KEY=VALUE", &s.Variables, 3, 6)
			a.input("超时（毫秒）", &s.Timeout, "30000", false)

		})
		checkbox(&s.Trust, a.tr("信任此服务"))

	})
	a.note("保存演示配置不会自动信任项目，不会执行命令或创建网络连接。")
	a.primary("保存配置").Disabled(live(func() bool { return strings.TrimSpace(s.MCPName) == "" })).OnClick(tap(s.saveMCP))
	ui.DialogFor(modalFor(&s.ConfirmServer, func() bool { return true }), func(name string, panel ui.Element) {
		a.text("删除演示工具服务？").Style(style.FontSize(18), style.FontWeight(600))
		ui.Text(name).Style(style.Font("monospace"))
		a.note("只删除当前预览的配置，正式 MCP 服务不受影响。")
		ui.Row().Style(style.Gap(10)).Children(func() {
			a.action("取消").OnClick(tap(func() { s.ConfirmServer = "" }))
			a.primary("确认删除").OnClick(tap(s.deleteServer))
		})
	})
}
func (s *settingsState) toggleAdvanced() {
	if s.Advanced {
		if strings.TrimSpace(s.JSON) == "" {
			s.Advanced, s.Error = false, ""
			return
		}
		if err := s.importMCPToForm(); err != nil {
			s.Error = err.Error()
			return
		}
		s.Error = ""
		return
	}
	if s.MCPEditName == "" && s.MCPName == "" && s.Command == "" && s.URL == "" && s.Args == "" && s.Variables == "" && s.MCPBase == nil {
		s.JSON, s.Advanced, s.Error = "", true, ""
		return
	}
	config, err := s.mcpFormConfig()
	if err != nil {
		s.Error = err.Error()
		return
	}
	// Updating one selected service must not drop the rest of an imported file.
	var root map[string]any
	_ = json.Unmarshal([]byte(s.JSON), &root)
	if servers, ok := root["mcpServers"].(map[string]any); ok && s.MCPImportName != "" && strings.TrimSpace(s.MCPName) != "" {
		if _, exists := servers[s.MCPName]; exists && s.MCPName != s.MCPImportName {
			s.Error = "JSON 中已有同名服务，请使用不同名称。"
			return
		}
		delete(servers, s.MCPImportName)
		servers[s.MCPName] = config
		s.MCPImportName = s.MCPName
		config = root
	}
	b, _ := json.MarshalIndent(config, "", "  ")
	s.JSON, s.Advanced, s.Error = string(b), true, ""
}
func (a *preview) capabilitySettings() {
	s := &a.Settings
	ui.Show(live(func() bool { return s.CapabilityTab == "" }), func() {

		s.CapabilityTab = "mine"

	})
	ui.Row().Style(style.Gap(6), style.Margin(0, 0, 12, 0)).Children(func() {
		tabs := []struct{ id, label string }{
			{"mine", "我的技能"},
			{"market", "市场"},
		}
		ui.For(indexedItems(func() []struct {
			id    string
			label string
		} {
			return tabs
		}), func(entry indexed[struct {
			id    string
			label string
		}]) int {
			return entry.Index
		}, func(entry indexed[struct {
			id    string
			label string
		}]) {
			_, t := entry.Index, entry.Item
			selected := derived(func() bool { return s.CapabilityTab == t.id })
			a.action(t.label).OnClick(tap(func() {
				s.CapabilityTab = t.id
			})).Style(style.When(live(func() bool { return (selected.Get()) }), style.TextColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.1))))
		})
	})

	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch s.CapabilityTab {
	case "market":
		a.skillSettings()
	default:
		a.heading("我的技能")
		a.note("本机/主机个人技能目录与项目目录中的技能。文件变更后新建会话生效。")
		var installed []*demoSkill
		for _, skill := range s.Skills {
			if skill.Installed {
				installed = append(installed, skill)
			}
		}
		ui.Show(live(func() bool { return len(installed) == 0 }), func() {

			a.note("当前没有已安装的技能，可前往「市场」子视图安装新技能。")
			a.action("去技能市场安装").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { s.CapabilityTab = "market" }))

		}, func() {

			ui.For(indexedItems(live(func() []*demoSkill { return installed })), func(row indexed[*demoSkill]) int { return row.Index }, func(row indexed[*demoSkill]) {
				_, skill := row.Index, row.Item

				ui.Row().Style(style.Padding(10, 16), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					ui.Column().Style(style.Gap(4)).Children(func() {
						a.text(live(func() string { return skill.Title })).Style(style.FontSize(13), style.FontWeight(500))
						ui.Text(live(func() string { return skill.Name })).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						a.note(live(func() string { return skill.Description }))
					})
					ui.Spacer()
					a.action("卸载").OnClick(tap(func() { s.ConfirmSkill = skill.Name }))
				})

			})

		})
	}
}
func (a *preview) feishuSettings() {
	c := ui.Current()
	s := &a.Settings
	ui.Column().Style(style.Gap(8), style.Padding(18, 0), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 1, 0)).Children(func() {
		a.text("配置所在主机").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Row().Children(func() {
			ui.Text(live(func() string { return s.host().Name })).Style(style.FontSize(16), style.FontWeight(500))
			ui.Spacer()
			a.action("刷新状态").OnClick(tap(func() { s.message("飞书演示状态已刷新。") }))
		})
		a.note("配置与配对均针对这台主机，消息由这里的 Agent 处理。")
	})
	ui.Show(live(func() bool { return s.host().Local }), func() {

		a.heading("快速绑定（扫码登录）")
		a.note("使用飞书手机客户端扫码授权，保存后启动飞书机器人。此预览未接入授权服务。")
		ui.Show(live(func() bool { return !s.QR }), func() {

			a.primary("扫码绑定飞书机器人").OnClick(tap(func() {
				s.QR = true
				s.QRAuthorized = false
				s.Error = "预览未连接授权服务，没有可用的真实二维码。"
			}))

		}, func() {

			ui.Box().Style(style.Width(192), style.Height(192)).Style(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Column().Style(style.Padding(14), style.Gap(12), style.Align(style.Center)).Children(func() {
					icon("link")
					a.text("尚未生成授权二维码").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
			})
			ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
				a.action("取消扫码").OnClick(tap(func() { s.QR = false; s.QRAuthorized = false; s.Error = "" }))
				a.action("演示扫码确认").OnClick(tap(func() {
					s.QRAuthorized = true
					s.Error = ""
					s.message("已进入模拟授权完成状态，没有进行真实授权。")
				}))
			})
			ui.Show(live(func() bool { return s.QRAuthorized }), func() {

				a.primary("确认保存授权凭据").OnClick(tap(func() {
					s.QR = false
					s.FeishuSaved = true
					s.AppID = "cli_preview_demo"
					s.message("演示凭据已确认，真实授权尚未接入。")
				}))

			})

		})
		a.heading("飞书连接（本机）")
		status := "已停止"
		if s.Bridge {
			status = "运行中（演示）"
		}
		a.note(live(func() string { return a.tr("当前状态：") + a.tr(status) }))
		action := "启动飞书机器人"
		if s.Bridge {
			action = "停止飞书机器人"
		}
		a.action(action).Disabled(live(func() bool { return !s.FeishuSaved })).OnClick(tap(func() {
			s.Bridge = !s.Bridge
			s.message("仅切换演示桥接状态，未启动或停止实际进程。")
		}))

	}, func() {

		a.heading("服务状态")
		ui.Box().Style(style.Columns(style.Repeat(3, style.Fr(1))), style.Gap(20)).Children(func() {
			ui.For(indexedItems(func() []string { return []string{"Agent", "飞书连接", "服务托管"} }), func(entry indexed[string]) int { return entry.Index }, func(entry indexed[string]) {
				_, service := entry.Index, entry.Item

				ui.Column().Style(style.Gap(6)).Children(func() {
					a.text(service).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					a.text("未连接 · 演示").Style(style.FontSize(13))
				})

			})
		})
		a.note("开机后台运行（linger）：未启用 · 演示")

	})
	a.heading("自建应用凭据（高级）")
	a.input("App ID", &s.AppID, "cli_…", false).ReadOnly(live(func() bool { return s.FeishuSaved }))
	a.input("App Secret", &s.AppSecret, "演示输入（不保存）", true)
	a.note("此预览不保存真实密钥，仅用于检查表单和状态变化。")
	a.primary("保存并重启机器人").Disabled(live(func() bool {
		return strings.TrimSpace(s.AppID) == "" || (!s.FeishuSaved && strings.TrimSpace(s.AppSecret) == "")
	})).OnClick(tap(func() {
		s.FeishuSaved = true
		s.AppSecret = ""
		s.Bridge = true
		s.message("演示配置已应用，没有保存密钥或重启真实桥接。")
	}))
	a.heading("使用者配对")
	ui.Show(live(func() bool { return s.Pairing }), func() {

		a.text("私聊机器人发送以下指令").Style(style.FontSize(12))
		command := "/pair PREVIEW-ONLY"
		ui.Row().Style(style.Gap(10)).Children(func() {
			textInput(&command).ReadOnly(true).Label("私聊配对指令").Style(style.Grow(1), style.Font("monospace"))
			a.action("复制").OnClick(tap(func() {
				c.WriteClipboard(command)
				s.message("演示配对指令已复制，不能用于真实机器人。")
			}))
		})
		a.note("这是无效的演示配对码，不会绑定账号。")
		a.action("隐藏指令").OnClick(tap(func() { s.Pairing = false }))

	}, func() {

		a.note("尚未配对")
		a.action("查看私聊配对指令").Disabled(live(func() bool { return !s.FeishuSaved })).OnClick(tap(func() { s.Pairing = true }))

	})
}

func (s *settingsState) loadServer(server *demoServer) {
	s.MCPName, s.Scope = server.Name, server.Scope
	config := map[string]any{}
	for k, v := range server.Config {
		config[k] = v
	}
	if len(config) == 0 {
		config["type"] = server.Transport
		if server.Transport == "stdio" {
			config["command"] = "demo-command"
		} else {
			config["url"] = "https://example.invalid/mcp"
		}
	}
	config["trust"] = server.Trusted
	b, _ := json.MarshalIndent(config, "", "  ")
	s.JSON = string(b)
	s.Advanced = true
	s.toggleAdvanced()
}

func (s *settingsState) confirmServerDelete(server *demoServer) {
	s.ConfirmServer, s.ConfirmScope, s.ConfirmHost, s.ConfirmWorkspace = server.Name, server.Scope, server.Host, server.Workspace
}
func (s *settingsState) deleteServer() {
	for i, server := range s.Servers {
		if server.Name == s.ConfirmServer && server.Scope == s.ConfirmScope && server.Host == s.ConfirmHost && server.Workspace == s.ConfirmWorkspace {
			s.Servers = append(s.Servers[:i], s.Servers[i+1:]...)
			break
		}
	}
	s.ConfirmServer = ""
	s.message("演示配置已删除。")
}

func (a *preview) feishuShortcut() {
	ui.Show(live(func() bool { return !a.Settings.Preferences.HideFeishuShortcut }), func() {
		flatButton("feishu", a.tr("飞书")).OnClick(tap(func() { a.openSettings("feishu") }))
	})
}
func (a *preview) connectorSettings() {
	s := &a.Settings
	info := func() map[string]any {
		if a.Live == nil {
			return nil
		}
		return object(a.Live.Data["feishu"])
	}
	status := derived(func() string {
		if l := a.Live; l != nil {
			m := info()
			switch {
			case l.Loading["feishu"]:
				return "正在读取…"
			case !l.Connected:
				return "主机未连接"
			case l.ResourceErrors["feishu"] != "" || len(m) == 0:
				return "读取失败"
			case boolean(m["managed"]):
				return "由运行主机管理"
			case !boolean(m["secret_configured"]):
				return "未配置"
			case !boolean(object(m["bridge"])["running"]):
				return "已停止"
			case !boolean(m["paired"]):
				return "运行中 · 待配对"
			default:
				return "运行中 · 已配对"
			}
		}
		if s.Bridge {
			return "运行中"
		}
		return "未配置"
	})
	unavailable := live(func() bool {
		return a.Live != nil && (!a.Live.Connected || a.Live.Loading["feishu"] || a.Live.ResourceErrors["feishu"] != "" || len(info()) == 0)
	})
	a.settingsCard("feishu-summary", func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			icon("feishu")
			a.settingsTitle("飞书").Label("飞书连接器")
			ui.Text(status.Get).Label("飞书连接状态").Style(style.FontSize(11), style.SingleLine(true), style.Padding(3, 7), style.Radius(5),
				style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.TextMuted),
				style.When(live(func() bool { return status.Get() == "运行中 · 已配对" }), style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent)),
				style.When(live(func() bool { return status.Get() == "读取失败" }), style.TextColor(style.Palette.Danger)))
			ui.Spacer()
			a.action(live(func() string {
				if status.Get() == "未配置" {
					return "配置飞书"
				}
				return "管理飞书"
			})).Disabled(unavailable).OnClick(tap(func() { a.openSettings("feishu") }))
		})
		if l := a.Live; l != nil {
			a.note(live(func() string {
				m := info()
				switch status.Get() {
				case "主机未连接":
					return "连接运行主机后即可管理飞书机器人。"
				case "正在读取…":
					return "正在获取机器人配置和配对状态。"
				case "读取失败":
					return "暂时无法读取飞书配置，请点击上方「刷新」重试。"
				case "未配置":
					return "用飞书扫码绑定机器人，完成配对后即可通过私聊提交任务。"
				}
				label, name := str(m["app_id"]), str(m["name"])
				if probe := object(l.Data["feishu-probe"]); str(probe["app_id"]) == str(m["app_id"]) && str(probe["name"]) != "" {
					name = str(probe["name"])
				}
				if name != "" {
					label = strings.TrimSuffix(name+" · "+label, " · ")
				}
				if last := str(object(m["bridge"])["last_message"]); last != "" {
					label += "   最近消息 " + last
				}
				return label
			}))
			ui.Show(live(func() bool { return !unavailable() && boolean(info()["secret_configured"]) }), func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					a.action("测试连接").Disabled(live(func() bool { return l.Loading["feishu-probe"] })).OnClick(tap(func() {
						delete(l.Data, "feishu-probe")
						a.operation("feishu-probe", "POST", "/settings/feishu/probe", map[string]any{}, func(v any) { l.Data["feishu-probe"] = v })
					}))
					ui.Show(live(func() bool { return !boolean(info()["managed"]) }), func() {
						running := func() bool { return boolean(object(info()["bridge"])["running"]) }
						a.action(live(func() string {
							if running() {
								return "停止机器人"
							}
							return "启动机器人"
						})).Disabled(live(func() bool { return l.Loading["bridge"] })).OnClick(tap(func() {
							run := func(action string) {
								a.operation("bridge", "POST", "/settings/feishu/bridge/"+action, map[string]any{}, func(v any) { l.Data["feishu"] = v })
							}
							if running() {
								a.requestConfirmation("停止飞书机器人", "停止后将无法接收新消息，正在等待的回报可能中断。", func() { run("stop") })
							} else {
								run("restart")
							}
						}))
					})
					a.note(live(func() string {
						if l.Loading["feishu-probe"] {
							return "正在检测…"
						}
						if l.ResourceErrors["feishu-probe"] != "" {
							return "连接失败，请检查凭据和网络。"
						}
						if m := object(l.Data["feishu-probe"]); str(m["app_id"]) == str(info()["app_id"]) && len(m) > 0 {
							return "机器人凭据有效"
						}
						return ""
					}))
				})
			})
			a.connectorRole()
		}
		a.preferenceRow("显示在首页侧边栏", "仅控制入口是否显示，不影响机器人运行。", func() {

			show := ui.NewSignal(!s.Preferences.HideFeishuShortcut)
			label := a.tr("显示在首页侧边栏")
			ui.Switch(show, "").Label(label).OnChange(tap(func() {
				s.Preferences.HideFeishuShortcut = !show.Peek()
				if !s.savePreferences() {
					s.Preferences.HideFeishuShortcut = show.Peek()
					show.Set(!show.Peek())
				}
			}))
		}).Style(style.BorderWidth(0), style.Padding(10, 0, 0, 0))
	})
}
