package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// ansiEscapeRegex matches complete ANSI escape sequences so they can be
// stripped from config values. Covers:
//   - OSC sequences: ESC ] ... BEL            (e.g. \x1b]11;rgb:...\x07)
//   - CSI sequences: ESC [ params... letter    (e.g. \x1b[A, \x1b[2;3H)
//   - Incomplete CSI opener: ESC [             (leftover when only ESC+[ leaked)
var ansiEscapeRegex = regexp.MustCompile(`\x1b\][^\x07]*\x07|\x1b\[[0-9;?<=>]*[a-zA-Z]|\x1b\[`)

// sanitizeConfigString strips ANSI escape sequences and other non-printable
// control characters from configuration string values.
//
// Root cause of the infamous "\x1b[A\x1b[/v1/chat/completions" bug:
// When a user presses arrow keys during interactive input (e.g. during
// install.sh's read prompts, or in the TUI before the fix), the raw ESC
// byte (0x1B) and subsequent CSI sequences can get written into .env
// files or environment variables. These control characters are invisible
// in most editors but cause URL parse failures and other subtle bugs.
//
// This function strips complete ANSI escape sequences FIRST (using regex),
// then removes any remaining stray control characters.
func sanitizeConfigString(s string) string {
	// Step 1: Remove complete ANSI escape sequences (ESC + printable chars)
	s = ansiEscapeRegex.ReplaceAllString(s, "")
	// Step 2: Remove any remaining individual control characters
	var b strings.Builder
	for _, r := range s {
		if r == '\t' || r >= 0x20 && r != 0x7F {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type Config struct {
	PrivacyMasking                bool // opt-in reversible credential masking for chat providers
	ThinkingMode, ReasoningEffort string
	ThinkingBudget                int
	Name                          string
	Host                          string
	Port                          int
	DataDir                       string
	// HooksDir is a trusted host-owned directory supplied by the entrypoint;
	// an empty value disables command hooks for embedded SDK users.
	HooksDir string
	MaxTurns int
	Timeout  time.Duration

	// Provider
	Provider string // anthropic / openai / openai-responses / deepv / codex

	// Anthropic
	AnthropicAPIKey  string
	AnthropicModel   string
	AnthropicBaseURL string

	// OpenAI-compatible
	OpenAIAPIKey  string
	OpenAIModel   string
	OpenAIBaseURL string
	Magpie        bool // OpenAI-compatible connection explicitly selected as Magpie.

	// Codex (ChatGPT OAuth subscription)
	CodexModel string

	// Tool sandbox
	AllowOutsideWorkspace  bool // Explicit file-path policy; independent of confirmation.
	Workspace              string
	EnableBash             bool
	AutoApprove            bool              // 全权模式：跳过危险工具的 y/n 确认（信得过自己环境再开）
	DefaultAccessMode      string            // ask/full; empty preserves AutoApprove compatibility.
	ChannelAccessModes     map[string]string // Application-defined channel defaults.
	EnableWeb              bool
	WebTimeoutSeconds      int
	EnableWebSearch        bool
	EnableComputerUse      bool     // experimental: expose the computer-use tool
	ComputerApprovalPolicy string   // computer perform_action 审批策略: "ask"(默认) | "auto"(仅高危确认)
	ApprovedApps           []string // 已批准执行键鼠控制的应用（bundle id 或名称）
	MCPConfigPath          string   // User MCP configuration; empty uses ~/.easyagent/mcp.json.
	ToolSearch             string   // off (default) or local; host tool-definition loading policy.

	// Execution backend
	ExecutionMode string // "local" (default) or "ssh"
	SSHHost       string // user@host for SSH mode
	SSHPort       int    // SSH port (default 22)
	SSHWorkDir    string // Remote working directory for SSH mode

	// Tool output
	MaxOutputLen int
	// MaxOutputTokens overrides the model catalog's per-request output limit
	// when positive; see the yamlConfig field of the same name.
	MaxOutputTokens int

	// 工具输出概览化阈值（字符）：超过该长度的大输出替换为结构概览，
	// 模型可用 full_output 按 ref 取回全文。0 用内置默认（30000）。
	SynopsisThreshold int

	// Tool filtering
	AllowedTools         []string
	BlockedTools         []string
	builtinTools         map[string]bool
	builtinCommandLine   map[string]bool
	builtinStartupSource map[string]string

	// Prompt
	PromptTemplate string

	// Guard profile (see guard.go). Every section is optional: nil keeps the
	// default behaviour for deployments that do not configure one.
	PromptFile string
	// ContextScope is empty/all for legacy instruction discovery, or project
	// to load instructions only from the explicitly configured workspace.
	ContextScope string
	Skills       *SkillsConfig
	FilePolicy   *FilePolicy
	BashPolicy   *BashPolicy
	Submit       *SubmitConfig

	// Knowledge base (second-brain)
	KBRepoPath string // path to the personal knowledge repo (default: ~/agent-lessons)

	// Non-chat model services, all optional. Each one is resolved per request
	// from the live config, so a connection saved from settings applies at once.
	ModelServices ModelServices

	// Legacy ASR fields remain available to SDK callers.
	ASRAPIKey             string
	ASRModel              string
	ASRBaseURL            string
	modelServicesOverride bool
	asrInitialized        bool

	// Skill marketplace (EasyCode official skill store)
	SkillMarketEnabled  bool   // expose skill_market tool and REST endpoints (default: true)
	SkillMarketBaseURL  string // store endpoint (default: https://skills.deepvlab.ai)
	SkillMarketSkillDir string // local install root (default: ~/.agents/skills)

	// Expert market (remote expert/team template catalog on the same store)
	ExpertMarketEnabled bool   // expose expert market REST endpoints (default: true)
	ExpertMarketBaseURL string // catalog endpoint (default: https://skills.deepvlab.ai)

	// Server security
	APIKey string // Bearer token for HTTP API auth (empty = no auth, backward compatible)
}

// ModelServices groups the model capabilities a host uses besides chat. The
// zero value means "follow the chat connection": no extra key, the provider's
// default endpoint, the provider's usual model.
type ModelServices struct {
	// ASR transcribes voice input (POST /asr/transcribe). Model defaults to
	// TeleAI/TeleSpeechASR; an empty BaseURL/APIKey inherits the chat provider's.
	ASRModel   string `json:"asr_model,omitempty"`
	ASRBaseURL string `json:"asr_base_url,omitempty"`
	ASRAPIKey  string `json:"asr_api_key,omitempty"`
	// Jev makes structured judgements (noul / choice / score) for triage. Empty
	// BaseURL/APIKey inherits the chat provider's, so a gateway serves both.
	JevModel   string `json:"jev_model,omitempty"`
	JevBaseURL string `json:"jev_base_url,omitempty"`
	JevAPIKey  string `json:"jev_api_key,omitempty"`
	// JevObserveTriage explicitly permits observation-mode message triage.
	JevObserveTriage bool `json:"jev_observe_triage,omitempty"`
	// Embedding vectorises knowledge for semantic retrieval. Not yet consumed
	// by the keyword index; it is configured so the page can show what is set.
	EmbeddingModel   string `json:"embedding_model,omitempty"`
	EmbeddingBaseURL string `json:"embedding_base_url,omitempty"`
	EmbeddingAPIKey  string `json:"embedding_api_key,omitempty"`
}

// HomeDirName is the directory name used for persistent EasyAgent user data.
const HomeDirName = ".easyagent"

func Default() Config {
	return Config{
		Name:       "easyagent",
		Host:       "127.0.0.1",
		Port:       8080,
		DataDir:    "./data",
		MaxTurns:   200,
		ToolSearch: "off",
		Timeout:    5 * time.Minute,

		Provider: "",

		AnthropicBaseURL: "https://api.anthropic.com",

		OpenAIAPIKey:  "sk-local-gateway-hwj123hwj",
		OpenAIBaseURL: "http://localhost:4001",
		OpenAIModel:   "longcat-opus",

		Workspace:              "", // empty = use cwd
		EnableBash:             true,
		EnableWeb:              true,
		WebTimeoutSeconds:      30,
		EnableWebSearch:        true,
		EnableComputerUse:      false, // opt-in experimental
		ComputerApprovalPolicy: "ask",

		MaxOutputLen: 51200,

		KBRepoPath:          "", // empty → defaults to ~/agent-lessons at runtime
		SkillMarketEnabled:  true,
		ExpertMarketEnabled: true,
	}
}

// HomeDir returns the user's persistent EasyAgent data directory.
func HomeDir() string {
	if dir := os.Getenv("EA_HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return HomeDirName
	}
	return filepath.Join(home, HomeDirName)
}

// ServerAPIKey separates the local client credential from the upstream model
// key while retaining EA_API_KEY compatibility for existing deployments.
func ServerAPIKey() string {
	if value := Env("EA_SERVER_API_KEY"); value != "" {
		return sanitizeConfigString(value)
	}
	return sanitizeConfigString(Env("EA_API_KEY"))
}

// Env reads an EasyAgent-prefixed environment variable (EA_*).
func Env(name string) string {
	return os.Getenv(name)
}

func getEnv(name, fallback string) string {
	if value := Env(name); value != "" {
		return value
	}
	return fallback
}

func getEnvBool(name string, fallback bool) bool {
	value := Env(name)
	if value == "" {
		return fallback
	}
	return strings.EqualFold(value, "true") || value == "1"
}

func getEnvInt(name string, fallback int) int {
	value := Env(name)
	if parsed, err := strconv.Atoi(value); value != "" && err == nil {
		return parsed
	}
	return fallback
}

// LoadFromEnv 从环境变量中加载配置，覆盖默认值。
func (c *Config) LoadFromEnv() {
	c.PrivacyMasking = getEnvBool("EA_PRIVACY_MASKING", c.PrivacyMasking)
	if value := getEnv("EA_TOOL_SEARCH", ""); value != "" {
		c.ToolSearch = value
	}
	if v := getEnv("EA_PROVIDER", ""); v != "" {
		c.Provider = v
	}
	if v := getEnv("EA_HOST", ""); v != "" {
		c.Host = v
	}
	if v := getEnvInt("EA_PORT", 0); v > 0 {
		c.Port = v
	}
	if v := getEnv("EA_DATA_DIR", ""); v != "" {
		c.DataDir = v
	}
	if v := getEnv("EA_WORKSPACE", ""); v != "" {
		c.Workspace = v
	}
	if v := getEnv("EA_MCP_CONFIG", ""); v != "" {
		c.MCPConfigPath = v
	}
	c.EnableBash = getEnvBool("EA_ENABLE_BASH", c.EnableBash)
	if Env("EA_ENABLE_BASH") != "" {
		c.markBuiltinStartupSource("bash", "environment")
	}
	c.AutoApprove = getEnvBool("EA_AUTO_APPROVE", c.AutoApprove)
	if mode := getEnv("EA_DEFAULT_ACCESS_MODE", ""); ValidAccessMode(mode) {
		c.DefaultAccessMode = mode
	}
	c.AllowOutsideWorkspace = getEnvBool("EA_ALLOW_OUTSIDE_WORKSPACE", c.AllowOutsideWorkspace)
	c.EnableWeb = getEnvBool("EA_ENABLE_WEB", c.EnableWeb)
	if Env("EA_ENABLE_WEB") != "" {
		c.markBuiltinStartupSource("web_fetch", "environment")
	}
	c.WebTimeoutSeconds = getEnvInt("EA_WEB_TIMEOUT_SECONDS", c.WebTimeoutSeconds)
	c.EnableWebSearch = getEnvBool("EA_ENABLE_WEB_SEARCH", c.EnableWebSearch)
	if Env("EA_ENABLE_WEB_SEARCH") != "" {
		c.markBuiltinStartupSource("web_search", "environment")
	}
	c.EnableComputerUse = getEnvBool("EA_ENABLE_COMPUTER_USE", c.EnableComputerUse)
	if p := os.Getenv("EA_COMPUTER_APPROVAL_POLICY"); p == "auto" || p == "ask" {
		c.ComputerApprovalPolicy = p
	}

	c.ThinkingMode = getEnv("EA_THINKING", c.ThinkingMode)
	c.ReasoningEffort = getEnv("EA_REASONING_EFFORT", c.ReasoningEffort)
	c.ThinkingBudget = getEnvInt("EA_THINKING_BUDGET", c.ThinkingBudget)
	// Anthropic
	if v := os.Getenv("ANTHROPIC_API_KEY"); v != "" {
		c.AnthropicAPIKey = sanitizeConfigString(v)
	}
	if v := os.Getenv("ANTHROPIC_MODEL"); v != "" {
		c.AnthropicModel = sanitizeConfigString(v)
	}
	if v := os.Getenv("ANTHROPIC_BASE_URL"); v != "" {
		c.AnthropicBaseURL = sanitizeConfigString(v)
	}

	// OpenAI-compatible gateway
	// EA_API_KEY is preferred; OPENAI_API_KEY remains accepted.
	if v := getEnv("EA_API_KEY", ""); v != "" {
		c.OpenAIAPIKey = sanitizeConfigString(v)
	} else if v := os.Getenv("OPENAI_API_KEY"); v != "" {
		c.OpenAIAPIKey = sanitizeConfigString(v)
	}
	if v := getEnv("EA_MODEL", ""); v != "" {
		c.OpenAIModel = sanitizeConfigString(v)
	} else if v := os.Getenv("OPENAI_MODEL"); v != "" {
		c.OpenAIModel = sanitizeConfigString(v)
	}
	if v := getEnv("EA_BASE_URL", ""); v != "" {
		c.OpenAIBaseURL = sanitizeConfigString(v)
	} else if v := os.Getenv("OPENAI_BASE_URL"); v != "" {
		c.OpenAIBaseURL = sanitizeConfigString(v)
	}

	// A Magpie preset must never pick up a direct provider's credentials.
	if c.Provider == "magpie" {
		c.Provider = "openai"
		c.Magpie = true
		c.OpenAIBaseURL = sanitizeConfigString(getEnv("MAGPIE_BASE_URL", MagpieLocalURL))
		c.OpenAIAPIKey = sanitizeConfigString(getEnv("MAGPIE_API_KEY", ""))
		c.OpenAIModel = sanitizeConfigString(getEnv("EA_MODEL", ""))
	} else if v := getEnv("EA_MODEL_GATEWAY", ""); v != "" {
		c.Magpie = v == "magpie" && c.Provider == "openai"
	}

	// Codex (ChatGPT OAuth subscription)
	if v := getEnv("EA_CODEX_MODEL", ""); v != "" {
		c.CodexModel = sanitizeConfigString(v)
	}

	// Tool output
	if n := getEnvInt("EA_MAX_OUTPUT_LEN", c.MaxOutputLen); n > 0 {
		c.MaxOutputLen = n
	}
	// Model output
	if n := getEnvInt("EA_MAX_OUTPUT_TOKENS", c.MaxOutputTokens); n > 0 {
		c.MaxOutputTokens = n
	}
	if n := getEnvInt("EA_SYNOPSIS_THRESHOLD", c.SynopsisThreshold); n > 0 {
		c.SynopsisThreshold = n
	}

	// Execution backend
	if v := getEnv("EA_EXECUTION_MODE", ""); v != "" {
		c.ExecutionMode = v
	}
	if v := getEnv("EA_SSH_HOST", ""); v != "" {
		c.SSHHost = v
	}
	if p := getEnvInt("EA_SSH_PORT", c.SSHPort); p > 0 {
		c.SSHPort = p
	}
	if v := getEnv("EA_SSH_WORKDIR", ""); v != "" {
		c.SSHWorkDir = v
	}

	// Tool filtering
	if v := getEnv("EA_ALLOWED_TOOLS", ""); v != "" {
		c.AllowedTools = strings.Split(v, ",")
	}
	if v := getEnv("EA_BLOCKED_TOOLS", ""); v != "" {
		c.BlockedTools = strings.Split(v, ",")
	}

	// Prompt
	if v := getEnv("EA_PROMPT_TEMPLATE", ""); v != "" {
		c.PromptTemplate = v
	}

	// Knowledge base
	if v := getEnv("EA_KB_REPO_PATH", ""); v != "" {
		c.KBRepoPath = v
	}

	// Skill marketplace
	c.SkillMarketEnabled = getEnvBool("EA_SKILL_MARKET", c.SkillMarketEnabled)
	if v := getEnv("EA_SKILL_MARKET_BASE_URL", ""); v != "" {
		c.SkillMarketBaseURL = sanitizeConfigString(v)
	}
	if v := getEnv("EA_SKILL_MARKET_SKILL_DIR", ""); v != "" {
		c.SkillMarketSkillDir = v
	}

	// Expert market
	c.ExpertMarketEnabled = getEnvBool("EA_EXPERT_MARKET", c.ExpertMarketEnabled)
	if v := getEnv("EA_EXPERT_MARKET_BASE_URL", ""); v != "" {
		c.ExpertMarketBaseURL = sanitizeConfigString(v)
	}

	// ASR: credentials and endpoint must come from the same provider. Never
	// forward a gateway key to the default SiliconFlow endpoint (or vice versa).
	asrKey, siliconKey, asrURL := os.Getenv("ASR_API_KEY"), os.Getenv("SILICONFLOW_API_KEY"), os.Getenv("ASR_BASE_URL")
	key, url := c.ASRAPIKey, c.ASRBaseURL
	model := c.ASRModel
	if c.asrInitialized {
		key, url, model = c.ModelServices.ASRAPIKey, c.ModelServices.ASRBaseURL, c.ModelServices.ASRModel
	}
	if asrKey != "" || asrURL != "" {
		// A new endpoint or key never borrows the other half from YAML.
		key, url = asrKey, asrURL
	} else if key == "" && url == "" && siliconKey != "" {
		key, url = siliconKey, "https://api.siliconflow.cn"
	}
	if key != "" && url == "" {
		url = "https://api.siliconflow.cn"
	}
	if v := os.Getenv("ASR_MODEL"); v != "" {
		model = v
	}
	c.ModelServices.ASRAPIKey, c.ModelServices.ASRBaseURL, c.ModelServices.ASRModel = key, url, model
	c.asrInitialized = true
	resolved := c.ResolvedModelServices()
	c.ASRAPIKey, c.ASRBaseURL, c.ASRModel = resolved.ASRAPIKey, resolved.ASRBaseURL, resolved.ASRModel

	// Server security
	if v := getEnv("EA_API_KEY", ""); v != "" {
		c.APIKey = sanitizeConfigString(v)
	}
	if v := getEnv("EA_SERVER_API_KEY", ""); v != "" {
		c.APIKey = sanitizeConfigString(v)
	}
}

// LoadDotEnv 从 .env 文件读取键值对，设置到环境变量中。
// 已有的环境变量不会被覆盖（即环境变量优先级 > .env 文件）。
func LoadDotEnv(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		// Strip ANSI escape codes from .env values — prevents the
		// "\x1b...http://localhost:4001/v1/chat/completions" URL bug.
		value = sanitizeConfigString(value)
		// 不覆盖已有环境变量
		if os.Getenv(key) == "" {
			_ = os.Setenv(key, value)
		}
	}
	return nil
}

// yamlConfig is the YAML representation of Config for file-based configuration.
// Uses yaml tags so users can write easyagent.yaml (legacy pi-go.yaml is still accepted).
type yamlConfig struct {
	PrivacyMasking        *bool  `yaml:"privacy_masking,omitempty"`
	ThinkingMode          string `yaml:"thinking,omitempty"`
	ReasoningEffort       string `yaml:"reasoning_effort,omitempty"`
	ThinkingBudget        int    `yaml:"thinking_budget,omitempty"`
	AllowOutsideWorkspace bool   `yaml:"allow_outside_workspace,omitempty"`
	Name                  string `yaml:"name,omitempty"`
	Host                  string `yaml:"host,omitempty"`
	Port                  int    `yaml:"port,omitempty"`
	DataDir               string `yaml:"data_dir,omitempty"`

	Provider string `yaml:"provider,omitempty"`

	AnthropicAPIKey  string `yaml:"anthropic_api_key,omitempty"`
	AnthropicModel   string `yaml:"anthropic_model,omitempty"`
	AnthropicBaseURL string `yaml:"anthropic_base_url,omitempty"`

	OpenAIAPIKey  string `yaml:"openai_api_key,omitempty"`
	OpenAIModel   string `yaml:"openai_model,omitempty"`
	OpenAIBaseURL string `yaml:"openai_base_url,omitempty"`

	Workspace          string            `yaml:"workspace,omitempty"`
	MCPConfigPath      string            `yaml:"mcp_config,omitempty"`
	EnableBash         *bool             `yaml:"enable_bash,omitempty"`
	AutoApprove        bool              `yaml:"auto_approve,omitempty"`
	DefaultAccessMode  string            `yaml:"default_access_mode,omitempty"`
	ChannelAccessModes map[string]string `yaml:"channel_access_modes,omitempty"`
	EnableWeb          *bool             `yaml:"enable_web,omitempty"`
	WebTimeoutSeconds  int               `yaml:"web_timeout_seconds,omitempty"`
	EnableWebSearch    *bool             `yaml:"enable_web_search,omitempty"`

	ExecutionMode string `yaml:"execution_mode,omitempty"`
	SSHHost       string `yaml:"ssh_host,omitempty"`
	SSHPort       int    `yaml:"ssh_port,omitempty"`
	SSHWorkDir    string `yaml:"ssh_work_dir,omitempty"`

	MaxOutputLen int `yaml:"max_output_len,omitempty"`

	// MaxOutputTokens overrides the per-request output limit. A model name
	// outside the catalog (a gateway chain such as "coding") otherwise falls
	// back to 4096, which a thinking model can spend on reasoning alone.
	// 0 keeps the catalog value.
	MaxOutputTokens int `yaml:"max_output_tokens,omitempty"`

	SynopsisThreshold int      `yaml:"synopsis_threshold,omitempty"`
	ToolSearch        string   `yaml:"tool_search,omitempty"`
	AllowedTools      []string `yaml:"allowed_tools,omitempty"`
	BlockedTools      []string `yaml:"blocked_tools,omitempty"`

	MaxTurns int           `yaml:"max_turns,omitempty"`
	Timeout  time.Duration `yaml:"timeout,omitempty"`

	APIKey string `yaml:"api_key,omitempty"`

	KBRepoPath string `yaml:"kb_repo_path,omitempty"`

	SkillMarketBaseURL  string `yaml:"skill_market_base_url,omitempty"`
	SkillMarketSkillDir string `yaml:"skill_market_skill_dir,omitempty"`

	ExpertMarketBaseURL string `yaml:"expert_market_base_url,omitempty"`

	ASRAPIKey  string `yaml:"asr_api_key,omitempty"`
	ASRModel   string `yaml:"asr_model,omitempty"`
	ASRBaseURL string `yaml:"asr_base_url,omitempty"`

	StrictConfig bool          `yaml:"strict_config,omitempty"`
	PromptFile   string        `yaml:"prompt_file,omitempty"`
	ContextScope string        `yaml:"context_scope,omitempty"`
	Skills       *SkillsConfig `yaml:"skills,omitempty"`
	FilePolicy   *FilePolicy   `yaml:"file_policy,omitempty"`
	BashPolicy   *BashPolicy   `yaml:"bash_policy,omitempty"`
	Submit       *SubmitConfig `yaml:"submit,omitempty"`
}

// LoadFromYAML loads configuration from a YAML file.
// This is the lowest-priority source: values here are overridden by env vars.
// Call this BEFORE LoadFromEnv for correct precedence.
func (c *Config) LoadFromYAML(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config file: %w", err)
	}

	var yc yamlConfig
	// strict_config rejects unknown keys so a mistyped guard rule fails loudly
	// instead of silently leaving a restriction unconfigured.
	if strictRequested(data) {
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		if err := decoder.Decode(&yc); err != nil {
			return fmt.Errorf("parse YAML: %w", err)
		}
		var extra yaml.Node
		if err := decoder.Decode(&extra); err != io.EOF {
			if err != nil {
				return fmt.Errorf("parse YAML trailing document: %w", err)
			}
			return fmt.Errorf("strict config must contain exactly one YAML document")
		}
	} else if err := yaml.Unmarshal(data, &yc); err != nil {
		return fmt.Errorf("parse YAML: %w", err)
	}
	if err := ValidateContextScope(yc.ContextScope); err != nil {
		return err
	}
	baseDir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("resolve config directory: %w", err)
	}
	for _, value := range []*string{&yc.Workspace, &yc.DataDir, &yc.MCPConfigPath, &yc.KBRepoPath, &yc.SkillMarketSkillDir} {
		if *value != "" {
			*value = resolveConfigPath(baseDir, *value)
		}
	}
	if yc.ContextScope != "" {
		c.ContextScope = yc.ContextScope
	}

	if yc.ThinkingMode != "" {
		c.ThinkingMode = yc.ThinkingMode
	}
	if yc.ReasoningEffort != "" {
		c.ReasoningEffort = yc.ReasoningEffort
	}
	if yc.ThinkingBudget != 0 {
		c.ThinkingBudget = yc.ThinkingBudget
	}
	// Apply YAML values only if non-zero (env vars override later)
	if yc.Name != "" {
		c.Name = yc.Name
	}
	if yc.Host != "" {
		c.Host = yc.Host
	}
	if yc.Port != 0 {
		c.Port = yc.Port
	}
	if yc.DataDir != "" {
		c.DataDir = yc.DataDir
	}
	if yc.PrivacyMasking != nil {
		c.PrivacyMasking = *yc.PrivacyMasking
	}
	if yc.Provider != "" {
		c.Provider = yc.Provider
	}
	if yc.AnthropicAPIKey != "" {
		c.AnthropicAPIKey = yc.AnthropicAPIKey
	}
	if yc.AnthropicModel != "" {
		c.AnthropicModel = yc.AnthropicModel
	}
	if yc.AnthropicBaseURL != "" {
		c.AnthropicBaseURL = yc.AnthropicBaseURL
	}
	if yc.OpenAIAPIKey != "" {
		c.OpenAIAPIKey = yc.OpenAIAPIKey
	}
	if yc.OpenAIModel != "" {
		c.OpenAIModel = yc.OpenAIModel
	}
	if yc.OpenAIBaseURL != "" {
		c.OpenAIBaseURL = yc.OpenAIBaseURL
	}
	if yc.Workspace != "" {
		c.Workspace = yc.Workspace
	}
	if yc.MCPConfigPath != "" {
		c.MCPConfigPath = yc.MCPConfigPath
	}
	if yc.EnableBash != nil {
		c.EnableBash = *yc.EnableBash
		c.markBuiltinStartupSource("bash", "yaml")
	}
	if yc.AllowOutsideWorkspace {
		c.AllowOutsideWorkspace = true
	}
	if yc.AutoApprove {
		c.AutoApprove = true
	}
	if yc.DefaultAccessMode != "" {
		if !ValidAccessMode(yc.DefaultAccessMode) {
			return fmt.Errorf("default_access_mode must be ask or full")
		}
		c.DefaultAccessMode = yc.DefaultAccessMode
	}
	for _, mode := range yc.ChannelAccessModes {
		if !ValidAccessMode(mode) {
			return fmt.Errorf("channel_access_modes values must be ask or full")
		}
	}
	if yc.ChannelAccessModes != nil {
		c.ChannelAccessModes = yc.ChannelAccessModes
	}
	if yc.EnableWeb != nil {
		c.EnableWeb = *yc.EnableWeb
		c.markBuiltinStartupSource("web_fetch", "yaml")
	}
	if yc.WebTimeoutSeconds > 0 {
		c.WebTimeoutSeconds = yc.WebTimeoutSeconds
	}
	if yc.EnableWebSearch != nil {
		c.EnableWebSearch = *yc.EnableWebSearch
		c.markBuiltinStartupSource("web_search", "yaml")
	}
	if yc.ExecutionMode != "" {
		c.ExecutionMode = yc.ExecutionMode
	}
	if yc.SSHHost != "" {
		c.SSHHost = yc.SSHHost
	}
	if yc.SSHPort > 0 {
		c.SSHPort = yc.SSHPort
	}
	if yc.SSHWorkDir != "" {
		c.SSHWorkDir = yc.SSHWorkDir
	}
	if yc.MaxOutputLen > 0 {
		c.MaxOutputLen = yc.MaxOutputLen
	}
	if yc.MaxOutputTokens > 0 {
		c.MaxOutputTokens = yc.MaxOutputTokens
	}
	if yc.SynopsisThreshold > 0 {
		c.SynopsisThreshold = yc.SynopsisThreshold
	}
	if yc.ToolSearch != "" {
		c.ToolSearch = yc.ToolSearch
	}
	if len(yc.AllowedTools) > 0 {
		c.AllowedTools = yc.AllowedTools
	}
	if len(yc.BlockedTools) > 0 {
		c.BlockedTools = yc.BlockedTools
	}
	if yc.MaxTurns > 0 {
		c.MaxTurns = yc.MaxTurns
	}
	if yc.Timeout > 0 {
		c.Timeout = yc.Timeout
	}
	if yc.APIKey != "" {
		c.APIKey = yc.APIKey
	}
	if yc.KBRepoPath != "" {
		c.KBRepoPath = yc.KBRepoPath
	}
	if yc.SkillMarketBaseURL != "" {
		c.SkillMarketBaseURL = yc.SkillMarketBaseURL
	}
	if yc.SkillMarketSkillDir != "" {
		c.SkillMarketSkillDir = yc.SkillMarketSkillDir
	}
	if yc.ExpertMarketBaseURL != "" {
		c.ExpertMarketBaseURL = yc.ExpertMarketBaseURL
	}
	if yc.ASRAPIKey != "" {
		c.ASRAPIKey = yc.ASRAPIKey
	}
	if yc.ASRModel != "" {
		c.ASRModel = yc.ASRModel
	}
	if yc.ASRBaseURL != "" {
		c.ASRBaseURL = yc.ASRBaseURL
	}

	return c.applyGuardProfile(baseDir, yc.PromptFile, yc.Skills, yc.FilePolicy, yc.BashPolicy, yc.Submit)
}

// ─── Runtime overrides (settings.json) ──────────────────────────────────────
//
// Desktop settings toggles need persistence that survives restarts without
// editing the user's yaml or env files. runtimeOverrides is a small
// machine-written overlay stored in <dataDir>/settings.json; this overlay is applied after
// boot-time env and yaml sources so saved runtime changes survive restarts.

const MagpieLocalURL = "http://127.0.0.1:3425/v1"

type runtimeOverrides struct {
	Magpie                 *bool             `json:"magpie,omitempty"`
	DefaultAccessMode      *string           `json:"default_access_mode,omitempty"`
	ChannelAccessModes     map[string]string `json:"channel_access_modes,omitempty"`
	ToolSearchMode         *string           `json:"tool_search_mode,omitempty"`
	DisabledSkills         []string          `json:"disabled_skills,omitempty"`
	EnableComputerUse      *bool             `json:"enable_computer_use,omitempty"`
	ComputerApprovalPolicy *string           `json:"computer_approval_policy,omitempty"`
	ApprovedApps           []string          `json:"approved_apps,omitempty"`
	DefaultModel           *string           `json:"default_model,omitempty"`
	DefaultProvider        *string           `json:"default_provider,omitempty"`
	EasyCodeDefaultModel   *string           `json:"easycode_default_model,omitempty"`
	BuiltinTools           map[string]bool   `json:"builtin_tools,omitempty"`
	OpenAIAPIKey           *string           `json:"openai_api_key,omitempty"`
	OpenAIBaseURL          *string           `json:"openai_base_url,omitempty"`
	AnthropicAPIKey        *string           `json:"anthropic_api_key,omitempty"`
	AnthropicBaseURL       *string           `json:"anthropic_base_url,omitempty"`
	ModelServices          json.RawMessage   `json:"model_services,omitempty"`
}

// LoadRuntimeOverrides applies <dataDir>/settings.json on top of c. Missing
// or malformed files are ignored (boot must never fail on settings).
func (c *Config) LoadRuntimeOverrides(dataDir string) {
	data, err := os.ReadFile(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		return
	}
	var o runtimeOverrides
	if json.Unmarshal(data, &o) != nil {
		return
	}
	if o.DefaultAccessMode != nil && ValidAccessMode(*o.DefaultAccessMode) {
		c.DefaultAccessMode = *o.DefaultAccessMode
	}
	if len(o.ChannelAccessModes) > 0 {
		modes := make(map[string]string, len(c.ChannelAccessModes)+len(o.ChannelAccessModes))
		for channel, mode := range c.ChannelAccessModes {
			modes[channel] = mode
		}
		for channel, mode := range o.ChannelAccessModes {
			if ValidAccessMode(mode) {
				modes[channel] = mode
			}
		}
		c.ChannelAccessModes = modes
	}
	if o.ToolSearchMode != nil {
		c.ToolSearch = *o.ToolSearchMode
	}
	c.applyBuiltinToolOverrides(o.BuiltinTools)
	if o.EnableComputerUse != nil {
		c.EnableComputerUse = *o.EnableComputerUse
	}
	if o.ComputerApprovalPolicy != nil && (*o.ComputerApprovalPolicy == "ask" || *o.ComputerApprovalPolicy == "auto") {
		c.ComputerApprovalPolicy = *o.ComputerApprovalPolicy
	}
	c.ApprovedApps = o.ApprovedApps
	if o.Magpie != nil {
		c.Magpie = *o.Magpie
	}
	// Only restore complete pairs; an old partial override must not be mixed
	// with credentials from another source.
	if o.OpenAIBaseURL != nil && o.OpenAIAPIKey != nil && *o.OpenAIBaseURL != "" && *o.OpenAIAPIKey != "" {
		c.OpenAIBaseURL, c.OpenAIAPIKey = *o.OpenAIBaseURL, *o.OpenAIAPIKey
	}
	if o.AnthropicBaseURL != nil && o.AnthropicAPIKey != nil && *o.AnthropicBaseURL != "" && *o.AnthropicAPIKey != "" {
		c.AnthropicBaseURL, c.AnthropicAPIKey = *o.AnthropicBaseURL, *o.AnthropicAPIKey
	}
	if c.Provider == "deepv" && o.EasyCodeDefaultModel != nil && *o.EasyCodeDefaultModel != "" {
		c.OpenAIModel = *o.EasyCodeDefaultModel
	} else if c.Provider != "deepv" && o.DefaultModel != nil && *o.DefaultModel != "" {
		if o.DefaultProvider != nil && *o.DefaultProvider != "" {
			c.Provider = *o.DefaultProvider
		}
		switch c.Provider {
		case "openai", "openai-responses":
			c.OpenAIModel = *o.DefaultModel
		case "anthropic":
			c.AnthropicModel = *o.DefaultModel
		case "codex":
			c.CodexModel = *o.DefaultModel
		default:
			c.OpenAIModel = *o.DefaultModel
		}
	}
	if len(o.ModelServices) != 0 && string(o.ModelServices) != "null" {
		svc := c.ModelServices
		var fields map[string]json.RawMessage
		if json.Unmarshal(o.ModelServices, &fields) == nil {
			if _, ok := fields["asr_base_url"]; ok {
				svc.ASRBaseURL, svc.ASRAPIKey = "", ""
			}
			if _, ok := fields["asr_api_key"]; ok {
				svc.ASRBaseURL, svc.ASRAPIKey = "", ""
			}
			if _, ok := fields["jev_base_url"]; ok {
				svc.JevBaseURL, svc.JevAPIKey = "", ""
			}
			if _, ok := fields["jev_api_key"]; ok {
				svc.JevBaseURL, svc.JevAPIKey = "", ""
			}
			if _, ok := fields["embedding_base_url"]; ok {
				svc.EmbeddingBaseURL, svc.EmbeddingAPIKey = "", ""
			}
			if _, ok := fields["embedding_api_key"]; ok {
				svc.EmbeddingBaseURL, svc.EmbeddingAPIKey = "", ""
			}
		}
		if json.Unmarshal(o.ModelServices, &svc) == nil {
			c.SetModelServices(svc)
		}
	}
}

// SetModelServices replaces the raw service settings, including follow mode.
func (c *Config) SetModelServices(svc ModelServices) {
	c.ModelServices = svc
	c.modelServicesOverride = true
	resolved := c.ResolvedModelServices()
	c.ASRAPIKey, c.ASRBaseURL, c.ASRModel = resolved.ASRAPIKey, resolved.ASRBaseURL, resolved.ASRModel
}

// ResolvedModelServices returns a per-request snapshot without modifying raw settings.
func (c Config) ResolvedModelServices() ModelServices {
	m := c.ModelServices
	if !c.asrInitialized && !c.modelServicesOverride && m.ASRAPIKey == "" && m.ASRBaseURL == "" {
		m.ASRAPIKey, m.ASRBaseURL = c.ASRAPIKey, c.ASRBaseURL
		if m.ASRModel == "" {
			m.ASRModel = c.ASRModel
		}
	}
	if m.ASRModel == "" {
		m.ASRModel = "TeleAI/TeleSpeechASR"
	}
	// Other provider types have separate credentials and are not OpenAI-compatible.
	baseURL, apiKey := "", ""
	if c.Provider == "" || c.Provider == "openai" {
		baseURL, apiKey = c.OpenAIBaseURL, c.OpenAIAPIKey
	}
	if m.ASRBaseURL == "" && m.ASRAPIKey == "" {
		if baseURL != "" && apiKey != "" {
			m.ASRBaseURL, m.ASRAPIKey = baseURL, apiKey
		} else {
			m.ASRBaseURL = "https://api.siliconflow.cn"
		}
	}
	m.InheritChat(baseURL, apiKey)
	return m
}

// InheritChat fills in the jev and embedding endpoints and keys from the chat
// provider's when a service has none of its own. A service with only a key or
// only an endpoint keeps exactly that: credentials and endpoint must come from
// the same source, and a half-inherited pair could send one provider's key to
// another's address.
func (m *ModelServices) InheritChat(baseURL, apiKey string) {
	inherit := func(baseURLField, apiKeyField *string) {
		if *baseURLField == "" && *apiKeyField == "" {
			*baseURLField, *apiKeyField = baseURL, apiKey
		}
	}
	inherit(&m.JevBaseURL, &m.JevAPIKey)
	inherit(&m.EmbeddingBaseURL, &m.EmbeddingAPIKey)
}

// SaveRuntimeOverrideModelServices persists raw service settings without changing other settings.
func SaveRuntimeOverrideModelServices(dataDir string, svc ModelServices) error {
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) {
		fields := map[string]json.RawMessage{}
		_ = json.Unmarshal(o.ModelServices, &fields)
		if fields == nil {
			fields = map[string]json.RawMessage{}
		}
		for _, key := range []string{"asr_model", "asr_base_url", "asr_api_key", "jev_model", "jev_base_url", "jev_api_key", "jev_observe_triage", "embedding_model", "embedding_base_url", "embedding_api_key"} {
			delete(fields, key)
		}
		data, _ := json.Marshal(svc)
		var updated map[string]json.RawMessage
		_ = json.Unmarshal(data, &updated)
		for key, value := range updated {
			fields[key] = value
		}
		o.ModelServices, _ = json.Marshal(fields)
	})
}

// SaveRuntimeOverrideModelServicesChanges persists only edited fields. Connection
// pairs are saved together, including explicit empty values, to prevent mixing sources.
func SaveRuntimeOverrideModelServicesChanges(dataDir string, before, after ModelServices) error {
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) {
		fields := map[string]json.RawMessage{}
		_ = json.Unmarshal(o.ModelServices, &fields)
		if fields == nil {
			fields = map[string]json.RawMessage{}
		}
		set := func(name string, value any) { fields[name], _ = json.Marshal(value) }
		if before.ASRModel != after.ASRModel {
			set("asr_model", after.ASRModel)
		}
		if before.ASRBaseURL != after.ASRBaseURL || before.ASRAPIKey != after.ASRAPIKey {
			set("asr_base_url", after.ASRBaseURL)
			set("asr_api_key", after.ASRAPIKey)
		}
		if before.JevModel != after.JevModel {
			set("jev_model", after.JevModel)
		}
		if before.JevBaseURL != after.JevBaseURL || before.JevAPIKey != after.JevAPIKey {
			set("jev_base_url", after.JevBaseURL)
			set("jev_api_key", after.JevAPIKey)
		}
		if before.JevObserveTriage != after.JevObserveTriage {
			set("jev_observe_triage", after.JevObserveTriage)
		}
		if before.EmbeddingModel != after.EmbeddingModel {
			set("embedding_model", after.EmbeddingModel)
		}
		if before.EmbeddingBaseURL != after.EmbeddingBaseURL || before.EmbeddingAPIKey != after.EmbeddingAPIKey {
			set("embedding_base_url", after.EmbeddingBaseURL)
			set("embedding_api_key", after.EmbeddingAPIKey)
		}
		o.ModelServices, _ = json.Marshal(fields)
	})
}

// SaveEasyCodeDefaultModel keeps the account's selection separate from the
// previous gateway/provider settings so signing out can restore them.
func SaveEasyCodeDefaultModel(dataDir, model string) error {
	if model == "" {
		return fmt.Errorf("model cannot be empty")
	}
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) { o.EasyCodeDefaultModel = &model })
}

// SaveRuntimeOverrideDefaultModel persists default model and optional provider.
func SaveRuntimeOverrideDefaultModel(dataDir, provider, model string) error {
	if model == "" {
		return fmt.Errorf("model cannot be empty")
	}
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) {
		o.DefaultModel = &model
		if provider != "" {
			o.DefaultProvider = &provider
		}
	})
}

// SaveModelConnection commits the preset, model and optional credential pair together.
// Never copy an inherited key to disk when the user changes only the model.
func SaveModelConnection(dir, provider, base, key, model string, magpie bool) error {
	return mutateRuntimeOverrides(dir, func(o *runtimeOverrides) {
		o.DefaultProvider, o.DefaultModel = &provider, &model
		if provider != "anthropic" {
			o.Magpie = &magpie
		}
		if key == "" {
			return
		}
		if provider == "anthropic" {
			o.AnthropicBaseURL, o.AnthropicAPIKey = &base, &key
		} else {
			o.OpenAIBaseURL, o.OpenAIAPIKey = &base, &key
		}
	})
}

// SaveRuntimeOverrideProviderConnection persists a provider connection (base
// URL / API key) configured at runtime, e.g. from the web settings page.
// Empty values keep the previous setting; provider must be openai or
// anthropic (deepv/codex credentials come from their own login flows).
func SaveRuntimeOverrideProviderConnection(dataDir, provider, baseURL, apiKey string) error {
	if provider != "openai" && provider != "openai-responses" && provider != "anthropic" {
		return fmt.Errorf("unsupported provider %q (only openai/openai-responses/anthropic)", provider)
	}
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) {
		switch provider {
		case "openai", "openai-responses":
			if baseURL != "" {
				o.OpenAIBaseURL = &baseURL
			}
			if apiKey != "" {
				o.OpenAIAPIKey = &apiKey
			}
		case "anthropic":
			if baseURL != "" {
				o.AnthropicBaseURL = &baseURL
			}
			if apiKey != "" {
				o.AnthropicAPIKey = &apiKey
			}
		}
	})
}

// SaveRuntimeOverrideComputerPolicy persists the approval policy ("ask"/"auto").
func SaveRuntimeOverrideComputerPolicy(dataDir, policy string) error {
	if policy != "ask" && policy != "auto" {
		return fmt.Errorf("非法审批策略 %q（仅 ask/auto）", policy)
	}
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) {
		o.ComputerApprovalPolicy = &policy
	})
}

// RecordApprovedApp dedupe-appends an app to the approved list (cap 50).
func RecordApprovedApp(dataDir, app string) error {
	if app == "" {
		return nil
	}
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) {
		for _, existing := range o.ApprovedApps {
			if existing == app {
				return
			}
		}
		o.ApprovedApps = append(o.ApprovedApps, app)
		if len(o.ApprovedApps) > 50 {
			o.ApprovedApps = o.ApprovedApps[len(o.ApprovedApps)-50:]
		}
	})
}

// ClearApprovedApps empties the approved-apps list.
func ClearApprovedApps(dataDir string) error {
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) {
		o.ApprovedApps = []string{}
	})
}

// runtimeOverridesMu serializes read-modify-write updates in this server.
var runtimeOverridesMu sync.Mutex

// mutateRuntimeOverrides writes an atomic overlay, retaining unrelated keys.
func mutateRuntimeOverrides(dataDir string, mutate func(o *runtimeOverrides)) error {
	runtimeOverridesMu.Lock()
	defer runtimeOverridesMu.Unlock()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dataDir, "settings.json")
	raw := map[string]json.RawMessage{}
	o := runtimeOverrides{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal(data, &o); err != nil {
			return err
		}
		if raw == nil {
			return fmt.Errorf("settings.json must be an object")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	mutate(&o)
	known, err := json.Marshal(o)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(known, &fields); err != nil {
		return err
	}
	for _, key := range []string{"default_access_mode", "channel_access_modes", "enable_computer_use", "computer_approval_policy", "approved_apps", "default_model", "default_provider", "easycode_default_model", "disabled_skills", "tool_search_mode", "builtin_tools"} {
		delete(raw, key)
	}
	for key, value := range fields {
		raw[key] = value
	}
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dataDir, ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// UpdateComputerRuntimeSettings validates and persists one settings request.
func UpdateComputerRuntimeSettings(dataDir string, enabled *bool, policy *string, clearApps bool) error {
	if policy != nil && *policy != "ask" && *policy != "auto" {
		return fmt.Errorf("非法审批策略 %q（仅 ask/auto）", *policy)
	}
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) {
		if enabled != nil {
			o.EnableComputerUse = enabled
		}
		if policy != nil {
			o.ComputerApprovalPolicy = policy
		}
		if clearApps {
			o.ApprovedApps = []string{}
		}
	})
}

// SaveRuntimeOverrideComputerUse persists the computer-use toggle only.
func SaveRuntimeOverrideComputerUse(dataDir string, enabled bool) error {
	return UpdateComputerRuntimeSettings(dataDir, &enabled, nil, false)
}

// DisabledSkillPaths reads EasyAgent-only loading preferences without modifying shared skill files.
func DisabledSkillPaths(dataDir string) (map[string]bool, error) {
	root, err := os.OpenRoot(dataDir)
	if os.IsNotExist(err) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	// Keep preference reads confined to the configured data directory, including symlinks.
	data, err := root.ReadFile("settings.json")
	if os.IsNotExist(err) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	var o runtimeOverrides
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, err
	}
	disabled := map[string]bool{}
	for _, path := range o.DisabledSkills {
		disabled[filepath.Clean(path)] = true
	}
	return disabled, nil
}

// SetSkillEnabled persists a preference by file path, so equally named skills in other roots remain independent.
func SetSkillEnabled(dataDir, path string, enabled bool) error {
	path = filepath.Clean(path)
	return mutateRuntimeOverrides(dataDir, func(o *runtimeOverrides) {
		paths := make([]string, 0, len(o.DisabledSkills)+1)
		for _, existing := range o.DisabledSkills {
			if filepath.Clean(existing) != path {
				paths = append(paths, existing)
			}
		}
		if !enabled {
			paths = append(paths, path)
		}
		o.DisabledSkills = paths
	})
}
