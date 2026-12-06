package runtime

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/ai/models"
	"github.com/nightgopher/easyagent/sdk/ai/providers"
	"github.com/nightgopher/easyagent/sdk/compaction"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/extensions"
	"github.com/nightgopher/easyagent/sdk/hooks"
	"github.com/nightgopher/easyagent/sdk/operations"
	"github.com/nightgopher/easyagent/sdk/prompt"
	"github.com/nightgopher/easyagent/sdk/session"
	"github.com/nightgopher/easyagent/sdk/sessionmgr"
	"github.com/nightgopher/easyagent/sdk/skill"
	"github.com/nightgopher/easyagent/sdk/util"
)

// Dependencies holds the shared dependencies needed to create an AgentSession.
// These are provided by the App layer and shared across sessions.
type Dependencies struct {
	Registry    *providers.Registry
	SessionMgr  *sessionmgr.Manager
	ExtRegistry *extensions.Registry
	Application Application
	// RefreshApplication resolves saved roles and permissions between turns.
	RefreshApplication func(context.Context) (Application, error)
	ExternalTools      []agent.ExternalToolDef
	BuildOperations    func(cfg config.Config, workspace string) *operations.Operations
	// AdditionalTools and ToolRevision let an application supply dynamically
	// discovered tools without coupling the SDK to a particular integration.
	AdditionalTools     func(workspace string) []agent.Tool
	ToolRevision        func(workspace string) uint64
	ToolDiscoveryPolicy func() (agent.ToolSearchMode, uint64)
	PrepareTools        func(context.Context, string) error
	// AcquireTools protects in-flight integrations from configuration teardown.
	AcquireTools func(context.Context, string) (func(), error)
}

// AgentSessionOptions holds the options for creating a new AgentSession.
type AgentSessionOptions struct {
	SessionID string
	Config    config.Config
	SkillDirs []string
	// Thinking 是创建时的会话级思考覆盖（nil=沿用全局配置）；恢复旧会话时
	// 仍以已保存的偏好优先。
	Thinking *ai.ThinkingOverride
}

// AgentSession is the central runtime abstraction for agent sessions.
// It unifies agent lifecycle, session, events, compaction, and branch navigation.
// All modes (interactive, print, serve) depend on this object.
// Application-specific state (profile, goal) is delegated to SessionExt.
type AgentSession struct {
	mu                sync.RWMutex
	skillsMu          sync.RWMutex
	loadedSkills      []skill.Skill
	runPrefix         []session.Entry
	running           bool
	mutating          bool
	toolVersion       uint64
	discoveryRevision uint64
	releaseTools      func()
	agent             *agent.Agent
	session           *session.Session
	sessionID         string
	sessionMgr        *sessionmgr.Manager
	cfg               config.Config
	extRegistry       *extensions.Registry
	sessionPath       string
	deps              Dependencies
	skillDirs         []string
	application       Application
	confirmFunc       agent.ConfirmFunc // Installed by the interactive or server entrypoint.
	// confirmEnabled 控制已注入回调的生效状态（/confirm on|off 运行时切换；
	// auto_approve/-y 只是它的初始值）。回调本身始终包装经此开关。
	confirmEnabled  atomic.Bool
	accessModeSaved bool
	ext             SessionExt

	// seenSkillDiagnostics dedupes skill load warnings across agent rebuilds
	// within this session: switching models or refreshing tools reloads skills
	// and would otherwise repeat identical diagnostics each time.
	seenSkillDiagnostics map[string]struct{}

	// thinkingOverride 是会话级显式思考覆盖（模型菜单设置），nil=沿用全局配置。
	// 不从 cfg 播种：cfg 里的 Thinking 字段是启动时的全局值，交给 provider 构造参数处理。
	thinkingOverride *ai.ThinkingOverride
}

var skillDiagnosticsMu sync.Mutex

// logSkillDiagnosticsOnce warns about a skill load problem once per session
// even when skills are reloaded repeatedly (model switches, tool refreshes).
func logSkillDiagnosticsOnce(s *AgentSession, diags []skill.Diagnostic) {
	skillDiagnosticsMu.Lock()
	defer skillDiagnosticsMu.Unlock()
	if s.seenSkillDiagnostics == nil {
		s.seenSkillDiagnostics = make(map[string]struct{})
	}
	for _, diag := range diags {
		key := string(diag.Code) + "\x00" + diag.Path + "\x00" + diag.Message
		if _, seen := s.seenSkillDiagnostics[key]; seen {
			continue
		}
		s.seenSkillDiagnostics[key] = struct{}{}
		slog.Warn("skill diagnostic", "code", diag.Code, "message", diag.Message, "path", diag.Path)
	}
}

// NewAgentSession creates a new AgentSession.
// If sessionID is empty, a new session is created.
// If sessionID is provided, an existing session is loaded.
func NewAgentSession(ctx context.Context, opts AgentSessionOptions, deps Dependencies) (*AgentSession, error) {
	if err := config.ValidateContextScope(opts.Config.ContextScope); err != nil {
		return nil, err
	}
	if opts.Config.ContextScope == "project" {
		if opts.Config.Workspace == "" || !filepath.IsAbs(opts.Config.Workspace) {
			return nil, fmt.Errorf("project context_scope requires an absolute workspace")
		}
		if opts.Config.ExecutionMode != "" && opts.Config.ExecutionMode != "local" {
			return nil, fmt.Errorf("project context_scope requires local execution")
		}
		workspace, err := filepath.EvalSymlinks(opts.Config.Workspace)
		if err != nil {
			return nil, fmt.Errorf("resolve project workspace: %w", err)
		}
		info, err := os.Stat(workspace)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("project workspace must be an existing directory")
		}
		opts.Config.Workspace = workspace
		opts.Config.AllowOutsideWorkspace = false
	}
	s := &AgentSession{
		cfg:              opts.Config,
		sessionMgr:       deps.SessionMgr,
		extRegistry:      deps.ExtRegistry,
		deps:             deps,
		skillDirs:        opts.SkillDirs,
		thinkingOverride: opts.Thinking,
	}

	s.application = deps.Application

	// Create per-session extension (holds application-specific state like profile/goal)
	if deps.Application != nil {
		s.ext = deps.Application.NewSessionExt()
		if cse, ok := s.ext.(interface{ SetRebuild(func() error) }); ok {
			cse.SetRebuild(func() error {
				// Use Background instead of the creation context: profile/goal
				// changes can happen long after the request that created this
				// session has completed and its context been canceled.
				_, err := s.rebuildAgent(context.Background(), s.deps.Registry, s.skillDirs)
				return err
			})
		}
	}

	var err error

	if opts.SessionID != "" && s.sessionMgr.Exists(opts.SessionID) {
		// Load existing session
		s.sessionID = opts.SessionID
		s.session, s.sessionPath, err = s.sessionMgr.Open(ctx, opts.SessionID)
		if err != nil {
			return nil, fmt.Errorf("open session %q: %w", opts.SessionID, err)
		}
		slog.Info("loaded existing session", "id", opts.SessionID)
	} else {
		// Create new session
		s.sessionID, s.sessionPath, err = s.sessionMgr.Create(ctx)
		if err != nil {
			return nil, fmt.Errorf("create session: %w", err)
		}
		// Re-open to get Session object
		s.session, s.sessionPath, err = s.sessionMgr.Open(ctx, s.sessionID)
		if err != nil {
			return nil, fmt.Errorf("open new session: %w", err)
		}
		slog.Info("created new session", "id", s.sessionID)
	}

	mode, err := s.sessionMgr.LoadAccessMode(s.sessionID)
	if err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("load session permissions: %w", err)
	}
	s.accessModeSaved = mode != ""
	if mode == "" {
		mode = opts.Config.InitialAccessMode()
		if opts.SessionID == "" {
			if err := s.sessionMgr.SaveAccessMode(s.sessionID, mode); err != nil {
				_ = s.Close()
				return nil, fmt.Errorf("save session permissions: %w", err)
			}
			s.accessModeSaved = true
		}
	}
	if mode == "full" {
		s.confirmFunc = func(_ context.Context, req agent.ConfirmationRequest) agent.ConfirmDecision {
			if req.RequiresApproval || req.ForceConfirmation {
				return agent.ConfirmDecision{Reason: "此操作需要交互审批通道"}
			}
			return agent.ConfirmDecision{Approved: true, Reason: "explicit full access mode"}
		}
	}

	choice, err := s.sessionMgr.LoadModel(s.sessionID)
	if err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("load session model: %w", err)
	}
	preserveSavedModel := false
	if choice.Model != "" && choice.Provider != s.cfg.Provider && (choice.Provider == "deepv" || s.cfg.Provider == "deepv") && deps.Registry != nil {
		_, savedAvailable := deps.Registry.Get(choice.Provider)
		_, currentAvailable := deps.Registry.Get(s.cfg.Provider)
		// A prior session may refer to a provider no longer configured after
		// switching accounts. Use the active source for this run, but retain the
		// saved preference so it returns if the original provider is restored.
		preserveSavedModel = !savedAvailable && currentAvailable
	}
	if choice.Model != "" && !preserveSavedModel {
		switch choice.Provider {
		case "openai", "openai-responses", "deepv":
			s.cfg.Provider, s.cfg.OpenAIModel = choice.Provider, choice.Model
		case "anthropic":
			s.cfg.Provider, s.cfg.AnthropicModel = choice.Provider, choice.Model
		case "codex":
			s.cfg.Provider, s.cfg.CodexModel = choice.Provider, choice.Model
		default:
			_ = s.Close()
			return nil, fmt.Errorf("unsupported saved model provider %q", choice.Provider)
		}
	}
	if choice.ThinkingSet() && opts.Thinking == nil {
		s.thinkingOverride = &ai.ThinkingOverride{Mode: choice.ThinkingMode, BudgetTokens: choice.ThinkingBudget, Effort: choice.ThinkingEffort}
	}

	// Build the agent
	var version uint64
	if deps.ToolRevision != nil {
		version = deps.ToolRevision(s.Workspace())
	}
	ag, err := s.buildAgent(ctx, deps.Registry, s.skillDirs)
	if err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("build agent: %w", err)
	}
	if !preserveSavedModel {
		if err := s.saveModel(); err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("save session model: %w", err)
		}
	}
	s.agent = ag
	s.toolVersion = version

	return s, nil
}

// Prompt sends a message and waits for the complete response.
func (s *AgentSession) Prompt(ctx context.Context, input string) (ai.AssistantMessage, error) {
	ag, err := s.preparePrompt(ctx)
	if err != nil {
		return ai.AssistantMessage{}, err
	}
	defer s.finishPrompt()
	return ag.Prompt(ctx, ai.NewTextUserMessage(input))
}

// PromptStream sends a message and returns an event channel for streaming.
func (s *AgentSession) PromptStream(ctx context.Context, input string) (<-chan agent.AgentStreamEvent, error) {
	return s.PromptMessageStream(ctx, ai.NewTextUserMessage(input))
}

// PromptMessageStream preserves structured user content through the runtime.
func (s *AgentSession) PromptMessageStream(ctx context.Context, input ai.UserMessage) (<-chan agent.AgentStreamEvent, error) {
	return s.promptMessageStream(ctx, input)
}

// ContinueStream resumes from persisted context without duplicating a user prompt.
func (s *AgentSession) ContinueStream(ctx context.Context) (<-chan agent.AgentStreamEvent, error) {
	return s.promptMessageStream(ctx, nil)
}

// Steer 向正在运行的 Agent 注入一条用户消息。消息会在下一个 tool/model 边界被
// 循环取走处理（并作为普通 user message 持久化），不打断当前任务。
// 没有正在处理的请求时返回 agent.ErrAgentNotRunning，调用方可回退为普通 Prompt。
// 注意队列在内存中：注入成功但进程随后退出，该消息不会落盘。
func (s *AgentSession) Steer(ctx context.Context, msg ai.Message) error {
	s.mu.RLock()
	ag := s.agent
	s.mu.RUnlock()
	if ag == nil || ag.State() != agent.StateRunning {
		return agent.ErrAgentNotRunning
	}
	ag.Steer(ctx, msg)
	return nil
}
func (s *AgentSession) promptMessageStream(ctx context.Context, input ai.Message) (<-chan agent.AgentStreamEvent, error) {
	ag, err := s.preparePrompt(ctx)
	if err != nil {
		return nil, err
	}
	stream, err := ag.PromptStream(ctx, input)
	if err != nil {
		s.finishPrompt()
		return nil, err
	}
	out := make(chan agent.AgentStreamEvent, 64)
	go func() {
		defer close(out)
		defer s.finishPrompt()
		for event := range stream {
			select {
			case out <- event:
			case <-ctx.Done():
			}
		}
	}()
	return out, nil
}

func (s *AgentSession) preparePrompt(ctx context.Context) (*agent.Agent, error) {
	var release func()
	if s.deps.AcquireTools != nil {
		var err error
		release, err = s.deps.AcquireTools(ctx, s.Workspace())
		if err != nil {
			return nil, err
		}
	}
	admitted := false
	defer func() {
		if !admitted && release != nil {
			release()
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busyLocked() {
		return nil, agent.ErrAgentBusy
	}
	workspace := s.workspaceLocked()
	if s.deps.PrepareTools != nil {
		if err := s.deps.PrepareTools(ctx, workspace); err != nil {
			return nil, err
		}
	}
	policyChanged := false
	if s.deps.ToolDiscoveryPolicy != nil {
		_, revision := s.deps.ToolDiscoveryPolicy()
		policyChanged = revision != s.discoveryRevision
	}
	if s.deps.RefreshApplication != nil || policyChanged || s.deps.ToolRevision != nil && s.deps.ToolRevision(workspace) != s.toolVersion {
		if err := s.refreshToolsLocked(ctx); err != nil {
			return nil, err
		}
	}
	var err error
	s.runPrefix, err = s.session.Storage().GetPathToRoot(ctx, "")
	if err != nil {
		return nil, err
	}
	s.running = true
	s.releaseTools = release
	admitted = true
	return s.agent, nil
}

func (s *AgentSession) finishPrompt() {
	s.mu.Lock()
	s.running = false
	release := s.releaseTools
	s.releaseTools = nil
	s.mu.Unlock()
	if release != nil {
		release()
	}
}

func (s *AgentSession) busyLocked() bool {
	return s.running || s.mutating || s.agent != nil && s.agent.State() == agent.StateRunning
}

// RefreshTools applies newly discovered tools between prompts, preserving an
// in-flight agent and its confirmation policy until the current run finishes.
func (s *AgentSession) RefreshTools(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busyLocked() {
		return agent.ErrAgentBusy
	}
	return s.refreshToolsLocked(ctx)
}

func (s *AgentSession) refreshToolsLocked(ctx context.Context) error {
	var version uint64
	if s.deps.ToolRevision != nil {
		version = s.deps.ToolRevision(s.workspaceLocked())
	}
	ag, err := s.buildAgent(ctx, s.deps.Registry, s.skillDirs)
	if err != nil {
		return err
	}
	s.agent = ag
	if s.deps.ToolRevision != nil {
		s.toolVersion = version
	}
	return nil
}

// SessionID returns the current session ID.
func (s *AgentSession) SessionID() string {
	return s.sessionID
}

// Session returns the underlying session object.
func (s *AgentSession) Session() *session.Session {
	return s.session
}

// Agent returns the underlying agent.
func (s *AgentSession) Agent() *agent.Agent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.agent
}

// Config returns the current config.
// Ext returns the application's per-session state (nil if the application has none).
func (s *AgentSession) Ext() SessionExt {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ext
}

func (s *AgentSession) Config() config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// Workspace returns the session's working directory.
func (s *AgentSession) Workspace() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.workspaceLocked()
}

func (s *AgentSession) workspaceLocked() string {
	if s.cfg.Workspace != "" {
		return s.cfg.Workspace
	}
	return util.CWD()
}

// ModelInfo returns the provider name and model ID.
func (s *AgentSession) ModelInfo() (string, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	modelID := s.cfg.AnthropicModel
	providerName := s.cfg.Provider
	if providerName == "openai" || providerName == "deepv" {
		modelID = s.cfg.OpenAIModel
	}
	if providerName == "codex" {
		modelID = s.cfg.CodexModel
	}
	if modelID == "" {
		providerName = ""
		modelID = ""
	}
	return providerName, modelID
}

// ToolNames returns the names of tools available in the current session.
func (s *AgentSession) ToolNames() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.agent == nil {
		return nil
	}
	return s.agent.ToolNames()
}

// SwitchModel changes the model (and optionally the provider) at runtime
// and rebuilds the agent. The change takes effect for subsequent prompts.
// If provider is non-empty, both provider and model are switched;
// otherwise only the model field for the current provider is updated.
func (s *AgentSession) SwitchModel(ctx context.Context, modelID string, provider string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busyLocked() {
		return agent.ErrAgentBusy
	}
	previousConfig := s.cfg
	// If provider is specified, switch to it
	if provider != "" && provider != s.cfg.Provider {
		s.cfg.Provider = provider
	}

	providerName := s.cfg.Provider
	switch providerName {
	case "openai", "openai-responses", "deepv":
		s.cfg.OpenAIModel = modelID
	case "anthropic":
		s.cfg.AnthropicModel = modelID
	case "codex":
		s.cfg.CodexModel = modelID
	default:
		s.cfg.Provider = "openai"
		s.cfg.OpenAIModel = modelID
		providerName = "openai"
	}

	// Rebuild agent with new model
	ag, err := s.buildAgent(ctx, s.deps.Registry, s.skillDirs)
	if err != nil {
		s.cfg = previousConfig
		return fmt.Errorf("rebuild agent with model %q: %w", modelID, err)
	}
	if err := s.saveModel(); err != nil {
		s.cfg = previousConfig
		return fmt.Errorf("save session model: %w", err)
	}
	s.agent = ag

	slog.Info("switched model", "provider", providerName, "model", modelID)
	return nil
}

func (s *AgentSession) saveModel() error {
	if s.sessionMgr == nil || s.sessionID == "" {
		return nil
	}
	model := s.cfg.AnthropicModel
	if s.cfg.Provider == "openai" || s.cfg.Provider == "deepv" {
		model = s.cfg.OpenAIModel
	}
	if s.cfg.Provider == "codex" {
		model = s.cfg.CodexModel
	}
	if model == "" || s.cfg.Provider == "" {
		return nil
	}
	choice := sessionmgr.ModelPreference{Model: model, Provider: s.cfg.Provider}
	if s.thinkingOverride != nil {
		choice.ThinkingMode = s.thinkingOverride.Mode
		choice.ThinkingEffort = s.thinkingOverride.Effort
		choice.ThinkingBudget = s.thinkingOverride.BudgetTokens
	}
	return s.sessionMgr.SaveModel(s.sessionID, choice)
}

// ThinkingInfo returns the session-level thinking override, if any.
func (s *AgentSession) ThinkingInfo() (string, string, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.thinkingOverride == nil {
		return "", "", 0
	}
	return s.thinkingOverride.Mode, s.thinkingOverride.Effort, s.thinkingOverride.BudgetTokens
}

// SetThinking applies a session-level thinking override and rebuilds the agent.
// Empty mode and effort clear the override (back to provider/global defaults);
// the change persists with the session's model preference and takes effect for
// subsequent prompts.
func (s *AgentSession) SetThinking(ctx context.Context, mode, effort string, budget int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busyLocked() {
		return agent.ErrAgentBusy
	}
	previous := s.thinkingOverride
	if mode == "" && effort == "" && budget == 0 {
		s.thinkingOverride = nil
	} else {
		opts := providers.ThinkingOptions{Mode: mode, BudgetTokens: budget, Effort: effort}
		if err := opts.Validate(s.cfg.Provider); err != nil {
			return err
		}
		s.thinkingOverride = &ai.ThinkingOverride{Mode: mode, BudgetTokens: budget, Effort: effort}
	}
	ag, err := s.buildAgent(ctx, s.deps.Registry, s.skillDirs)
	if err != nil {
		s.thinkingOverride = previous
		return fmt.Errorf("rebuild agent with thinking override: %w", err)
	}
	if err := s.saveModel(); err != nil {
		s.thinkingOverride = previous
		return fmt.Errorf("save session thinking: %w", err)
	}
	s.agent = ag
	slog.Info("switched thinking", "provider", s.cfg.Provider, "mode", mode, "effort", effort, "budget", budget)
	return nil
}

// Compact manually triggers context compaction.
// It generates an LLM summary of older messages, persists it to session storage,
// and returns the summary along with trimming stats.
func (s *AgentSession) Compact(ctx context.Context, customInstructions string) (string, int, int, error) {
	s.mu.Lock()
	if s.busyLocked() {
		s.mu.Unlock()
		return "", 0, 0, agent.ErrAgentBusy
	}
	if s.agent == nil {
		s.mu.Unlock()
		return "", 0, 0, fmt.Errorf("no active agent")
	}
	s.running = true
	ag := s.agent
	s.mu.Unlock()
	defer s.finishPrompt()
	return ag.CompactNow(ctx, customInstructions)
}

// ClearContext empties the live context in place, keeping the session ID and
// its stored transcript. The next turn starts from a blank context. No LLM
// call is involved. Returns the number of dropped messages.
func (s *AgentSession) ClearContext(ctx context.Context) (int, error) {
	s.mu.Lock()
	if s.busyLocked() {
		s.mu.Unlock()
		return 0, agent.ErrAgentBusy
	}
	if s.agent == nil {
		s.mu.Unlock()
		return 0, fmt.Errorf("no active agent")
	}
	s.running = true
	ag := s.agent
	s.mu.Unlock()
	defer s.finishPrompt()
	return ag.ClearContextNow(ctx)
}

// Profile returns the current profile name.
// Delegates to SessionExt if available.
func (s *AgentSession) Profile() string {
	if s.ext != nil {
		return s.ext.Profile()
	}
	return ""
}

// SwitchProfile changes the active profile and rebuilds the agent
// so that the new profile's system prompt takes effect immediately.
// Delegates to SessionExt if available.
func (s *AgentSession) SwitchProfile(ctx context.Context, profile string) error {
	s.mu.Lock()
	if s.busyLocked() {
		s.mu.Unlock()
		return agent.ErrAgentBusy
	}
	s.mutating = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.mutating = false; s.mu.Unlock() }()
	if s.ext == nil {
		return fmt.Errorf("profile switching not supported")
	}
	return s.ext.SwitchProfile(ctx, profile)
}

// Goal returns the current session goal.
// Delegates to SessionExt if available.
func (s *AgentSession) Goal() string {
	if s.ext != nil {
		return s.ext.Goal()
	}
	return ""
}

// SetGoal sets the current session goal and rebuilds the agent
// so the goal is injected into the system prompt immediately.
// Delegates to SessionExt if available.
func (s *AgentSession) SetGoal(goal string) {
	if err := s.TrySetGoal(goal); err != nil {
		slog.Warn("goal unchanged", "error", err)
	}
}

// TrySetGoal avoids changing the policy of a run already in progress.
func (s *AgentSession) TrySetGoal(goal string) error {
	s.mu.Lock()
	if s.busyLocked() {
		s.mu.Unlock()
		return agent.ErrAgentBusy
	}
	if s.ext == nil {
		s.mu.Unlock()
		return fmt.Errorf("goals not supported")
	}
	s.mutating = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.mutating = false; s.mu.Unlock() }()
	if goal == "" {
		s.ext.ClearGoal()
	} else {
		s.ext.SetGoal(goal)
	}
	return nil
}

// ClearGoal clears the current session goal and rebuilds the agent.
// Delegates to SessionExt if available.
func (s *AgentSession) ClearGoal() {
	s.SetGoal("")
}

// MoveTo navigates the session to a specific entry (branch navigation).
func (s *AgentSession) MoveTo(ctx context.Context, entryID string, summary string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busyLocked() {
		return agent.ErrAgentBusy
	}
	if s.session == nil {
		return fmt.Errorf("no active session")
	}
	return s.session.MoveTo(ctx, entryID, summary)
}

// Close cleans up resources.
func (s *AgentSession) Close() error {
	if closer, ok := s.ext.(io.Closer); ok {
		_ = closer.Close()
	}
	if s.session != nil && s.session.Storage() != nil {
		return s.session.Storage().Close()
	}
	return nil
}

// rebuildAgent rebuilds the agent with the current session state.
// This is called after profile/goal changes via SessionExt's rebuild callback.
func (s *AgentSession) rebuildAgent(ctx context.Context, registry *providers.Registry, skillDirs []string) (*agent.Agent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running || s.agent != nil && s.agent.State() == agent.StateRunning {
		return nil, agent.ErrAgentBusy
	}
	ag, err := s.buildAgent(ctx, registry, skillDirs)
	if err != nil {
		return nil, err
	}
	s.agent = ag
	return ag, nil
}

// buildAgent constructs the agent.Agent for this session.
// Tool and prompt assembly is delegated to the injected Application.
func (s *AgentSession) buildAgent(ctx context.Context, registry *providers.Registry, skillDirs []string) (*agent.Agent, error) {
	if s.deps.RefreshApplication != nil {
		application, err := s.deps.RefreshApplication(ctx)
		if err != nil {
			return nil, err
		}
		s.application = application
	}
	cfg := s.cfg
	if configurable, ok := s.application.(interface {
		WithRuntimeOverrides(config.Config) Application
	}); ok {
		s.application = configurable.WithRuntimeOverrides(cfg)
	}
	if err := config.ValidateToolSearch(cfg.ToolSearch); err != nil {
		return nil, err
	}
	searchMode, policyRevision := agent.ToolSearchMode(cfg.ToolSearch), uint64(0)
	if s.deps.ToolDiscoveryPolicy != nil {
		searchMode, policyRevision = s.deps.ToolDiscoveryPolicy()
	}
	disabledReason := ""
	if searchMode == agent.ToolSearchLocal && !toolAllowed(agent.SearchToolsName, cfg.AllowedTools, cfg.BlockedTools) {
		searchMode, disabledReason = agent.ToolSearchOff, "search_tools_filtered"
	}
	cwd := s.workspaceLocked()

	// Load context files
	contextFiles := prompt.LoadProjectContextFiles(cwd, config.HomeDir(), cfg.ContextScope)

	// Load skills. Apply host preferences after precedence resolution: disabling a winner
	// must not silently activate an older duplicate from another shared directory.
	disabledSkills, err := config.DisabledSkillPaths(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("read skill preferences: %w", err)
	}
	var skills []skill.Skill
	skillDirs = sessionSkillDirs(cfg, skillDirs, cwd)
	result := skill.LoadFromDirs(skillDirs...)
	for _, loaded := range result.Skills {
		if !disabledSkills[filepath.Clean(loaded.FilePath)] && !skillDenied(cfg.Skills, loaded.Name) {
			skills = append(skills, loaded)
		}
	}
	if len(result.Diagnostics) > 0 {
		logSkillDiagnosticsOnce(s, result.Diagnostics)
	}

	if filter, ok := s.application.(interface {
		FilterSkills([]skill.Skill) []skill.Skill
	}); ok {
		skills = filter.FilterSkills(skills)
	}
	if err := validateRequiredSkills(cfg.Skills, skills, result.Diagnostics); err != nil {
		return nil, err
	}
	s.skillsMu.Lock()
	s.loadedSkills = append([]skill.Skill(nil), skills...)
	s.skillsMu.Unlock()

	// Build tools via Application interface
	toolList := s.application.BuildTools(s.toolBuildOptions(cwd))

	// 输出概览化机制：大输出被概览替代后，full_output 让模型能按 ref 取回
	// 全文（概览结尾给出 ref）。store 与钩子共享同一实例。
	synopsisStore := agent.NewToolOutputStore(0)
	toolList = append(toolList, agent.NewFullOutputTool(synopsisStore))

	// Determine model
	modelID := cfg.AnthropicModel
	providerName := cfg.Provider
	if providerName == "openai" || providerName == "deepv" {
		modelID = cfg.OpenAIModel
	}
	if providerName == "codex" {
		modelID = cfg.CodexModel
	}
	if modelID == "" {
		providerName = ""
	}

	model := ai.Model{
		ID:            modelID,
		Name:          modelID,
		Provider:      providerName,
		ContextWindow: models.ContextWindow(modelID),
		MaxTokens:     modelMaxOutput(cfg, modelID),
	}
	if providerName == "deepv" {
		// The EasyCode service limits input plus output per request. Other
		// providers' model catalogs may advertise a larger context/output.
		if model.ContextWindow > 160000 {
			model.ContextWindow = 160000
		}
		if model.MaxTokens > 32000 {
			model.MaxTokens = 32000
		}
	}
	model = s.resolveModel(model)

	taskTool := s.newTaskTool(model, registry, toolList, searchMode)
	if taskTool != nil {
		toolList = append(toolList, taskTool)
	}

	// Compaction settings
	compactionSettings := compaction.DefaultSettings()
	summarizeFunc := compaction.LLMSummarizer(registry, model)

	// Read profile/goal from SessionExt
	var profileName, goal string
	if s.ext != nil {
		profileName = s.ext.Profile()
		goal = s.ext.Goal()
	}

	// Build system prompt via Application interface
	buildPrompt := func(tools []agent.Tool) (string, error) {
		visible, summary, err := agent.DiscoveryPromptTools(tools, searchMode)
		if err != nil {
			return "", err
		}
		return s.application.BuildPrompt(PromptBuildOptions{
			CustomPrompt: cfg.PromptTemplate, CWD: cwd, Tools: visible,
			ContextFiles: contextFiles, Skills: skills,
		}, profileName, goal) + summary, nil
	}
	systemPrompt, err := buildPrompt(toolList)
	if err != nil {
		return nil, err
	}
	if taskTool != nil {
		taskTool.SetSystemPrompt(systemPrompt)
		taskTool.SetPromptBuilder(buildPrompt)
	}

	// Aggregate lifecycle hooks from extension registry
	var lifecycleHooks agent.LifecycleHooks
	if s.extRegistry != nil {
		lifecycleHooks = s.extRegistry.LifecycleHooks()
	}
	beforeCommand, afterCommand := hooks.CommandHooks(cfg.HooksDir, cwd)
	lifecycleHooks.Before = append(lifecycleHooks.Before, beforeCommand)
	lifecycleHooks.After = append(lifecycleHooks.After, afterCommand)
	startCommand, endCommand, compactCommand := hooks.CommandObservers(cfg.HooksDir, cwd)
	lifecycleHooks.SessionStart = append(lifecycleHooks.SessionStart, startCommand)
	lifecycleHooks.SessionEnd = append(lifecycleHooks.SessionEnd, endCommand)
	lifecycleHooks.PreCompress = append(lifecycleHooks.PreCompress, compactCommand)

	// Register the auto-synopsis hook: large tool outputs are automatically
	// replaced with a structural synopsis, saving context window tokens.
	// The full output is preserved in UserFacing for the UI, and in the
	// synopsis store for the model to fetch via full_output.
	synopsisSettings := agent.DefaultSynopsisSettings()
	if cfg.SynopsisThreshold > 0 {
		synopsisSettings.Threshold = cfg.SynopsisThreshold
	}
	lifecycleHooks.After = append(lifecycleHooks.After, agent.NewSynopsisAfterHook(synopsisSettings, synopsisStore))

	s.discoveryRevision = policyRevision
	return agent.New(agent.Options{
		Model:                    model,
		Registry:                 registry,
		System:                   systemPrompt,
		Tools:                    toolList,
		ToolSearchMode:           searchMode,
		ToolSearchDisabledReason: disabledReason,
		MaxTurns:                 cfg.MaxTurns,
		Goal:                     goal,
		Session:                  s.session,
		CompactionSettings:       compactionSettings,
		SummarizeFunc:            summarizeFunc,
		LifecycleHooks:           lifecycleHooks,
		ConfirmFunc:              s.wrapConfirm(s.confirmFunc),
		LoopDetectSettings:       agent.DefaultLoopDetectSettings(),
		Thinking:                 s.thinkingOverride,
	}), nil
}

// subagentExcludedTools 是子 agent 不继承的工具：子 agent 无法与用户交互，也不应改写主会话的
// 待办与概览存储。
var subagentExcludedTools = map[string]bool{"ask_user_question": true, "send_message": true, "send_file": true, "todo_write": true, "full_output": true, "create_workflow": true, "resume_workflow": true, "get_workflow": true}

// newTaskTool 为声明支持子 agent 的应用创建 task 工具；工具过滤配置同样作用于 task。
func (s *AgentSession) newTaskTool(model ai.Model, registry *providers.Registry, tools []agent.Tool, searchMode agent.ToolSearchMode) *agent.TaskTool {
	app, ok := s.application.(interface{ SubagentsEnabled() bool })
	if !ok || !app.SubagentsEnabled() || !toolAllowed(agent.TaskToolName, s.cfg.AllowedTools, s.cfg.BlockedTools) {
		return nil
	}
	var childTools []agent.Tool
	for _, tool := range tools {
		if !subagentExcludedTools[tool.Name()] {
			childTools = append(childTools, tool)
		}
	}
	beforeCommand, afterCommand := hooks.CommandHooks(s.cfg.HooksDir, s.workspaceLocked())
	startCommand, endCommand, compactCommand := hooks.CommandObservers(s.cfg.HooksDir, s.workspaceLocked())
	return agent.NewTaskTool(agent.TaskToolOptions{
		ResolveModel: func(id, provider string) (ai.Model, error) {
			return s.resolveModel(ai.Model{ID: id, Name: id, Provider: provider, ContextWindow: models.ContextWindow(id), MaxTokens: modelMaxOutput(s.cfg, id)}), nil
		},
		Model:          model,
		Registry:       registry,
		Tools:          childTools,
		ToolSearchMode: searchMode,
		ConfirmFunc:    s.wrapConfirm(s.confirmFunc),
		LifecycleHooks: agent.LifecycleHooks{Before: []agent.BeforeToolCallHook{beforeCommand}, After: []agent.AfterToolCallHook{afterCommand}, SessionStart: []agent.SessionStartHook{startCommand}, SessionEnd: []agent.SessionEndHook{endCommand}, PreCompress: []agent.PreCompressHook{compactCommand}},
	})
}

// modelMaxOutput is the per-request output limit: the deployment's
// max_output_tokens when set, otherwise the model catalog value.
func modelMaxOutput(cfg config.Config, modelID string) int {
	if cfg.MaxOutputTokens > 0 {
		return cfg.MaxOutputTokens
	}
	return models.MaxOutput(modelID)
}

func (s *AgentSession) resolveModel(model ai.Model) ai.Model {
	if resolver, ok := s.application.(interface{ ResolveModel(ai.Model) ai.Model }); ok {
		return resolver.ResolveModel(model)
	}
	return model
}

func toolAllowed(name string, allowed, blocked []string) bool {
	for _, b := range blocked {
		if b == name {
			return false
		}
	}
	if len(allowed) == 0 {
		return true
	}
	for _, a := range allowed {
		if a == name {
			return true
		}
	}
	return false
}

// SetConfirmFunc 注入危险工具执行前的确认回调。
// TUI and server runs install their respective confirmation transport here.
// 在首次 PromptStream 之前调用即可生效；若 agent 已构建则会触发重建。
func (s *AgentSession) SetConfirmFunc(fn agent.ConfirmFunc) {
	if err := s.TrySetConfirmFunc(fn); err != nil {
		slog.Warn("confirmation handler unchanged", "error", err)
	}
}

// TrySetConfirmFunc refuses to replace an active run's agent or approval owner.
func (s *AgentSession) TrySetConfirmFunc(fn agent.ConfirmFunc) error {
	return s.trySetConfirmFunc(fn, nil, false)
}

// TrySetAccessMode changes the confirmation owner and mode atomically while idle.
func (s *AgentSession) TrySetAccessMode(fn agent.ConfirmFunc, ask bool) error {
	return s.trySetConfirmFunc(fn, &ask, false)
}

// TrySetInitialAccessMode adopts a channel default for legacy sessions only.
// Saved defaults and explicit session choices always win.
func (s *AgentSession) TrySetInitialAccessMode(fn agent.ConfirmFunc, mode string) error {
	if !config.ValidAccessMode(mode) {
		return fmt.Errorf("access mode must be ask or full")
	}
	ask := mode == "ask"
	return s.trySetConfirmFunc(fn, &ask, true)
}

func (s *AgentSession) trySetConfirmFunc(fn agent.ConfirmFunc, ask *bool, initial bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busyLocked() {
		return agent.ErrAgentBusy
	}
	if initial && s.accessModeSaved {
		ask = nil
	}
	previous, enabled := s.confirmFunc, s.confirmEnabled.Load()
	previousAgent, previousVersion := s.agent, s.toolVersion
	wasUnset := previous == nil
	s.confirmFunc = fn
	if wasUnset && fn != nil {
		// Installing an interactive callback enables confirmations by default.
		// Callers such as `easyagent -y` can immediately override this below.
		s.confirmEnabled.Store(true)
	}
	if ask != nil {
		s.confirmEnabled.Store(*ask)
	}
	if s.agent != nil {
		if err := s.refreshToolsLocked(context.Background()); err != nil {
			s.confirmFunc = previous
			s.confirmEnabled.Store(enabled)
			return err
		}
	}
	if ask != nil && s.sessionMgr != nil {
		mode := "full"
		if *ask {
			mode = "ask"
		}
		if err := s.sessionMgr.SaveAccessMode(s.sessionID, mode); err != nil {
			s.confirmFunc = previous
			s.confirmEnabled.Store(enabled)
			s.agent, s.toolVersion = previousAgent, previousVersion
			return err
		}
	}
	if ask != nil {
		s.accessModeSaved = true
	}
	return nil
}

// IsBusy includes runtime admission and preparation, before the core starts.
func (s *AgentSession) IsBusy() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.busyLocked()
}

// wrapConfirm lets /confirm off skip ordinary tool prompts. MCP tools requiring
// approval still use the callback unless auto-approval was explicitly configured.
// A nil callback retains the engine's noninteractive behavior.
func (s *AgentSession) wrapConfirm(fn agent.ConfirmFunc) agent.ConfirmFunc {
	if fn == nil {
		return nil
	}
	return func(ctx context.Context, req agent.ConfirmationRequest) agent.ConfirmDecision {
		if !req.ForceConfirmation && !s.confirmEnabled.Load() && (!req.RequiresApproval || s.cfg.AutoApprove) {
			return agent.ConfirmDecision{Approved: true, Reason: "全权模式（/confirm on 可恢复确认）"}
		}
		return fn(ctx, req)
	}
}

// SetConfirmEnabled 运行时切换确认开关（/confirm on|off）。
func (s *AgentSession) SetConfirmEnabled(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.confirmFunc == nil {
		return // 从未注入回调：本来就没确认可言
	}
	if s.sessionMgr != nil {
		mode := "full"
		if enabled {
			mode = "ask"
		}
		if err := s.sessionMgr.SaveAccessMode(s.sessionID, mode); err != nil {
			slog.Warn("session permissions unchanged", "error", err)
			return
		}
	}
	s.accessModeSaved = true
	s.confirmEnabled.Store(enabled)
}

// ConfirmEnabled 返回确认开关当前状态；未注入回调时恒为 false（无确认）。
func (s *AgentSession) ConfirmEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.confirmFunc != nil && s.confirmEnabled.Load()
}

// toolBuildOptions constructs ToolBuildOptions from the current config and session state.
func (s *AgentSession) toolBuildOptions(cwd string) ToolBuildOptions {
	cfg := s.cfg

	// Resolve workspace: prefer config, fallback to cwd
	workspace := cfg.Workspace
	if workspace == "" {
		workspace = cwd
	}

	// Build operations backend via Dependencies callback
	var ops *operations.Operations
	if s.deps.BuildOperations != nil {
		ops = s.deps.BuildOperations(cfg, workspace)
	} else {
		ops = operations.NewLocalOperations()
	}

	// In SSH mode, override workspace with remote working directory
	if cfg.ExecutionMode == "ssh" && cfg.SSHWorkDir != "" {
		workspace = cfg.SSHWorkDir
	}

	// Extension tools
	var extTools []agent.Tool
	if s.extRegistry != nil {
		extTools = s.extRegistry.Tools()
	}

	// External tools (registered via HTTP callback)
	for _, def := range s.deps.ExternalTools {
		if t, err := agent.NewExternalTool(def); err == nil {
			extTools = append(extTools, t)
		} else {
			slog.Warn("skip invalid external tool", "name", def.Name, "error", err)
		}
	}
	if s.deps.AdditionalTools != nil {
		extTools = append(extTools, s.deps.AdditionalTools(workspace)...)
	}

	return ToolBuildOptions{
		SessionExt:     s.ext,
		SessionID:      s.sessionID,
		Skills:         s.LoadedSkills(),
		Workspace:      workspace,
		MaxOutputLen:   cfg.MaxOutputLen,
		BashOps:        ops.Bash,
		FileOps:        ops.Files,
		ExtensionTools: extTools,
		AllowedTools:   cfg.AllowedTools,
		BlockedTools:   cfg.EffectiveBlockedTools(),
	}
}

// ConfirmationCallback returns the live parent confirmation policy for child sessions.
func (s *AgentSession) ConfirmationCallback() agent.ConfirmFunc {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.wrapConfirm(s.confirmFunc)
}

// AccessMode includes the server's secure default before a callback is installed.
func (s *AgentSession) AccessMode() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ask := s.confirmEnabled.Load()
	if s.confirmFunc == nil {
		ask = true // The server installs an interactive callback before the first run.
	}
	if ask {
		return "ask"
	}
	return "full"
}

func (s *AgentSession) ContextUsage(ctx context.Context) (agent.ContextUsage, error) {
	if s == nil {
		return agent.ContextUsage{}, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.agent == nil {
		return agent.ContextUsage{}, nil
	}
	return s.agent.ContextUsage(ctx)
}

// ContextSnapshot rejects live mutations so the preview cannot race a prompt or compaction.
func (s *AgentSession) ContextSnapshot(ctx context.Context) (agent.ContextSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busyLocked() {
		return agent.ContextSnapshot{}, agent.ErrAgentBusy
	}
	if s.agent == nil {
		return agent.ContextSnapshot{}, fmt.Errorf("no active agent")
	}
	return s.agent.ContextSnapshot(ctx)
}
