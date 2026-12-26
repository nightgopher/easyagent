package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestModelIncompleteHintListsMissingFields(t *testing.T) {
	if got := modelIncompleteHint(SettingCopyDesktopMode, "", "", false); got != "请先填写：服务地址、默认模型" {
		t.Fatalf("unexpected hint: %q", got)
	}
	if got := modelIncompleteHint(SettingCopyDesktopMode, "https://api.openai.com/v1", "", false); got != "请先填写：默认模型" {
		t.Fatalf("unexpected hint: %q", got)
	}
	if got := modelIncompleteHint(SettingCopyDesktopMode, "https://api.openai.com/v1", "gpt-5.4", false); got != "" {
		t.Fatalf("expected empty hint when complete, got %q", got)
	}
	if got := modelIncompleteHint(SettingCopyEasyCodeMode, "", "", false); !strings.Contains(got, "EasyCode 飞书登录") {
		t.Fatalf("unexpected easycode hint: %q", got)
	}
}

func TestDesktopOnboardingWizardThreeStepFlow(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Connected = true
	a.Live.Data["models"] = map[string]any{"source": "unconfigured", "models": []any{}}
	a.Settings.Open = true
	a.Settings.Tab = "models"

	// The primary screen should not require understanding API services.
	tt := ui.NewTester(a.View, 1100, 820)
	for _, want := range []string{"选择对话方式", "使用 ChatGPT 账号", "其他接入方式", "稍后设置"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q on onboarding step 1", want)
		}
	}

	// Step 2: Choosing API Key shows missing-field hint when model is empty.
	click(t, tt, "其他接入方式")
	click(t, tt, "API Key 或网关")
	if a.Settings.Provider == SettingCopyMagpieProvider || a.Settings.BaseURL != "" {
		t.Fatal("a new install should not assume an existing gateway")
	}
	a.Settings.Model = ""
	tt = ui.NewTester(a.View, 1100, 820)
	for _, want := range []string{"返回重选来源", "应用并连接", "请先填写：服务地址、默认模型"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q on onboarding step 2 (api-key)", want)
		}
	}

	// Choosing Coding Plan pre-populates Zhipu base URL and preset model.
	a.selectOnboardingPath("coding-plan")
	if a.Settings.BaseURL != SettingCopyZhipuBaseURL {
		t.Fatalf("expected zhipu base URL, got %q", a.Settings.BaseURL)
	}
	if a.Settings.Model == "" {
		t.Fatal("expected preset default model for zhipu coding plan")
	}

	// Configuration alone is not evidence that the service has replied.
	a.Live.SavedModelForm = a.Settings.modelForm
	a.Settings.OnboardingCompleted = true
	a.Live.Data["models"] = map[string]any{
		"source":  "configured",
		"current": map[string]any{"id": "glm-5.3"},
		"models":  []any{map[string]any{"id": "glm-5.3"}},
	}
	tt = ui.NewTester(a.View, 1100, 820)
	if _, ok := tt.Find("返回对话"); !ok || tt.HasText("模型连接已生效") {
		t.Fatal("the first task should not require a test message")
	}
	click(t, tt, "填入测试问题")
	if a.current().Draft != onboardingTestPrompt || a.current().Sending || a.Settings.Open {
		t.Fatal("testing must prepare an editable prompt and wait for the user")
	}
	a.Settings.Open = true

	// Switching to full settings dismisses wizard and preserves "打开新手向导" re-entry.
	a.Settings.OnboardingForce = false
	a.Settings.OnboardingDismissed = true
	a.Settings.OnboardingCompleted = false
	tt = ui.NewTester(a.View, 1100, 820)
	if _, ok := tt.Find("打开新手向导"); !ok {
		t.Fatal("expected re-entry button to onboarding wizard in full model settings")
	}
}

func TestFirstRunUsesRealAssistantsAndKeepsDraft(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	l, s := a.Live, a.current()
	l.Connected = true
	l.Data["models"] = map[string]any{"source": "unconfigured"}
	if len(a.externalAgentsList()) != 0 {
		t.Fatal("live clients must never use sample agents")
	}
	l.Data["external-agents"] = map[string]any{"agents": []nativeExternalAgentStatus{
		{ID: "claude", Name: "Claude Code", Installed: true, Enabled: true, AuthStatus: "missing", LoginHint: "请先运行 claude /login"},
		{ID: "codex", Name: "Codex", Installed: true, Enabled: true, AuthStatus: "login_required", LoginHint: "请运行 codex login"},
		{ID: "agy", Name: "Antigravity", Installed: true, Enabled: true, AuthStatus: "unknown"},
		{ID: "opencode", Name: "OpenCode", Installed: true, Enabled: false, AuthStatus: "configured"},
	}}
	s.Draft = "请把周会记录整理成行动清单"
	tt := ui.NewTester(a.View, 994, 786)
	click(t, tt, "选择对话方式")
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "first-assistants.png"))
	}
	if !tt.HasText("请先运行 claude /login") || !tt.HasText("请运行 codex login") || tt.HasText("使用 OpenCode") || tt.HasText("使用 Codex") || tt.HasText("使用 Claude Code") {
		t.Fatalf("misleading setup choices: %v", tt.Texts())
	}
	click(t, tt, "稍后设置")
	if a.Settings.Open || s.Draft == "" {
		t.Fatal("skipping setup must keep the draft")
	}
	a.submitLive()
	if !a.Settings.Open || s.Sending || s.ExternalAgent != "" {
		t.Fatal("unconfigured send should return to setup")
	}
	touch()
	tt.Frame()
	click(t, tt, "试用 Antigravity")
	if a.Settings.Open || s.ExternalAgent != "agy" || s.Draft != "请把周会记录整理成行动清单" || s.Sending || tt.HasText("选择对话方式") {
		t.Fatalf("selection sent or lost existing input or showed setup again: %q %s", s.Draft, l.Error)
	}
}

func TestOnboardingSwitchingProvidersDoesNotCarryCredentials(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Live.Connected = true
	a.Live.Data["models"] = map[string]any{"source": "unconfigured"}
	a.Settings.Open, a.Settings.Tab = true, "models"
	a.selectOnboardingPath("coding-plan")
	a.Settings.APIKey = "fixture-key"
	tt := ui.NewTester(a.View, 994, 786)
	click(t, tt, SettingCopyVolcProvider)
	if a.Settings.APIKey != "" || a.Settings.BaseURL != SettingCopyVolcBaseURL || a.Settings.Model != "" {
		t.Fatal("new provider reused previous form")
	}
	a.Settings.APIKey, a.Settings.Model = "fixture-key-2", "ep-123"
	click(t, tt, SettingCopyZhipuProvider)
	if a.Settings.APIKey != "" || a.Settings.Model == "ep-123" || a.Settings.BaseURL != SettingCopyZhipuBaseURL {
		t.Fatal("switching back kept the other provider's credentials or model")
	}
}

func TestOnboardingAPIKeepsExistingEndpoint(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	for _, provider := range []string{SettingCopyMagpieProvider, "OpenAI 兼容服务 / 网关"} {
		a.Settings.modelForm = modelForm{Mode: SettingCopyDesktopMode, Provider: provider, BaseURL: "https://gateway.example/v1", Model: "my-model"}
		want := a.Settings.modelForm
		a.selectOnboardingPath("api-key")
		if a.Settings.modelForm != want {
			t.Fatal("opening the wizard must not replace an existing service")
		}
	}
}
