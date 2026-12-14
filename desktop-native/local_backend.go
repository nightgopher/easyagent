package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type secretStore interface {
	Get(string) (string, error)
	Set(string, string) error
	Delete(string) error
}

func desktopAccountEnv(dir string) map[string]string {
	desktop := filepath.Join(dir, "core-home")
	shared := os.Getenv("EA_HOME")
	if shared == "" {
		if home, err := os.UserHomeDir(); err == nil {
			shared = filepath.Join(home, ".easyagent")
		}
	}
	return map[string]string{"EA_DESKTOP_ACCOUNT_HOME": desktop, "EA_SHARED_ACCOUNT_HOME": shared}
}

type hostConfig struct {
	ID, Name, URL, Workspace string
	HistoryGroup             string `json:",omitempty"`
	Local                    bool
	HasToken                 bool
	Relay                    *relayConfig `json:",omitempty"`
}
type modelConfig struct {
	Thinking, ReasoningEffort, ThinkingBudget, StreamIdleTimeout string
	Mode, Provider, BaseURL, Model                               string
	HasKey                                                       bool
	Magpie                                                       bool `json:",omitempty"`
	ProfileSecret                                                bool `json:",omitempty"`
}
type clientConfig struct {
	Hosts         []hostConfig
	HostHistory   []hostConfig `json:",omitempty"`
	ActiveHost    string
	Model         modelConfig
	PreviousModel *modelConfig           `json:",omitempty"`
	ModelProfiles map[string]modelConfig `json:",omitempty"`
	Workspace     string
	// DirectAccess 属于这台电脑而非某个运行主机，直连开启时本地核心额外监听它。
	DirectAccess *directAccessConfig `json:"direct_access,omitempty"`
}

// A distinct persisted mode prevents older clients from applying an old shared
// key to a newer profile endpoint when a user rolls back the desktop app.
func isModelOverride(cfg modelConfig) bool {
	return cfg.Mode == "override" || cfg.Mode == "profile" && cfg.ProfileSecret
}

// Profile secret names are bound to the exact endpoint and protocol. Legacy
// configurations continue to use the original "model" key until migrated.
func modelProfileID(cfg modelConfig) string {
	sum := sha256.Sum256([]byte(cfg.Provider + "\x00" + strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")))
	return hex.EncodeToString(sum[:])
}
func modelSecretName(cfg modelConfig) string {
	if cfg.ProfileSecret {
		return "model-profile-" + modelProfileID(cfg)
	}
	return "model"
}

func atomicJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".native-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_ = f.Chmod(0600)
	if _, err = f.Write(append(data, '\n')); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

type localBackend struct {
	mu            sync.Mutex
	cmd           *exec.Cmd
	done          chan struct{}
	client        *backendClient
	directErr     string // 直连未生效的原因，空字符串表示正常
	closed        bool
	dir           string
	watchOn       bool
	watchGroups   string
	watchInterval string
	watchErr      string
	watchCmd      *exec.Cmd
	watchDone     chan struct{}
	watchStderr   *ringBuffer

	// The child's stdout copier updates this independently of mu.
	watchDelivery watchDelivery
}

// coreBinary locates the EasyAgent core binary to serve the local backend.
//
// Prefer the macOS bundle resource, then the Linux sibling, then PATH.
// Every source (including the override) must exclude the UI by file identity:
// path strings cannot detect case-insensitive aliases, symlinks or hardlinks.
func coreBinary() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("无法定位原生客户端：%w", err)
	}
	return coreBinaryAt(exe)
}

// coreBinaryAt is coreBinary with the UI executable path injected (tests).
// See coreBinary for the search order and why PATH comes last.
func coreBinaryAt(exe string) (string, error) {
	ui, err := os.Stat(exe)
	if err != nil {
		return "", fmt.Errorf("无法识别原生客户端：%w", err)
	}
	isCore := func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && info.Mode().IsRegular() && !os.SameFile(ui, info)
	}
	if raw := os.Getenv("EASYAGENT_NATIVE_CORE"); raw != "" {
		if isCore(raw) {
			return raw, nil
		}
		return "", errors.New("EASYAGENT_NATIVE_CORE 必须指向独立于原生客户端的核心可执行文件")
	}
	dir := filepath.Dir(exe)
	for _, candidate := range []string{
		filepath.Clean(filepath.Join(dir, "../Resources/easyagent")), // macOS .app bundle 布局
		filepath.Join(dir, "easyagent-core"),                         // deb / tar.gz 布局：核心与 UI 同目录（UI 可执行占用了 easyagent 名）
		filepath.Join(dir, "easyagent-core.exe"),                     // Windows 安装布局：核心与 UI 同目录，必须有 .exe 才能被 exec 启动
	} {
		if isCore(candidate) {
			return candidate, nil
		}
	}
	if raw, err := exec.LookPath("easyagent"); err == nil {
		if isCore(raw) && coreSupportsServe(raw) {
			return raw, nil
		}
		return "", fmt.Errorf("PATH 里的 easyagent（%s）指向原生客户端自身或不支持 serve 子命令；请安装新版或设置 EASYAGENT_NATIVE_CORE", raw)
	}
	return "", errors.New("安装包缺少 EasyAgent 核心，请重新构建原生试用版")
}

// coreSupportsServe reports whether the binary at path understands the
// `serve` subcommand (unknown flags make it print usage and exit non-zero).
func coreSupportsServe(path string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "serve", "--help")
	return cmd.Run() == nil
}
func filterEnvironment(overrides map[string]string) []string {
	env := []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, ok := overrides[key]; !ok {
			env = append(env, entry)
		}
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}
func (m *localBackend) start(ctx context.Context, dir string, model modelConfig, secrets secretStore) (*backendClient, error) {
	if phoneClient {
		return nil, errors.New("手机版不支持本地核心：请在设置 → 连接中配置远程 EasyAgent 服务器")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, context.Canceled
	}
	if m.client != nil {
		select {
		case <-m.done:
			m.client = nil
			m.cmd = nil
		default:
			return m.client, nil
		}
	}
	binary, err := coreBinary()
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	address := listener.Addr().String()
	_ = listener.Close()
	var random [32]byte
	if _, err = rand.Read(random[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(random[:])
	m.dir = dir
	if err = os.MkdirAll(filepath.Join(dir, "core-data"), 0700); err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	env := map[string]string{"EA_DESKTOP_BOOTSTRAP": "1", "EA_DATA_DIR": filepath.Join(dir, "core-data"), "EA_SERVER_API_KEY": token, "EA_ALLOW_NO_AUTH": "0", "EA_ALLOWED_ORIGINS": "", "EA_ENABLE_TERMINAL": "1", "EA_HOME": filepath.Join(dir, "core-home"), "EA_MCP_CONFIG": filepath.Join(dir, "core-home", "mcp.json")}
	for k, v := range desktopAccountEnv(dir) {
		env[k] = v
	}
	// Codex traffic only (token exchange and the ChatGPT backend): gateways,
	// Feishu and MCP keep their direct routes. The name mirrors
	// sdk/ai.CodexProxyEnv; this module does not import the core.
	if u := codexProxyURL(); u != "" {
		env["EA_CODEX_PROXY"] = u
	}
	for k, v := range inheritedCoreEnvironment(home) {
		if _, fixed := env[k]; !fixed && os.Getenv(k) == "" {
			env[k] = v
		}
	}
	if os.Getenv("EA_ENV_FILE") == "" {
		env["EA_ENV_FILE"] = filepath.Join(home, ".easyagent", ".env")
	}
	if os.Getenv("EA_WORKSPACE") == "" && env["EA_WORKSPACE"] == "" {
		env["EA_WORKSPACE"] = home
	}
	if model.Mode == "easycode" {
		env["EA_PROVIDER"] = "deepv"
		env["EA_MODEL"], env["OPENAI_MODEL"] = model.Model, model.Model
	} else if model.Mode == "codex" {
		env["EA_PROVIDER"], env["EA_CODEX_MODEL"] = "codex", model.Model
		env["EA_DESKTOP_CODEX_MODEL"] = model.Model
	} else if isModelOverride(model) {
		key, err := secrets.Get(modelSecretName(model))
		if err != nil {
			return nil, err
		}
		if key == "" {
			return nil, errors.New("已保存的模型配置缺少密钥，请重新填写")
		}
		env["EA_PROVIDER"] = model.Provider
		env["EA_MODEL_GATEWAY"] = "direct"
		if model.Magpie {
			env["EA_MODEL_GATEWAY"] = "magpie"
		}
		env["EA_THINKING"], env["EA_REASONING_EFFORT"], env["EA_THINKING_BUDGET"], env["EA_STREAM_IDLE_TIMEOUT"] = model.Thinking, model.ReasoningEffort, model.ThinkingBudget, model.StreamIdleTimeout
		if model.Provider == "anthropic" {
			env["ANTHROPIC_API_KEY"] = key
			env["ANTHROPIC_BASE_URL"] = model.BaseURL
			env["ANTHROPIC_MODEL"] = model.Model
		} else {
			env["EA_API_KEY"] = key
			env["EA_BASE_URL"] = model.BaseURL
			env["EA_MODEL"] = model.Model
			env["OPENAI_API_KEY"] = key
			env["OPENAI_BASE_URL"] = model.BaseURL
			env["OPENAI_MODEL"] = model.Model
		}
	}
	// GUI-launched processes often omit Homebrew or nvm from PATH.
	if userHome, err := os.UserHomeDir(); err == nil {
		if bin := resolveLarkCLI(userHome); bin != "" && os.Getenv("EA_LARKWATCH_LARK_CLI") == "" {
			env["EA_LARKWATCH_LARK_CLI"] = bin
		}
		if nodeDir := resolveNodeDir(userHome); nodeDir != "" {
			env["PATH"] = nodeDir + string(os.PathListSeparator) + os.Getenv("PATH")
		}
	}
	serveArgs := []string{"--listen", address}
	m.directErr = ""
	if direct := readDirectAccess(dir); direct != nil {
		// 直连是附加能力：令牌不可用时保持仅本机可连，原因在设置页可见。
		// env 在上面已按随机令牌构造，换用稳定令牌时两处都要更新。
		if stable, err := directToken(secrets); err == nil {
			token = stable
			env["EA_SERVER_API_KEY"] = stable
			serveArgs = append(serveArgs, "--also-listen", direct.listen())
		} else {
			m.directErr = "直连未生效：" + err.Error()
		}
	}
	cmd := exec.Command(binary, append([]string{"serve"}, serveArgs...)...)
	cmd.Dir = home
	cmd.Env = filterEnvironment(env)
	// Capture the core's early-output (up to 64KiB) so that when it exits
	// before becoming ready we can surface the real reason instead of the
	// generic "本地核心已退出" with no clue. Ring buffer via ringBuffer.
	stderrTail := newRingBuffer(64 * 1024)
	cmd.Stdout = stderrTail
	cmd.Stderr = stderrTail
	if err = cmd.Start(); err != nil {
		return nil, errors.New("无法启动本地 EasyAgent 核心")
	}
	m.cmd = cmd
	m.done = make(chan struct{})
	done := m.done
	go func() { _ = cmd.Wait(); close(done) }()
	ready := false
	defer func() {
		if !ready {
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
			m.cmd = nil
			m.client = nil
		}
	}()
	client, _ := newBackendClient("http://"+address, token)
	// The packaged-bundle smoke test stretches this budget: core startup on a
	// busy shared desktop can exceed 15s without being broken. Real breakage
	// never answers at all, so a longer ceiling keeps that guarantee.
	readyBudget := 15 * time.Second
	if v := os.Getenv("EASYAGENT_CORE_READY_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 5 && n <= 300 {
			readyBudget = time.Duration(n) * time.Second
		}
	}
	deadline := time.NewTimer(readyBudget)
	defer deadline.Stop()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = cmd.Process.Signal(os.Interrupt)
			return nil, ctx.Err()
		case <-done:
			m.cmd = nil
			msg := "本地核心已退出"
			if tail := strings.TrimSpace(stderrTail.String()); tail != "" {
				lines := strings.Split(tail, "\n")
				if len(lines) > 5 {
					lines = lines[len(lines)-5:]
				}
				msg += "：\n" + strings.Join(lines, "\n")
			} else {
				msg += "，请检查模型配置后重试"
			}
			return nil, errors.New(msg)
		case <-deadline.C:
			_ = cmd.Process.Signal(os.Interrupt)
			return nil, errors.New("本地核心 15 秒内未就绪")
		case <-tick.C:
			probe, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
			req, _ := http.NewRequestWithContext(probe, "GET", client.URL+"/health", nil)
			res, err := client.HTTP.Do(req)
			cancel()
			if err == nil {
				_ = res.Body.Close()
				if res.StatusCode == 200 {
					m.client = client
					if m.watchOn {
						// 看门狗拉起失败不阻断核心就绪，错误在飞书设置页可见。
						if werr := m.startLarkWatchLocked(); werr != nil {
							m.watchErr = werr.Error()
						}
					}
					ready = true
					return client, nil
				}
			}
		}
	}
}
func (m *localBackend) stop() {
	m.mu.Lock()
	cmd, done := m.cmd, m.done
	m.cmd = nil
	m.client = nil
	m.stopLarkWatchLocked()
	m.mu.Unlock()
	if cmd == nil {
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	select {
	case <-done:
	case <-time.After(16 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}
func (m *localBackend) close() { m.mu.Lock(); m.closed = true; m.mu.Unlock(); m.stop() }
func validatedModel(cfg modelConfig) (modelConfig, error) {
	if cfg.Thinking != "" && cfg.Thinking != "enabled" && cfg.Thinking != "disabled" && !(cfg.Provider == "anthropic" && cfg.Thinking == "adaptive") {
		return cfg, errors.New("不支持的思考模式")
	}
	if cfg.Provider == "anthropic" && cfg.Thinking == "enabled" {
		n, err := strconv.Atoi(cfg.ThinkingBudget)
		if err != nil || n < 1024 {
			return cfg, errors.New("Anthropic 思考预算至少为 1024 token")
		}
	}
	if cfg.StreamIdleTimeout != "" {
		d, err := time.ParseDuration(cfg.StreamIdleTimeout)
		if err != nil || d <= 0 {
			return cfg, errors.New("流空闲超时请填写正数时长，例如 300s")
		}
	}

	if cfg.Mode == "inherit" {
		return modelConfig{Mode: "inherit"}, nil
	}
	if cfg.Mode == "easycode" && cfg.Provider == "deepv" {
		cfg.Model = strings.TrimSpace(cfg.Model)
		if cfg.Model == "" || len(cfg.Model) > 200 || strings.ContainsAny(cfg.Model, "\r\n\t") {
			return cfg, errors.New("请选择可用的 EasyCode 模型")
		}
		return cfg, nil
	}
	if !isModelOverride(cfg) || (cfg.Provider != "openai" && cfg.Provider != "openai-responses" && cfg.Provider != "anthropic") {
		return cfg, errors.New("请选择有效的模型服务类型")
	}
	b, err := newBackendClient(cfg.BaseURL, "")
	if err != nil {
		return cfg, err
	}
	cfg.BaseURL = strings.TrimSuffix(strings.TrimRight(b.URL, "/"), "/v1")
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.Model == "" || len(cfg.Model) > 200 || strings.ContainsAny(cfg.Model, "\r\n\t") {
		return cfg, errors.New("请输入有效的模型 ID")
	}
	return cfg, nil
}
func modelEnvironmentDescription(cfg modelConfig) string {
	if cfg.Mode == "easycode" {
		return "EasyCode · " + cfg.Model
	}
	if !isModelOverride(cfg) {
		return "沿用命令行配置"
	}
	return fmt.Sprintf("%s · %s", cfg.Provider, cfg.Model)
}

// Read the regular CLI's model/tool defaults into the child environment only.
// The native core's writable home, receipts and MCP configuration remain private.
func inheritedCoreEnvironment(home string) map[string]string {
	result := map[string]string{}
	var values map[string]any
	if data, err := os.ReadFile(filepath.Join(home, ".easyagent", "config.yaml")); err == nil {
		_ = yaml.Unmarshal(data, &values)
	}
	fields := map[string]string{"thinking": "EA_THINKING", "reasoning_effort": "EA_REASONING_EFFORT", "thinking_budget": "EA_THINKING_BUDGET", "stream_idle_timeout": "EA_STREAM_IDLE_TIMEOUT", "workspace": "EA_WORKSPACE", "provider": "EA_PROVIDER", "openai_api_key": "OPENAI_API_KEY", "openai_base_url": "OPENAI_BASE_URL", "openai_model": "OPENAI_MODEL", "anthropic_api_key": "ANTHROPIC_API_KEY", "anthropic_base_url": "ANTHROPIC_BASE_URL", "anthropic_model": "ANTHROPIC_MODEL", "enable_bash": "EA_ENABLE_BASH", "enable_web": "EA_ENABLE_WEB", "enable_web_search": "EA_ENABLE_WEB_SEARCH", "kb_repo_path": "EA_KB_REPO_PATH", "asr_api_key": "ASR_API_KEY", "asr_base_url": "ASR_BASE_URL", "asr_model": "ASR_MODEL"}
	for field, name := range fields {
		if v, ok := values[field]; ok {
			result[name] = fmt.Sprint(v)
		}
	}
	return result
}
func (m *localBackend) ensureIdle(ctx context.Context) error {
	m.mu.Lock()
	b := m.client
	if m.done != nil {
		select {
		case <-m.done:
			b = nil
		default:
		}
	}
	m.mu.Unlock()
	if b == nil {
		return nil
	}
	var sessions []map[string]any
	if err := b.request(ctx, "GET", "/sessions", nil, &sessions); err != nil {
		return err
	}
	for _, item := range sessions {
		var snapshot envelope
		if err := b.request(ctx, "GET", sessionPath(str(item["id"]))+"/run", nil, &snapshot); err != nil {
			return err
		}
		if snapshot.Run.active() {
			return errors.New("本地核心仍有运行中的任务，请先停止任务再应用模型配置")
		}
	}
	return nil
}
