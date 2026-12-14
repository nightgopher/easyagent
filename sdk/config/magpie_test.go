package config

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestMagpiePreset(t *testing.T) {
	t.Setenv("EA_PROVIDER", "magpie")
	t.Setenv("EA_MODEL", "chat")
	t.Setenv("EA_API_KEY", "service-only")
	t.Setenv("OPENAI_API_KEY", "direct-only")
	t.Setenv("OPENAI_BASE_URL", "https://direct.example")
	t.Setenv("MAGPIE_BASE_URL", "")
	t.Setenv("MAGPIE_API_KEY", "")
	c := Default()
	c.LoadFromEnv()
	require.Equal(t, "openai", c.Provider)
	require.True(t, c.Magpie)
	require.Empty(t, c.OpenAIAPIKey)
	require.Equal(t, MagpieLocalURL, c.OpenAIBaseURL)
	t.Setenv("MAGPIE_API_KEY", "gateway")
	t.Setenv("MAGPIE_BASE_URL", "https://gateway.example/v1")
	c.LoadFromEnv()
	require.Equal(t, "gateway", c.OpenAIAPIKey)
	require.Equal(t, "chat", c.OpenAIModel)
	c.SetModelServices(ModelServices{JevBaseURL: "https://judge.example", JevAPIKey: "independent"})
	services := c.ResolvedModelServices()
	require.Equal(t, "independent", services.JevAPIKey)
	require.Equal(t, "gateway", services.EmbeddingAPIKey)
	require.Equal(t, "https://gateway.example/v1", services.ASRBaseURL)
}
