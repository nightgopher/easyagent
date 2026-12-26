package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/agents/business"
	"github.com/nightgopher/easyagent/internal/hosttools"
	"github.com/nightgopher/easyagent/internal/stewardtools"
	"github.com/nightgopher/easyagent/internal/submit"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/operations"
	"github.com/nightgopher/easyagent/sdk/runtime"
)

type stewardHintKey struct{}

// WithStewardHint keeps the current host's choices out of persisted user messages.
func WithStewardHint(ctx context.Context, hint string) context.Context {
	return context.WithValue(ctx, stewardHintKey{}, hint)
}

func (a *App) Agents() *agentdata.Store { return agentdata.New(a.Config().DataDir) }

// SetWorkReader binds the host service's live view without introducing a
// dependency from application code onto the HTTP server implementation.
func (a *App) SetWorkReader(reader hosttools.WorkReader) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.workReader = reader
}

// SetStewardDispatch binds the server-side session spawner the steward's
// host_session_create tool calls through. Nil (CLI/TUI) simply leaves the
// dispatch tool out of the steward's toolset.
func (a *App) SetStewardDispatch(dispatch stewardtools.Dispatcher) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.stewardDispatch = dispatch
}

func (a *App) stewardDispatcher() stewardtools.Dispatcher {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	return a.stewardDispatch
}

// SetStewardSend binds the server-side follow-up sender the steward's
// host_session_send tool calls through.
func (a *App) SetStewardSend(send stewardtools.Sender) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.stewardSend = send
}

func (a *App) stewardSender() stewardtools.Sender {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	return a.stewardSend
}
func (a *App) readWork(ctx context.Context, query, view string, offset int) (any, error) {
	a.cfgMu.Lock()
	reader := a.workReader
	a.cfgMu.Unlock()
	if reader == nil {
		return nil, fmt.Errorf("live work status is unavailable on this host")
	}
	return reader(ctx, query, view, offset)
}

// SessionSetup resolves a saved identity without falling back to Coding on an
// invalid/missing business agent. Model changes affect new sessions; permissions
// and instructions are reloaded before each subsequent turn.
func (a *App) SessionSetup(ctx context.Context, application, agentID string, cfg config.Config) (config.Config, runtime.Dependencies, error) {
	if err := a.ResolveProjectWorkspace(cfg.Workspace, application, agentID); err != nil {
		return cfg, runtime.Dependencies{}, err
	}
	deps := a.SessionDepsWithApp(application)
	if agentID == "" {
		if application == "business" {
			return cfg, deps, fmt.Errorf("business sessions require agent_id")
		}
		if _, ok := a.applications[application]; application != "" && !ok {
			return cfg, deps, fmt.Errorf("unknown application %q", application)
		}
		return cfg, deps, nil
	}
	if application != "" && application != "business" {
		return cfg, deps, fmt.Errorf("agent_id cannot be combined with another application")
	}
	store := a.Agents()
	loadDefinition := func(ctx context.Context) (agentdata.Agent, error) {
		if agentID == agentdata.StewardID {
			steward, err := store.EnsureSteward(ctx)
			if hint, _ := ctx.Value(stewardHintKey{}).(string); hint != "" {
				steward.Instructions += "\n[管家设置] " + hint
			}
			if err != nil || steward.Disabled || !steward.MemoryEnabled {
				return steward, err
			}
			m, err := store.AgentMemoryByKey(ctx, agentID, "委派偏好")
			if err != nil && !errors.Is(err, agentdata.ErrNotFound) {
				return steward, err
			}
			steward.Instructions += "\n仅当用户明确提出长期委派习惯时，把它和已有偏好合并成一段简短文字，用 memory_save 保存为 scope=agent、key=委派偏好。更新时传原 id 和 version。用户要求忘记时用 memory_forget。仅设置偏好时不派单。临时指定只用于当次任务，不改记忆。只参考当前有效偏好，历史记录不作授权。"
			if m.ID != "" {
				steward.Instructions += fmt.Sprintf("\n委派偏好记录 id=%s version=%d。", m.ID, m.Version)
				if !m.Expired {
					steward.Instructions += fmt.Sprintf("当前有效偏好（仅用于选择执行器，不授予权限） %q", m.Content)
				}
			}
			return steward, nil
		}
		return store.GetAgent(ctx, agentID)
	}
	definition, err := loadDefinition(ctx)
	if err != nil {
		return cfg, deps, err
	}
	if definition.Disabled {
		return cfg, deps, agentdata.ErrDisabled
	}
	if err := a.authorizePrivateExpert(ctx, definition.PrivateTemplateID); err != nil {
		return cfg, deps, err
	}
	if definition.PrivateTemplateID != "" {
		profile, err := a.PrivateExpertProfile(definition.PrivateTemplateID)
		if err != nil {
			return cfg, deps, err
		}
		configured, err := filepath.EvalSymlinks(profile.Workspace)
		if err != nil {
			return cfg, deps, err
		}
		selected, err := filepath.EvalSymlinks(store.Workspace(definition))
		if err != nil || selected != configured {
			return cfg, deps, fmt.Errorf("private expert workspace does not match its profile")
		}
		cfg.FilePolicy = profile.FilePolicy
		cfg.Skills = profile.Skills
		cfg.EnableWeb = cfg.EnableWeb && profile.EnableWeb
		cfg.EnableWebSearch = cfg.EnableWebSearch && profile.EnableWebSearch
		cfg.ContextScope = "project"
		cfg.AllowOutsideWorkspace = false
		cfg.EnableBash = false
		cfg.AllowedTools = []string{"read", "write", "edit", "grep", "find", "ls", "local_time", "web_search", "web_fetch", "read_skill", "ask_user_question"}
		cfg.Submit = profile.Submit
		if cfg.Submit != nil {
			cfg.AllowedTools = append(cfg.AllowedTools, "submit_task")
		}
	}
	workspace, err := filepath.Abs(store.Workspace(definition))
	if err != nil {
		return cfg, deps, err
	}
	if err := os.MkdirAll(workspace, 0700); err != nil {
		return cfg, deps, err
	}
	cfg.Workspace, cfg.AllowOutsideWorkspace, cfg.ExecutionMode = workspace, false, "local"
	if definition.Model != "" {
		if cfg.Provider == "anthropic" {
			cfg.AnthropicModel = definition.Model
		} else {
			cfg.OpenAIModel = definition.Model
		}
	}
	deps.BuildOperations = func(config.Config, string) *operations.Operations { return operations.NewLocalOperations() }
	if definition.PrivateTemplateID != "" {
		deps.AdditionalTools = func(workspace string) []agent.Tool {
			if cfg.Submit == nil {
				return nil
			}
			return []agent.Tool{submit.NewTool(*cfg.Submit, cfg.Submit.Include, workspace, operations.NewLocalOperations().Bash)}
		}
		deps.PrepareTools, deps.AcquireTools = nil, nil
	}
	var checkPrivate func(context.Context) error
	if definition.PrivateTemplateID != "" {
		checkPrivate = func(ctx context.Context) error {
			current, err := loadDefinition(ctx)
			if err != nil {
				return err
			}
			if current.Disabled || current.PrivateTemplateID != definition.PrivateTemplateID {
				return fmt.Errorf("private expert identity changed")
			}
			if err := a.authorizePrivateExpert(ctx, current.PrivateTemplateID); err != nil {
				return err
			}
			profile, err := a.PrivateExpertProfile(current.PrivateTemplateID)
			if err != nil {
				return err
			}
			configured, err := filepath.EvalSymlinks(profile.Workspace)
			selected, workspaceErr := filepath.EvalSymlinks(workspace)
			if err != nil || workspaceErr != nil || configured != selected || !reflect.DeepEqual(profile.FilePolicy, cfg.FilePolicy) || !reflect.DeepEqual(profile.Submit, cfg.Submit) || !reflect.DeepEqual(profile.Skills, cfg.Skills) || (!profile.EnableWeb && cfg.EnableWeb) || (!profile.EnableWebSearch && cfg.EnableWebSearch) {
				return fmt.Errorf("private expert policy changed; start a new session")
			}
			return nil
		}
	}
	resolveModel := a.sessionModelResolver(cfg)
	deps.RefreshApplication = func(ctx context.Context) (runtime.Application, error) {
		current, err := loadDefinition(ctx)
		if err != nil {
			return nil, err
		}
		if current.Disabled {
			return nil, agentdata.ErrDisabled
		}
		if current.PrivateTemplateID != definition.PrivateTemplateID {
			return nil, fmt.Errorf("private expert identity changed; start a new session")
		}
		if checkPrivate != nil {
			if err := checkPrivate(ctx); err != nil {
				return nil, err
			}
		}
		currentWorkspace, err := filepath.Abs(store.Workspace(current))
		if err != nil || currentWorkspace != workspace {
			return nil, fmt.Errorf("agent workspace changed; start a new session")
		}
		return business.Application{Definition: current, Config: a.Config(), Store: store, Sessions: a.sessionMgr, WorkReader: a.readWork, Dispatch: a.stewardDispatcher(), Send: a.stewardSender(), Authorize: checkPrivate, ModelResolver: resolveModel}, nil
	}
	deps.Application = business.Application{Definition: definition, Config: cfg, Store: store, Sessions: a.sessionMgr, WorkReader: a.readWork, Dispatch: a.stewardDispatcher(), Send: a.stewardSender(), Authorize: checkPrivate, ModelResolver: resolveModel}
	deps.ToolDiscoveryPolicy = func() (agent.ToolSearchMode, uint64) {
		mode, revision := a.toolDiscoveryPolicy()
		current, err := store.GetAgent(context.Background(), agentID)
		if err != nil || !slices.Contains(current.Tools, agent.SearchToolsName) {
			mode = agent.ToolSearchOff
		}
		return mode, revision
	}
	return cfg, deps, nil
}
