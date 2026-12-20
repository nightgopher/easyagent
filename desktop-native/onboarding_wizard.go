package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const onboardingTestPrompt = "你好，请用一句话自我介绍，确认连接正常。"

func modelIncompleteHint(mode, baseURL, model string, easyCodeLoggedIn bool) string {
	switch mode {
	case SettingCopyDesktopMode:
		var missing []string
		if strings.TrimSpace(baseURL) == "" {
			missing = append(missing, "服务地址")
		}
		if strings.TrimSpace(model) == "" {
			missing = append(missing, "默认模型")
		}
		if len(missing) == 0 {
			return ""
		}
		return "请先填写：" + strings.Join(missing, "、")
	case SettingCopyEasyCodeMode:
		if !easyCodeLoggedIn && strings.TrimSpace(model) == "" {
			return "请先完成 EasyCode 飞书登录并选择默认模型"
		}
		if !easyCodeLoggedIn {
			return "请先完成 EasyCode 飞书登录"
		}
		if strings.TrimSpace(model) == "" {
			return "请先选择默认模型"
		}
		return ""
	default:
		return ""
	}
}

func (a *preview) shouldShowModelOnboarding() bool {
	if a.Live == nil || !a.Settings.host().Local || phoneClient {
		return false
	}
	s := &a.Settings
	if s.OnboardingDismissed {
		return false
	}
	if s.OnboardingForce || s.OnboardingCompleted {
		return true
	}
	return str(object(a.Live.Data["models"])["source"]) == "unconfigured"
}

func (a *preview) selectOnboardingPath(path string) {
	s := &a.Settings
	s.OnboardingPath = path
	s.OnboardingCompleted = false
	s.ModelShowChatGPT = false
	a.clearModelCheck()
	switch path {
	case "chatgpt":
		s.ModelShowChatGPT = true
	case "coding-plan":
		s.Mode = SettingCopyDesktopMode
		if s.Provider != SettingCopyZhipuProvider && s.Provider != SettingCopyVolcProvider {
			s.Provider = SettingCopyZhipuProvider
		}
		if s.Provider == SettingCopyZhipuProvider {
			s.BaseURL = SettingCopyZhipuBaseURL
			if strings.TrimSpace(s.Model) == "" && len(zhipuModelPresets) > 0 {
				s.Model = zhipuModelPresets[0]
			}
		} else {
			s.BaseURL = SettingCopyVolcBaseURL
		}
	case "api-key":
		s.Mode = SettingCopyDesktopMode
		if s.Provider != SettingCopyMagpieProvider && (strings.TrimSpace(s.BaseURL) == "" || s.Provider == SettingCopyZhipuProvider || s.Provider == SettingCopyVolcProvider || s.BaseURL == "http://localhost:4001") {
			s.Provider, s.BaseURL, s.APIKey, s.Model = SettingCopyMagpieProvider, SettingCopyMagpieBaseURL, "", ""
		}
	}
}

func (a *preview) sendOnboardingTestMessage() {
	s := &a.Settings
	s.OnboardingForce = false
	s.OnboardingCompleted = false
	s.OnboardingPath = ""
	s.Open = false
	session := a.current()
	a.sendLivePrompt(session, onboardingTestPrompt, onboardingTestPrompt, nil)
}

func (a *preview) modelOnboardingWizard() {
	s, l := &a.Settings, a.Live
	busy := derived(func() bool { return l.configBusy() || l.Loading["model-check"] || l.Loading["model-default"] })
	configured := derived(func() bool {
		return str(object(l.Data["models"])["source"]) != "unconfigured" && str(object(l.Data["models"])["source"]) != ""
	})
	currentModel := derived(func() string { return str(object(object(l.Data["models"])["current"])["id"]) })

	ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
		a.settingsTitle("快速配置模型")
		ui.Spacer()
		a.action("切换到完整设置").OnClick(tap(func() {
			s.OnboardingForce = false
			s.OnboardingDismissed = true
			s.OnboardingCompleted = false
		}))
	})

	// Step 3: Configured & ready to send first message.
	ui.Show(live(func() bool { return !(s.OnboardingCompleted && configured.Get()) }), func() {
		ui.Show(live(func() bool { return !(s.OnboardingPath == "") }), func() {
			a.note("第 2 步 / 共 3 步：完成当前路径的必要配置。")
			ui.Row().Style(style.Gap(8)).Children(func() {
				a.action("返回重选来源").OnClick(tap(func() {
					s.OnboardingPath = ""
					s.ModelShowChatGPT = false
					a.clearModelCheck()
				}))
			})

			remountOn(live(func() string { return s.OnboardingPath }), func() {
				switch s.OnboardingPath {
				case "chatgpt":
					a.note("在下方完成 ChatGPT 账号登录并启用模型，授权成功后即可直接开始对话。")
					a.codexSettings()
					return

				case "none":
					ui.Column().Style(style.Padding(16), style.Gap(10), style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
						ui.Text(live(func() string { return a.tr("如何快速获得可用模型") })).Style(style.FontSize(14), style.FontWeight(600))
						a.note("1. 国内用户推荐：开通智谱 GLM Coding Plan（open.bigmodel.cn）或火山引擎 Coding Plan（console.volcengine.com），创建 API Key 后回来选「我有国内 Coding Plan」。")
						a.note("2. 已有 ChatGPT Plus/Pro 订阅：直接回来选「我有 ChatGPT 订阅」一键授权登录，免配 Key。")
						a.note("3. 已有 OpenAI / Anthropic / 本地网关：回来选「我有 OpenAI / 兼容 API Key」填写地址与密钥。")
						ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
							a.primary("我有国内 Coding Plan").OnClick(tap(func() { a.selectOnboardingPath("coding-plan") }))
							a.action("我有 ChatGPT 订阅").OnClick(tap(func() { a.selectOnboardingPath("chatgpt") }))
							a.action("我有 API Key").OnClick(tap(func() { a.selectOnboardingPath("api-key") }))
						})
					})
					return

				case "coding-plan":
					ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
						selectedButton(a.action(SettingCopyZhipuProvider), live(func() bool { return s.Provider == SettingCopyZhipuProvider })).Disabled(busy.Get).OnClick(tap(func() {
							s.Provider = SettingCopyZhipuProvider
							s.BaseURL = SettingCopyZhipuBaseURL
							if strings.TrimSpace(s.Model) == "" && len(zhipuModelPresets) > 0 {
								s.Model = zhipuModelPresets[0]
							}
							a.clearModelCheck()
						}))
						selectedButton(a.action(SettingCopyVolcProvider), live(func() bool { return s.Provider == SettingCopyVolcProvider })).Disabled(busy.Get).OnClick(tap(func() {
							s.Provider = SettingCopyVolcProvider
							s.BaseURL = SettingCopyVolcBaseURL
							s.Model = ""
							a.clearModelCheck()
						}))
					})
					ui.Show(live(func() bool { return s.Provider == SettingCopyZhipuProvider }), func() {

						a.note("服务地址已自动填好。套餐与 API Key 可在智谱开放平台（open.bigmodel.cn）的 Coding Plan 页面获取。")

					}, func() {

						a.note("服务地址已自动填好。API Key 与接入点/模型 ID 可在火山方舟控制台（console.volcengine.com）的 Coding Plan 页面获取。")

					})
					a.input("API Key", &s.APIKey, "粘贴你的 Coding Plan API Key", true).OnChange(tap(a.clearModelCheck))
					a.input("默认模型", &s.Model, "选择常用模型或填写模型 ID", false)
					ui.Show(live(func() bool { return s.Provider == SettingCopyZhipuProvider }), func() {

						ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
							ui.For(indexedItems(live(func() []string { return zhipuModelPresets })), func(row indexed[string]) int { return row.Index }, func(row indexed[string]) {
								_, preset := row.Index, row.Item

								name := derived(func() string { return preset })
								selectedButton(a.action(name.Get), live(func() bool { return s.Model == name.Get() })).Disabled(busy.Get).OnClick(tap(func() { s.Model = name.Get() }))

							})
						})

					})

				case "api-key":
					a.dropdown("模型服务", &s.Provider, []string{SettingCopyMagpieProvider, SettingCopyDeepSeekProvider, SettingCopyOpenAIProvider, SettingCopyOpenAIResponsesProvider, "Anthropic", "OpenAI 兼容服务 / 网关"}).OnChange(tap(func() {

						s.APIKey = ""
						a.clearModelCheck()
						switch s.Provider {
						case SettingCopyMagpieProvider:
							s.BaseURL = SettingCopyMagpieBaseURL
							s.Model = ""
						case SettingCopyDeepSeekProvider:
							s.BaseURL = SettingCopyDeepSeekBaseURL
							if strings.TrimSpace(s.Model) == "" {
								s.Model = "deepseek-chat"
							}
						case SettingCopyOpenAIProvider, SettingCopyOpenAIResponsesProvider:
							s.BaseURL = SettingCopyOpenAIBaseURL
						case "Anthropic":
							s.BaseURL = "https://api.anthropic.com"
						default:
							s.BaseURL = "http://localhost:4001"
						}
					}))
					a.input("服务地址", &s.BaseURL, "https://api.deepseek.com/v1", false).OnChange(tap(a.clearModelCheck))
					a.input("API Key", &s.APIKey, "粘贴你的 API Key", true).OnChange(tap(a.clearModelCheck))
					a.input("默认模型", &s.Model, "例如 deepseek-chat / gpt-5.2 / claude-sonnet-4-6", false)
				}

				running := derived(func() bool {
					running := false
					for _, session := range a.Sessions {
						running = running || session.Running || session.Pending || session.Sending
					}
					return running
				})
				missingHint := derived(func() string { return modelIncompleteHint(s.Mode, s.BaseURL, s.Model, l.EasyCode.LoggedIn) })
				incomplete := derived(func() bool { return missingHint.Peek() != "" })
				ui.Row().Style(style.Gap(10), style.Wrap(true), style.Margin(10, 0, 0, 0)).Children(func() {
					a.primary("应用并连接").Disabled(live(func() bool { return busy.Peek() || l.Connecting || incomplete.Peek() || running.Peek() })).OnClick(tap(func() {
						s.OnboardingCompleted = true
						a.applyLiveModel()
					}))
					ui.Show(live(func() bool { return s.Provider != SettingCopyZhipuProvider }), func() {

						a.action("检测连接").Disabled(live(func() bool { return busy.Peek() || strings.TrimSpace(s.BaseURL) == "" })).OnClick(tap(a.checkLiveModel))

					})
				})
				a.note(missingHint.Get)
				ui.Show(busy.Get, func() { a.note("正在应用模型配置并重连…") })
			})
		}, func() {

			a.note("第 1 步 / 共 3 步：选择你当前拥有的模型来源，只需按步骤填写必要信息。")
			paths := []struct {
				ID, Title, Desc string
			}{
				{"chatgpt", "我有 ChatGPT 订阅", "使用 Plus / Pro 账号直接登录授权，无需单独购买 API Key。"},
				{"coding-plan", "我有国内 Coding Plan", "支持智谱 GLM Coding Plan、火山引擎 Coding Plan，填好密钥即可直连。"},
				{"api-key", "我有 OpenAI / 兼容 API Key", "使用 OpenAI、Anthropic 或其他兼容接口的服务地址与 API Key。"},
				{"none", "暂时没有模型账号", "查看获取方式与入门建议，准备好后再回来继续。"},
			}
			ui.For(indexedItems(func() []struct {
				ID    string
				Title string
				Desc  string
			} {
				return paths
			}), func(entry indexed[struct {
				ID    string
				Title string
				Desc  string
			}]) int {
				return entry.Index
			}, func(entry indexed[struct {
				ID    string
				Title string
				Desc  string
			}]) {
				_, item := entry.Index, entry.Item
				p := item
				ui.Column().Key("onboarding-"+p.ID).Style(style.Padding(14), style.Gap(6), style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
					ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						ui.Text(live(func() string { return a.tr(p.Title) })).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
						a.primary("选择").Label("选择向导路径：" + p.Title).OnClick(tap(func() { a.selectOnboardingPath(p.ID) }))
					})
					a.note(p.Desc)
				})
			})
			return

		})
	}, func() {

		a.note("第 3 步 / 共 3 步：模型已就绪，可以开始第一条对话。")
		ui.Column().Style(style.Padding(16), style.Gap(10), style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
			title := derived(func() string {
				title := "模型连接已生效"
				if currentModel.Peek() != "" {
					title = fmt.Sprintf("模型连接已生效 · 当前默认模型：%s", currentModel.Peek())
				}
				return title
			})
			ui.Text(live(func() string { return a.tr(title.Peek()) })).Style(style.FontSize(14), style.FontWeight(600))
			a.note("点击下方按钮将自动发送一条问候测试，确认能正常收到回复。")
			ui.Row().Style(style.Gap(10), style.Wrap(true)).Children(func() {
				a.primary("发送测试消息并开始对话").Disabled(live(func() bool { return !l.Connected || busy.Peek() })).OnClick(tap(a.sendOnboardingTestMessage))
				a.action("返回工作区").OnClick(tap(func() {
					s.OnboardingCompleted = false
					s.OnboardingPath = ""
					s.Open = false
				}))
			})
		})
		return

	})
}
