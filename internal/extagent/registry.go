package extagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Spec describes a supported external CLI coding agent.
type Spec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Binary      string `json:"binary"`
	Description string `json:"description"`
	LoginHint   string `json:"login_hint"`
	InstallHint string `json:"install_hint"`
}

// Status reports the probed installation, login, and enablement state of an external agent.
type Status struct {
	Spec
	Installed    bool   `json:"installed"`
	BinaryPath   string `json:"binary_path,omitempty"`
	Version      string `json:"version,omitempty"`
	Enabled      bool   `json:"enabled"`
	AuthStatus   string `json:"auth_status"` // "unknown", "configured", "missing", "login_required"
	AuthDetail   string `json:"auth_detail,omitempty"`
	SessionCount int    `json:"session_count"`
}

// SessionRecord maps a logical session key to an external CLI's native session/thread ID.
type SessionRecord struct {
	AgentID         string    `json:"agent_id"`
	SessionKey      string    `json:"session_key"`
	Workspace       string    `json:"workspace,omitempty"`
	NativeSessionID string    `json:"native_session_id"`
	Turns           int       `json:"turns"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// DefaultCatalog lists the built-in external CLI coding agents.
var DefaultCatalog = []Spec{
	{
		ID:          "claude",
		Name:        "Claude Code",
		Binary:      "claude",
		Description: "Anthropic 的编程 Agent 命令行（claude）",
		LoginHint:   "第一次用之前，先在终端运行 claude /login 登录。",
		InstallHint: "npm install -g @anthropic-ai/claude-code",
	},
	{
		ID:          "codex",
		Name:        "Codex",
		Binary:      "codex",
		Description: "OpenAI 的编程 Agent 命令行（codex）",
		LoginHint:   "第一次用之前，先在终端运行 codex login 登录。",
		InstallHint: "npm install -g @openai/codex",
	},
	{
		ID:          "agy",
		Name:        "Antigravity",
		Binary:      "agy",
		Description: "Google Antigravity 的命令行（agy）",
		LoginHint:   "第一次用之前，先在终端运行 agy 登录。",
		InstallHint: "在 Antigravity 客户端中安装 agy 命令行",
	},
	{
		ID:          "opencode",
		Name:        "OpenCode",
		Binary:      "opencode",
		Description: "开源的编程 Agent 命令行（opencode）",
		LoginHint:   "第一次用之前，先在终端运行 opencode auth login 登录。",
		InstallHint: "npm install -g @opencode/cli",
	},
}

type persistedConfig struct {
	Enabled map[string]bool `json:"enabled"`
}

type persistedSessions struct {
	Sessions map[string]SessionRecord `json:"sessions"`
}

// ExecFunc executes an external CLI command and returns stdout, stderr, and any error.
type ExecFunc func(ctx context.Context, binary string, args []string, dir string) (stdout []byte, stderr []byte, err error)

// Manager discovers external CLI agents, persists enablement and native session
// mappings, and runs prompts while preserving multi-turn context.
type Manager struct {
	mu       sync.Mutex
	dataDir  string
	homeDir  string
	catalog  []Spec
	lookPath func(string) (string, error)
	execCmd  ExecFunc

	enabled  map[string]bool
	sessions map[string]SessionRecord
}

// NewManager creates an external agent manager backed by dataDir.
func NewManager(dataDir string) *Manager {
	home, _ := os.UserHomeDir()
	m := &Manager{
		dataDir:  strings.TrimSpace(dataDir),
		homeDir:  home,
		catalog:  append([]Spec(nil), DefaultCatalog...),
		lookPath: defaultLookPath,
		enabled:  map[string]bool{},
		sessions: map[string]SessionRecord{},
	}
	m.loadConfig()
	m.loadSessions()
	return m
}

// SetRunnerHooks overrides binary discovery and command execution for tests.
func (m *Manager) SetRunnerHooks(lookPath func(string) (string, error), execCmd ExecFunc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if lookPath != nil {
		m.lookPath = lookPath
	}
	if execCmd != nil {
		m.execCmd = execCmd
	}
}

// Spec returns the catalog spec for an agent ID.
func (m *Manager) Spec(id string) (Spec, bool) {
	id = strings.TrimSpace(strings.ToLower(id))
	for _, spec := range m.catalog {
		if spec.ID == id {
			return spec, true
		}
	}
	return Spec{}, false
}

// List probes and returns the status of every external agent in the catalog.
func (m *Manager) List(ctx context.Context) []Status {
	out := make([]Status, 0, len(m.catalog))
	for _, spec := range m.catalog {
		out = append(out, m.probeSpec(ctx, spec))
	}
	return out
}

// Check probes a single external agent by ID.
func (m *Manager) Check(ctx context.Context, id string) (Status, error) {
	spec, ok := m.Spec(id)
	if !ok {
		return Status{}, fmt.Errorf("unknown external agent %q", id)
	}
	return m.probeSpec(ctx, spec), nil
}

// SetEnabled persists whether an external agent is enabled for direct chat and delegation.
func (m *Manager) SetEnabled(id string, enabled bool) error {
	spec, ok := m.Spec(id)
	if !ok {
		return fmt.Errorf("unknown external agent %q", id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.enabled[spec.ID] = enabled
	return m.saveConfigLocked()
}

// Available checks the selected CLI without probing accounts or running it.
func (m *Manager) Available(id string) bool {
	spec, ok := m.Spec(id)
	if !ok || !m.IsEnabled(spec.ID, true) {
		return false
	}
	path, err := m.lookPath(spec.Binary)
	return err == nil && path != ""
}

// IsEnabled reports whether an external agent is enabled (defaults to true when installed if unset).
func (m *Manager) IsEnabled(id string, installed bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.enabled[id]; ok {
		return v
	}
	return installed
}

// ResetSession removes the stored native session mapping for (agentID, sessionKey).
func (m *Manager) ResetSession(agentID, sessionKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, rec := range m.sessions {
		if rec.AgentID == strings.ToLower(strings.TrimSpace(agentID)) && rec.SessionKey == strings.TrimSpace(sessionKey) {
			delete(m.sessions, key)
		}
	}
	return m.saveSessionsLocked()
}

func (m *Manager) probeSpec(ctx context.Context, spec Spec) Status {
	st := Status{
		Spec:       spec,
		AuthStatus: "unknown",
	}
	if binPath, err := m.lookPath(spec.Binary); err == nil && binPath != "" {
		st.Installed = true
		st.BinaryPath = binPath
		st.Version = m.probeVersion(ctx, binPath)
		st.AuthStatus, st.AuthDetail = m.probeAuth(ctx, spec.ID, binPath)
	}
	st.Enabled = m.IsEnabled(spec.ID, st.Installed)
	st.SessionCount = m.countSessions(spec.ID)
	return st
}

func (m *Manager) probeVersion(ctx context.Context, binPath string) string {
	vctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var out bytes.Buffer
	errOut, err := m.execute(vctx, binPath, []string{"--version"}, "", &out)
	raw := strings.TrimSpace(out.String())
	if raw == "" {
		raw = strings.TrimSpace(string(errOut))
	}
	if err != nil && raw == "" {
		return ""
	}
	if line, _, ok := strings.Cut(raw, "\n"); ok {
		raw = strings.TrimSpace(line)
	}
	if len(raw) > 80 {
		raw = raw[:80]
	}
	return raw
}

func (m *Manager) probeAuth(ctx context.Context, id, binPath string) (string, string) {
	if id == "codex" {
		// A model provider's key and a config file say nothing about the active
		// CLI login. Keep the status output private, including account details.
		probe, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		var out bytes.Buffer
		stderr, err := m.execute(probe, binPath, []string{"login", "status"}, "", &out)
		status := strings.ToLower(out.String() + "\n" + string(stderr))
		switch {
		case strings.Contains(status, "not logged in"):
			if os.Getenv("CODEX_API_KEY") == "" {
				return "login_required", "Codex 未登录，请在运行主机的终端执行 codex login"
			}
		case err == nil && strings.Contains(status, "logged in"):
			return "configured", "Codex 已登录"
		}
		return "unknown", "未能确认 Codex 登录状态"
	}
	home := m.homeDir
	if home == "" {
		return "unknown", ""
	}
	switch id {
	case "claude":
		if os.Getenv("ANTHROPIC_API_KEY") != "" {
			return "configured", "已检测到 ANTHROPIC_API_KEY"
		}
		if fileExists(filepath.Join(home, ".claude.json")) || dirExists(filepath.Join(home, ".claude")) {
			return "configured", "已检测到本机 Claude 配置"
		}
		return "missing", "未检测到登录配置，请先运行 claude /login"
	case "agy":
		if dirExists(filepath.Join(home, ".gemini", "antigravity")) {
			return "configured", "已检测到本机 Antigravity 配置"
		}
		return "missing", "未检测到登录配置，请先运行 agy 登录"
	case "opencode":
		if dirExists(filepath.Join(home, ".local", "share", "opencode")) || dirExists(filepath.Join(home, ".config", "opencode")) {
			return "configured", "已检测到本机 OpenCode 配置"
		}
		return "missing", "未检测到登录配置，请先运行 opencode auth login"
	default:
		return "unknown", ""
	}
}

func (m *Manager) countSessions(agentID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, rec := range m.sessions {
		if rec.AgentID == agentID {
			n++
		}
	}
	return n
}

func compositeSessionKey(agentID, sessionKey string) string {
	return strings.ToLower(strings.TrimSpace(agentID)) + "::" + strings.TrimSpace(sessionKey)
}

func (m *Manager) configPath() string {
	if m.dataDir == "" {
		return ""
	}
	return filepath.Join(m.dataDir, "external-agents.json")
}

func (m *Manager) sessionsPath() string {
	if m.dataDir == "" {
		return ""
	}
	return filepath.Join(m.dataDir, "external-agent-sessions.json")
}

func (m *Manager) loadConfig() {
	path := m.configPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path) // #nosec G304 -- app-owned config path under dataDir
	if err != nil {
		return
	}
	var cfg persistedConfig
	if json.Unmarshal(data, &cfg) == nil && cfg.Enabled != nil {
		m.enabled = cfg.Enabled
	}
}

func (m *Manager) saveConfigLocked() error {
	path := m.configPath()
	if path == "" {
		return nil
	}
	return writeAtomicJSON(path, persistedConfig{Enabled: m.enabled})
}

func (m *Manager) loadSessions() {
	path := m.sessionsPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path) // #nosec G304 -- app-owned config path under dataDir
	if err != nil {
		return
	}
	var st persistedSessions
	if json.Unmarshal(data, &st) == nil && st.Sessions != nil {
		// Re-index old records by workspace too. Never guess the original
		// directory for a legacy relative or unspecified working directory.
		for oldKey, rec := range st.Sessions {
			if !filepath.IsAbs(rec.Workspace) {
				continue
			}
			if oldKey == compositeSessionKey(rec.AgentID, rec.SessionKey) {
				if resolved, err := filepath.EvalSymlinks(rec.Workspace); err == nil {
					rec.Workspace = resolved
				}
			}
			key := workspaceSessionKey(rec.AgentID, rec.SessionKey, filepath.Clean(rec.Workspace))
			if old, exists := m.sessions[key]; !exists || old.UpdatedAt.Before(rec.UpdatedAt) {
				m.sessions[key] = rec
			}
		}
	}
}

func (m *Manager) saveSessionsLocked() error {
	path := m.sessionsPath()
	if path == "" {
		return nil
	}
	return writeAtomicJSON(path, persistedSessions{Sessions: m.sessions})
}

func writeAtomicJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func defaultLookPath(binary string) (string, error) {
	if p, err := exec.LookPath(binary); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".npm-global", "bin", binary),
		filepath.Join(home, ".local", "bin", binary),
		filepath.Join("/opt/homebrew/bin", binary),
		filepath.Join("/usr/local/bin", binary),
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return c, nil
		}
	}
	return "", errors.New("binary not found")
}

func (m *Manager) execute(ctx context.Context, binary string, args []string, dir string, stdout io.Writer) ([]byte, error) {
	if m.execCmd != nil {
		data, stderr, err := m.execCmd(ctx, binary, args, dir)
		_, _ = stdout.Write(data)
		return stderr, err
	}
	cmd := exec.CommandContext(ctx, binary, args...) // #nosec G204 -- binary is resolved from the fixed external-agent catalog
	isolateAgent(cmd)
	cmd.WaitDelay = 2 * time.Second
	if dir != "" {
		cmd.Dir = dir
	}
	var stderr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stderr.Bytes(), err
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
