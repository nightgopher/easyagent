package main

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

var speechLinks = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
var speechMarkup = regexp.MustCompile("(?m)^\\s{0,3}(?:#{1,6}|[-*+]>?)\\s+|[`*_~]")

func speechText(text string) string {
	text = speechLinks.ReplaceAllString(text, "$1")
	text = speechMarkup.ReplaceAllString(text, "")
	return strings.TrimSpace(text)
}
func (a *preview) stopSpeech() {
	if a.Live == nil {
		return
	}
	l := a.Live
	l.SpeechPendingText, l.SpeechPendingSession = "", nil
	l.SpeechGeneration++
	if l.SpeechCancel != nil {
		l.SpeechCancel()
		l.SpeechCancel = nil
	}
	l.SpeechPlaying = false
	if l.Notice == "正在准备语音…" {
		l.Notice = ""
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = platformStopSpeech(ctx)
	}()
}

// completedSpeechText only returns a newly finished run's reply, never history.
func completedSpeechText(s *session, wasRunning bool, runID string) string {
	if !wasRunning || s.Running || s.Run == nil || s.Run.State != "completed" || runID == "" || s.Run.ID != runID {
		return ""
	}
	for i := len(s.Messages) - 1; i >= 0; i-- {
		m := s.Messages[i]
		matchesRun := m.RunID == runID || (s.Run.AssistantEntry != "" && m.EntryID == s.Run.AssistantEntry)
		if matchesRun && !m.User && m.Kind == "" && m.Tool == "" {
			return strings.TrimSpace(m.Text)
		}
	}
	return ""
}

func (a *preview) autoSpeechButton(c *ui.Context) {
	if !platformSpeechAvailable() || a.Live == nil {
		return
	}
	enabled := a.Settings.Preferences.SpeechAuto
	label, glyph := "开启自动朗读", "volume-off"
	if enabled {
		label, glyph = "关闭自动朗读", "volume-on"
	}
	button := iconButton(c, glyph, label)
	if enabled {
		button.TextColor(c.Theme().Accent)
	}
	button.OnClick(func() {
		a.Settings.Preferences.SpeechAuto = !enabled
		a.Settings.savePreferences()
		if enabled {
			a.stopSpeech()
		}
	})
}
func (a *preview) playSpeech(text string) {
	if a.Live == nil || !platformSpeechAvailable() {
		return
	}
	l := a.Live
	if l.SpeechPlaying || l.Loading["speech"] {
		a.stopSpeech()
		return
	}
	text = speechText(text)
	if text == "" {
		l.Error = "没有可朗读的文字"
		return
	}
	l.SpeechGeneration++
	generation := l.SpeechGeneration
	l.Error = ""
	l.Notice = "正在准备语音…"
	ctx, cancel := context.WithTimeout(l.ctx, 60*time.Second)
	l.SpeechCancel = cancel
	provider, voice := a.Settings.Preferences.SpeechProvider, a.Settings.Preferences.SpeechVoice
	prefs := a.Settings.Preferences
	if voice == "" {
		voice = "zh-CN-XiaoxiaoNeural"
	}
	a.run("speech", func(context.Context, *backendClient) (any, error) {
		defer cancel()
		if provider == "system" {
			return platformSystemSpeech(ctx, text), nil
		}
		var audio []byte
		var err error
		if provider == "siliconflow" {
			if !prefs.SiliconSpeechHasKey {
				return errors.New("请先保存硅基流动 API 密钥"), nil
			}
			key, readErr := l.Secrets.Get(siliconSpeechCredential)
			if readErr != nil || key == "" {
				return errors.New("无法读取硅基流动密钥，请重新保存"), nil
			}
			model, selectedVoice := siliconSpeechSettings(prefs)
			audio, err = customSpeech(ctx, siliconSpeechEndpoint, model, selectedVoice, text, key)
		} else if provider == "custom" {
			key := ""
			if prefs.SpeechHasKey {
				key, err = l.Secrets.Get(speechCredential)
				if err != nil {
					return errors.New("无法读取语音接口密钥，请重新保存"), nil
				}
			}
			audio, err = customSpeech(ctx, prefs.SpeechEndpoint, prefs.SpeechModel, prefs.SpeechCustomVoice, text, key)
		} else {
			audio, err = edgeSpeech(ctx, text, voice)
		}
		if err == nil && ctx.Err() != nil {
			err = ctx.Err()
		}
		if err == nil {
			err = platformPlaySpeech(ctx, audio)
		}
		return err, nil
	}, func(v any) {
		if l.SpeechGeneration != generation {
			return
		}
		l.Notice = ""
		l.SpeechCancel = nil
		if err, ok := v.(error); ok && err != nil {
			l.Error = "朗读失败：" + err.Error()
			return
		}
		l.SpeechPlaying = true
		l.SpeechNext = time.Now().Add(2 * time.Second)
	})
}

func siliconSpeechSettings(prefs localPreferences) (string, string) {
	model, voice := strings.TrimSpace(prefs.SiliconSpeechModel), strings.TrimSpace(prefs.SiliconSpeechVoice)
	if model == "" {
		model = siliconSpeechDefaultModel
	}
	if voice == "" {
		voice = siliconSpeechDefaultVoice
	}
	return model, voice
}
func (a *preview) speechButton(c *ui.Context, text, label string) {
	if !platformSpeechAvailable() || a.Live == nil {
		return
	}
	iconName := "play"
	if a.Live.SpeechPlaying || a.Live.Loading["speech"] {
		iconName = "stop"
		label = "停止朗读"
	}
	iconButton(c, iconName, label).Disabled(strings.TrimSpace(text) == "" && !a.Live.SpeechPlaying && !a.Live.Loading["speech"]).OnClick(func() { a.playSpeech(text) })
}
func (a *preview) speechSettings(c *ui.Context) {
	a.settingsCard(c, "speech-settings-card", func() {
		a.heading(c, "语音朗读")
		if !platformSpeechAvailable() {
			a.note(c, "当前设备暂不支持朗读。")
			return
		}
		a.speechSettingsBody(c)
	})
}
func (a *preview) speechTestAction(c *ui.Context) {
	if a.Live != nil && (a.Live.SpeechPlaying || a.Live.Loading["speech"]) {
		a.action(c, "停止朗读").OnClick(a.stopSpeech)
		return
	}
	a.action(c, "试听声音").OnClick(func() { a.playSpeech("你好，我是 EasyAgent。今天想一起完成什么？") })
}
func (a *preview) speechSettingsBody(c *ui.Context) {
	s := &a.Settings
	provider := s.Preferences.SpeechProvider
	choices := []string{"Edge 在线", "系统语音", "自定义语音模型", "硅基流动"}
	selected := choices[0]
	if provider == "system" {
		selected = choices[1]
	} else if provider == "custom" {
		selected = choices[2]
	} else if provider == "siliconflow" {
		selected = choices[3]
	}
	if a.selectControl(c, "朗读服务", &selected, choices).Width(260).Changed() {
		if strings.TrimSpace(s.SpeechAPIKey) != "" {
			s.Error = "请先保存或清空当前输入的语音密钥，再切换服务。"
			return
		}
		if selected == choices[1] {
			s.Preferences.SpeechProvider = "system"
		} else if selected == choices[2] {
			s.Preferences.SpeechProvider = "custom"
		} else if selected == choices[3] {
			s.Preferences.SpeechProvider = "siliconflow"
		} else {
			s.Preferences.SpeechProvider = "edge"
		}
		s.savePreferences()
	}
	if s.Preferences.SpeechProvider == "system" {
		a.note(c, "使用当前设备的系统语音引擎；声音与语言由系统设置管理。")
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			a.speechTestAction(c)
		})
	} else if s.Preferences.SpeechProvider == "siliconflow" {
		a.note(c, "使用硅基流动语音接口；文字将发送到硅基流动，费用以账号及所选模型为准。")
		a.input(c, "语音模型", &s.Preferences.SiliconSpeechModel, siliconSpeechDefaultModel, false)
		a.input(c, "语音音色", &s.Preferences.SiliconSpeechVoice, siliconSpeechDefaultVoice, false)
		a.input(c, "API 密钥", &s.SpeechAPIKey, "留空保留已保存的密钥", true)
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			a.primary(c, "保存语音配置").Disabled(a.Live == nil || a.Live.Loading["speech-config"]).OnClick(func() {
				key := strings.TrimSpace(s.SpeechAPIKey)
				if key == "" {
					s.savePreferences()
					return
				}
				a.run("speech-config", func(context.Context, *backendClient) (any, error) {
					return nil, a.Live.Secrets.Set(siliconSpeechCredential, key)
				}, func(any) {
					s.SpeechAPIKey = ""
					s.Preferences.SiliconSpeechHasKey = true
					s.savePreferences()
				})
			})
			a.speechTestAction(c)
			if s.Preferences.SiliconSpeechHasKey {
				a.action(c, "移除语音密钥").Disabled(a.Live == nil || a.Live.Loading["speech-config"]).OnClick(func() {
					a.run("speech-config", func(context.Context, *backendClient) (any, error) {
						return nil, a.Live.Secrets.Delete(siliconSpeechCredential)
					}, func(any) { s.Preferences.SiliconSpeechHasKey = false; s.savePreferences() })
				})
			}
		})
	} else if s.Preferences.SpeechProvider == "custom" {
		a.note(c, "使用 OpenAI 兼容的语音接口，朗读文字会发送到你配置的服务。")
		a.input(c, "语音接口地址", &s.Preferences.SpeechEndpoint, "https://服务地址/v1/audio/speech", false)
		a.input(c, "语音模型", &s.Preferences.SpeechModel, "例如 tts-1", false)
		a.input(c, "语音音色", &s.Preferences.SpeechCustomVoice, "例如 alloy", false)
		a.input(c, "API 密钥", &s.SpeechAPIKey, "留空保留已保存的密钥", true)
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			a.primary(c, "保存语音配置").Disabled(a.Live == nil || a.Live.Loading["speech-config"]).OnClick(func() {
				key := strings.TrimSpace(s.SpeechAPIKey)
				if key == "" {
					s.savePreferences()
					return
				}
				a.run("speech-config", func(context.Context, *backendClient) (any, error) {
					return nil, a.Live.Secrets.Set(speechCredential, key)
				}, func(any) {
					s.SpeechAPIKey = ""
					s.Preferences.SpeechHasKey = true
					s.savePreferences()
				})
			})
			a.speechTestAction(c)
			if s.Preferences.SpeechHasKey {
				a.action(c, "移除语音密钥").Disabled(a.Live == nil || a.Live.Loading["speech-config"]).OnClick(func() {
					a.run("speech-config", func(context.Context, *backendClient) (any, error) {
						return nil, a.Live.Secrets.Delete(speechCredential)
					}, func(any) { s.Preferences.SpeechHasKey = false; s.savePreferences() })
				})
			}
		})
	} else {
		a.note(c, "使用 Edge 在线自然语音，朗读时文字会发送到微软；需要网络连接。")
		if s.Preferences.SpeechVoice == "" {
			s.Preferences.SpeechVoice = "zh-CN-XiaoxiaoNeural"
		}
		voices := []struct{ ID, Name string }{{"zh-CN-XiaoxiaoNeural", "小晓 · 女声"}, {"zh-CN-XiaoyiNeural", "晓伊 · 女声"}, {"zh-CN-YunxiNeural", "云希 · 男声"}, {"zh-CN-YunyangNeural", "云扬 · 男声"}}
		labels := make([]string, 0, len(voices)+1)
		selected := s.Preferences.SpeechVoice
		for _, v := range voices {
			labels = append(labels, v.Name)
			if v.ID == s.Preferences.SpeechVoice {
				selected = v.Name
			}
		}
		if selected == s.Preferences.SpeechVoice {
			labels = append(labels, selected)
		}
		if a.selectControl(c, "音色", &selected, labels).Width(260).Changed() {
			for _, v := range voices {
				if v.Name == selected {
					s.Preferences.SpeechVoice = v.ID
					break
				}
			}
			s.savePreferences()
		}
		a.input(c, "Edge 音色 ID", &s.Preferences.SpeechVoice, "例如 zh-CN-XiaoxiaoNeural", false)
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			a.primary(c, "保存音色 ID").OnClick(func() {
				if !edgeVoiceID.MatchString(s.Preferences.SpeechVoice) {
					s.Error = "音色 ID 仅能包含字母、数字和连字符"
					return
				}
				s.savePreferences()
			})
			a.speechTestAction(c)
		})
	}
	if a.Live != nil && strings.HasPrefix(a.Live.Error, "朗读失败：") {
		ui.Text(c, a.Live.Error).TextColor(c.Theme().Danger).Role(ui.RoleStatus)
	}
}
