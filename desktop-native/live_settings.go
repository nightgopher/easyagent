package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) connectionLabel() string {
	l := a.Live
	if l.Connecting {
		return "正在连接…"
	}
	if l.Connected {
		return "已连接"
	}
	return "未连接"
}
func (a *preview) operation(key, method, path string, body any, done func(any)) {
	l := a.Live
	if l.Loading[key] {
		return
	}
	l.Loading[key] = true
	delete(l.ResourceErrors, key)
	epoch, ctx, b := l.epoch, l.hostCtx, l.Client
	go func() {
		var v any
		var err error
		if b == nil {
			err = errors.New("尚未连接运行主机")
		} else {
			err = b.request(ctx, method, path, body, &v)
		}
		a.post(epoch, func() {
			l.Loading[key] = false
			if err != nil {
				a.reportLiveError(err)
				l.ResourceErrors[key] = l.Error
				return
			}
			if !l.CredentialRepair {
				l.Error = ""
			}
			if done != nil {
				done(v)
			}
		})
	}()
}
func (a *preview) loadSettingsPage() {
	l := a.Live
	if a.Settings.Tab == "models" && a.Settings.host().Local && (a.Settings.Mode == SettingCopyEasyCodeMode || l.Config.Model.Mode == "easycode") {
		a.refreshEasyCodeStatus()
		if l.Config.Model.Mode == "easycode" {
			a.refreshEasyCodeModels()
		}
	}
	if a.Settings.Tab == "models" && a.Settings.host().Local && !a.shouldShowModelOnboarding() {
		a.refreshCodexStatus()
		a.refreshAccountSharing("codex")
		a.refreshAccountSharing("easycode")
	}
	if l.Client == nil {
		return
	}
	s := &a.Settings
	if s.Tab == "models" && !s.host().Local && l.Client != nil &&
		!l.Loading["provider-settings"] && l.Data["provider-settings"] == nil && l.ResourceErrors["provider-settings"] == "" {
		a.operation("provider-settings", "GET", "/settings/provider", nil, func(v any) {
			s.applyRemoteProviderSettings(v)
		})
	}
	switch s.Tab {
	case "workflows":
		a.resource("workflows", "/dynamic-workflows")
	case "hooks":
		a.loadHookSettings(false)
	case "remote-access":
		if s.host().Local {
			a.resource("remote-access", "/remote-access")
			a.refreshDirectAccess()
		}
	case "permissions":
		a.resource("permissions", "/settings/permissions")
		if !l.Loading["tool-discovery-save"] {
			a.resource("tool-discovery", "/settings/tool-discovery")
		}
		if !l.Loading["builtin-tools-save"] {
			a.resource("builtin-tools", "/settings/builtin-tools")
		}
	case "agents":
		a.refreshTeams()
		if s.Business.ExpertTab == "market" {
			a.loadExpertMarket()
		}
	case "memory-knowledge":
		a.refreshBusiness()
		if s.Business.Tab == "profile" {
			a.resource("profile", "/profile")
		}
		if s.Business.Tab == "embedding" {
			s.Business.EmbeddingLoaded = false
			a.operation("embedding-load", "GET", "/knowledge/embeddings", nil, func(v any) { s.Business.setEmbedding(v) })
		}
		if s.Business.Tab == "memories" {
			a.loadAgentMemories()
		}
	case "teams":
		a.refreshTeams()
	case "models":
		a.refreshModels()
		if a.shouldShowModelOnboarding() && !l.Loading["external-agents"] {
			a.resource("external-agents", "/external-agents")
		}
		if !phoneClient && s.ModelTab == "embedding" && !s.Business.EmbeddingLoaded {
			a.operation("embedding-load", "GET", "/knowledge/embeddings", nil, func(v any) { s.Business.setEmbedding(v) })
		}
		if !phoneClient && (s.ModelTab == "decision" || s.ModelTab == "asr") && !s.ModelServicesLoaded {
			a.loadModelServices()
		}
	case "usage":
		a.resource("usage", "/usage/summary")
	case "experiments":
		a.resource("computer", "/computer/settings")
	case "mcp":
		a.loadMCPStatus(false)
	case "capabilities":
		a.refreshSkillLists()
		a.resource("companions", "/companions")
	case "steward", "connectors":
		if !s.DelegationDirty {
			delete(l.Data, "business-delegation")
		}
		a.resource("steward-policy", "/settings/steward")
		if s.Tab == "connectors" {
			a.resource("connector-mcp", "/mcp"+query(map[string]string{"workspace": s.Workspace}))
			a.resource("feishu", "/settings/feishu")
			a.resource("business-agents", "/agents")
		} else {
			a.refreshModels()
		}
	case "feishu":
		a.resource("feishu", "/settings/feishu")
	case "external-agents":
		a.resource("external-agents", "/external-agents")
		a.resource("permissions", "/settings/permissions")
	case "skillMarket":
		a.searchMarket()
		a.marketRead("installed", "/skills/market/installed", nil)
		a.marketRead("sections", "/skills/market/sections", nil)
	}
}
func (a *preview) saveLiveDefaultModel(model string) {
	if strings.TrimSpace(model) == "" {
		return
	}
	currentInfo := object(object(a.Live.Data["models"])["current"])
	provider := str(currentInfo["provider"])
	payload := map[string]any{
		"model": strings.TrimSpace(model),
	}
	if provider != "" {
		payload["provider"] = provider
	}
	a.operation("model-default", "PUT", "/models/default", payload, func(v any) {
		a.Settings.message("已保存主机默认模型（需重启核心生效）")
		a.refreshModels()
	})
}

// remoteProviderSettings renders the 远程主机「模型连接（远程）」card: it reads
// and writes the connected host's provider connection via GET/PUT
// /settings/provider, so the model plane can be re-pointed without SSH.
func (a *preview) remoteProviderSettings() {
	s := &a.Settings
	l := a.Live
	a.heading("模型连接（远程）")
	ui.Show(live(func() bool { return l.Loading["provider-settings"] }), func() {

		a.note("正在读取…")

	})
	if errText, bad := l.ResourceErrors["provider-settings"]; bad && errText != "" {
		a.note("读取失败：" + errText + "。远程主机核心需要升级到包含 /settings/provider 的版本。")
		return
	}
	ui.Show(live(func() bool { return !(l.Data["provider-settings"] == nil) }), func() {
		a.dropdown("提供方", &s.RemoteProvider, []string{"magpie", "openai", "openai-responses", "anthropic"}).OnChange(tap(func() {
			s.RemoteAPIKey = ""
			if s.RemoteProvider == "magpie" && s.RemoteBaseURL == "" {
				s.RemoteBaseURL = SettingCopyMagpieBaseURL
			}
		}))
		a.input("接口地址", &s.RemoteBaseURL, "留空保持不变（可选）", false)
		a.input("API 密钥", &s.RemoteAPIKey, "留空保持不变", true)
		a.input("模型", &s.RemoteModel, "模型 ID", false)
		ui.Show(live(func() bool { return s.RemoteKeySet }), func() {

			a.note(live(func() string { return "已保存密钥（" + s.RemoteKeyHint + "）；留空保留现有密钥。" }))

		})
		a.action("保存").Disabled(live(func() bool { return l.Loading["provider-save"] })).OnClick(tap(func() { a.saveRemoteProviderSettings() }))
		a.note("保存后新会话立即使用新连接；进行中的会话仍使用原连接。")
	}, func() {

		return

	})
}

func (a *preview) saveRemoteProviderSettings() {
	s := &a.Settings
	payload := map[string]any{
		"provider": s.RemoteProvider,
		"base_url": strings.TrimSpace(s.RemoteBaseURL),
		"api_key":  strings.TrimSpace(s.RemoteAPIKey),
		"model":    strings.TrimSpace(s.RemoteModel),
	}
	a.operation("provider-save", "PUT", "/settings/provider", payload, func(v any) {
		s.applyRemoteProviderSettings(v)
		s.message("已保存。新会话将使用新连接；进行中的会话仍使用原连接。")
		s.RemoteAPIKey = ""
	})
}

func (a *preview) liveSettingsPage() {
	l := a.Live
	// The settings view remounts the page on tab changes.
	switch a.Settings.Tab {
	case "shortcuts":
		a.shortcutSettings()
	case "steward":
		a.stewardSettings()
	case "web-ai":
		a.researchPanel()
	case "connectors":
		a.connectorSettings()
	case "external-agents":
		a.externalAgentsSettings()
	case "workflows":
		a.liveWorkflowSettings()
	case "hooks":
		a.liveHookSettings()
	case "remote-access":
		a.liveRemoteAccessSettings()
	case "agents":
		a.businessSettings()
	case "teams":
		a.teamSettings()
	case "memory-knowledge":
		a.memoryKnowledgeSettings()
	case "permissions":
		a.livePermissionSettings()
		a.liveBuiltinToolSettings()
		a.toolDiscoverySettings()
	case "general":
		a.generalSettings()
		a.note("会话、草稿、主机和桌面对话模型配置保存在此原生应用的数据目录。桌面对话模型 API Key 与主机密钥保存在 macOS 钥匙串；判断和识别服务配置由运行主机保存。EasyCode 登录凭据保存在仅当前用户可访问的目录。")
		a.action("打开应用数据目录").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { go mygo.Shell.OpenPath(l.Dir) }))
	case "appearance":
		a.appearanceSettings()
	case "speech":
		a.speechSettings()
	case "models":
		if phoneClient {
			a.liveModelSettings()
		} else {
			a.unifiedModelSettings()
		}
	case "connections":
		a.liveConnectionSettings()
	case "usage":
		a.liveUsageSettings()
	case "experiments":
		a.liveComputerSettings()
	case "mcp":
		a.liveMCPSettings()
	case "capabilities":
		a.liveCapabilitySettings()
	case "skillMarket":
		a.liveMarketSettings()
	case "feishu":
		a.liveFeishuSettings()
	}
}
func (a *preview) modelServiceTabs() {
	s := &a.Settings
	ui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
		ui.For(indexedItems(func() []businessChoice {
			return []businessChoice{{"chat", "对话"}, {"decision", "判断"}, {"asr", "语音识别"}, {"tts", "语音朗读"}, {"embedding", "向量检索"}}
		}), func(entry indexed[businessChoice]) int { return entry.Index }, func(entry indexed[businessChoice]) {
			_, tab := entry.Index, entry.Item

			btn := a.action(live(func() string { return tab.Label })).Style(style.When(live(func() bool { return (s.ModelTab == tab.ID || s.ModelTab == "" && tab.ID == "chat") }), style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent)))

			btn.OnClick(tap(func() {
				if s.ModelTab == tab.ID || s.ModelTab == "" && tab.ID == "chat" {
					return
				}
				if a.Live.Loading["model-services-save"] {
					return
				}
				next := func() {
					s.ModelTab = tab.ID
					s.Notice, s.Error = "", ""
					if tab.ID == "embedding" && !s.Business.EmbeddingLoaded {
						a.operation("embedding-load", "GET", "/knowledge/embeddings", nil, func(v any) { s.Business.setEmbedding(v) })
					}
					if (tab.ID == "decision" || tab.ID == "asr") && !s.ModelServicesLoaded {
						a.loadModelServices()
					}
				}
				if s.ModelServicesLoaded && s.ModelServices != s.SavedModelServices {
					a.requestConfirmation("放弃未保存的修改？", "当前模型服务设置尚未保存，切换将丢弃这些修改。", func() {
						s.ModelServices = s.SavedModelServices
						a.businessNavigate(next)
					})
				} else {
					a.businessNavigate(next)
				}
			}))

		})
	})
}

func (a *preview) unifiedModelSettings() {
	s := &a.Settings
	ui.Show(live(func() bool { return s.ModelTab != "" && s.ModelTab != "chat" || !a.shouldShowModelOnboarding() }), a.modelServiceTabs)
	remountOn(live(func() string { return s.ModelTab }), func() {
		switch s.ModelTab {
		case "decision", "asr":
			a.modelServicesSettings(s.ModelTab)
		case "tts":
			a.note("朗读由当前设备提供，不使用运行主机的模型配置。")
			a.speechSettings()
		case "embedding":
			a.embeddingSettings()
		default:
			a.liveModelSettings()
		}
	})
}

func (a *preview) loadModelServices() {
	a.operation("model-services-load", "GET", "/settings/model-services", nil, func(v any) {
		m := object(v)
		s := &a.Settings
		s.ModelServices = modelServicesForm{
			JevModel: str(m["jev_model"]), JevBaseURL: str(m["jev_base_url"]), JevKeySet: boolean(m["jev_api_key_set"]),
			ASRModel: str(m["asr_model"]), ASRBaseURL: str(m["asr_base_url"]), ASRKeySet: boolean(m["asr_api_key_set"]),
			Observe: boolean(m["jev_observe_triage"]),
		}
		s.SavedModelServices = s.ModelServices
		s.ModelServicesLoaded = true
	})
}

func (a *preview) modelServicesSettings(tab string) {
	s, l := &a.Settings, a.Live
	if tab == "decision" {
		a.heading("判断模型")
		a.note("开启观察后，选中会话的新消息内容将发送到所选判断模型服务（含其上游），用于分类；观察模式只记录判断，不会静默消息，也不会代替审批。关闭后不再发送。")
	} else {
		a.heading("语音识别")
		a.note("语音输入由当前运行主机发送至所配置的识别服务。")
	}
	ui.Show(live(func() bool { return !(!s.ModelServicesLoaded) }), func() {
		v := &s.ModelServices
		busy := derived(func() bool { return l.Loading["model-services-save"] })
		if tab == "decision" {
			a.input("判断模型", &v.JevModel, "留空使用主机默认值", false).Disabled(busy.Get)
			a.input("判断服务地址", &v.JevBaseURL, "留空使用主机默认值", false).Disabled(busy.Get)
			a.input("判断服务密钥", &v.JevAPIKey, "留空保留已保存的密钥", true).Disabled(busy.Get)
			ui.Show(live(func() bool { return v.JevKeySet }), func() {

				a.note("已保存判断服务密钥。")

			})
			checkbox(&v.Observe, "允许观察选中会话的新消息").Disabled(busy.Get)
		} else {
			a.input("识别模型", &v.ASRModel, "留空使用主机默认值", false).Disabled(busy.Get)
			a.input("识别服务地址", &v.ASRBaseURL, "留空使用主机默认值", false).Disabled(busy.Get)
			a.input("识别服务密钥", &v.ASRAPIKey, "留空保留已保存的密钥", true).Disabled(busy.Get)
			ui.Show(live(func() bool { return v.ASRKeySet }), func() {

				a.note("已保存识别服务密钥。")

			})
		}
		a.note("这里显示已保存的配置；环境变量可能覆盖配置，实际生效值以主机为准。更换服务地址会清除原地址保存的密钥，请同时填写新密钥。")
		ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
			a.primary("保存模型服务").Disabled(busy.Get).OnClick(tap(func() {
				var payload map[string]any
				if tab == "decision" {
					payload = map[string]any{"jev_model": v.JevModel, "jev_base_url": v.JevBaseURL, "jev_api_key": v.JevAPIKey, "jev_observe_triage": v.Observe}
				} else {
					payload = map[string]any{"asr_model": v.ASRModel, "asr_base_url": v.ASRBaseURL, "asr_api_key": v.ASRAPIKey}
				}
				a.saveModelServices(payload)
			}))
			ui.Show(live(func() bool { return tab == "decision" && v.JevKeySet || tab == "asr" && v.ASRKeySet }), func() {

				a.action("清除已保存密钥").Disabled(live(func() bool { return busy.Peek() || s.ModelServices != s.SavedModelServices })).OnClick(tap(func() {
					a.requestConfirmation("清除已保存密钥？", "此操作会清除主机上保存的密钥；环境变量中的密钥不受影响。", func() {
						key := "clear_jev_api_key"
						if tab == "asr" {
							key = "clear_asr_api_key"
						}
						a.saveModelServices(map[string]any{key: true})
					})
				}))

			})
		})
	}, func() {

		if errText := l.ResourceErrors["model-services-load"]; errText != "" {
			a.note("读取模型服务配置失败：" + errText + "。请确认主机支持模型服务设置接口。")
		} else if l.Loading["model-services-load"] {
			a.note("正在读取配置…")
		} else {
			a.note("尚未读取模型服务配置。")
		}
		a.action("重新读取模型服务").Disabled(live(func() bool { return l.Loading["model-services-load"] })).OnClick(tap(a.loadModelServices))
		return

	})
}

func (a *preview) saveModelServices(payload map[string]any) {
	a.operation("model-services-save", "PUT", "/settings/model-services", payload, func(v any) {
		a.Settings.ModelServicesLoaded = false
		a.Settings.ModelServices = modelServicesForm{}
		a.Settings.SavedModelServices = modelServicesForm{}
		a.Settings.message("模型服务配置已保存，正在重新读取。")
		a.loadModelServices()
	})
}

func (a *preview) liveModelSettings() {
	ui.Show(live(func() bool { return !(a.shouldShowModelOnboarding()) }), func() {
		s := &a.Settings
		l := a.Live
		busy := derived(func() bool { return l.configBusy() || l.Loading["model-check"] || l.Loading["model-default"] })
		ui.Show(live(func() bool { return s.host().Local && !phoneClient }), func() {

			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				a.note("新手可使用分步向导快速接入模型。")
				ui.Spacer()
				ui.Show(live(func() bool {
					return s.Mode != SettingCopyDesktopMode && s.Mode != SettingCopyEasyCodeMode && !s.ModelShowChatGPT
				}), func() {
					a.action("配置全局模型").Style(style.AlignSelf(style.Start)).OnClick(tap(func() {
						s.Mode = "在桌面客户端配置"
						if s.Model == "" {
							s.Model = str(object(object(l.Data["models"])["current"])["id"])
						}
						a.clearModelCheck()
					}))
				})
				a.action("打开新手向导").OnClick(tap(func() {
					s.OnboardingForce = true
					s.OnboardingDismissed = false
					s.OnboardingCompleted = false
					s.OnboardingPath = ""
					if l.Client != nil {
						a.resource("external-agents", "/external-agents")
					}
				}))
			})

		})
		a.settingsCard("model-overview", func() {
			ui.Row().Style(style.Align(style.Center)).Children(func() {
				a.settingsTitle(live(func() string { return SettingCopyGlobalModelConfig + a.dirtySuffix() }))
				ui.Spacer()
				a.action(SettingCopyRefreshModels).Disabled(live(func() bool { return busy.Peek() || l.Loading["model-list"] })).OnClick(tap(a.refreshModels))
			})
			currentInfo := derived(func() map[string]any { return object(object(l.Data["models"])["current"]) })
			defaultModel := derived(func() string {
				defaultModel := str(currentInfo.Peek()["id"])
				if defaultModel == "" {
					defaultModel = "尚未读取"
				}
				return defaultModel
			})
			ui.Show(live(func() bool { return s.DefaultModelChoice == "" && defaultModel.Get() != "尚未读取" }), func() {

				s.DefaultModelChoice = defaultModel.Peek()

			})
			ui.Column().Style(style.Gap(8)).Children(func() {
				ui.Row().Style(style.Gap(12), style.Wrap(true), style.Align(style.Center)).Children(func() {
					ui.Text(live(func() string { return a.tr(SettingCopyDefaultModel) })).Style(style.FontSize(13), style.FontWeight(500))
					ui.Show(live(func() bool { return len(l.Models) > 0 }), func() {

						choices := derived(func() []string { return l.Models })
						ui.Show(live(func() bool { return s.DefaultModelChoice == "" }), func() {

							s.DefaultModelChoice = choices.Peek()[0]

						})
						a.selectControl("选择主机默认模型", &s.DefaultModelChoice, choices.Peek()).Style(style.Width(280), style.MaxWidth(320), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(32)).Disabled(busy.Get)

					}, func() {

						a.input("", &s.DefaultModelChoice, "填写模型 ID", false).Label("主机默认模型")

					})
					a.primary(SettingCopySaveDefaultModel).Disabled(live(func() bool { return busy.Peek() || strings.TrimSpace(s.DefaultModelChoice) == "" })).OnClick(tap(func() {
						a.saveLiveDefaultModel(s.DefaultModelChoice)
					}))
				})
				if discoveryError := str(object(l.Data["models"])["discovery_error"]); discoveryError != "" {
					a.note("模型拉取失败: " + discoveryError)
				}
			})
			a.preferenceRow(SettingCopyCurrentModel, live(func() string { return a.current().Model }), func() {
				a.note(live(func() string {
					provider := str(currentInfo.Get()["provider"])
					if provider == "" {
						return "主机" + a.connectionLabel()
					}
					return provider + " · 主机" + a.connectionLabel()
				}))
			})
			a.note(SettingCopyModelNote)
		})
		ui.Show(live(func() bool { return str(object(l.Data["models"])["source"]) == "unconfigured" && s.host().Local }), func() {

			a.note(unconfiguredModelNotice)

		})
		ui.Show(live(func() bool { return !(!s.host().Local) }), func() {
			a.settingsCard("model-sources", func() {
				a.settingsTitle("模型服务")
				a.modelSourceSelector(busy.Get)
			})
			ui.Show(live(func() bool { return !(s.ModelShowChatGPT) }), func() {
				ui.Show(live(func() bool { return s.Mode == SettingCopyDesktopMode }), func() {

					a.savedModelProfiles()

				})
				ui.Column().Style(style.Gap(12)).Disabled(busy.Get).Children(func() {
					ui.Show(live(func() bool { return s.Mode == "在桌面客户端配置" }), func() {

						ui.Row().Style(style.Gap(16), style.Wrap(true)).Children(func() {
							for index := 0; index < 4; index++ {
								ui.Column().Key(index).Style(style.Basis(220), style.Grow(1), style.MinWidth(180)).Children(func() {
									switch index {
									case 0:
										a.dropdown("模型服务", &s.Provider, []string{SettingCopyMagpieProvider, "OpenAI 兼容服务 / 网关", SettingCopyOpenAIResponsesProvider, "Anthropic", SettingCopyDeepSeekProvider, SettingCopyOpenAIProvider, SettingCopyZhipuProvider, SettingCopyVolcProvider}).OnChange(tap(func() {

											s.APIKey = ""
											a.clearModelCheck()
											if s.Provider == SettingCopyMagpieProvider {
												s.BaseURL = SettingCopyMagpieBaseURL
												s.Model = ""
												return
											}
											// 切到预设服务时把仍是各家默认占位的地址替换为对应端点，已有自定义地址不动
											if s.Provider == SettingCopyZhipuProvider || s.Provider == SettingCopyVolcProvider || s.Provider == SettingCopyOpenAIProvider || s.Provider == SettingCopyOpenAIResponsesProvider || s.Provider == SettingCopyDeepSeekProvider {
												switch s.BaseURL {
												case "", SettingCopyMagpieBaseURL, "http://localhost:4001", "https://api.anthropic.com", SettingCopyZhipuBaseURL, SettingCopyVolcBaseURL, SettingCopyOpenAIBaseURL, SettingCopyDeepSeekBaseURL:
													switch s.Provider {
													case SettingCopyZhipuProvider:
														s.BaseURL = SettingCopyZhipuBaseURL
													case SettingCopyVolcProvider:
														s.BaseURL = SettingCopyVolcBaseURL
													case SettingCopyDeepSeekProvider:
														s.BaseURL = SettingCopyDeepSeekBaseURL
													default:
														s.BaseURL = SettingCopyOpenAIBaseURL
													}
												}
											}
										}))
									case 1:
										placeholder := live(func() string {
											switch s.Provider {
											case SettingCopyMagpieProvider:
												return SettingCopyMagpieBaseURL
											case "Anthropic":
												return "https://api.anthropic.com"
											case SettingCopyZhipuProvider:
												return SettingCopyZhipuBaseURL
											case SettingCopyVolcProvider:
												return SettingCopyVolcBaseURL
											case SettingCopyDeepSeekProvider:
												return SettingCopyDeepSeekBaseURL
											case SettingCopyOpenAIProvider, SettingCopyOpenAIResponsesProvider:
												return SettingCopyOpenAIBaseURL
											}
											return "http://localhost:4001"
										})
										a.input("服务地址", &s.BaseURL, placeholder, false).Label("全局模型服务地址").OnChange(tap(a.clearModelCheck))
									case 2:
										placeholder := live(func() string {
											if s.Provider == SettingCopyZhipuProvider {
												return "填写模型 ID，或从下方常用模型选择"
											}
											return "填写模型 ID，或检测连接后选择"
										})
										a.input("默认模型", &s.Model, placeholder, false).Label("全局默认模型")
									case 3:
										placeholder := live(func() string {
											provider := desktopModelProviderID(s.Provider)
											target := modelConfig{Provider: provider, BaseURL: s.BaseURL}
											profile, saved := availableModelProfiles(l.Config)[modelProfileID(target)]
											if l.Config.Model.HasKey && sameModelCredentialTarget(l.Config.Model, target) || saved && profile.HasKey && sameModelCredentialTarget(profile, target) {
												return "留空保留已存入钥匙串的密钥"
											}
											return "首次配置请输入 API Key"
										})
										a.input("API Key", &s.APIKey, placeholder, true).OnChange(tap(a.clearModelCheck))
									}
								})
							}
						})
						nativeDisclosure("reasoning-settings", "高级设置 · 思考与流式响应", func() {
							remountOn(live(func() string { return s.Provider }), func() {
								choices := []string{"沿用模型默认", "开启思考", "关闭思考"}
								if s.Provider == "Anthropic" {
									choices = append(choices, "自适应思考")
								}
								a.dropdown("思考模式", &s.Thinking, choices)
								ui.Show(live(func() bool { return s.Provider == "Anthropic" && thinkingMode(s.Thinking) == "enabled" }), func() {
									a.input("思考预算（token）", &s.ThinkingBudget, "至少 1024，例如 4096", false)
								})
								if s.Provider != "Anthropic" {
									a.dropdown("推理强度", &s.ReasoningEffort, []string{"沿用模型默认", "none", "minimal", "low", "medium", "high", "xhigh", "max"})
								}
							})
							a.input("流空闲超时", &s.StreamIdleTimeout, "默认 300s；例如 5m", false)
							a.note("留空沿用模型默认；仅对支持的模型开启思考，可能增加耗时和 token。adaptive 仅供支持它的 Anthropic 模型使用。")
						})
						a.note("配置适用于此 Mac 的本地 Agent。密钥保存在 macOS 钥匙串；远程 Agent 的访问令牌在运行主机中配置。")
						ui.Show(live(func() bool { return s.Provider == SettingCopyOpenAIProvider }), func() {

							a.note("OpenAI API Key 使用 API 账户计费；ChatGPT 订阅登录请使用下方登录入口。")

						})

					}, func() {
						ui.Show(live(func() bool { return s.Mode == SettingCopyEasyCodeMode }), func() {

							a.note("使用飞书登录 EasyCode，无需单独配置网关；模型使用所登录账号的额度。")

						}, func() {

							a.note("读取 ~/.easyagent/config.yaml、~/.easyagent/.env 和当前环境中的模型与工具配置。修改后点击应用即可重新读取。")

						})
					})
				})
				ui.Show(live(func() bool { return s.Mode == SettingCopyEasyCodeMode }), func() {

					a.easyCodeSettings()

				})
				a.note("检测只读取模型目录，不发送推理请求。应用后新会话使用新的默认模型，已有会话的单独选择保留。")
				ui.Show(live(func() bool { return len(object(l.Data["model-check"])) > 0 }), func() {
					a.heading("检测到的模型")
					a.note(live(func() string { return str(object(l.Data["model-check"])["message"]) }))
					a.input("搜索检测到的模型", &s.ModelCatalogSearch, "按模型 ID 搜索", false)
					names := derived(func() []string {
						var names []string
						query := strings.ToLower(s.ModelCatalogSearch)
						for _, item := range list(object(l.Data["model-check"])["data"]) {
							name := str(object(item)["id"])
							if strings.Contains(strings.ToLower(name), query) {
								names = append(names, name)
							}
						}
						return names
					})
					ui.Show(live(func() bool { return len(names.Get()) == 0 }), func() { a.note("没有匹配的模型") })
					ui.List(indexedItems(names.Get), func(item indexed[string]) int { return item.Index }, func(item indexed[string], row ui.ListRow) {
						name := item.Item
						menuOption("cpu", name, live(func() bool { return s.Model == name })).Label("设为默认模型：" + name).Disabled(live(func() bool { return busy.Get() || s.Mode != "在桌面客户端配置" })).OnClick(tap(func() { s.Model = name }))
					}).Label("默认模型目录").Style(style.MaxHeight(260), style.NoShrink(true))
				})
				ui.Show(live(func() bool { return s.Mode == "在桌面客户端配置" && s.Provider == SettingCopyZhipuProvider }), func() {

					a.heading("常用模型")
					a.note(SettingCopyZhipuModelNote)
					a.note("套餐与 API Key 可在智谱开放平台（open.bigmodel.cn）的 Coding Plan 页面获取。")
					ui.List(zhipuModelPresets, func(name string) string { return name }, func(name string, row ui.ListRow) {
						menuOption("cpu", name, live(func() bool { return s.Model == name })).Label("设为默认模型：" + name).Disabled(busy.Get).OnClick(tap(func() { s.Model = name }))
					}).Label("智谱常用模型").Style(style.MaxHeight(180), style.NoShrink(true))

				})
				if catalog := object(l.Data["models"]); str(catalog["discovery_error"]) != "" {
					a.note("模型目录读取失败；当前配置的模型仍可选择。")
				}
			}, func() {

				a.codexSettings()
				return

			})
		}, func() {

			a.note(SettingCopyRemoteModelNote)
			ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
				ui.For(indexedItems(live(func() []hostConfig { return l.Config.Hosts })), func(entry indexed[hostConfig]) int { return entry.Index }, func(entry indexed[hostConfig]) {
					index, h := entry.Index, entry.Item

					selectedButton(a.action(live(func() string { return h.Name })), h.ID == l.Config.ActiveHost).Disabled(live(func() bool { return l.Connecting })).OnClick(tap(func() { a.selectLiveHost(index) }))

				})
			})
			a.remoteProviderSettings()
			return

		})
	}, func() {

		a.modelOnboardingWizard()
		return

	})
}

func modelSource(form modelForm) string {
	if form.Mode == SettingCopyEasyCodeMode {
		return "easycode"
	}
	if form.Mode != SettingCopyDesktopMode {
		return "inherit"
	}
	switch form.Provider {
	case SettingCopyMagpieProvider:
		return "magpie"
	case SettingCopyDeepSeekProvider:
		return "deepseek"
	case SettingCopyOpenAIProvider:
		return "openai"
	case SettingCopyZhipuProvider:
		return "zhipu"
	case SettingCopyVolcProvider:
		return "volc"
	default:
		return "custom"
	}
}

func availableModelProfiles(cfg clientConfig) map[string]modelConfig {
	profiles := cloneConfig(cfg).ModelProfiles
	if profiles == nil {
		profiles = map[string]modelConfig{}
	}
	add := func(p modelConfig) {
		if isModelOverride(p) && p.HasKey {
			id := modelProfileID(p)
			if _, exists := profiles[id]; !exists {
				profiles[id] = p
			}
		}
	}
	add(cfg.Model)
	if cfg.PreviousModel != nil {
		add(*cfg.PreviousModel)
	}
	return profiles
}

func (a *preview) selectModelSource(source string) {
	s, l := &a.Settings, a.Live
	if source == "chatgpt" {
		s.ModelShowChatGPT = true
		a.refreshAccountSharing("codex")
		return
	}
	if modelSource(s.modelForm) == source {
		s.ModelShowChatGPT = false
		return
	}
	change := func() {
		choice := s.DefaultModelChoice
		s.modelForm = l.SavedModelForm
		s.ModelShowChatGPT = false
		s.APIKey = ""
		switch source {
		case "inherit":
			s.Mode = SettingCopyCmdlineMode
		case "easycode":
			a.refreshAccountSharing("easycode")
			s.Mode = SettingCopyEasyCodeMode
			if l.Config.Model.Mode != "easycode" {
				s.Model = ""
			}
			a.refreshEasyCodeStatus()
			if l.EasyCode.LoggedIn {
				a.refreshEasyCodeModels()
			}
		default:
			provider, base := "OpenAI 兼容服务 / 网关", ""
			switch source {
			case "magpie":
				provider, base = SettingCopyMagpieProvider, SettingCopyMagpieBaseURL
			case "deepseek":
				provider, base = SettingCopyDeepSeekProvider, SettingCopyDeepSeekBaseURL
			case "openai":
				provider, base = SettingCopyOpenAIProvider, SettingCopyOpenAIBaseURL
			case "zhipu":
				provider, base = SettingCopyZhipuProvider, SettingCopyZhipuBaseURL
			case "volc":
				provider, base = SettingCopyVolcProvider, SettingCopyVolcBaseURL
			}
			candidate := modelConfig{Mode: "override", Provider: "openai", BaseURL: base}
			if p, ok := availableModelProfiles(l.Config)[modelProfileID(candidate)]; base != "" && ok && sameModelCredentialTarget(p, candidate) {
				s.modelForm = modelFormFromConfig(p)
				if source == "magpie" {
					s.Provider = SettingCopyMagpieProvider
				}
			} else if modelSource(l.SavedModelForm) == source {
				s.modelForm = l.SavedModelForm
			} else {
				s.modelForm = modelForm{Mode: SettingCopyDesktopMode, Provider: provider, BaseURL: base, Thinking: "沿用模型默认", ReasoningEffort: "沿用模型默认"}
			}
		}
		s.DefaultModelChoice = choice
		a.clearModelCheck()
	}
	if a.settingsFormDirty() {
		a.requestConfirmation("切换模型配置", "当前有未保存的模型设置，切换将丢弃这些修改。", change)
		return
	}
	change()
}

func (a *preview) modelSourceSelector(busy func() bool) {
	s := &a.Settings
	selected := derived(func() string {
		selected := modelSource(s.modelForm)
		if s.ModelShowChatGPT {
			selected = "chatgpt"
		}
		return selected
	})
	ui.For(indexedItems(func() []struct {
		title   string
		entries [][2]string
	} {
		return []struct {
			title   string
			entries [][2]string
		}{
			{"账号登录", [][2]string{{"chatgpt", "ChatGPT 订阅登录"}, {"easycode", "EasyCode 飞书登录"}}},
			{"API 与 Coding Plan", [][2]string{{"magpie", SettingCopyMagpieProvider}, {"deepseek", SettingCopyDeepSeekProvider}, {"openai", SettingCopyOpenAIProvider}, {"zhipu", SettingCopyZhipuProvider}, {"volc", SettingCopyVolcProvider}, {"custom", "其他服务"}, {"inherit", "沿用命令行配置"}}},
		}
	}), func(slot indexed[struct {
		title   string
		entries [][2]string
	}]) int {
		return slot.Index
	}, func(slot indexed[struct {
		title   string
		entries [][2]string
	}]) {
		_, group := slot.Index, slot.Item
		a.note(group.title)
		ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
			ui.For(indexedItems(func() [][2]string { return group.entries }), func(row indexed[[2]string]) int { return row.Index }, func(row indexed[[2]string]) {
				_, entry := row.Index, row.Item

				id, label := entry[0], entry[1]
				selectedButton(a.action(label), live(func() bool { return selected.Get() == id })).Disabled(busy).OnClick(tap(func() { a.selectModelSource(id) }))

			})
		})
	})
}

func (a *preview) savedModelProfiles() {
	profiles := availableModelProfiles(a.Live.Config)
	ui.Show(live(func() bool { return !(len(profiles) == 0) }), func() {
		ids := derived(func() []string {
			ids := make([]string, 0, len(profiles))
			for id, p := range profiles {
				if isModelOverride(p) && p.HasKey && id == modelProfileID(p) {
					ids = append(ids, id)
				}
			}
			return ids
		})
		sort.Strings(ids.Peek())
		if len(ids.Peek()) == 0 {
			return
		}
		a.heading("已保存的模型服务")
		a.note("各服务的密钥分别保存；选择后可检查配置并应用为当前主机的模型服务。")
		ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
			ui.For(indexedItems(func() []string { return ids.Peek() }), func(entry indexed[string]) int { return entry.Index }, func(entry indexed[string]) {
				_, id := entry.Index, entry.Item

				p := derived(func() modelConfig { return profiles[id] })
				label := modelFormFromConfig(p.Peek()).Provider + " · " + p.Peek().Model
				if u, err := url.Parse(p.Peek().BaseURL); err == nil && u.Host != "" {
					label += " · " + u.Host
				}
				load := func() {
					choice := a.Settings.DefaultModelChoice
					a.Settings.modelForm = modelFormFromConfig(p.Get())
					a.Settings.DefaultModelChoice = choice
					a.clearModelCheck()
				}
				a.action(label).Style(style.MaxWidth(320)).Disabled(live(func() bool { return a.Live.configBusy() })).OnClick(tap(func() {
					if a.settingsFormDirty() {
						a.requestConfirmation("切换模型配置", "当前有未保存的模型设置，切换将丢弃这些修改。", load)
						return
					}
					load()
				}))

			})
		})
	}, func() {

		return

	})
}
func (a *preview) clearModelCheck() {
	delete(a.Live.Data, "model-check")
	delete(a.Live.ResourceErrors, "model-check")
	a.Settings.ModelCatalogSearch = ""
	a.Live.Versions["model-check"]++
}

func desktopModelProviderID(label string) string {
	switch label {
	case "Anthropic":
		return "anthropic"
	case SettingCopyOpenAIResponsesProvider:
		return "openai-responses"
	default:
		return "openai"
	}
}

func (a *preview) modelCandidate() (modelConfig, string, error) {
	return a.modelCandidateWithModel(a.Settings.Model)
}
func (a *preview) modelCandidateWithModel(model string) (modelConfig, string, error) {
	s := &a.Settings
	cfg := modelConfig{Mode: "inherit"}
	if s.Mode == "在桌面客户端配置" {
		provider := desktopModelProviderID(s.Provider)
		cfg = modelConfig{Magpie: s.Provider == SettingCopyMagpieProvider, Thinking: thinkingMode(s.Thinking), ReasoningEffort: reasoningEffort(s.ReasoningEffort), ThinkingBudget: s.ThinkingBudget, StreamIdleTimeout: s.StreamIdleTimeout, Mode: "override", Provider: provider, BaseURL: s.BaseURL, Model: model, HasKey: true}
	}
	cfg, err := validatedModel(cfg)
	key := strings.TrimSpace(s.APIKey)
	if strings.ContainsAny(key, " \t\r\n") || len(key) > 8192 {
		err = errors.New("模型密钥包含无效字符")
	}
	return cfg, key, err
}

// Catalog discovery needs a connection, but not a model selected in advance.
func (a *preview) modelCandidateForCheck() (modelConfig, string, error) {
	model := a.Settings.Model
	if strings.TrimSpace(model) == "" {
		model = "catalog-discovery"
	}
	return a.modelCandidateWithModel(model)
}

// A stored key belongs to the configured endpoint, not every compatible API.
func sameModelCredentialTarget(old, next modelConfig) bool {
	return old.Provider == next.Provider && strings.TrimRight(strings.TrimSpace(old.BaseURL), "/") == strings.TrimRight(strings.TrimSpace(next.BaseURL), "/")
}

func savedModelCredential(cfg modelConfig, current modelConfig, profiles map[string]modelConfig, secrets secretStore) (string, error) {
	if p, ok := profiles[modelProfileID(cfg)]; ok && isModelOverride(p) && p.HasKey && sameModelCredentialTarget(p, cfg) {
		return secrets.Get(modelSecretName(p))
	}
	if isModelOverride(current) && current.HasKey && sameModelCredentialTarget(current, cfg) {
		return secrets.Get(modelSecretName(current))
	}
	return "", errors.New("切换模型服务地址或类型时需要填写密钥")
}

func (a *preview) checkLiveModel() {
	l := a.Live
	if a.Settings.Mode == SettingCopyEasyCodeMode {
		a.refreshEasyCodeModels()
		return
	}
	if l.configBusy() || l.Loading["model-check"] {
		return
	}
	cfg, key, err := a.modelCandidateForCheck()
	if err != nil {
		l.ResourceErrors["model-check"] = err.Error()
		l.Error = err.Error()
		return
	}
	if cfg.Mode == "inherit" {
		a.refreshModels()
		l.Notice = "已读取核心当前配置的模型目录；未执行推理请求。"
		return
	}
	a.clearModelCheck()
	version := l.Versions["model-check"]
	l.Loading["model-check"] = true
	epoch, ctx, secrets := l.epoch, l.ctx, l.Secrets
	oldModel := l.Config.Model
	if oldModel.Mode == "easycode" && l.Config.PreviousModel != nil {
		oldModel = *l.Config.PreviousModel
	}
	profiles := cloneConfig(l.Config).ModelProfiles
	go func() {
		var err error
		if key == "" {
			key, err = savedModelCredential(cfg, oldModel, profiles, secrets)
		}
		var result map[string]any
		if err == nil && key == "" {
			err = errors.New("请输入模型密钥")
		}
		if err == nil {
			b, _ := newBackendClient(cfg.BaseURL, key)
			if cfg.Provider == "anthropic" {
				req, _ := newModelRequest(ctx, b, key)
				err = b.execute(req, &result)
			} else {
				err = b.request(ctx, "GET", modelCatalogPath(b.URL), nil, &result)
			}
		}
		if err == nil {
			rows, ok := result["data"].([]any)
			if !ok {
				err = errors.New("模型目录响应格式无效")
			} else {
				clean := []any{}
				for _, raw := range rows {
					item := object(raw)
					id := str(item["id"])
					if id == "" || len(id) > 512 || strings.ContainsAny(id, "\r\n\t") {
						continue
					}
					if key != "" && strings.Contains(id, key) {
						err = errors.New("模型服务返回了无效目录")
						break
					}
					clean = append(clean, map[string]any{"id": id})
				}
				result = map[string]any{"data": clean}
			}
		}
		a.post(epoch, func() {
			l.Loading["model-check"] = false
			if version != l.Versions["model-check"] {
				return
			}
			if err != nil {
				l.ResourceErrors["model-check"] = err.Error()
				l.Error = err.Error()
				return
			}
			result["message"] = "已连接模型目录，未执行推理请求。"
			l.Data["model-check"] = result
			l.Error = ""
		})
	}()
}
func (a *preview) applyLiveModel() {
	l := a.Live
	if a.Settings.Mode == SettingCopyEasyCodeMode {
		a.applyEasyCodeModel(a.Settings.Model)
		return
	}
	if l.configBusy() || l.Loading["model-check"] {
		l.Error = "正在保存配置，请稍后再试"
		return
	}
	cfg, key, err := a.modelCandidate()
	if err != nil {
		l.Error = err.Error()
		return
	}
	for _, s := range a.Sessions {
		if s.Running || s.Sending || s.Pending {
			l.Error = "请先等待或停止正在运行的任务，再应用模型配置"
			return
		}
	}
	l.Loading["model-save"] = true
	epoch, ctx, secrets, dir := l.epoch, l.ctx, l.Secrets, l.Dir
	old := cloneConfig(l.Config)
	next := cloneConfig(old)
	previousModel := old.Model
	if previousModel.Mode == "easycode" && old.PreviousModel != nil {
		previousModel = *old.PreviousModel
	}
	go func() {
		var err error
		var rollbackErr error
		var replacedKey string
		var hadStoredKey, keySaved bool
		var configWritten, coreStopped bool
		var targetSecret string
		if err = l.Core.ensureIdle(ctx); err != nil {
			a.post(epoch, func() { l.Loading["model-save"] = false; l.Error = err.Error() })
			return
		}
		if next.ModelProfiles == nil {
			next.ModelProfiles = map[string]modelConfig{}
		}
		if isModelOverride(previousModel) && previousModel.HasKey {
			id := modelProfileID(previousModel)
			if _, exists := next.ModelProfiles[id]; !exists {
				next.ModelProfiles[id] = previousModel
			}
		}
		if cfg.Mode == "override" {
			if key == "" {
				key, err = savedModelCredential(cfg, previousModel, old.ModelProfiles, secrets)
			}
			if err == nil && key == "" {
				err = errors.New("请输入模型密钥")
			}
			cfg.ProfileSecret = true
			cfg.Mode = "profile"
			targetSecret = modelSecretName(cfg)
			if err == nil {
				replacedKey, err = secrets.Get(targetSecret)
				hadStoredKey = replacedKey != ""
			}
			if err == nil {
				keySaved = true // Set may write successfully before reporting an error.
				err = secrets.Set(targetSecret, key)
				if err == nil {
					next.ModelProfiles[modelProfileID(cfg)] = cfg
				}
			}
		}
		next.Model = cfg
		if err == nil {
			err = atomicJSON(filepath.Join(dir, "connections.json"), next)
			configWritten = err == nil
		}
		if err == nil {
			l.Core.stop()
			coreStopped = true
			_, err = l.Core.start(ctx, dir, cfg, secrets)
		}
		if err != nil {
			if keySaved && hadStoredKey {
				rollbackErr = errors.Join(rollbackErr, secrets.Set(targetSecret, replacedKey))
			} else if keySaved {
				rollbackErr = errors.Join(rollbackErr, secrets.Delete(targetSecret))
			}
			if configWritten {
				rollbackErr = errors.Join(rollbackErr, atomicJSON(filepath.Join(dir, "connections.json"), old))
			}
			if coreStopped {
				l.Core.stop()
				_, restartErr := l.Core.start(ctx, dir, old.Model, secrets)
				rollbackErr = errors.Join(rollbackErr, restartErr)
			}
		}
		a.post(epoch, func() {
			l.Loading["model-save"] = false
			if err != nil {
				a.connectLive()
				if rollbackErr != nil {
					l.Error = "应用失败：" + err.Error() + "；恢复原配置失败，请检查连接设置：" + rollbackErr.Error()
				} else {
					l.Error = "应用失败，已恢复原配置：" + err.Error()
				}
				return
			}
			a.Settings.APIKey = ""
			l.Config = next
			a.syncSettingsConfig()
			a.clearModelCheck()
			l.Notice = "全局模型配置已保存，新建会话将使用新的默认模型。"
			a.connectLive()
		})
	}()
}
func (a *preview) liveConnectionSettings() {
	l := a.Live
	s := &a.Settings
	if phoneClient {
		a.phonePairView()
	}
	if phoneClient {
		a.note("已连接的电脑；会话和文件保存在对应电脑上。")
	} else {
		a.note("管理本机与远程连接。会话、文件和工具保存在各自主机上。")
	}
	ui.For(indexedItems(live(func() []hostConfig { return l.Config.Hosts })), func(entry indexed[hostConfig]) int { return entry.Index }, func(entry indexed[hostConfig]) {
		index, h := entry.Index, entry.Item

		active := derived(func() bool { return h.ID == l.Config.ActiveHost })
		borderColor := style.Palette.Border
		if active.Peek() {
			borderColor = style.Palette.Accent.Alpha(.30)
		}
		hostIcon := "globe"
		if h.Local {
			hostIcon = "laptop"
		}
		// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key(h.ID).Style(style.Gap(12), style.Align(style.Center), style.Padding(14, 16), style.Margin(4, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(borderColor)).Children(func() {
			a.expertIconTile(hostIcon)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					a.text(live(func() string { return h.Name })).Style(style.FontWeight(style.Bold))
					if active.Peek() {
						a.accentBadge("当前主机")
					}
				})
				value := derived(func() string {
					value := h.URL
					if h.Local {
						value = "应用管理的本地核心"
					} else if h.Relay != nil {
						value = "加密中继连接"
					}
					return value
				})
				a.note(value.Peek())
			})
			label := derived(func() string {
				label := "连接"
				if active.Peek() {
					label = a.connectionLabel()
				}
				return label
			})
			a.action(label.Peek()).Disabled(live(func() bool { return l.Connecting })).OnClick(tap(func() { a.selectLiveHost(index) }))
			ui.Show(live(func() bool { return !h.Local }), func() {

				a.action("编辑").OnClick(tap(func() {
					s.hostForm = hostForm{EditHost: h.ID, HostName: h.Name, HostURL: h.URL}
					a.PhoneHostEditor = true
				}))
				a.danger("移除").OnClick(tap(func() {
					l.Confirm = &nativeConfirmation{"移除主机连接？", h.Name + "；不会删除主机上的会话或文件。", func() { a.removeLiveHost(index) }}
				}))

			})
		})

	})
	ui.Show(live(func() bool { return phoneClient && !a.PhoneHostEditor }), func() {

		a.action("手动添加连接").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.PhoneHostEditor = true; s.hostForm = hostForm{} }))

	})
	ui.Show(live(func() bool { return !phoneClient || a.PhoneHostEditor }), func() {

		heading := live(func() string {
			if s.EditHost != "" {
				return "编辑连接" + a.dirtySuffix()
			}
			return "添加远程主机" + a.dirtySuffix()
		})
		saveLabel := live(func() string {
			if s.EditHost != "" {
				return "保存修改"
			}
			return "保存连接"
		})
		a.heading(heading)
		a.input("连接名称", &s.HostName, "例如 迷你主机", false)
		a.input("服务地址", &s.HostURL, "http://192.0.2.10:8080", false)
		tokenField := a.input("访问令牌", &s.HostToken, "原地址留空保留令牌；新连接留空表示无令牌", true).Ref(&s.HostTokenField)
		if s.RepairCredential {
			tokenField.AutoFocus()
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			a.primary(saveLabel).Disabled(live(func() bool { return l.Loading["host-save"] })).OnClick(tap(a.saveLiveHost))
			ui.Show(live(func() bool { return a.settingsFormDirty() }), func() {

				a.action("放弃修改").OnClick(tap(a.discardSettingsForms))

			})
			a.action("新增连接").OnClick(tap(func() { s.hostForm = hostForm{} }))
		})

	})

	a.action("重连当前主机").Style(style.AlignSelf(style.Start)).Disabled(live(func() bool { return l.Connecting })).OnClick(tap(a.connectLive))
}
func (a *preview) selectLiveHost(index int) {
	l := a.Live
	if l.Loading["model-services-save"] {
		l.Error = "正在保存配置，请稍后切换主机"
		return
	}
	if a.Settings.ModelServicesLoaded && a.Settings.ModelServices != a.Settings.SavedModelServices {
		a.requestConfirmation("放弃未保存的修改？", "切换主机将丢弃未保存的模型服务设置。", func() {
			a.Settings.ModelServices = a.Settings.SavedModelServices
			a.selectLiveHost(index)
		})
		return
	}
	if a.Settings.Business.dirty() {
		a.businessNavigate(func() { a.selectLiveHost(index) })
		return
	}
	if l.configBusy() {
		l.Error = "正在保存配置，请稍后切换主机"
		return
	}
	if index < 0 || index >= len(l.Config.Hosts) {
		return
	}
	a.captureDraftInputs()
	for _, s := range a.Sessions {
		l.Drafts[l.Config.ActiveHost+"/"+s.RemoteID] = s.Draft
	}
	l.Config.ActiveHost = l.Config.Hosts[index].ID
	a.Settings.Host = index
	l.Data = map[string]any{}
	l.Loading = map[string]bool{}
	l.ResourceErrors = map[string]string{}
	l.QRCode = ""
	l.QRImage = nil
	l.LoginName = ""
	l.Confirm = nil
	l.Rename = false
	l.RenameOwner = nil
	l.EditQueueID = ""
	l.EditQueueOwner = nil
	a.Settings.APIKey = ""
	a.Settings.Business = businessSettingsState{}
	a.Settings.ModelServices = modelServicesForm{}
	a.Settings.SavedModelServices = modelServicesForm{}
	a.Settings.ModelServicesLoaded = false
	a.Settings.feishuForm = feishuForm{}
	a.Settings.mcpForm = mcpForm{Workspace: l.workspace()}
	a.Live.SavedMCPForm = a.Settings.mcpForm
	a.Settings.hostForm = hostForm{}
	a.Settings.remoteModelForm = remoteModelForm{}
	a.Sessions = []*session{{ID: a.NextID, Title: "新会话", UpdatedAt: time.Now().UTC().Format(time.RFC3339), Workspace: l.workspace(), Draft: l.Drafts[l.Config.ActiveHost+"/"]}}
	a.Active = a.NextID
	a.NextID++
	a.restoreDraftInputs(a.current())
	a.syncSettingsConfig()
	a.connectLive()
	next := cloneConfig(l.Config)
	version := l.Store.reserve("connections.json")
	a.run("configuration", func(context.Context, *backendClient) (any, error) {
		return nil, l.Store.save("connections.json", version, next)
	}, nil)
}
func (a *preview) saveLiveHost() {
	l := a.Live
	if l.configBusy() {
		l.Error = "正在保存配置，请稍后再试"
		return
	}
	s := &a.Settings
	if strings.TrimSpace(s.HostName) == "" {
		l.Error = "请输入连接名称"
		return
	}
	_, err := newBackendClient(s.HostURL, s.HostToken)
	if err != nil {
		l.Error = err.Error()
		return
	}
	form, old := s.hostForm, cloneConfig(l.Config)
	wasActive := form.EditHost == old.ActiveHost
	l.Loading["host-save"] = true
	epoch := l.epoch
	go func() {
		saved, err := persistHostProfile(l.Dir, l.Secrets, old, form)
		a.post(epoch, func() {
			l.Loading["host-save"] = false
			if err != nil {
				a.reportLiveError(err)
				return
			}
			l.Config = saved.Config
			if wasActive && saved.NewIdentity {
				// selectLiveHost captures the old host's draft before switching.
				// The persisted config already points to the new identity.
				l.Config.ActiveHost = form.EditHost
			}
			s.EditHost = saved.Config.Hosts[saved.Index].ID
			s.HostToken = ""
			s.RepairCredential = false
			a.syncSettingsConfig()
			if !l.CredentialRepair {
				l.Error = ""
			}
			l.Notice = "主机连接已保存。"
			if saved.NewIdentity {
				l.Notice = "主机连接已更新；不同地址或令牌的草稿分别保留。"
			}
			if wasActive && saved.NewIdentity {
				a.selectLiveHost(saved.Index)
			} else if wasActive && l.CredentialRepair {
				a.connectLive()
			}
		})
	}()
}

func (a *preview) removeLiveHost(index int) {
	l := a.Live
	if l.configBusy() {
		l.Error = "正在保存配置，请稍后再试"
		return
	}
	if index < 0 || index >= len(l.Config.Hosts) || l.Config.Hosts[index].Local {
		return
	}
	old := cloneConfig(l.Config)
	id := old.Hosts[index].ID
	active := old.ActiveHost == id
	a.run("configuration", func(context.Context, *backendClient) (any, error) {
		return persistHostRemoval(l.Dir, l.Secrets, old, index)
	}, func(value any) {
		removed := value.(removedHostProfile)
		l.Config = removed.Config
		if a.Settings.EditHost == id {
			a.Settings.hostForm = hostForm{}
		}
		if active {
			// Keep the source identity until switching has captured its drafts.
			l.Config.ActiveHost = id
			a.selectLiveHost(0)
		} else {
			a.syncSettingsConfig()
		}
		if !l.CredentialRepair {
			l.Error = ""
		}
		l.Notice = "主机连接已移除。"
		if removed.CleanupError != nil {
			l.Notice = "连接已移除，但系统钥匙串中的旧访问令牌未能清理。"
		}
	})
}

func (a *preview) liveUsageSettings() {
	a.renderResourceFeedback("usage", a.loadSettingsPage)
	ui.Show(live(func() bool { return !(a.resourceFeedback("usage", a.loadSettingsPage)) }), func() {
		m := derived(func() map[string]any { return object(a.Live.Data["usage"]) })
		total := derived(func() map[string]any { return object(m.Peek()["total"]) })
		total.Peek()["total_tokens"] = number(total.Peek()["input_tokens"]) + number(total.Peek()["output_tokens"])
		a.heading("近 30 天用量概览")
		a.note("基于核心持久化的执行收据统计，包含多轮工具调用与子 Agent 用量。")
		// Without a connection the totals would read as zero, which reads as
		// "no usage" — show an explicit placeholder instead.
		format := formatCount
		if !a.Live.Connected {
			format = func(any) string { return "—" }
		}
		ui.Row().Style(style.Gap(12)).Children(func() {
			ui.For(indexedItems(func() []struct {
				label string
				key   string
			} {
				return []struct{ label, key string }{{"总 Tokens", "total_tokens"}, {"输入 Tokens", "input_tokens"}, {"输出 Tokens", "output_tokens"}, {"总任务数 (Runs)", "run_count"}}
			}), func(entry indexed[struct {
				label string
				key   string
			}]) int {
				return entry.Index
			}, func(entry indexed[struct {
				label string
				key   string
			}]) {
				_, item := entry.Index, entry.Item
				ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(8), style.Padding(12), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8)).Children(func() {
					a.note(item.label)
					ui.Text(format(total.Peek()[item.key])).Style(style.FontSize(20), style.FontWeight(style.Bold))
				})
			})
		})
		child := derived(func() map[string]any { return object(total.Peek()["subagent_usage"]) })
		a.note("其中子 Agent · 输入 " + format(child.Peek()["input_tokens"]) + " · 输出 " + format(child.Peek()["output_tokens"]))
		a.heading("会话用量排行")
		ui.For(indexedItems(live(func() []any { return list(m.Peek()["sessions"]) })), func(slot indexed[any]) int { return slot.Index }, func(slot indexed[any]) {
			_, raw := slot.Index, slot.Item

			row := derived(func() map[string]any { return object(raw) })
			id := derived(func() string { return str(row.Peek()["session_id"]) })
			title := derived(func() string {
				title := id.Peek()
				for _, s := range a.Sessions {
					if s.RemoteID == id.Peek() {
						title = s.Title
					}
				}
				return title
			})
			a.preferenceRow(title.Peek(), fmt.Sprintf("%s 次任务 · 输入 %s · 输出 %s · 合计 %s", formatCount(row.Peek()["run_count"]), formatCount(row.Peek()["input_tokens"]), formatCount(row.Peek()["output_tokens"]), formatCount(live(func() float64 { return number(row.Peek()["input_tokens"]) + number(row.Peek()["output_tokens"]) }))), func() {
				a.action("打开会话").OnClick(tap(func() {
					for _, s := range a.Sessions {
						if s.RemoteID == id.Get() {
							a.closeSettings()
							a.selectSession(s.ID)
						}
					}
				}))
			})

		})
		ui.Show(live(func() bool { return len(list(m.Get()["sessions"])) == 0 }), func() {

			a.note("暂无执行用量。")

		})
	}, func() {

		return

	})
}
func (a *preview) liveComputerSettings() {
	a.renderResourceFeedback("computer", a.loadSettingsPage)
	ui.Show(live(func() bool { return !(a.resourceFeedback("computer", a.loadSettingsPage)) }), func() {
		l := a.Live
		m := derived(func() map[string]any { return object(l.Data["computer"]) })
		ui.Show(live(func() bool { return !(l.Data["computer"] == nil) }), func() {
			a.settingsCard("computer-control-card", func() {
				a.note("开关对新会话生效。实际权限由当前运行主机的系统管理。")
				enabled := ui.NewSignal(false)
				ui.Watch(live(func() bool { return boolean(m.Get()["enabled"]) }), func(value, _ bool) { enabled.Set(value) })
				a.preferenceRow("启用电脑控制", "允许新会话使用电脑控制工具。", func() {
					ui.Switch(enabled, "").Label("启用电脑控制").Disabled(live(func() bool { return l.Loading["computer-save"] })).OnChange(tap(func() {
						next := enabled.Peek()
						a.operation("computer-save", "POST", "/computer/settings", map[string]any{"enabled": next}, func(v any) { l.Data["computer"] = v })
						enabled.Set(boolean(m.Get()["enabled"]))
					}))
				})
				a.preferenceRow("审批策略", "普通操作可自动执行；高风险操作仍会询问。", func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						for _, choice := range []struct{ key, label string }{{"ask", "逐批询问"}, {"auto", "自动执行"}} {
							selectedButton(a.action(choice.label), live(func() bool { return str(m.Get()["approval_policy"]) == choice.key })).Disabled(live(func() bool { return l.Loading["computer-save"] })).OnClick(tap(func() {
								a.operation("computer-save", "POST", "/computer/settings", map[string]any{"approval_policy": choice.key}, func(v any) { l.Data["computer"] = v })
							}))
						}
					})
				})
			})
			availability, permissions, lease := "不可用（需要 macOS 14+ 桌面组件）", "当前主机未提供电脑控制组件", str(m.Peek()["lease_holder"])
			if lease == "" {
				lease = "空闲"
			}
			if boolean(m.Peek()["available"]) {
				availability = "组件已就绪，等待系统授权"
				permissions = "缺少系统授权"
				if missing := list(m.Peek()["missing"]); len(missing) > 0 {
					permissions = "缺少：" + displayText(missing)
				}
			}
			if boolean(m.Peek()["granted"]) {
				availability = "就绪"
				permissions = "已授予"
			}
			ui.For(indexedItems(live(func() []struct {
				label string
				value string
			} {
				return []struct{ label, value string }{{"Provider", str(m.Peek()["provider"])}, {"可用性", availability}, {"系统权限", permissions}, {"当前占用", lease}, {"已控制应用（审计）", displayText(m.Peek()["approved_apps"])}}
			})), func(entry indexed[struct {
				label string
				value string
			}]) int {
				return entry.Index
			}, func(entry indexed[struct {
				label string
				value string
			}]) {
				_, row := entry.Index, entry.Item
				a.preferenceRow(row.label, row.value, func() {})
			})
			a.action("请求系统权限").Style(style.AlignSelf(style.Start)).Disabled(live(func() bool {
				return !a.Settings.host().Local || !boolean(m.Peek()["available"]) || l.Loading["permissions"]
			})).OnClick(tap(func() {
				a.operation("permissions", "POST", "/computer/permissions", map[string]any{}, func(any) { a.loadSettingsPage() })
			}))
			a.danger("清除应用审计记录").Style(style.AlignSelf(style.Start)).OnClick(tap(func() {
				l.Confirm = &nativeConfirmation{"清除应用审计记录？", "仅清除审批记录，不会撤销系统权限。", func() {
					a.operation("computer-save", "POST", "/computer/settings", map[string]any{"clear_approved_apps": true}, func(v any) { l.Data["computer"] = v })
				}}
			}))
		}, func() {

			a.note("正在读取电脑控制状态，请连接主机后刷新。")
			return

		})
	}, func() {

		return

	})
}
func (a *preview) liveCapabilitySettings() {
	s := &a.Settings
	ui.Show(live(func() bool { return s.CapabilityTab == "" }), func() {

		s.CapabilityTab = "mine"

	})
	ui.Row().Style(style.Gap(10), style.Wrap(true), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Gap(2), style.Padding(3), style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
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
				flatButton("", live(func() string { return a.tr(t.label) })).Style(style.Padding(7, 12)).Checked(selected.Get).OnClick(tap(func() {
					if s.CapabilityTab != t.id {
						a.Settings.Notice, a.Settings.Error = "", ""
					}
					s.CapabilityTab = t.id
					if t.id == "market" {
						a.openSkillMarket()
					} else {
						a.loadLocalSkills()
					}
				})).Style(style.When(live(func() bool { return (selected.Get()) }), style.TextColor(style.Palette.Text), style.Background(style.Palette.SurfaceHover)))
			})
		})
		ui.Spacer()
		a.action("刷新").Disabled(live(func() bool { return a.Live.Loading[localSkillsKey] || a.Live.Loading["market"] })).OnClick(tap(func() {
			if s.CapabilityTab == "market" {
				a.searchMarket()
			} else {
				a.refreshSkillLists()
				a.resource("companions", "/companions")
			}
		}))
	})
	ui.Show(live(func() bool { return !(s.CapabilityTab == "market") }), func() {
		a.liveLocalSkills()
		a.companionStrip()
	}, func() {

		a.liveMarketSettings()
		return

	})
}
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}
func sortStrings(v []string) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j] < v[j-1]; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}
func idString(v any) string {
	if s := str(v); s != "" {
		return s
	}
	return strconv.FormatInt(int64(number(v)), 10)
}
func pathSegment(v string) string { return url.PathEscape(v) }

func thinkingMode(label string) string {
	switch label {
	case "沿用模型默认":
		return ""
	case "开启思考":
		return "enabled"
	case "关闭思考":
		return "disabled"
	case "自适应思考":
		return "adaptive"
	}
	return label
}
func thinkingLabel(mode string) string {
	switch mode {
	case "":
		return "沿用模型默认"
	case "enabled":
		return "开启思考"
	case "disabled":
		return "关闭思考"
	case "adaptive":
		return "自适应思考"
	}
	return mode
}
func reasoningEffort(label string) string {
	if label == "沿用模型默认" {
		return ""
	}
	return label
}

func (a *preview) modelActionBar() {
	s, l := &a.Settings, a.Live
	busy := derived(func() bool { return l.configBusy() || l.Loading["model-check"] || l.Loading["model-default"] })
	ui.Column().Style(style.NoShrink(true), style.Background(style.Palette.Surface), style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border), style.Padding(12, 20)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(780), style.Margin(0, style.AutoMargin), style.Gap(4)).Children(func() {
			running := derived(func() bool {
				running := false
				for _, session := range a.Sessions {
					running = running || session.Running || session.Pending || session.Sending
				}
				return running
			})
			missingURL := derived(func() bool { return s.Mode == "在桌面客户端配置" && strings.TrimSpace(s.BaseURL) == "" })
			missingHint := derived(func() string { return modelIncompleteHint(s.Mode, s.BaseURL, s.Model, l.EasyCode.LoggedIn) })
			incomplete := derived(func() bool { return missingHint.Get() != "" })
			ui.Row().Style(style.Gap(12), style.Wrap(true), style.Align(style.Center)).Children(func() {
				a.action("检测连接").Disabled(live(func() bool { return busy.Get() || missingURL.Get() })).OnClick(tap(a.checkLiveModel))
				a.primary("应用并重新连接").Disabled(live(func() bool { return busy.Get() || l.Connecting || incomplete.Get() || running.Get() })).OnClick(tap(a.applyLiveModel))
				a.action("撤销未保存修改").Disabled(busy.Get).OnClick(tap(func() { a.syncSettingsConfig(); s.APIKey = ""; a.clearModelCheck() }))
			})
			ui.Show(live(func() bool { return missingHint.Get() != "" }), func() { a.note(missingHint.Get) })
			ui.Show(busy.Get, func() { a.note("正在处理模型配置…") })
			ui.Show(running.Get, func() { a.note("当前有任务正在执行，完成或停止任务后即可应用配置。") })

			ui.Show(live(func() bool { return l.ResourceErrors["model-check"] != "" || l.Data["model-check"] != nil }), func() {
				a.note(live(func() string {
					if msg := l.ResourceErrors["model-check"]; msg != "" {
						return msg
					}
					return str(object(l.Data["model-check"])["message"])
				}))
			})
		})
	})
}
