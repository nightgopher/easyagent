package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nightgopher/easyagent/internal/easycode"
	"github.com/nightgopher/easyagent/sdk/config"
	"golang.org/x/term"
)

type loginPreset struct {
	Name         string
	Protocol     string // "openai" | "openai-responses" | "anthropic"
	ProtocolName string
	BaseURL      string
	DefaultModel string
}

const magpiePreset = "Magpie 网关（推荐）"

var loginPresets = []loginPreset{
	{Name: magpiePreset, Protocol: "openai", ProtocolName: "OpenAI Chat Completions", BaseURL: config.MagpieLocalURL},
	{Name: "DeepSeek", Protocol: "openai", ProtocolName: "OpenAI Chat Completions", BaseURL: "https://api.deepseek.com/v1", DefaultModel: "deepseek-chat"},
	{Name: "OpenAI 官方", Protocol: "openai-responses", ProtocolName: "OpenAI Responses", BaseURL: "https://api.openai.com/v1", DefaultModel: "gpt-5.2"},
	{Name: "Anthropic Claude", Protocol: "anthropic", ProtocolName: "Anthropic Messages", BaseURL: "https://api.anthropic.com", DefaultModel: "claude-sonnet-4-6"},
	{Name: "智谱 GLM", Protocol: "openai", ProtocolName: "OpenAI Chat Completions", BaseURL: "https://open.bigmodel.cn/api/paas/v4", DefaultModel: "glm-4.7"},
	{Name: "Kimi / Moonshot", Protocol: "openai", ProtocolName: "OpenAI Chat Completions", BaseURL: "https://api.moonshot.cn/v1", DefaultModel: "kimi-k2.5"},
	{Name: "OpenRouter", Protocol: "openai", ProtocolName: "OpenAI Chat Completions", BaseURL: "https://openrouter.ai/api/v1", DefaultModel: "anthropic/claude-sonnet-4.6"},
}

type protocolOption struct {
	ID   string
	Name string
	Hint string
}

var universalProtocols = []protocolOption{
	{ID: "openai", Name: "OpenAI Chat Completions", Hint: "/v1/chat/completions（最通用：DeepSeek、GLM、Kimi、Qwen、Ollama、中转网关等）"},
	{ID: "openai-responses", Name: "OpenAI Responses", Hint: "/v1/responses（OpenAI GPT-5 / o3 / Codex API 及兼容网关）"},
	{ID: "anthropic", Name: "Anthropic Messages", Hint: "/v1/messages（Claude 官方及 Anthropic 兼容端点）"},
}

func runLoginCLI(args []string) {
	if err := runLoginCommand(context.Background(), args, config.HomeDir(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func isInteractiveTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func runLoginCommand(ctx context.Context, args []string, home string, in io.Reader, out io.Writer) error {
	if len(args) > 0 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "codex", "chatgpt":
			return loginWithCodex(ctx, home, out)
		case "easycode":
			return runEasyCodeCommand(ctx, append([]string{"login"}, args[1:]...), home, os.Getenv("EA_EASYCODE_BASE_URL"), out)
		case "-h", "--help", "help":
			fmt.Fprintln(out, "usage: easyagent login [codex|easycode]")
			fmt.Fprintln(out, "交互式登录 ChatGPT (Codex) 或配置任意 OpenAI Chat Completions / OpenAI Responses / Anthropic Messages 模型服务。")
			return nil
		default:
			return fmt.Errorf("未知登录方式 %q；直接运行 easyagent login 打开交互式向导", args[0])
		}
	}

	reader := bufio.NewReader(in)
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "EasyAgent 模型登录与配置")
	fmt.Fprintln(out, "选择一种方式开始使用（直接回车默认选 1）：")
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "  1) ChatGPT / Codex 登录（推荐 · 浏览器 OAuth，免填 API Key）")
	for i, p := range loginPresets {
		fmt.Fprintf(out, "  %d) %s（%s · %s）\n", i+2, p.Name, p.ProtocolName, p.BaseURL)
	}
	customIdx := len(loginPresets) + 2
	easyCodeIdx := customIdx + 1
	fmt.Fprintf(out, "  %d) 自定义模型服务（自选 3 种通用协议：OpenAI Chat Completions / OpenAI Responses / Anthropic Messages）\n", customIdx)
	fmt.Fprintf(out, "  %d) EasyCode 飞书账号（可选）\n", easyCodeIdx)
	fmt.Fprintln(out, "")

	choiceRaw, err := promptLine(reader, out, fmt.Sprintf("请选择 [1-%d，默认 1]: ", easyCodeIdx))
	if err != nil {
		return err
	}
	if choiceRaw == "" {
		choiceRaw = "1"
	}
	choice, err := strconv.Atoi(choiceRaw)
	if err != nil || choice < 1 || choice > easyCodeIdx {
		return fmt.Errorf("无效选项 %q，请输入 1-%d 之间的数字", choiceRaw, easyCodeIdx)
	}

	switch {
	case choice == 1:
		return loginWithCodex(ctx, home, out)
	case choice >= 2 && choice < customIdx:
		preset := loginPresets[choice-2]
		return configureAPIKeyProvider(reader, out, home, preset.Name, preset.Protocol, preset.BaseURL, preset.DefaultModel)
	case choice == customIdx:
		return configureCustomProvider(reader, out, home)
	default:
		return runEasyCodeCommand(ctx, []string{"login"}, home, os.Getenv("EA_EASYCODE_BASE_URL"), out)
	}
}

func loginWithCodex(ctx context.Context, home string, out io.Writer) error {
	if err := runCodexCommand(ctx, []string{"login"}, home, out); err != nil {
		return err
	}
	if err := saveCLIDefault(home, cliDefaultModel{Provider: "codex", Model: codexModels[0].ID}); err != nil {
		return err
	}
	// Clear any previously pinned EasyCode CLI selection so Codex takes effect.
	_ = clearEasyCodeCLISelection(home)
	fmt.Fprintf(out, "已将 CLI 默认模型设为 codex/%s。后续可用 /model 切换模型，或再次运行 easyagent login 更换服务商。\n", codexModels[0].ID)
	return nil
}

func clearEasyCodeCLISelection(home string) error {
	mgr, err := easycode.NewManager(home, os.Getenv("EA_EASYCODE_BASE_URL"))
	if err != nil {
		return err
	}
	return mgr.ClearCLIModel(context.Background())
}

func configureCustomProvider(reader *bufio.Reader, out io.Writer, home string) error {
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "选择接口协议（默认 1）：")
	for i, proto := range universalProtocols {
		fmt.Fprintf(out, "  %d) %s — %s\n", i+1, proto.Name, proto.Hint)
	}
	raw, err := promptLine(reader, out, "协议 [1-3，默认 1]: ")
	if err != nil {
		return err
	}
	if raw == "" {
		raw = "1"
	}
	idx, err := strconv.Atoi(raw)
	if err != nil || idx < 1 || idx > len(universalProtocols) {
		return fmt.Errorf("无效协议选项 %q", raw)
	}
	proto := universalProtocols[idx-1]
	defaultBase := "https://api.openai.com/v1"
	defaultModel := "gpt-4o"
	switch proto.ID {
	case "openai-responses":
		defaultModel = "gpt-5.2"
	case "anthropic":
		defaultBase = "https://api.anthropic.com"
		defaultModel = "claude-sonnet-4-6"
	}
	return configureAPIKeyProvider(reader, out, home, proto.Name, proto.ID, defaultBase, defaultModel)
}

func configureAPIKeyProvider(reader *bufio.Reader, out io.Writer, home, label, protocol, defaultBase, defaultModel string) error {
	fmt.Fprintf(out, "\n配置 %s（协议：%s）\n", label, protocol)
	apiKey, err := promptLine(reader, out, "API Key: ")
	if err != nil {
		return err
	}
	if apiKey == "" {
		return errors.New("API Key 不能为空")
	}

	modelPrompt := fmt.Sprintf("默认模型 ID [默认 %s]: ", defaultModel)
	if defaultModel == "" {
		modelPrompt = "网关中可用的对话模型 ID: "
	}
	model, err := promptLine(reader, out, modelPrompt)
	if err != nil {
		return err
	}
	if model == "" {
		model = defaultModel
		if model == "" {
			return errors.New("模型 ID 不能为空")
		}
	}

	basePrompt := fmt.Sprintf("服务地址 Base URL [默认 %s]: ", defaultBase)
	baseURL, err := promptLine(reader, out, basePrompt)
	if err != nil {
		return err
	}
	if baseURL == "" {
		baseURL = defaultBase
	}
	baseURL = strings.TrimRight(baseURL, "/")

	updates := map[string]string{
		"EA_PROVIDER":      protocol,
		"EA_MODEL_GATEWAY": "direct",
	}
	if label == magpiePreset {
		updates["EA_MODEL_GATEWAY"] = "magpie"
	}
	if protocol == "anthropic" {
		updates["ANTHROPIC_API_KEY"] = apiKey
		updates["ANTHROPIC_BASE_URL"] = baseURL
		updates["ANTHROPIC_MODEL"] = model
	} else {
		updates["OPENAI_API_KEY"] = apiKey
		updates["OPENAI_BASE_URL"] = baseURL
		updates["OPENAI_MODEL"] = model
	}

	envPath := filepath.Join(home, ".env")
	if err := upsertDotEnv(envPath, updates); err != nil {
		return fmt.Errorf("保存配置到 %s 失败: %w", envPath, err)
	}
	if err := saveCLIDefault(home, cliDefaultModel{Provider: protocol, Model: model}); err != nil {
		return err
	}
	_ = clearEasyCodeCLISelection(home)

	// Export into the current process so first-run onboarding can launch TUI immediately.
	for k, v := range updates {
		_ = os.Setenv(k, v)
	}
	fmt.Fprintf(out, "\n已保存配置到 %s（%s / %s）。\n", envPath, protocol, model)
	return nil
}

func promptLine(reader *bufio.Reader, out io.Writer, label string) (string, error) {
	if _, err := fmt.Fprint(out, label); err != nil {
		return "", err
	}
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if errors.Is(err, io.EOF) && strings.TrimSpace(line) == "" {
		return "", errors.New("已取消配置")
	}
	return strings.TrimSpace(line), nil
}

// upsertDotEnv updates or appends KEY=VALUE pairs in path while preserving
// comments and unrelated entries. The file is written atomically with 0600 mode.
func upsertDotEnv(path string, updates map[string]string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	var lines []string
	if raw, err := os.ReadFile(path); err == nil { // #nosec G304 -- user-owned ~/.easyagent/.env config file
		lines = strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
		if len(lines) == 1 && lines[0] == "" {
			lines = nil
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	seen := map[string]bool{}
	out := make([]string, 0, len(lines)+len(updates))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out = append(out, line)
			continue
		}
		key, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			out = append(out, line)
			continue
		}
		key = strings.TrimSpace(strings.TrimPrefix(key, "export "))
		// Drop legacy alias keys when writing canonical provider keys so they
		// cannot shadow the newly saved settings.
		if _, writingOpenAI := updates["OPENAI_API_KEY"]; writingOpenAI && (key == "EA_API_KEY" || key == "EA_BASE_URL" || key == "EA_MODEL") {
			continue
		}
		if val, exists := updates[key]; exists {
			out = append(out, key+"="+val)
			seen[key] = true
			continue
		}
		out = append(out, line)
	}
	// Deterministic key order for newly appended keys.
	order := []string{"EA_PROVIDER", "EA_MODEL_GATEWAY", "OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_MODEL", "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL"}
	for _, k := range order {
		if v, ok := updates[k]; ok && !seen[k] {
			out = append(out, k+"="+v)
			seen[k] = true
		}
	}
	for k, v := range updates {
		if !seen[k] {
			out = append(out, k+"="+v)
		}
	}

	tmp, err := os.CreateTemp(dir, ".env.tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(0600); err == nil {
		_, err = tmp.WriteString(strings.Join(out, "\n") + "\n")
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
