package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefault(t *testing.T) {
	cfg := Default()
	assert.Equal(t, "easyagent", cfg.Name)
	assert.Equal(t, "127.0.0.1", cfg.Host)
	assert.Equal(t, 8080, cfg.Port)
	assert.Equal(t, "", cfg.Provider)
	assert.Equal(t, 200, cfg.MaxTurns)
}

func TestBashDefaultOnAndRespectExplicitOverrides(t *testing.T) {
	t.Setenv("EA_ENABLE_BASH", "")
	cfg := Default()
	require.True(t, cfg.EnableBash)

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("enable_bash: false\n"), 0o600))
	require.NoError(t, cfg.LoadFromYAML(path))
	require.False(t, cfg.EnableBash)

	t.Setenv("EA_ENABLE_BASH", "true")
	cfg.LoadFromEnv()
	require.True(t, cfg.EnableBash)
	t.Setenv("EA_ENABLE_BASH", "false")
	cfg.LoadFromEnv()
	require.False(t, cfg.EnableBash)

	cfg = Default()
	dir := t.TempDir()
	require.NoError(t, SaveBuiltinToolSetting(dir, "bash", false))
	cfg.LoadRuntimeOverrides(dir)
	require.False(t, cfg.EnableBash)
}

func TestWebToolsDefaultOnAndRespectExplicitOverrides(t *testing.T) {
	t.Setenv("EA_ENABLE_WEB", "")
	t.Setenv("EA_ENABLE_WEB_SEARCH", "")
	cfg := Default()
	require.True(t, cfg.EnableWeb)
	require.True(t, cfg.EnableWebSearch)

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("enable_web: false\nenable_web_search: false\n"), 0o600))
	require.NoError(t, cfg.LoadFromYAML(path))
	require.False(t, cfg.EnableWeb)
	require.False(t, cfg.EnableWebSearch)

	t.Setenv("EA_ENABLE_WEB", "true")
	t.Setenv("EA_ENABLE_WEB_SEARCH", "true")
	cfg.LoadFromEnv()
	require.True(t, cfg.EnableWeb)
	require.True(t, cfg.EnableWebSearch)

	t.Setenv("EA_ENABLE_WEB", "false")
	t.Setenv("EA_ENABLE_WEB_SEARCH", "0")
	cfg.LoadFromEnv()
	require.False(t, cfg.EnableWeb)
	require.False(t, cfg.EnableWebSearch)
}

func TestLoadFromEnv(t *testing.T) {
	cfg := Default()

	os.Setenv("EA_PROVIDER", "openai")
	os.Setenv("OPENAI_API_KEY", "test-key")
	os.Setenv("OPENAI_MODEL", "gpt-4")
	os.Setenv("OPENAI_BASE_URL", "https://api.test.com")
	os.Setenv("EA_PORT", "9090")
	defer func() {
		os.Unsetenv("EA_PROVIDER")
		os.Unsetenv("OPENAI_API_KEY")
		os.Unsetenv("OPENAI_MODEL")
		os.Unsetenv("OPENAI_BASE_URL")
		os.Unsetenv("EA_PORT")
	}()

	cfg.LoadFromEnv()
	assert.Equal(t, "openai", cfg.Provider)
	assert.Equal(t, "test-key", cfg.OpenAIAPIKey)
	assert.Equal(t, "gpt-4", cfg.OpenAIModel)
	assert.Equal(t, "https://api.test.com", cfg.OpenAIBaseURL)
	assert.Equal(t, 9090, cfg.Port)
}

func TestEnvReadsEAPrefixOnly(t *testing.T) {
	t.Setenv("EA_PROVIDER", "openai")
	t.Setenv("PI_GO_PROVIDER", "anthropic")
	assert.Equal(t, "openai", Env("EA_PROVIDER"))

	t.Setenv("EA_PROVIDER", "")
	assert.Equal(t, "", Env("EA_PROVIDER"))
}

func TestServerKeyDoesNotOverrideModelKey(t *testing.T) {
	t.Setenv("EA_API_KEY", "upstream-key")
	t.Setenv("EA_SERVER_API_KEY", "desktop-session-key")
	t.Setenv("EA_MCP_CONFIG", "/tmp/user-mcp.json")
	cfg := Default()
	cfg.LoadFromEnv()
	assert.Equal(t, "upstream-key", cfg.OpenAIAPIKey)
	assert.Equal(t, "desktop-session-key", cfg.APIKey)
	assert.Equal(t, "desktop-session-key", ServerAPIKey())
	assert.Equal(t, "/tmp/user-mcp.json", cfg.MCPConfigPath)
	t.Setenv("EA_SERVER_API_KEY", "")
	assert.Equal(t, "upstream-key", ServerAPIKey())
}

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	content := "TEST_VAR_123=hello_world\n# comment\n\nANOTHER_VAR=456\n"
	require.NoError(t, os.WriteFile(envFile, []byte(content), 0o644))

	err := LoadDotEnv(envFile)
	require.NoError(t, err)
	defer func() {
		os.Unsetenv("TEST_VAR_123")
		os.Unsetenv("ANOTHER_VAR")
	}()

	assert.Equal(t, "hello_world", os.Getenv("TEST_VAR_123"))
	assert.Equal(t, "456", os.Getenv("ANOTHER_VAR"))
}

func TestLoadDotEnv_NotExist(t *testing.T) {
	err := LoadDotEnv("/nonexistent/.env")
	assert.Error(t, err)
}

func TestASRProviderCredentialPairing(t *testing.T) {
	for _, tc := range []struct{ name, asr, silicon, gateway, base, override, wantKey, wantURL string }{
		{name: "gateway", gateway: "gw", base: "https://gateway.test/v1", wantKey: "gw", wantURL: "https://gateway.test/v1"},
		{name: "gateway without endpoint", gateway: "gw", wantURL: "https://api.siliconflow.cn"},
		{name: "explicit URL must not receive gateway key", gateway: "gw", base: "https://gateway.test", override: "https://other.test", wantURL: "https://other.test"},
		{name: "explicit URL must not receive silicon key", silicon: "sf", override: "https://other.test", wantURL: "https://other.test"},
		{name: "silicon precedence", silicon: "sf", gateway: "gw", base: "https://gateway.test", wantKey: "sf", wantURL: "https://api.siliconflow.cn"},
		{name: "explicit provider", asr: "explicit", gateway: "gw", base: "https://gateway.test", override: "https://asr.test", wantKey: "explicit", wantURL: "https://asr.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, name := range []string{"ASR_API_KEY", "ASR_BASE_URL", "SILICONFLOW_API_KEY", "EA_API_KEY", "OPENAI_API_KEY", "EA_BASE_URL", "OPENAI_BASE_URL"} {
				t.Setenv(name, "")
			}
			t.Setenv("ASR_API_KEY", tc.asr)
			t.Setenv("ASR_BASE_URL", tc.override)
			t.Setenv("SILICONFLOW_API_KEY", tc.silicon)
			c := Default()
			c.OpenAIAPIKey, c.OpenAIBaseURL = tc.gateway, tc.base
			c.LoadFromEnv()
			assert.Equal(t, tc.wantKey, c.ASRAPIKey)
			assert.Equal(t, tc.wantURL, c.ASRBaseURL)
		})
	}
}

func TestASRPreservesFileConfiguration(t *testing.T) {
	for _, name := range []string{"ASR_API_KEY", "ASR_BASE_URL", "ASR_MODEL", "SILICONFLOW_API_KEY"} {
		t.Setenv(name, "")
	}
	c := Default()
	c.ASRAPIKey = "file-key"
	c.ASRBaseURL = "https://file.test/v1"
	c.ASRModel = "file-model"
	c.LoadFromEnv()
	assert.Equal(t, "file-key", c.ModelServices.ASRAPIKey)
	assert.Equal(t, "https://file.test/v1", c.ModelServices.ASRBaseURL)
	assert.Equal(t, "file-model", c.ModelServices.ASRModel)
}

func TestModelServicesFollowAndPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"unknown":{"keep":true},"model_services":{"future":"keep","asr_api_key":"old"}}`), 0600))
	original := ModelServices{JevModel: "judge", JevObserveTriage: true}
	require.NoError(t, SaveRuntimeOverrideModelServices(dir, original))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"future": "keep"`)
	assert.Contains(t, string(data), `"unknown"`)
	assert.NotContains(t, string(data), `"old"`)
	c := Config{OpenAIBaseURL: "https://one.test", OpenAIAPIKey: "one"}
	c.LoadRuntimeOverrides(dir)
	assert.Equal(t, original, c.ModelServices)
	assert.Equal(t, "one", c.ResolvedModelServices().ASRAPIKey)
	assert.Equal(t, "https://one.test", c.ResolvedModelServices().JevBaseURL)
	c.OpenAIBaseURL, c.OpenAIAPIKey = "https://two.test", "two"
	assert.Equal(t, "two", c.ResolvedModelServices().ASRAPIKey)
	assert.Equal(t, "https://two.test", c.ResolvedModelServices().JevBaseURL)
	assert.Equal(t, original, c.ModelServices)
	c.SetModelServices(ModelServices{ASRAPIKey: "private", JevBaseURL: "https://other.test"})
	assert.Empty(t, c.ResolvedModelServices().ASRBaseURL)
	assert.Empty(t, c.ResolvedModelServices().JevAPIKey)
}

func TestRuntimeModelServicesPartialPairDoesNotBorrowEnvironment(t *testing.T) {
	for _, field := range []string{`"asr_base_url":"https://saved.test"`, `"asr_api_key":"saved-key"`} {
		t.Run(field, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"model_services":{`+field+`}}`), 0600))
			t.Setenv("ASR_API_KEY", "env-key")
			t.Setenv("ASR_BASE_URL", "https://env.test")
			t.Setenv("SILICONFLOW_API_KEY", "")
			c := Default()
			c.LoadFromEnv()
			c.LoadRuntimeOverrides(dir)
			if field == `"asr_base_url":"https://saved.test"` {
				require.Equal(t, "https://saved.test", c.ModelServices.ASRBaseURL)
				require.Empty(t, c.ModelServices.ASRAPIKey)
			} else {
				require.Empty(t, c.ModelServices.ASRBaseURL)
				require.Equal(t, "saved-key", c.ModelServices.ASRAPIKey)
			}
		})
	}
}

func TestASRYAMLAndEnvDoNotMixPairs(t *testing.T) {
	for _, name := range []string{"ASR_API_KEY", "ASR_BASE_URL", "ASR_MODEL", "SILICONFLOW_API_KEY"} {
		t.Setenv(name, "")
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("asr_api_key: yaml-key\nasr_base_url: https://yaml.test\nasr_model: yaml-model\n"), 0600))
	c := Default()
	require.NoError(t, c.LoadFromYAML(path))
	assert.Equal(t, "yaml-key", c.ASRAPIKey)
	t.Setenv("ASR_BASE_URL", "https://env.test")
	c.LoadFromEnv()
	assert.Empty(t, c.ASRAPIKey)
	assert.Equal(t, "https://env.test", c.ASRBaseURL)
	assert.Equal(t, "yaml-model", c.ASRModel)
}

func TestPrivacyMaskingConfigPrecedence(t *testing.T) {
	t.Setenv("EA_PRIVACY_MASKING", "")
	cfg := Default()
	if cfg.PrivacyMasking {
		t.Fatal("privacy must default off")
	}
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte("privacy_masking: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := cfg.LoadFromYAML(file); err != nil {
		t.Fatal(err)
	}
	if !cfg.PrivacyMasking {
		t.Fatal("yaml did not enable privacy")
	}
	t.Setenv("EA_PRIVACY_MASKING", "0")
	cfg.LoadFromEnv()
	if cfg.PrivacyMasking {
		t.Fatal("environment did not override yaml")
	}
	t.Setenv("EA_PRIVACY_MASKING", "1")
	cfg.LoadFromEnv()
	if !cfg.PrivacyMasking {
		t.Fatal("environment did not enable privacy")
	}
}
