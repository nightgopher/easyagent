package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/nightgopher/easyagent/internal/agents/business"
	"github.com/nightgopher/easyagent/internal/agents/coding"
	"github.com/nightgopher/easyagent/internal/codex"
	"github.com/nightgopher/easyagent/internal/command"
	"github.com/nightgopher/easyagent/internal/dynamicflow"
	"github.com/nightgopher/easyagent/internal/extagent"
	"github.com/nightgopher/easyagent/internal/easycode"
	"github.com/nightgopher/easyagent/internal/profile"
	"github.com/nightgopher/easyagent/internal/scheduler"
	"github.com/nightgopher/easyagent/internal/stewardtools"
	"github.com/nightgopher/easyagent/internal/submit"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/ai/providers"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/extensions"
	"github.com/nightgopher/easyagent/sdk/operations"
	"github.com/nightgopher/easyagent/sdk/runtime"
	"github.com/nightgopher/easyagent/sdk/sessionmgr"
	"github.com/nightgopher/easyagent/sdk/slashcmd"
	basetools "github.com/nightgopher/easyagent/sdk/tools"
)

// App is the thin assembly layer for the agent.
// It assembles dependencies (providers, session manager, runtime registry, etc.)
// but does NOT carry session-specific behavior — that belongs to AgentSession.
type App struct {
	flows             *dynamicflow.Manager
	extAgents         *extagent.Manager
	workflowConfirmMu sync.Mutex
	mcpState          mcpState
	skillMarket       *skillMarketState
	expertMarket      *expertMarketState
	cfgMu             sync.Mutex
	cfg               config.Config
	discoveryRevision uint64
	workReader        func(context.Context, string, string, int) (any, error)
	stewardDispatch   stewardtools.Dispatcher
	stewardSend       stewardtools.Sender
	skillDirs         []string
	sessionMgr        *sessionmgr.Manager
	registry          *providers.Registry
	sessionStore      *runtime.SessionRegistry
	extRegistry       *extensions.Registry
	application       runtime.Application            // default application (backward compat)
	applications      map[string]runtime.Application // named applications for per-session selection
	extraTools        []agent.ExternalToolDef
	profile           *profile.Store // unified user profile (shared across agents)
	command           *command.Store // personal command center (spaces/goals/results)
	loopMgr           *scheduler.LoopManager
}

// AppOptions holds the options for creating a new App.
type AppOptions struct {
	Config config.Config
	// AllowUnconfiguredProvider is reserved for the desktop's first-run setup.
	// Explicitly configured but invalid providers still fail startup.
	AllowUnconfiguredProvider bool
	SkillDirs                 []string
	Application               runtime.Application // inject a concrete Application; defaults to CodingApplication

	// Applications is a named map of available applications.
	// Keys are application names (e.g. "coding", "kb") that the frontend
	// can use to select which application a session should use.
	// If empty, falls back to Application (or CodingApplication).
	Applications map[string]runtime.Application

	// Profile is the unified user profile store (shared across agents).
	// Optional — if nil, profile API endpoints return empty.
	Profile *profile.Store

	// Command is the personal command center store (spaces, goals, results,
	// inbox). Optional — if nil, command endpoints return empty.
	Command *command.Store
}

// New creates a new App, assembling all shared dependencies.
func New(opts AppOptions) (*App, error) {
	cfg := opts.Config
	if err := config.ValidateToolSearch(cfg.ToolSearch); err != nil {
		return nil, err
	}
	if cfg.ToolSearch == "" {
		cfg.ToolSearch = "off"
	}

	// 后台任务进程组记录：异常退出（SIGKILL/崩溃）后，下次启动清理残留的后台进程
	basetools.CleanupBackgroundTasks(cfg.DataDir)

	// Provider registry
	reg := providers.NewRegistry()
	if cfg.PrivacyMasking {
		reg.EnablePrivacy()
	}
	if !opts.AllowUnconfiguredProvider || cfg.Provider != "" {
		if err := registerProviders(reg, cfg); err != nil {
			return nil, fmt.Errorf("provider setup: %w", err)
		}
	}

	// Session manager
	mgr := sessionmgr.NewManager(cfg.DataDir)

	// Extension registry
	extReg := extensions.NewRegistry()

	// Session registry (runtime)
	store := runtime.NewSessionRegistry()

	// Build application map
	apps := make(map[string]runtime.Application)
	for k, v := range opts.Applications {
		apps[k] = v
	}

	// Use injected Application, or default to CodingApplication
	application := opts.Application
	if application == nil {
		application = coding.NewCodingApplication(cfg)
	}

	// Ensure "coding" is always in the map
	if _, ok := apps["coding"]; !ok {
		apps["coding"] = application
	}

	result := &App{
		cfg:               cfg,
		discoveryRevision: 1,
		skillDirs:         opts.SkillDirs,
		sessionMgr:        mgr,
		registry:          reg,
		sessionStore:      store,
		extRegistry:       extReg,
		application:       application,
		applications:      apps,
		profile:           opts.Profile,
		command:           opts.Command,
		loopMgr:           scheduler.NewLoopManager(),
	}
	runtimePath, err := dynamicflow.InstallRuntime(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	flows, err := dynamicflow.New(filepath.Join(cfg.DataDir, "dynamic-workflows"), runtimePath, workflowHost{app: result})
	if err != nil {
		return nil, err
	}
	result.flows = flows
	result.extAgents = extagent.NewManager(cfg.DataDir)
	result.initMCP()
	result.skillMarket = initSkillMarket(cfg)
	result.expertMarket = initExpertMarket(cfg)
	return result, nil
}

// ApplicationNames returns the names of all registered applications.
func (a *App) ApplicationNames() []string {
	names := make([]string, 0, len(a.applications))
	for name := range a.applications {
		names = append(names, name)
	}
	return names
}

// ResolveApplication returns the Application for the given name.
// Falls back to the default application if name is empty or unknown.
func (a *App) ResolveApplication(name string) runtime.Application {
	application := a.application
	if selected, ok := a.applications[name]; name != "" && ok {
		application = selected
	}
	if configurable, ok := application.(interface {
		WithRuntimeOverrides(config.Config) runtime.Application
	}); ok {
		application = configurable.WithRuntimeOverrides(a.Config())
	}
	return application
}

// Profile returns the unified user profile store (may be nil if not configured).
// Command returns the personal command center store (nil-safe callers
// should treat nil as "feature disabled").
func (a *App) Command() *command.Store {
	return a.command
}

func (a *App) Profile() *profile.Store {
	return a.profile
}

// NewSession creates a new AgentSession with a fresh session.
func (a *App) NewSession(ctx context.Context) (*runtime.AgentSession, error) {
	deps := a.deps()
	opts := runtime.AgentSessionOptions{
		Config:    a.Config(),
		SkillDirs: a.skillDirs,
	}
	sess, err := a.sessionStore.Create(ctx, opts, deps)
	if err == nil {
		if err = a.sessionMgr.SaveMeta(sess.SessionID(), sess.Workspace(), "coding"); err != nil {
			_ = a.sessionStore.Delete(sess.SessionID())
			return nil, err
		}
	}
	return sess, err
}

// LoadSession loads an existing AgentSession by ID.
// If already loaded in the registry, returns the cached instance.
func (a *App) LoadSession(ctx context.Context, sessionID string) (*runtime.AgentSession, error) {
	// Cached sessions must not outlive an authorization revocation.
	if agentID, err := a.sessionMgr.AgentID(sessionID); err != nil {
		return nil, err
	} else if agentID != "" {
		definition, err := a.Agents().GetAgent(ctx, agentID)
		if err != nil {
			return nil, err
		}
		if err := a.authorizePrivateExpert(ctx, definition.PrivateTemplateID); err != nil {
			return nil, err
		}
	}
	if a.Config().ContextScope == "project" {
		workspace, application := a.sessionMgr.Metadata(sessionID)
		agentID, err := a.sessionMgr.AgentID(sessionID)
		if err != nil {
			return nil, err
		}
		if err := a.checkProjectSession(workspace, application, agentID); err != nil {
			return nil, err
		}
	}
	if a.flows != nil && a.flows.ActorSession(sessionID) {
		return a.loadWorkflowActor(ctx, sessionID)
	}
	if loaded, ok := a.sessionStore.Get(sessionID); ok {
		return loaded, nil
	}
	opts := runtime.AgentSessionOptions{
		Config:    a.Config(),
		SkillDirs: a.skillDirs,
	}
	workspace, application := a.sessionMgr.Metadata(sessionID)
	if workspace != "" {
		opts.Config.Workspace = workspace
	}
	agentID, err := a.sessionMgr.AgentID(sessionID)
	if err != nil {
		return nil, err
	}
	// Team sessions reload from the snapshot frozen at creation, so later team
	// edits never change what an existing session runs with.
	var teamSnapshot business.TeamSnapshot
	if err := a.sessionMgr.TeamSessionMeta(sessionID, &teamSnapshot); err == nil && teamSnapshot.ID != "" && teamSnapshot.LeaderID == agentID {
		cfg, deps, err := a.TeamSessionSetupFromSnapshot(ctx, teamSnapshot, opts.Config)
		opts.Config = cfg
		if err != nil {
			return nil, err
		}
		if workspace != "" && opts.Config.Workspace != workspace {
			return nil, fmt.Errorf("agent workspace changed; start a new session")
		}
		return a.sessionStore.Load(ctx, sessionID, opts, deps)
	}
	if application == retiredMusicApplication && agentID == "" {
		deps := a.deps()
		deps.Application = retiredMusicApp{}
		return a.sessionStore.Load(ctx, sessionID, opts, deps)
	}
	if application == retiredKBApplication && agentID == "" {
		deps := a.deps()
		deps.Application = retiredKBApp{}
		return a.sessionStore.Load(ctx, sessionID, opts, deps)
	}
	cfg, deps, err := a.SessionSetup(ctx, application, agentID, opts.Config)
	opts.Config = cfg
	if err != nil {
		return nil, err
	}
	if agentID != "" && workspace != "" && opts.Config.Workspace != workspace {
		return nil, fmt.Errorf("agent workspace changed; start a new session")
	}
	return a.sessionStore.Load(ctx, sessionID, opts, deps)
}

// LoadOrCreateSession loads an existing session or creates a new one.
// If sessionID is empty, creates a new session.
func (a *App) LoadOrCreateSession(ctx context.Context, sessionID string) (*runtime.AgentSession, error) {
	if sessionID == "" {
		return a.NewSession(ctx)
	}
	return a.LoadSession(ctx, sessionID)
}

// SessionManager returns the session persistence manager.
func (a *App) SessionManager() *sessionmgr.Manager {
	return a.sessionMgr
}

// SessionStore returns the runtime session registry.
func (a *App) SessionStore() *runtime.SessionRegistry {
	return a.sessionStore
}

// SessionDeps returns the dependencies for creating sessions (exposed for server).
func (a *App) SessionDeps() runtime.Dependencies {
	return a.deps()
}

// SessionDepsWithApp returns dependencies with a specific application selected by name.
// Falls back to the default application if name is empty or unknown.
func (a *App) SessionDepsWithApp(appName string) runtime.Dependencies {
	d := a.deps()
	if appName != "" {
		d.Application = a.ResolveApplication(appName)
		if appName == "coding" {
			d.Application = workflowApplication{Application: d.Application, app: a}
		}
	}
	return d
}

// ReloadRuntimeOverrides refreshes saved settings for future sessions only.
func (a *App) ReloadRuntimeOverrides() {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	previous := a.cfg.ToolSearch
	a.cfg.LoadRuntimeOverrides(a.cfg.DataDir)
	if config.ValidateToolSearch(a.cfg.ToolSearch) != nil {
		a.cfg.ToolSearch = previous
	}
	if a.cfg.ToolSearch != previous {
		a.discoveryRevision++
	}
}

// SetDefaultModel updates the in-memory configuration and persists the choice to settings.json.
func (a *App) SetDefaultModel(provider, model string) error {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if model == "" {
		return fmt.Errorf("model cannot be empty")
	}
	if provider == "" {
		provider = a.cfg.Provider
		if provider == "" {
			provider = "openai"
		}
	}
	a.cfg.Provider = provider
	switch provider {
	case "openai", "openai-responses", "deepv":
		a.cfg.OpenAIModel = model
	case "anthropic":
		a.cfg.AnthropicModel = model
	case "codex":
		a.cfg.CodexModel = model
	default:
		a.cfg.OpenAIModel = model
	}
	if provider == "deepv" {
		return config.SaveEasyCodeDefaultModel(a.cfg.DataDir, model)
	}
	return config.SaveRuntimeOverrideDefaultModel(a.cfg.DataDir, provider, model)
}

// SetProviderConnection updates the provider connection (base URL, API key,
// default model) at runtime, re-registers the provider client so new sessions
// pick it up, and persists the values as runtime overrides. Empty arguments
// keep the current value. In-flight sessions keep their previous client.
func (a *App) SetProviderConnection(provider, baseURL, apiKey, model string) (config.Config, error) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if provider == "" {
		provider = a.cfg.Provider
	}
	switch provider {
	case "openai", "openai-responses", "anthropic":
	case "deepv", "codex":
		return config.Config{}, fmt.Errorf("provider %q 的连接由登录账号管理，请使用对应的登录入口", provider)
	default:
		return config.Config{}, fmt.Errorf("unknown provider %q (supported: openai, openai-responses, anthropic)", provider)
	}
	currentURL := a.cfg.OpenAIBaseURL
	if provider == "anthropic" {
		currentURL = a.cfg.AnthropicBaseURL
	}
	if baseURL != "" && strings.TrimSuffix(baseURL, "/") != strings.TrimSuffix(currentURL, "/") && apiKey == "" {
		return config.Config{}, fmt.Errorf("changing the provider endpoint requires its API key")
	}
	thinking := providers.ThinkingOptions{Mode: a.cfg.ThinkingMode, BudgetTokens: a.cfg.ThinkingBudget, Effort: a.cfg.ReasoningEffort}
	if err := thinking.Validate(provider); err != nil {
		return config.Config{}, err
	}
	switch provider {
	case "openai", "openai-responses":
		if baseURL != "" {
			a.cfg.OpenAIBaseURL = strings.TrimSuffix(baseURL, "/")
		}
		if apiKey != "" {
			a.cfg.OpenAIAPIKey = apiKey
		}
		if model != "" {
			a.cfg.OpenAIModel = model
		}
		if a.cfg.OpenAIAPIKey == "" {
			return config.Config{}, fmt.Errorf("API key 不能为空")
		}
		if provider == "openai-responses" {
			a.registry.Register(providers.NewOpenAIResponsesProvider(a.cfg.OpenAIAPIKey, a.cfg.OpenAIBaseURL, thinking))
		} else {
			a.registry.Register(providers.NewOpenAIProvider(a.cfg.OpenAIAPIKey, a.cfg.OpenAIBaseURL, thinking))
		}
	case "anthropic":
		if baseURL != "" {
			a.cfg.AnthropicBaseURL = strings.TrimSuffix(baseURL, "/")
		}
		if apiKey != "" {
			a.cfg.AnthropicAPIKey = apiKey
		}
		if model != "" {
			a.cfg.AnthropicModel = model
		}
		if a.cfg.AnthropicAPIKey == "" {
			return config.Config{}, fmt.Errorf("API key 不能为空")
		}
		a.registry.Register(providers.NewAnthropicProvider(a.cfg.AnthropicAPIKey, a.cfg.AnthropicBaseURL, thinking))
	}
	if apiKey != "" {
		savedURL := a.cfg.OpenAIBaseURL
		if provider == "anthropic" {
			savedURL = a.cfg.AnthropicBaseURL
		}
		if err := config.SaveRuntimeOverrideProviderConnection(a.cfg.DataDir, provider, savedURL, apiKey); err != nil {
			return config.Config{}, err
		}
	}
	if model != "" {
		if err := config.SaveRuntimeOverrideDefaultModel(a.cfg.DataDir, provider, model); err != nil {
			return config.Config{}, err
		}
	}
	return a.cfg, nil
}

// SetModelServices replaces the non-chat model services (ASR, Jev, embedding)
// with the given settings and persists them. Callers read the current values
// first and send the whole set back, so an untouched service keeps its values
// and only the edited field changes. The save happens before the live config
// is swapped: a failed write leaves the running settings as they were.
func (a *App) SetModelServices(svc config.ModelServices) (config.Config, error) {
	return a.UpdateModelServices(func(current *config.ModelServices) error {
		*current = svc
		return nil
	})
}

// UpdateModelServices merges changes under the configuration lock. Failed
// validation or persistence leaves both live and saved settings unchanged.
func (a *App) UpdateModelServices(update func(*config.ModelServices) error) (config.Config, error) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	svc := a.cfg.ModelServices
	if err := update(&svc); err != nil {
		return config.Config{}, err
	}
	if err := config.SaveRuntimeOverrideModelServicesChanges(a.cfg.DataDir, a.cfg.ModelServices, svc); err != nil {
		return config.Config{}, err
	}
	a.cfg.SetModelServices(svc)
	return a.cfg, nil
}

// ApplyCLIDefaultModel updates this CLI process after its user-scoped
// preference has been persisted. The current provider is already registered.
func (a *App) ApplyCLIDefaultModel(provider, model string) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.cfg.Provider = provider
	switch provider {
	case "codex":
		a.cfg.CodexModel = model
	case "anthropic":
		a.cfg.AnthropicModel = model
	default:
		a.cfg.OpenAIModel = model
	}
}

// ModelServices returns the raw settings, preserving follow mode for editing.
func (a *App) ModelServices() config.ModelServices {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	return a.cfg.ModelServices
}

// Config returns a snapshot of the current configuration with resolved services.
func (a *App) Config() config.Config {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	cfg := a.cfg
	cfg.ModelServices = cfg.ResolvedModelServices()
	cfg.ASRAPIKey, cfg.ASRBaseURL, cfg.ASRModel = cfg.ModelServices.ASRAPIKey, cfg.ModelServices.ASRBaseURL, cfg.ModelServices.ASRModel
	return cfg
}

// GlobalSkillDirs lists the project-independent directories sessions load skills from, in
// precedence order.
func (a *App) GlobalSkillDirs() []string {
	cfg := a.Config()
	marketDir := ""
	if cfg.SkillMarketEnabled {
		marketDir = cfg.SkillMarketSkillDir
	}
	return runtime.GlobalSkillDirs(a.skillDirs, marketDir)
}

// ExtRegistry returns the extension registry.
func (a *App) ExtRegistry() *extensions.Registry {
	return a.extRegistry
}

// LoopManager returns the loop manager for recurring task scheduling.
func (a *App) LoopManager() *scheduler.LoopManager {
	return a.loopMgr
}

// Close cleans up all resources.
func (a *App) Close() error {
	if a.flows != nil {
		a.flows.Close()
	}
	a.closeMCP()
	basetools.StopBackgroundTasks()
	if a.loopMgr != nil {
		a.loopMgr.StopAll()
	}
	return a.sessionStore.CloseAll()
}

// SetExternalTools stores externally registered tool definitions (e.g. from bridge).
func (a *App) SetExternalTools(tools []agent.ExternalToolDef) {
	a.extraTools = tools
}

// RegisterProvider adds or replaces a provider in the app registry. Aimed at
// tests and embedders that supply their own in-process transport.
func (a *App) RegisterProvider(p providers.Provider) {
	a.registry.Register(p)
}

// deps constructs the Dependencies struct for AgentSession creation.
func (a *App) deps() runtime.Dependencies {
	return runtime.Dependencies{
		Registry:            a.registry,
		SessionMgr:          a.sessionMgr,
		ExtRegistry:         a.extRegistry,
		Application:         workflowApplication{Application: a.ResolveApplication(""), app: a},
		ExternalTools:       a.extraTools,
		AdditionalTools:     func(workspace string) []agent.Tool { return a.additionalTools(workspace) },
		ToolRevision:        a.combinedToolRevision,
		ToolDiscoveryPolicy: a.toolDiscoveryPolicy,
		PrepareTools:        a.prepareMCP,
		AcquireTools:        a.acquireMCP,
		BuildOperations:     a.buildOperations,
	}
}

// buildOperations selects the execution backend the tools run on.
func (a *App) buildOperations(cfg config.Config, _ string) *operations.Operations {
	switch cfg.ExecutionMode {
	case "ssh":
		return operations.NewSSHOperations(operations.SSHConfig{
			Host:    cfg.SSHHost,
			Port:    cfg.SSHPort,
			WorkDir: cfg.SSHWorkDir,
		})
	default:
		return operations.NewLocalOperations()
	}
}

// additionalTools returns MCP tools, the skill-market tool and, for a
// deployment with a guard profile gate, the submit tool. Used as
// runtime.Dependencies.AdditionalTools.
func (a *App) additionalTools(workspace string) []agent.Tool {
	list := a.MCP(workspace).AllTools()
	if tool := a.SkillMarketTool(); tool != nil {
		list = append(list, tool)
	}
	if tool := a.submitTool(workspace); tool != nil {
		list = append(list, tool)
	}
	return list
}

// submitTool registers submit_task when the guard profile configures a gate.
// The paths it may commit default to the paths the file tools may write.
func (a *App) submitTool(workspace string) agent.Tool {
	cfg := a.Config()
	if cfg.Submit == nil {
		return nil
	}
	include := cfg.Submit.Include
	if len(include) == 0 && cfg.FilePolicy != nil {
		include = cfg.FilePolicy.WriteAllow
	}
	return submit.NewTool(*cfg.Submit, include, workspace, a.buildOperations(cfg, workspace).Bash)
}

// combinedToolRevision merges the MCP and skill-market revision counters so
// either one triggers a session rebuild on change.
func (a *App) combinedToolRevision(workspace string) uint64 {
	rev := a.mcpRevision(workspace)
	if sm := a.skillMarketRevision(); sm > 0 {
		// Compose both counters: MCP revisions can be small numbers, so
		// offset the skill-market counter into a disjoint range.
		rev += sm << 32
	}
	return rev
}

// ToolNames returns the names of tools available given the current config and extensions.
// This accounts for EnableBash, AllowedTools, BlockedTools, and extension tools.
func (a *App) ToolNames() []string {
	cfg := a.Config()

	// Try to delegate to Application
	type toolNamer interface {
		ToolNames(enableBash bool) []string
	}
	var baseNames []string
	application := a.application
	if configurable, ok := application.(interface {
		WithRuntimeOverrides(config.Config) runtime.Application
	}); ok {
		application = configurable.WithRuntimeOverrides(cfg)
	}
	if tn, ok := application.(toolNamer); ok {
		baseNames = tn.ToolNames(cfg.EnableBash)
	} else {
		baseNames = coding.BaseToolNames(cfg.EnableBash)
	}

	// Extension tools
	if a.extRegistry != nil {
		for _, t := range a.extRegistry.Tools() {
			baseNames = append(baseNames, t.Name())
		}
	}

	// External tools (registered via HTTP)
	for _, def := range a.extraTools {
		baseNames = append(baseNames, def.Name)
	}

	if a.skillMarket != nil {
		baseNames = append(baseNames, "skill_market")
	}
	if cfg.Submit != nil {
		baseNames = append(baseNames, submit.ToolName)
	}
	for _, tool := range a.MCP(cfg.Workspace).AllTools() {
		baseNames = append(baseNames, tool.Name())
	}
	// Apply filtering
	blockedTools := cfg.EffectiveBlockedTools()
	if len(cfg.AllowedTools) == 0 && len(blockedTools) == 0 {
		return baseNames
	}

	allowedSet := make(map[string]bool, len(cfg.AllowedTools))
	for _, name := range cfg.AllowedTools {
		allowedSet[name] = true
	}
	blockedSet := make(map[string]bool, len(blockedTools))
	for _, name := range blockedTools {
		blockedSet[name] = true
	}

	var filtered []string
	for _, name := range baseNames {
		if len(cfg.AllowedTools) > 0 && !allowedSet[name] {
			continue
		}
		if blockedSet[name] {
			continue
		}
		filtered = append(filtered, name)
	}
	return filtered
}

// registerProviders registers AI providers based on config.
// Returns an error if the configured provider cannot be initialized
// (e.g. missing API key).
func registerProviders(registry *providers.Registry, cfg config.Config) error {
	thinking := providers.ThinkingOptions{Mode: cfg.ThinkingMode, BudgetTokens: cfg.ThinkingBudget, Effort: cfg.ReasoningEffort}
	if err := thinking.Validate(cfg.Provider); err != nil {
		return err
	}
	switch cfg.Provider {
	case "deepv":
		account, err := easycode.NewManager(config.HomeDir(), os.Getenv("EA_EASYCODE_BASE_URL"))
		if err != nil {
			return err
		}
		registry.Register(providers.NewDeepVProvider(account.BaseURL(), account))
		return nil
	case "codex":
		account, err := codex.NewManager(config.HomeDir(), "")
		if err != nil {
			return err
		}
		cred, err := account.CurrentCredentials(context.Background())
		if err != nil {
			return err
		}
		registry.Register(providers.NewCodexProvider(cred.AccountID, account, thinking))
		slog.Info("registered codex provider", "model", cfg.CodexModel, "account", cred.AccountID)
		return nil
	case "anthropic":
		if cfg.AnthropicAPIKey != "" {
			registry.Register(providers.NewAnthropicProvider(cfg.AnthropicAPIKey, cfg.AnthropicBaseURL, thinking))
			slog.Info("registered anthropic provider", "model", cfg.AnthropicModel, "base_url", cfg.AnthropicBaseURL)
			return nil
		}
		return fmt.Errorf("EA_PROVIDER=anthropic but ANTHROPIC_API_KEY is empty")
	case "openai":
		if cfg.OpenAIAPIKey != "" {
			registry.Register(providers.NewOpenAIProvider(cfg.OpenAIAPIKey, cfg.OpenAIBaseURL, thinking))
			slog.Info("registered openai provider", "model", cfg.OpenAIModel, "base_url", cfg.OpenAIBaseURL)
			return nil
		}
		return fmt.Errorf("EA_PROVIDER=openai but OPENAI_API_KEY is empty")
	case "openai-responses":
		if cfg.OpenAIAPIKey != "" {
			registry.Register(providers.NewOpenAIResponsesProvider(cfg.OpenAIAPIKey, cfg.OpenAIBaseURL, thinking))
			slog.Info("registered openai-responses provider", "model", cfg.OpenAIModel, "base_url", cfg.OpenAIBaseURL)
			return nil
		}
		return fmt.Errorf("EA_PROVIDER=openai-responses but OPENAI_API_KEY is empty")
	case "":
		return fmt.Errorf("EA_PROVIDER is not set (valid values: openai, openai-responses, anthropic, codex, deepv)")
	default:
		return fmt.Errorf("unknown EA_PROVIDER %q (valid values: openai, openai-responses, anthropic, codex, deepv)", cfg.Provider)
	}
}

// ListSessionsInfo implements slashcmd.AppContext.
func (a *App) ListSessionsInfo() ([]slashcmd.SessionInfo, error) {
	mgr := a.sessionMgr
	sessions, err := mgr.List(context.Background())
	if err != nil {
		return nil, err
	}
	result := make([]slashcmd.SessionInfo, len(sessions))
	for i, s := range sessions {
		result[i] = slashcmd.SessionInfo{
			ID:           s.ID,
			Title:        s.Title,
			Workspace:    s.Workspace,
			Application:  s.Application,
			MessageCount: s.MessageCount,
			LastActive:   s.LastActive,
		}
	}
	return result, nil
}

// CreateSession creates a new session and returns it as a SessionContext.
// This implements the slashcmd.AppContext interface.
func (a *App) CreateSession(ctx context.Context) (slashcmd.SessionContext, error) {
	return a.NewSession(ctx)
}

// SwitchSession loads an existing session and returns it as a SessionContext.
// This implements the slashcmd.AppContext interface.
func (a *App) SwitchSession(ctx context.Context, sessionID string) (slashcmd.SessionContext, error) {
	return a.LoadSession(ctx, sessionID)
}

// Profiles returns the list of available profile names.
// This implements the slashcmd.AppContext interface.
func (a *App) Profiles() []string {
	type profileLister interface{ Profiles() []string }
	if pl, ok := a.application.(profileLister); ok {
		return pl.Profiles()
	}
	return nil
}

// AvailableModels returns the list of models available for switching.
// This implements the slashcmd.AppContext interface.
func (a *App) AvailableModels() []slashcmd.ModelInfo {
	type modelLister interface{ AvailableModels() []slashcmd.ModelInfo }
	if ml, ok := a.application.(modelLister); ok {
		return ml.AvailableModels()
	}
	return nil
}

// Ensure App implements slashcmd.AppContext at compile time.
var _ slashcmd.AppContext = (*App)(nil)
