package runtime

import (
	"testing"

	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/stretchr/testify/require"
)

// ModelInfo 把会话当前模型回报给客户端（桌面端输入框下方的模型按钮），必须与
// buildAgent / saveModel 一样按 provider 读取对应的模型字段。
func TestModelInfoReportsModelForEveryProvider(t *testing.T) {
	// 只给对应 provider 的模型字段赋值，其余保持默认，避免默认值干扰期望。
	cases := []struct {
		provider, field, model string
	}{
		{"openai", "OpenAIModel", "openai-model"},
		{"deepv", "OpenAIModel", "easycode-model"},
		{"anthropic", "AnthropicModel", "anthropic-model"},
		{"codex", "CodexModel", "codex-model"},
	}
	for _, tc := range cases {
		t.Run(tc.provider, func(t *testing.T) {
			cfg := config.Default()
			cfg.Provider = tc.provider
			cfg.AnthropicModel, cfg.OpenAIModel, cfg.CodexModel = "", "", ""
			switch tc.field {
			case "AnthropicModel":
				cfg.AnthropicModel = tc.model
			case "OpenAIModel":
				cfg.OpenAIModel = tc.model
			case "CodexModel":
				cfg.CodexModel = tc.model
			}
			provider, model := (&AgentSession{cfg: cfg}).ModelInfo()
			require.Equal(t, tc.provider, provider)
			require.Equal(t, tc.model, model)
		})
	}
}

func TestModelInfoEmptyWhenNoModel(t *testing.T) {
	cfg := config.Default()
	cfg.Provider = "codex"
	cfg.AnthropicModel, cfg.OpenAIModel, cfg.CodexModel = "", "", ""
	provider, model := (&AgentSession{cfg: cfg}).ModelInfo()
	require.Empty(t, provider)
	require.Empty(t, model)
}
