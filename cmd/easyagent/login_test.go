package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoginPresetDeepSeekWritesEnvAndCLIDefault(t *testing.T) {
	home := t.TempDir()
	// Choice 3 = DeepSeek, API key, default model (Enter), default base URL (Enter)
	in := strings.NewReader("3\nsk-deepseek-123\n\n\n")
	var out bytes.Buffer

	if err := runLoginCommand(context.Background(), nil, home, in, &out); err != nil {
		t.Fatalf("runLoginCommand: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(home, ".env"))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	content := string(raw)
	for _, want := range []string{
		"EA_PROVIDER=openai",
		"OPENAI_API_KEY=sk-deepseek-123",
		"OPENAI_BASE_URL=https://api.deepseek.com/v1",
		"OPENAI_MODEL=deepseek-chat",
	} {
		if !strings.Contains(content, want) {
			t.Errorf(".env missing %q:\n%s", want, content)
		}
	}

	choice, err := loadCLIDefault(home)
	if err != nil {
		t.Fatalf("loadCLIDefault: %v", err)
	}
	if choice.Provider != "openai" || choice.Model != "deepseek-chat" {
		t.Fatalf("unexpected cli default: %+v", choice)
	}
}

func TestLoginCustomOpenAIResponses(t *testing.T) {
	home := t.TempDir()
	// Choice 9 = Custom, Protocol 2 = OpenAI Responses, API key, model, custom base URL
	in := strings.NewReader("9\n2\nsk-resp-key\ngpt-5.2\nhttps://relay.example.com/v1\n")
	var out bytes.Buffer

	if err := runLoginCommand(context.Background(), nil, home, in, &out); err != nil {
		t.Fatalf("runLoginCommand: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(home, ".env"))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	content := string(raw)
	for _, want := range []string{
		"EA_PROVIDER=openai-responses",
		"OPENAI_API_KEY=sk-resp-key",
		"OPENAI_BASE_URL=https://relay.example.com/v1",
		"OPENAI_MODEL=gpt-5.2",
	} {
		if !strings.Contains(content, want) {
			t.Errorf(".env missing %q:\n%s", want, content)
		}
	}

	choice, err := loadCLIDefault(home)
	if err != nil {
		t.Fatalf("loadCLIDefault: %v", err)
	}
	if choice.Provider != "openai-responses" || choice.Model != "gpt-5.2" {
		t.Fatalf("unexpected cli default: %+v", choice)
	}
}

func TestUpsertDotEnvPreservesUnrelatedAndDropsLegacyAliases(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	initial := "# user comment\nEA_ENABLE_BASH=true\nEA_API_KEY=old-key\nEA_BASE_URL=http://localhost:4001\nEA_MODEL=old-model\n"
	if err := os.WriteFile(envPath, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	if err := upsertDotEnv(envPath, map[string]string{
		"EA_PROVIDER":     "openai",
		"OPENAI_API_KEY":  "sk-new",
		"OPENAI_BASE_URL": "https://api.deepseek.com/v1",
		"OPENAI_MODEL":    "deepseek-chat",
	}); err != nil {
		t.Fatalf("upsertDotEnv: %v", err)
	}
	raw, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	if !strings.Contains(got, "# user comment") || !strings.Contains(got, "EA_ENABLE_BASH=true") {
		t.Fatalf("unrelated lines lost:\n%s", got)
	}
	if strings.Contains(got, "EA_API_KEY=") || strings.Contains(got, "EA_BASE_URL=") || strings.Contains(got, "EA_MODEL=") {
		t.Fatalf("legacy alias keys should be removed:\n%s", got)
	}
	if !strings.Contains(got, "OPENAI_API_KEY=sk-new") {
		t.Fatalf("missing new key:\n%s", got)
	}
}

func TestLoginMagpie(t *testing.T) {
	for _, name := range []string{"EA_PROVIDER", "EA_MODEL_GATEWAY", "OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_MODEL"} {
		t.Setenv(name, "")
	}
	home := t.TempDir()
	var out bytes.Buffer
	if err := runLoginCommand(context.Background(), nil, home, strings.NewReader("2\nfixture-key\ngateway/chat\n\n"), &out); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("EA_MODEL_GATEWAY") != "magpie" || os.Getenv("OPENAI_BASE_URL") != "http://127.0.0.1:3425/v1" || strings.Contains(out.String(), "fixture-key") {
		t.Fatal("incorrect Magpie preset")
	}
}
