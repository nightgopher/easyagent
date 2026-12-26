package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/stewardtools"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/runtime"
	"github.com/nightgopher/easyagent/sdk/sessionmgr"
)

// createSessionRecord creates a session with a resolved application/agent
// identity, mirroring the POST /sessions flow without HTTP concerns. Used by
// both the steward session endpoint and the steward dispatch tool.
func (s *Server) createSessionRecord(ctx context.Context, application, agentID, cwd, model string) (string, error) {
	cfg := s.app.Config()
	if cwd != "" {
		cfg.Workspace = cwd
	}
	if model != "" {
		switch cfg.Provider {
		case "openai", "openai-responses", "deepv":
			cfg.OpenAIModel = model
		case "anthropic":
			cfg.AnthropicModel = model
		case "codex":
			cfg.CodexModel = model
		}
	}
	cfg, deps, err := s.app.SessionSetup(ctx, application, agentID, cfg)
	if err != nil {
		return "", err
	}
	if agentID != "" && cwd != "" && cwd != cfg.Workspace {
		return "", fmt.Errorf("use the agent workspace or edit its configuration first")
	}
	// An explicit session model overrides the agent default.
	if model != "" {
		if cfg.Provider == "anthropic" {
			cfg.AnthropicModel = model
		} else {
			cfg.OpenAIModel = model
		}
	}
	opts := runtime.AgentSessionOptions{Config: cfg}
	sess, err := s.app.SessionStore().Create(ctx, opts, deps)
	if err != nil {
		return "", err
	}
	if agentID != "" {
		err = s.app.SessionManager().SaveAgentMeta(sess.SessionID(), sess.Workspace(), agentID)
	} else {
		err = s.app.SessionManager().SaveMeta(sess.SessionID(), sess.Workspace(), application)
	}
	if err != nil {
		_ = s.app.SessionStore().Delete(sess.SessionID())
		return "", fmt.Errorf("cannot save session metadata")
	}
	return sess.SessionID(), nil
}

// dispatchStewardSession implements stewardtools.Dispatcher: spawn an
// independent task session (coding by default, or a configured business
// agent) and optionally deliver its first prompt through the session queue,
// where it starts a run as soon as the session is free.
func (s *Server) dispatchStewardSession(ctx context.Context, req stewardtools.DispatchRequest) (string, bool, error) {
	run, _ := ctx.Value(runContextKey{}).(*sessionRun)
	external := req.ExternalAgent
	if run != nil {
		if run.policy.Mode == "direct" {
			return "", false, fmt.Errorf("管家已设置为直接处理，禁止委派")
		}
		if run.policy.Single {
			s.runs.mu.Lock()
			sent := len(run.delegated) > 0
			s.runs.mu.Unlock()
			if sent {
				return "", false, fmt.Errorf("已关闭并行委派，本轮只能派发一个任务")
			}
		}
	}
	if external != "" {
		if run == nil || run.SessionID == "" || run.SessionID != req.ParentSessionID || req.Model != "" || req.AgentID != "" || (req.Application != "" && req.Application != "coding") || strings.TrimSpace(req.Prompt) == "" || strings.HasPrefix(strings.TrimSpace(req.Prompt), "/") {
			return "", false, fmt.Errorf("仅可向外部 Agent 委派普通任务")
		}
		spec, ok := s.app.ExternalAgents().Spec(external)
		if !ok {
			return "", false, fmt.Errorf("未知的外部 Agent")
		}
		external = spec.ID
		if err := s.approveStewardExternal(ctx, run, stewardtools.ToolName, external, req.Prompt, req.Cwd); err != nil {
			return "", false, err
		}
		req.Title = "[" + spec.Name + "] " + req.Title
	}
	application := req.Application
	if application == "" {
		application = "coding"
	}
	if req.AgentID != "" {
		if req.AgentID == agentdata.StewardID {
			return "", false, fmt.Errorf("the steward cannot spawn another steward session")
		}
		application = "business"
	}
	sessionID, err := s.createSessionRecord(ctx, application, req.AgentID, req.Cwd, req.Model)
	if err != nil {
		return "", false, err
	}
	if req.ParentSessionID != "" {
		if err := s.app.SessionManager().SaveParentSession(sessionID, req.ParentSessionID); err != nil {
			_ = s.app.SessionStore().Delete(sessionID)
			return "", false, fmt.Errorf("cannot link task to steward session: %w", err)
		}
	}
	queued := false
	if prompt := strings.TrimSpace(req.Prompt); prompt != "" {
		buf := make([]byte, 8)
		_, _ = rand.Read(buf)
		mutation := queueMutation{Inputs: promptInputs{ExternalAgent: external}, Action: "add", ID: "steward-" + hex.EncodeToString(buf), Prompt: prompt}
		if _, qErr := s.changeQueue(sessionID, mutation); qErr == nil {
			queued = true
			if req.ParentSessionID != "" {
				s.runs.mu.Lock()
				if parent := s.runs.sessions[req.ParentSessionID]; parent != nil && parent.run != nil && runActive(parent.run) {
					parent.run.delegated = append(parent.run.delegated, delegatedTask{sessionID, queueRequestID(sessionID, mutation.ID), req.Title})
				}
				s.runs.mu.Unlock()
			}
		}
	}
	if req.Title != "" {
		_ = s.app.SessionManager().UpdatePreferences(sessionID, sessionmgr.PreferencePatch{Title: &req.Title})
	}
	// Automatically enroll steward-spawned task sessions in /work so live
	// run_state and attention items (approvals, failures, questions) surface
	// immediately in the steward attention feed and host_work_search.
	if store := s.app.Agents(); store != nil {
		workTitle := strings.TrimSpace(req.Title)
		if workTitle == "" {
			if p := strings.TrimSpace(req.Prompt); p != "" {
				runes := []rune(strings.ReplaceAll(p, "\n", " "))
				if len(runes) > 48 {
					workTitle = string(runes[:48]) + "…"
				} else {
					workTitle = string(runes)
				}
			} else {
				workTitle = "管家派发任务"
			}
		}
		workspace := req.Cwd
		if ws, _ := s.app.SessionManager().Metadata(sessionID); ws != "" {
			workspace = ws
		}
		_, _ = store.TrackWork(ctx, agentdata.WorkItem{
			SessionID:   sessionID,
			AgentID:     req.AgentID,
			Application: application,
			Workspace:   workspace,
			WorkUpdate:  agentdata.WorkUpdate{Title: workTitle},
		})
	}
	return sessionID, queued, nil
}

// sendStewardSession implements stewardtools.Sender: enqueue a follow-up prompt
// into an existing non-archived, non-steward task session on this host.
func (s *Server) sendStewardSession(ctx context.Context, sessionID, prompt string) (bool, error) {
	parent, _ := ctx.Value(runContextKey{}).(*sessionRun)
	if parent != nil && parent.policy.Mode == "direct" {
		return false, fmt.Errorf("管家已设置为直接处理，禁止追发")
	}
	sessionID = strings.TrimSpace(sessionID)
	prompt = strings.TrimSpace(prompt)
	if sessionID == "" || strings.ContainsAny(sessionID, `/\`) {
		return false, fmt.Errorf("invalid session_id")
	}
	if prompt == "" {
		return false, fmt.Errorf("prompt is required")
	}
	if !s.app.SessionManager().Exists(sessionID) {
		return false, fmt.Errorf("session not found: %s", sessionID)
	}
	if agentID, err := s.app.SessionManager().AgentID(sessionID); err == nil && agentID == agentdata.StewardID {
		return false, fmt.Errorf("the steward cannot send follow-up prompts to itself")
	}
	var parentID string
	if infos, err := s.app.SessionManager().List(ctx); err == nil {
		for _, info := range infos {
			if info.ID != sessionID {
				continue
			}
			parentID = info.ParentSessionID
			if info.Archived {
				return false, fmt.Errorf("cannot send follow-up prompt to archived session: %s", sessionID)
			}
		}
	}
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	mutation := queueMutation{Action: "add", ID: "steward-send-" + hex.EncodeToString(buf), Prompt: prompt}
	// Never inherit a manual desktop choice or route a follow-up to another provider.
	s.runs.mu.Lock()
	if state := s.runs.sessions[sessionID]; state != nil && state.run != nil {
		if external := state.run.Inputs.ExternalAgent; external != "" {
			if parent == nil || parentID == "" || parentID != parent.SessionID || !strings.HasPrefix(state.run.RequestID, "queue:") {
				s.runs.mu.Unlock()
				return false, fmt.Errorf("请在原外部 Agent 会话中手动继续")
			}
			mutation.Inputs.ExternalAgent = external
		}
	}
	s.runs.mu.Unlock()
	if id := mutation.Inputs.ExternalAgent; id != "" {
		workspace, _ := s.app.SessionManager().Metadata(sessionID)
		if err := s.approveStewardExternal(ctx, parent, stewardtools.SendToolName, id, prompt, workspace); err != nil {
			return false, err
		}
	}
	if _, err := s.changeQueue(sessionID, mutation); err != nil {
		return false, nil
	}
	return true, nil
}

// A remembered preference can recommend a provider, but does not authorize
// sending data to it. The user confirms the recipient, prompt and workspace.
func (s *Server) approveStewardExternal(ctx context.Context, run *sessionRun, tool, id, prompt, cwd string) error {
	if !run.allowExternal || s.app.Config().ContextScope == "project" || !s.app.ExternalAgents().Available(id) {
		return fmt.Errorf("本轮外部 Agent %s 不可用，请检查安装、启用状态和主机权限", id)
	}
	spec, _ := s.app.ExternalAgents().Spec(id)
	if cwd == "" {
		cwd = s.app.Config().Workspace
	}
	data, _ := json.Marshal(map[string]string{"任务": prompt, "工作目录": cwd})
	decision := s.confirmRunTool(ctx, agent.ConfirmationRequest{ToolName: tool, ToolCallID: newRunID("delegate_"), Args: data, Description: "将本次任务交给 " + spec.Name + "？", ForceConfirmation: true})
	if !decision.Approved {
		return fmt.Errorf("用户未批准委派给 %s，请勿改派", spec.Name)
	}
	return nil
}
