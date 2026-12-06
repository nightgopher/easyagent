package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nightgopher/easyagent/internal/dynamicflow"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/runtime"
)

type actorConfig struct {
	Workspace, Provider, Model        string
	Persona                           dynamicflow.Persona
	RequireConfirmation               bool
	AllowedTools                      []string
	EnableBash, AllowOutsideWorkspace bool
}

func (r actorConfig) apply(cfg *config.Config) {
	cfg.Workspace = r.Workspace
	cfg.Provider = r.Provider
	switch r.Provider {
	case "openai", "openai-responses", "deepv":
		cfg.OpenAIModel = r.Model
	case "codex":
		cfg.CodexModel = r.Model
	default:
		cfg.AnthropicModel = r.Model
	}
	// Both the captured allow-list and current deployment deny-list apply.
	allowed := append([]string{}, r.AllowedTools...)
	if len(cfg.AllowedTools) > 0 {
		allowed = nil
		for _, original := range r.AllowedTools {
			for _, current := range cfg.AllowedTools {
				if original == current {
					allowed = append(allowed, original)
					break
				}
			}
		}
	}
	if len(allowed) == 0 {
		allowed = []string{"__workflow_no_tools__"}
	}
	cfg.AllowedTools = allowed
	cfg.EnableBash = cfg.EnableBash && r.EnableBash
	cfg.AllowOutsideWorkspace = cfg.AllowOutsideWorkspace && r.AllowOutsideWorkspace
}

func validActorID(id string) bool {
	return filepath.IsLocal(id) && id != "." && !strings.ContainsAny(id, `/\`)
}
func (a *App) saveActorConfig(id string, cfg actorConfig) error {
	if !validActorID(id) {
		return fmt.Errorf("invalid workflow actor session id")
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(a.sessionMgr.SessionPath(id)), "workflow-actor.json")
	f, err := os.OpenFile(path+".tmp", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600) // #nosec G304 -- id is validated and path is under the configured session directory.
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(path+".tmp", path)
}
func (a *App) readActorConfig(id string) (actorConfig, error) {
	var cfg actorConfig
	if !validActorID(id) {
		return cfg, fmt.Errorf("invalid workflow actor session id")
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(a.sessionMgr.SessionPath(id)), "workflow-actor.json"))
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal(data, &cfg)
	return cfg, err
}
func (a *App) loadWorkflowActor(ctx context.Context, id string) (*runtime.AgentSession, error) {
	record, err := a.readActorConfig(id)
	if err != nil {
		return nil, err
	}
	cfg := a.Config()
	record.apply(&cfg)
	cfg.PromptTemplate += "\n\nWorkflow actor: " + record.Persona.Name + "\n" + record.Persona.System
	deps := a.deps()
	deps.Application = a.ResolveApplication("")
	sess, err := a.sessionStore.Load(ctx, id, runtime.AgentSessionOptions{Config: cfg, SkillDirs: a.skillDirs}, deps)
	if err == nil && record.RequireConfirmation && sess.ConfirmationCallback() == nil {
		sess.SetConfirmFunc(func(context.Context, agent.ConfirmationRequest) agent.ConfirmDecision {
			return agent.ConfirmDecision{Approved: false, Reason: "请回到原工作流会话确认操作"}
		})
	}
	return sess, err
}
