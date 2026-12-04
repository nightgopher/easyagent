package main

import (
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

	// Step 1: Blank install shows onboarding wizard with 4 plain-language paths.
	tt := ui.NewTester(a.View, 1100, 820)
	for _, want := range []string{"快速配置模型", "我有 ChatGPT 订阅", "我有国内 Coding Plan", "我有 OpenAI / 兼容 API Key", "暂时没有模型账号"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q on onboarding step 1", want)
		}
	}

	// Step 2: Choosing API Key shows missing-field hint when model is empty.
	a.selectOnboardingPath("api-key")
	a.Settings.Model = ""
	tt = ui.NewTester(a.View, 1100, 820)
	for _, want := range []string{"返回重选来源", "应用并连接", "请先填写：默认模型"} {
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

	// Step 3: After model becomes configured, completion card offers one-click test message.
	a.Settings.OnboardingCompleted = true
	a.Live.Data["models"] = map[string]any{
		"source":  "configured",
		"current": map[string]any{"id": "glm-5.3"},
		"models":  []any{map[string]any{"id": "glm-5.3"}},
	}
	tt = ui.NewTester(a.View, 1100, 820)
	if _, ok := tt.Find("发送测试消息并开始对话"); !ok {
		t.Fatal("expected test message CTA on onboarding step 3")
	}

	// Switching to full settings dismisses wizard and preserves "打开新手向导" re-entry.
	a.Settings.OnboardingForce = false
	a.Settings.OnboardingDismissed = true
	a.Settings.OnboardingCompleted = false
	tt = ui.NewTester(a.View, 1100, 820)
	if _, ok := tt.Find("打开新手向导"); !ok {
		t.Fatal("expected re-entry button to onboarding wizard in full model settings")
	}
}
