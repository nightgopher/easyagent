package main

import (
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

func (a *preview) needsConversationSetup(s *session) bool {
	return !phoneClient && a.Live != nil && a.Live.Connected && a.Settings.host().Local &&
		s.ExternalAgent == "" && s.AgentID == "" && s.TeamID == "" && s.SelectedExpertID == "" && s.Application != "business" &&
		s.Model == "" && str(object(a.Live.Data["models"])["source"]) == "unconfigured"
}

func (a *preview) openConversationSetup() {
	s := &a.Settings
	s.OnboardingPath, s.ModelTab = "", "chat"
	s.OnboardingDismissed, s.OnboardingCompleted = false, false
	a.openSettings("models")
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

// Start with a fresh draft whenever the user chooses a different service.
// Existing saved profiles are kept by the host.
func (a *preview) setOnboardingService(provider string) {
	s := &a.Settings
	s.Provider, s.BaseURL, s.APIKey, s.Model = provider, "", "", ""
	a.clearModelCheck()
	switch provider {
	case SettingCopyZhipuProvider:
		s.BaseURL = SettingCopyZhipuBaseURL
		if len(zhipuModelPresets) > 0 {
			s.Model = zhipuModelPresets[0]
		}
	case SettingCopyVolcProvider:
		s.BaseURL = SettingCopyVolcBaseURL
	case SettingCopyMagpieProvider:
		s.BaseURL = SettingCopyMagpieBaseURL
	case SettingCopyDeepSeekProvider:
		s.BaseURL, s.Model = SettingCopyDeepSeekBaseURL, "deepseek-chat"
	case SettingCopyOpenAIProvider, SettingCopyOpenAIResponsesProvider:
		s.BaseURL = SettingCopyOpenAIBaseURL
	case "Anthropic":
		s.BaseURL = "https://api.anthropic.com"
	}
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
		a.refreshCodexStatus()
		a.refreshAccountSharing("codex")
	case "coding-plan":
		s.Mode = SettingCopyDesktopMode
		if s.Provider != SettingCopyZhipuProvider && s.Provider != SettingCopyVolcProvider {
			a.setOnboardingService(SettingCopyZhipuProvider)
		}
	case "api-key":
		s.Mode = SettingCopyDesktopMode
		if s.Provider == SettingCopyZhipuProvider || s.Provider == SettingCopyVolcProvider {
			a.setOnboardingService("OpenAI 兼容服务 / 网关")
		}
	}
}

func (a *preview) finishConversationSetup(testDraft bool) {
	a.closeSettings()
	if a.Settings.Open {
		return
	}
	a.Settings.OnboardingForce, a.Settings.OnboardingCompleted = false, false
	a.Settings.OnboardingPath = ""
	if s := a.current(); testDraft && s.Draft == "" {
		s.Draft = a.tr(onboardingTestPrompt)
	}
	a.ReturnToComposer = true
}

func (a *preview) onboardingAssistants() {
	l := a.Live
	ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
		a.primary("使用 ChatGPT 账号").OnClick(tap(func() { a.selectOnboardingPath("chatgpt") }))
		a.note("登录后选择模型，无需填写 API Key。")
	})
	ui.Divider()
	ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
		a.settingsTitle("本机助手")
		ui.Spacer()
		a.action("重新检测").Disabled(live(func() bool { return l.Loading["external-agents"] })).OnClick(tap(func() { a.resource("external-agents", "/external-agents") }))
		a.action("管理助手").OnClick(tap(func() { a.openSettings("external-agents") }))
	})
	a.note("使用各自的账号和额度。选择后回到对话，点击发送才会交给助手。")
	agents := live(func() []nativeExternalAgentStatus {
		var result []nativeExternalAgentStatus
		if l.ResourceErrors["external-agents"] == "" {
			for _, item := range a.externalAgentsList() {
				if item.Installed && item.Enabled {
					result = append(result, item)
				}
			}
		}
		return result
	})
	ui.Show(live(func() bool { return len(agents()) == 0 }), func() {
		a.note(live(func() string {
			switch {
			case l.Loading["external-agents"]:
				return "正在检测本机助手…"
			case l.ResourceErrors["external-agents"] != "":
				return "暂时无法检测，请重试。"
			default:
				return "还没有检测到已启用的助手。"
			}
		}))
	})
	ui.For(agents, externalAgentCardKey, func(agent nativeExternalAgentStatus) {
		ui.Row().Style(style.Align(style.Center), style.Gap(10), style.Padding(4, 0)).Children(func() {
			ui.Text(agent.Name).Style(style.FontSize(14), style.FontWeight(500), style.MinWidth(100))
			if agent.needsLogin() {
				a.note(agent.LoginHint)
				return
			}
			label := a.tr("试用") + " " + agent.Name
			if agent.AuthStatus == "configured" {
				if agent.ID == "codex" {
					a.note("已登录")
				} else {
					a.note("已检测到配置")
				}
				label = a.tr("使用") + " " + agent.Name
			} else {
				a.note("登录状态待确认")
			}
			ui.Spacer()
			a.action(label).Disabled(live(func() bool { return l.Loading["external-agents"] || l.configBusy() })).OnClick(tap(func() { a.startExternalAgentChat(agent.ID) }))
		})
	})
	ui.Divider()
	a.action("其他接入方式").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.selectOnboardingPath("more") }))
	a.note("API Key、兼容网关或国内 Coding Plan")
}

func (a *preview) modelOnboardingWizard() {
	s, l := &a.Settings, a.Live
	busy := derived(func() bool { return l.configBusy() || l.Loading["model-check"] || l.Loading["model-default"] })
	configured := derived(func() bool {
		return str(object(l.Data["models"])["source"]) != "unconfigured" && str(object(l.Data["models"])["source"]) != ""
	})
	currentModel := derived(func() string { return str(object(object(l.Data["models"])["current"])["id"]) })

	ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
		a.settingsTitle("选择对话方式")
		ui.Spacer()
		a.action("稍后设置").OnClick(tap(func() { a.finishConversationSetup(false) }))
		a.action("切换到完整设置").OnClick(tap(func() {
			s.OnboardingForce = false
			s.OnboardingDismissed = true
			s.OnboardingCompleted = false
			a.loadSettingsPage()
		}))
	})

	// Step 3: Configured & ready to send first message.
	ui.Show(live(func() bool { return !(s.OnboardingCompleted && configured.Get()) }), func() {
		ui.Show(live(func() bool { return !(s.OnboardingPath == "") }), func() {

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
					a.note("登录 ChatGPT 账号后，选择并启用一个模型。")
					a.codexSettings()
					return

				case "more":
					a.settingsTitle("其他接入方式")
					a.action("API Key 或网关").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.selectOnboardingPath("api-key") }))
					a.note("OpenAI、Anthropic、DeepSeek 或自定义服务地址")
					a.action("我有国内 Coding Plan").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.selectOnboardingPath("coding-plan") }))
					a.note("支持智谱和火山引擎的 Coding Plan。")
					a.note("暂时没有账号也可以先写草稿，稍后再接入。")
					return
				case "coding-plan":
					ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
						for _, provider := range []string{SettingCopyZhipuProvider, SettingCopyVolcProvider} {
							selectedButton(a.action(provider), live(func() bool { return s.Provider == provider })).Disabled(busy.Get).OnClick(tap(func() {
								if s.Provider != provider {
									a.setOnboardingService(provider)
								}
							}))
						}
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
					a.dropdown("模型服务", &s.Provider, []string{"OpenAI 兼容服务 / 网关", SettingCopyOpenAIProvider, SettingCopyOpenAIResponsesProvider, "Anthropic", SettingCopyDeepSeekProvider, SettingCopyMagpieProvider}).OnChange(tap(func() {
						a.setOnboardingService(s.Provider)
					}))
					a.input("服务地址", &s.BaseURL, "https://api.deepseek.com/v1", false).OnChange(tap(func() { s.APIKey = ""; a.clearModelCheck() }))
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

			a.onboardingAssistants()
		})
	}, func() {

		a.settingsTitle("已保存模型设置")
		ui.Show(live(func() bool { return currentModel.Get() != "" }), func() { a.note(currentModel.Get) })
		a.note("回到对话开始第一件事，也可以先填入测试问题，检查能否收到回复。")
		ui.Row().Style(style.Gap(10), style.Wrap(true)).Children(func() {
			a.primary("返回对话").OnClick(tap(func() { a.finishConversationSetup(false) }))
			ui.Show(live(func() bool { return a.current().Draft == "" }), func() {
				a.action("填入测试问题").OnClick(tap(func() { a.finishConversationSetup(true) }))
			})
		})
		return

	})
}
