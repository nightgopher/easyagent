package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/ai/providers"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/stretchr/testify/require"
)

func TestModelSettingsEnvironmentRotation(t *testing.T) {
	for _, provider := range []string{"openai", "anthropic"} {
		t.Run(provider, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("EA_API_KEY", "chat-old")
			t.Setenv("EA_BASE_URL", "https://chat-old.test")
			t.Setenv("ANTHROPIC_API_KEY", "chat-old")
			t.Setenv("ANTHROPIC_BASE_URL", "https://chat-old.test")
			t.Setenv("ASR_API_KEY", "asr-old")
			t.Setenv("ASR_BASE_URL", "https://asr-old.test")
			t.Setenv("SILICONFLOW_API_KEY", "")
			cfg := config.Default()
			cfg.DataDir, cfg.Provider = dir, provider
			cfg.LoadFromEnv()
			a := &App{cfg: cfg, registry: providers.NewRegistry()}
			_, err := a.SetProviderConnection(provider, "", "", "new-model")
			require.NoError(t, err)
			_, err = a.UpdateModelServices(func(m *config.ModelServices) error { m.JevModel = "judge"; m.ASRModel = "speech"; return nil })
			require.NoError(t, err)
			data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
			require.NoError(t, err)
			require.NotContains(t, string(data), "chat-old")
			require.NotContains(t, string(data), "asr-old")
			t.Setenv("EA_API_KEY", "chat-new")
			t.Setenv("EA_BASE_URL", "https://chat-new.test")
			t.Setenv("ANTHROPIC_API_KEY", "chat-new")
			t.Setenv("ANTHROPIC_BASE_URL", "https://chat-new.test")
			t.Setenv("ASR_API_KEY", "asr-new")
			t.Setenv("ASR_BASE_URL", "https://asr-new.test")
			fresh := config.Default()
			fresh.Provider = provider
			fresh.LoadFromEnv()
			fresh.LoadRuntimeOverrides(dir)
			if provider == "openai" {
				require.Equal(t, "chat-new", fresh.OpenAIAPIKey)
				require.Equal(t, "https://chat-new.test", fresh.OpenAIBaseURL)
				require.Equal(t, "new-model", fresh.OpenAIModel)
			} else {
				require.Equal(t, "chat-new", fresh.AnthropicAPIKey)
				require.Equal(t, "https://chat-new.test", fresh.AnthropicBaseURL)
				require.Equal(t, "new-model", fresh.AnthropicModel)
			}
			require.Equal(t, "asr-new", fresh.ModelServices.ASRAPIKey)
			require.Equal(t, "https://asr-new.test", fresh.ModelServices.ASRBaseURL)
			require.Equal(t, "speech", fresh.ModelServices.ASRModel)
			require.Equal(t, "judge", fresh.ModelServices.JevModel)
		})
	}
}

func TestModelServicesChangedConnectionIsSourceIsolated(t *testing.T) {
	for _, name := range []string{"ASR_MODEL", "SILICONFLOW_API_KEY"} {
		t.Setenv(name, "")
	}
	t.Setenv("ASR_API_KEY", "env-secret")
	t.Setenv("ASR_BASE_URL", "https://env.test")
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = dir
	cfg.LoadFromEnv()
	a := &App{cfg: cfg}
	_, err := a.UpdateModelServices(func(m *config.ModelServices) error {
		m.ASRBaseURL, m.ASRAPIKey = "https://other.test", ""
		return nil
	})
	require.NoError(t, err)
	t.Setenv("ASR_API_KEY", "rotated-secret")
	t.Setenv("ASR_BASE_URL", "https://rotated.test")
	fresh := config.Default()
	fresh.LoadFromEnv()
	fresh.LoadRuntimeOverrides(dir)
	require.Equal(t, "https://other.test", fresh.ModelServices.ASRBaseURL)
	require.Empty(t, fresh.ModelServices.ASRAPIKey)
	_, err = a.UpdateModelServices(func(m *config.ModelServices) error { m.ASRBaseURL = ""; return nil })
	require.NoError(t, err)
	fresh = config.Default()
	fresh.LoadFromEnv()
	fresh.LoadRuntimeOverrides(dir)
	require.Empty(t, fresh.ModelServices.ASRBaseURL)
	require.Empty(t, fresh.ModelServices.ASRAPIKey)
}

func TestCodingDiscoveryFiltersPromptAndPreservesSkillMetadata(t *testing.T) {
	for _, mode := range []string{"off", "local"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("EA_HOME", t.TempDir())
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/models" {
					t.Errorf("unexpected provider call: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				fmt.Fprint(w, `{"data":[]}`)
			}))
			defer provider.Close()
			cfg := config.Default()
			cfg.DataDir, cfg.Workspace = t.TempDir(), t.TempDir()
			cfg.Provider, cfg.OpenAIAPIKey, cfg.OpenAIBaseURL = "openai", "fixture", provider.URL
			cfg.ToolSearch, cfg.EnableWeb, cfg.SkillMarketEnabled = mode, true, false
			skills := t.TempDir()
			path := filepath.Join(skills, "SKILL.md")
			require.NoError(t, os.WriteFile(path, []byte("---\nname: fixture-skill\ndescription: Fixture skill metadata stays visible.\n---\nSECRET_BODY_ONLY_READ_ON_DEMAND\n"), 0600))
			a, err := New(AppOptions{Config: cfg, SkillDirs: []string{skills}})
			require.NoError(t, err)
			defer a.Close()
			s, err := a.LoadOrCreateSession(context.Background(), "")
			require.NoError(t, err)
			snapshot, err := s.ContextSnapshot(context.Background())
			require.NoError(t, err)
			require.Contains(t, snapshot.System, "Fixture skill metadata stays visible.")
			require.Contains(t, snapshot.System, path)
			require.NotContains(t, snapshot.System, "SECRET_BODY_ONLY_READ_ON_DEMAND")
			var names []string
			for _, tool := range snapshot.Tools {
				names = append(names, tool.Name)
			}
			require.Contains(t, names, "read")
			u := snapshot.Usage.ToolDiscovery
			require.Equal(t, len(snapshot.Tools), u.Resident+u.Loaded)
			require.Equal(t, snapshot.Usage.Tools, u.DefinitionTokens)
			require.NotContains(t, snapshot.System, "### web_fetch")
			if mode == "local" {
				require.NotContains(t, snapshot.System, "The URL to fetch (http or https).")
				require.NotContains(t, names, "web_fetch")
				require.Contains(t, names, agent.SearchToolsName)
			} else {
				require.Contains(t, names, "web_fetch")
				require.NotContains(t, names, agent.SearchToolsName)
				for _, tool := range snapshot.Tools {
					if tool.Name == "web_fetch" {
						require.NotEmpty(t, tool.Description)
						require.NotEmpty(t, tool.Parameters)
					}
				}
			}
		})
	}
}

func TestCodingSessionLoadsSavedGlobalMemory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("EA_HOME", home)
	require.NoError(t, os.WriteFile(filepath.Join(home, "CLAUDE.md"), []byte("global instructions"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(home, "AGENTS.md"), []byte("saved preference"), 0o600))
	cfg := config.Default()
	cfg.DataDir, cfg.Workspace, cfg.OpenAIBaseURL = t.TempDir(), t.TempDir(), ""
	cfg.Provider, cfg.OpenAIAPIKey = "openai", "fixture"
	a, err := New(AppOptions{Config: cfg})
	require.NoError(t, err)
	defer a.Close()
	s, err := a.NewSession(context.Background())
	require.NoError(t, err)
	snapshot, err := s.ContextSnapshot(context.Background())
	require.NoError(t, err)
	require.Contains(t, snapshot.System, "global instructions")
	require.Contains(t, snapshot.System, "saved preference")
}
