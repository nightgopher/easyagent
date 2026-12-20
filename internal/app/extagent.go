package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nightgopher/easyagent/internal/extagent"
	"github.com/nightgopher/easyagent/sdk/agent"
)

// ExternalAgents returns the manager for local external CLI coding agents
// (Claude Code, Codex, Antigravity, OpenCode).
func (a *App) ExternalAgents() *extagent.Manager {
	if a.extAgents == nil {
		a.extAgents = extagent.NewManager(a.Config().DataDir)
	}
	return a.extAgents
}

type externalAgentTool struct {
	app       *App
	parent    string
	workspace string
}

func (t *externalAgentTool) Name() string { return "delegate_external_agent" }

func (t *externalAgentTool) Description() string {
	return "Delegate a coding or analysis task to a locally installed external CLI agent (claude, codex, agy, or opencode) using its own account and quota. Multi-turn context is automatically preserved per conversation (and optional thread name) via the CLI's native session resume."
}

func (t *externalAgentTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"agent": map[string]any{
				"type":        "string",
				"enum":        []string{"claude", "codex", "agy", "opencode"},
				"description": "Target external CLI agent ID.",
			},
			"prompt": map[string]any{
				"type":        "string",
				"description": "Task instructions or follow-up message to send to the external agent.",
			},
			"thread": map[string]any{
				"type":        "string",
				"description": "Optional sub-thread name to isolate separate multi-turn contexts within the same EasyAgent conversation.",
			},
			"context_summary": map[string]any{
				"type":        "string",
				"description": "Optional brief context handoff included only on the first turn of a new external agent session.",
			},
			"reset": map[string]any{
				"type":        "boolean",
				"description": "If true, start a brand new external agent session instead of resuming the existing one.",
			},
		},
		"required":             []string{"agent", "prompt"},
		"additionalProperties": false,
	}
}

func (t *externalAgentTool) Validate(params json.RawMessage) (json.RawMessage, error) {
	var p struct {
		Agent  string `json:"agent"`
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, err
	}
	if _, ok := t.app.ExternalAgents().Spec(p.Agent); !ok {
		return nil, fmt.Errorf("unsupported external agent %q", p.Agent)
	}
	if strings.TrimSpace(p.Prompt) == "" {
		return nil, errors.New("prompt is required")
	}
	return params, nil
}

func (t *externalAgentTool) Execute(ctx context.Context, params json.RawMessage, onUpdate func(agent.PartialResult)) (agent.ToolResult, error) {
	var p struct {
		Agent          string `json:"agent"`
		Prompt         string `json:"prompt"`
		Thread         string `json:"thread"`
		ContextSummary string `json:"context_summary"`
		Reset          bool   `json:"reset"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return agent.ToolResult{}, err
	}
	if onUpdate != nil {
		onUpdate(agent.PartialResult{Content: fmt.Sprintf("正在调用外部 Agent (%s)…", p.Agent)})
	}
	sessionKey := t.parent
	if strings.TrimSpace(p.Thread) != "" {
		sessionKey = sessionKey + "/" + strings.TrimSpace(p.Thread)
	}
	workspace := t.workspace
	if workspace == "" && t.parent != "" {
		if sess, ok := t.app.sessionStore.Get(t.parent); ok {
			workspace = sess.Workspace()
		}
	}
	res, err := t.app.ExternalAgents().Run(ctx, extagent.RunRequest{
		AgentID:        p.Agent,
		Prompt:         p.Prompt,
		Workspace:      workspace,
		SessionKey:     sessionKey,
		ContextSummary: p.ContextSummary,
		Reset:          p.Reset,
	})
	if err != nil {
		return agent.ToolResult{Content: err.Error(), IsError: true}, nil
	}
	payload, _ := json.Marshal(map[string]any{
		"agent":             res.AgentID,
		"native_session_id": res.NativeSessionID,
		"resumed":           res.Resumed,
		"output":            res.Output,
		"duration_ms":       res.DurationMS,
	})
	return agent.ToolResult{
		Content: string(payload),
		Details: map[string]string{
			"external_agent":    res.AgentID,
			"native_session_id": res.NativeSessionID,
		},
	}, nil
}
