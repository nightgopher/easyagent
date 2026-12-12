package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/stewardtools"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/runtime"
	"github.com/nightgopher/easyagent/sdk/sessionmgr"
	"github.com/nightgopher/easyagent/sdk/slashcmd"
)

// ─── GET /sessions ────────────────────────────────────────────────────────────

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	mgr := s.app.SessionManager()
	sessions, err := mgr.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	visible := s.sessionVisibility(r.Context())
	filtered := make([]sessionmgr.SessionInfo, 0, len(sessions))
	for _, info := range sessions {
		if visible(info.AgentID) {
			filtered = append(filtered, info)
		}
	}
	sessions = filtered

	// Live run state lets clients mark sessions that are working or waiting for
	// approval without opening each one. Fields are omitted for idle sessions.
	type listedSession struct {
		sessionmgr.SessionInfo
		TaskRunID            string `json:"task_run_id,omitempty"`
		TaskState            string `json:"task_state,omitempty"`
		RunState             string `json:"run_state,omitempty"`
		PendingConfirmations int    `json:"pending_confirmations,omitempty"`
	}
	listed := make([]listedSession, len(sessions))
	s.runs.mu.Lock()
	for i, info := range sessions {
		listed[i] = listedSession{SessionInfo: info}
		state := s.runs.sessions[info.ID]
		if state == nil || state.run == nil {
			continue
		}
		if info.ParentSessionID != "" {
			listed[i].TaskRunID, listed[i].TaskState = state.run.ID, state.run.State
		}
		if runActive(state.run) {
			listed[i].RunState = state.run.State
			listed[i].PendingConfirmations = len(state.run.pending)
		}
	}
	s.runs.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(listed)
}

// ─── POST /sessions ───────────────────────────────────────────────────────────

// CreateSessionRequest is the request body for creating a session.
type CreateSessionRequest struct {
	ParentSessionID string `json:"parent_session_id,omitempty"`
	Channel         string `json:"channel,omitempty"`
	AgentID         string `json:"agent_id,omitempty"`
	TeamID          string `json:"team_id,omitempty"`
	Cwd             string `json:"cwd,omitempty"`
	Model           string `json:"model,omitempty"`
	Application     string `json:"application,omitempty"` // e.g. "coding", "kb"
	ThinkingMode    string `json:"thinking_mode,omitempty"`
	ThinkingEffort  string `json:"thinking_effort,omitempty"`
	ThinkingBudget  int    `json:"thinking_budget,omitempty"`
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var req CreateSessionRequest
	// Allow an empty body, but never fall back to Coding on malformed identity input.
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
	if err := decoder.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, 400, "invalid session request")
		return
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		writeError(w, 400, "expected one session request")
		return
	}
	cfg := s.app.Config()
	if cfg.ContextScope == "project" {
		if req.AgentID != "" || req.TeamID != "" || req.ParentSessionID != "" || (req.Application != "" && req.Application != "coding") {
			writeError(w, http.StatusForbidden, "project-scoped sessions cannot select another identity or application")
			return
		}
		root, err := s.projectWorkspace(cfg.Workspace)
		if err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if req.Cwd != "" {
			if _, err := s.projectWorkspace(req.Cwd); err != nil {
				writeError(w, http.StatusForbidden, "project-scoped sessions must use the configured workspace")
				return
			}
		}
		cfg.Workspace = root
	}
	// The steward owns exactly one managed session; clients must resolve it
	// through POST /agents/steward/session instead of spawning copies.
	if req.AgentID == agentdata.StewardID {
		writeError(w, http.StatusConflict, "steward session is managed; use POST /agents/steward/session")
		return
	}
	if req.ParentSessionID != "" {
		parent := req.ParentSessionID
		if req.AgentID == "" || filepath.Base(parent) != parent || parent == "." || parent == ".." || strings.ContainsAny(parent, "/\\") || !s.app.SessionManager().Exists(parent) {
			writeError(w, http.StatusBadRequest, "invalid parent session")
			return
		}
	}

	if req.Channel != "" && req.Channel != "feishu" {
		writeError(w, http.StatusBadRequest, "unknown session channel")
		return
	}
	cfg.DefaultAccessMode = channelAccessMode(cfg, req.Channel)

	// Apply cwd override if provided
	if req.Cwd != "" && cfg.ContextScope != "project" {
		cfg.Workspace = req.Cwd
	}

	// Apply model override if provided
	if req.Model != "" {
		switch cfg.Provider {
		case "openai", "openai-responses", "deepv":
			cfg.OpenAIModel = req.Model
		case "anthropic":
			cfg.AnthropicModel = req.Model
		case "codex":
			cfg.CodexModel = req.Model
		}
	}

	if req.TeamID != "" {
		s.createTeamSession(w, r, req, cfg)
		return
	}

	cfg, deps, err := s.app.SessionSetup(r.Context(), req.Application, req.AgentID, cfg)
	if err != nil {
		agentDataError(w, err)
		return
	}
	if req.AgentID != "" && req.Cwd != "" && req.Cwd != cfg.Workspace {
		writeError(w, 400, "use the agent workspace or edit its configuration first")
		return
	}
	// An explicit session model overrides the agent default.
	if req.Model != "" {
		if cfg.Provider == "anthropic" {
			cfg.AnthropicModel = req.Model
		} else {
			cfg.OpenAIModel = req.Model
		}
	}
	opts := runtime.AgentSessionOptions{
		Config: cfg,
	}
	if req.ThinkingMode != "" || req.ThinkingEffort != "" || req.ThinkingBudget != 0 {
		opts.Thinking = &ai.ThinkingOverride{Mode: req.ThinkingMode, BudgetTokens: req.ThinkingBudget, Effort: req.ThinkingEffort}
	}
	sess, err := s.app.SessionStore().Create(r.Context(), opts, deps)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Persist the resolved workspace, including sessions using the server default.
	if req.AgentID != "" {
		err = s.app.SessionManager().SaveAgentMeta(sess.SessionID(), sess.Workspace(), req.AgentID)
	} else {
		err = s.app.SessionManager().SaveMeta(sess.SessionID(), sess.Workspace(), req.Application)
	}
	if err != nil {
		_ = s.app.SessionStore().Delete(sess.SessionID())
		writeError(w, http.StatusInternalServerError, "cannot save session metadata")
		return
	}
	if req.ParentSessionID != "" {
		if err := s.app.SessionManager().SaveParentSession(sess.SessionID(), req.ParentSessionID); err != nil {
			_ = s.app.SessionStore().Delete(sess.SessionID())
			writeError(w, http.StatusInternalServerError, "cannot save parent session")
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(SessionResponse{
		ID:        sess.SessionID(),
		CreatedAt: time.Now().Unix(),
	})
}

// createTeamSession starts a session where the team's leader agent coordinates
// its members. The team structure is frozen into the session metadata.
func (s *Server) createTeamSession(w http.ResponseWriter, r *http.Request, req CreateSessionRequest, cfg config.Config) {
	if req.AgentID != "" || (req.Application != "" && req.Application != "business") {
		writeError(w, 400, "team_id cannot be combined with agent_id or another application")
		return
	}
	cfg, deps, snapshot, err := s.app.TeamSessionSetup(r.Context(), req.TeamID, cfg)
	if err != nil {
		agentDataError(w, err)
		return
	}
	if req.Cwd != "" && req.Cwd != cfg.Workspace {
		writeError(w, 400, "use the team leader workspace or edit its configuration first")
		return
	}
	// An explicit session model overrides the leader default.
	if req.Model != "" {
		if cfg.Provider == "anthropic" {
			cfg.AnthropicModel = req.Model
		} else {
			cfg.OpenAIModel = req.Model
		}
	}
	sess, err := s.app.SessionStore().Create(r.Context(), runtime.AgentSessionOptions{Config: cfg}, deps)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.app.SessionManager().SaveTeamSession(sess.SessionID(), sess.Workspace(), snapshot.LeaderID, snapshot.ID, snapshot.Name, snapshot); err != nil {
		_ = s.app.SessionStore().Delete(sess.SessionID())
		writeError(w, http.StatusInternalServerError, "cannot save session metadata")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(SessionResponse{
		ID:        sess.SessionID(),
		CreatedAt: time.Now().Unix(),
	})
}

// ─── GET /sessions/{id}/messages ──────────────────────────────────────────────

func (s *Server) getSessionMessages(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")

	// Check if session exists in the session manager
	if !s.app.SessionManager().Exists(sessionID) {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	sess, err := s.app.LoadSession(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	messages, err := sess.Session().BuildDisplayContext(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(serializeSessionContext(sess, messages))
}

// ─── DELETE /sessions/{id} ────────────────────────────────────────────────────

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	if s.rejectActiveWorkflowActor(w, r.PathValue("id")) {
		return
	}
	sessionID := r.PathValue("id")
	s.runs.mu.Lock()
	defer s.runs.mu.Unlock()
	if state := s.runs.sessions[sessionID]; sessionBusy(state) {
		writeError(w, http.StatusConflict, "会话仍在执行任务，请先取消或等待完成")
		return
	}
	if sess, ok := s.app.SessionStore().Get(sessionID); ok && sess.IsBusy() {
		writeError(w, http.StatusConflict, "会话仍在执行另一入口的任务，请先取消或等待完成")
		return
	}
	// Close SQLite handles before deleting the directory; Windows cannot remove
	// an open database file. If removal fails, the session can be reopened.
	if _, ok := s.app.SessionStore().Get(sessionID); ok {
		if err := s.app.SessionStore().Delete(sessionID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	mgr := s.app.SessionManager()
	if err := mgr.Delete(sessionID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	delete(s.runs.sessions, sessionID)
	for requestID, run := range s.runs.requests {
		if run.SessionID == sessionID {
			delete(s.runs.requests, requestID)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
}

// ─── GET /sessions/{id}/info ──────────────────────────────────────────────────

func (s *Server) getSessionInfo(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")

	if !s.app.SessionManager().Exists(sessionID) {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	sess, err := s.app.LoadSession(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	provider, modelID := sess.ModelInfo()
	thinkingMode, thinkingEffort, thinkingBudget := sess.ThinkingInfo()
	agentID, _ := s.app.SessionManager().AgentID(sessionID)

	usage, err := sess.ContextUsage(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Get workspace from config
	workspace := sess.Config().Workspace
	// Clients expand "~/" in file links with this host's home, not their own machine's.
	home, _ := os.UserHomeDir()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"agent_id":                agentID,
		"home":                    home,
		"access_mode":             sess.AccessMode(),
		"context_usage":           usage,
		"id":                      sess.SessionID(),
		"provider":                provider,
		"model":                   modelID,
		"thinking_mode":           thinkingMode,
		"thinking_effort":         thinkingEffort,
		"thinking_budget":         thinkingBudget,
		"workspace":               workspace,
		"allow_outside_workspace": sess.Config().AllowOutsideWorkspace,
	})
}

// ─── POST /sessions/{id}/model ────────────────────────────────────────────────

// SwitchModelRequest is the request body for switching a session's model.
type SwitchModelRequest struct {
	Model    string `json:"model"`
	Provider string `json:"provider,omitempty"` // Optional: change provider along with model
}

func (s *Server) switchModel(w http.ResponseWriter, r *http.Request) {
	if s.rejectActiveWorkflowActor(w, r.PathValue("id")) {
		return
	}
	sessionID := r.PathValue("id")

	var req SwitchModelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Model == "" {
		writeError(w, http.StatusBadRequest, "model is required")
		return
	}

	sess, err := s.app.LoadSession(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	unlock := s.runs.lockModel(sessionID)
	defer unlock()
	if err := sess.SwitchModel(r.Context(), req.Model, req.Provider); err != nil {
		writeError(w, http.StatusInternalServerError, "switch model failed: "+err.Error())
		return
	}

	provider, modelID := sess.ModelInfo()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"provider": provider,
		"model":    modelID,
	})
}

// ─── POST /sessions/{id}/thinking ─────────────────────────────────────────────

// ThinkingRequest is the request body for switching a session's thinking
// override. Empty mode and effort clear the override (back to the global
// configuration); a mode without effort toggles thinking on/off, an effort
// without mode picks a reasoning level (Anthropic maps it to a budget).
type ThinkingRequest struct {
	Mode   string `json:"mode,omitempty"`
	Effort string `json:"effort,omitempty"`
	Budget int    `json:"budget,omitempty"`
}

func (s *Server) setThinking(w http.ResponseWriter, r *http.Request) {
	if s.rejectActiveWorkflowActor(w, r.PathValue("id")) {
		return
	}
	sessionID := r.PathValue("id")

	var req ThinkingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	sess, err := s.app.LoadSession(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	if err := sess.SetThinking(r.Context(), req.Mode, req.Effort, req.Budget); err != nil {
		if errors.Is(err, agent.ErrAgentBusy) {
			writeError(w, http.StatusConflict, "session is busy")
			return
		}
		writeError(w, http.StatusInternalServerError, "set thinking failed: "+err.Error())
		return
	}

	mode, effort, budget := sess.ThinkingInfo()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"mode":   mode,
		"effort": effort,
		"budget": budget,
	})
}

type SetDefaultModelRequest struct {
	Model    string `json:"model"`
	Provider string `json:"provider,omitempty"`
}

func (s *Server) setDefaultModel(w http.ResponseWriter, r *http.Request) {
	var req SetDefaultModelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Model == "" {
		writeError(w, http.StatusBadRequest, "model is required")
		return
	}

	if err := s.app.SetDefaultModel(req.Provider, req.Model); err != nil {
		writeError(w, http.StatusInternalServerError, "set default model failed: "+err.Error())
		return
	}

	cfg := s.app.Config()
	provider := cfg.Provider
	modelID := ""
	switch provider {
	case "openai", "openai-responses", "deepv":
		modelID = cfg.OpenAIModel
	case "anthropic":
		modelID = cfg.AnthropicModel
	case "codex":
		modelID = cfg.CodexModel
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"provider": provider,
		"model":    modelID,
		"current":  &ModelInfo{ID: modelID, Provider: provider, Name: modelID},
	})
}

// ─── POST /sessions/{id}/compact ──────────────────────────────────────────────

// CompactRequest is the request body for context compaction.
type CompactRequest struct {
	CustomInstructions string `json:"custom_instructions,omitempty"`
}

// CompactResponse is the response for context compaction.
type CompactResponse struct {
	Summary     string `json:"summary"`
	TrimmedFrom int    `json:"trimmed_from"`
	TrimmedTo   int    `json:"trimmed_to"`
}

func (s *Server) compactSession(w http.ResponseWriter, r *http.Request) {
	if s.rejectActiveWorkflowActor(w, r.PathValue("id")) {
		return
	}
	sessionID := r.PathValue("id")
	if s.rejectActiveRun(w, sessionID) {
		return
	}

	var req CompactRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid compaction request")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	sess, err := s.app.LoadSession(ctx, sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	summary, trimmedFrom, trimmedTo, err := sess.Compact(ctx, req.CustomInstructions)
	if err != nil {
		if errors.Is(err, agent.ErrAgentBusy) {
			writeError(w, http.StatusConflict, "会话仍在执行任务，请先取消或等待完成")
			return
		}
		writeError(w, http.StatusInternalServerError, "compact failed: "+err.Error())
		return
	}
	s.invalidateRunSnapshot(sessionID)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(CompactResponse{
		Summary:     summary,
		TrimmedFrom: trimmedFrom,
		TrimmedTo:   trimmedTo,
	})
}

// ─── POST /sessions/{id}/clear-context ────────────────────────────────────────

// clearSessionContext empties the live context in place: the session keeps
// its ID and stored transcript, and the next turn starts from a blank
// context. Unlike /compact no summary is generated and history is not kept.
func (s *Server) clearSessionContext(w http.ResponseWriter, r *http.Request) {
	if s.rejectActiveWorkflowActor(w, r.PathValue("id")) {
		return
	}
	sessionID := r.PathValue("id")
	if s.rejectActiveRun(w, sessionID) {
		return
	}

	sess, err := s.app.LoadSession(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	dropped, err := sess.ClearContext(r.Context())
	if err != nil {
		if errors.Is(err, agent.ErrAgentBusy) {
			writeError(w, http.StatusConflict, "会话仍在执行任务，请先取消或等待完成")
			return
		}
		writeError(w, http.StatusInternalServerError, "clear context failed: "+err.Error())
		return
	}
	s.invalidateRunSnapshot(sessionID)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"dropped": dropped})
}

// ─── POST /sessions/{id}/command ──────────────────────────────────────────────

// CommandRequest is the request body for executing a slash command.
type CommandRequest struct {
	Command string `json:"command"` // e.g. "/model claude-sonnet-4-6"
}

// CommandResponse is the response for slash command execution.
type CommandResponse struct {
	Output      string `json:"output"`
	ShouldQuery bool   `json:"should_query"`
	QueryPrompt string `json:"query_prompt,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	Skill       string `json:"skill,omitempty"`
}

func (s *Server) executeCommand(w http.ResponseWriter, r *http.Request) {
	if s.rejectActiveWorkflowActor(w, r.PathValue("id")) {
		return
	}
	sessionID := r.PathValue("id")
	if s.rejectActiveRun(w, sessionID) {
		return
	}

	var req CommandRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Command == "" {
		writeError(w, http.StatusBadRequest, "command is required")
		return
	}

	if s.slashCmds == nil {
		writeError(w, http.StatusNotImplemented, "slash commands not available in server mode")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	sess, err := s.app.LoadSession(ctx, sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	fields := strings.Fields(req.Command)
	if len(fields) > 0 && fields[0] == "/workflow" {
		agentID, err := s.app.SessionManager().AgentID(sessionID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read session identity")
			return
		}
		if agentID != "" && agentID != agentdata.StewardID {
			writeError(w, http.StatusBadRequest, "动态工作流请在编程会话或管家对话中使用")
			return
		}
		if agentID == agentdata.StewardID && len(fields) > 1 {
			task := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Command), "/workflow"))
			id, queued, err := s.dispatchStewardSession(ctx, stewardtools.DispatchRequest{ParentSessionID: sessionID, Application: "coding", Prompt: "/workflow " + task})
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if !queued {
				writeError(w, http.StatusInternalServerError, "已创建编程会话 "+id+"，但任务未能加入队列；请重试或在该会话中发送任务")
				return
			}
			jsonResponse(w, CommandResponse{Output: "已创建编程会话并提交工作流任务。", SessionID: id})
			return
		}
	}

	cmdCtx := slashcmd.Context{
		Ctx:     ctx,
		Session: sess,
		App:     s.app,
	}
	name, _ := slashcmd.ParseSlashCommand(req.Command)
	if name == "model" {
		unlock := s.runs.lockModel(sessionID)
		defer unlock()
	}
	if s.slashCmds.Command(name).Handler == nil {
		if err := sess.RefreshTools(ctx); err != nil {
			writeError(w, http.StatusConflict, "无法刷新技能："+err.Error())
			return
		}
		for _, selected := range sess.LoadedSkills() {
			if selected.Name == name {
				jsonResponse(w, CommandResponse{ShouldQuery: true, QueryPrompt: req.Command, Skill: name})
				return
			}
		}
	}

	result, err := s.slashCmds.Execute(cmdCtx, req.Command)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	resp := CommandResponse{
		Output: result.Output,
	}
	s.invalidateRunSnapshot(sessionID)
	if result.SessionSwitchTo != nil {
		resp.SessionID = result.SessionSwitchTo.SessionID()
	}
	if result.ShouldQuery {
		resp.ShouldQuery = true
		resp.QueryPrompt = result.QueryPrompt
		if resp.QueryPrompt == "" {
			resp.QueryPrompt = "Start working..."
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// setSessionPermissions does not resolve an already pending approval or change a busy run.
func (s *Server) setSessionPermissions(w http.ResponseWriter, r *http.Request) {
	if s.rejectActiveWorkflowActor(w, r.PathValue("id")) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Mode string `json:"mode"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || (req.Mode != "ask" && req.Mode != "full") {
		writeError(w, http.StatusBadRequest, "mode must be ask or full")
		return
	}
	s.runs.mu.Lock()
	defer s.runs.mu.Unlock()
	if state := s.runs.sessions[id]; sessionBusy(state) {
		writeError(w, http.StatusConflict, "请等待当前任务完成后切换权限")
		return
	}
	sess, err := s.app.LoadSession(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if err := sess.TrySetAccessMode(s.confirmRunTool, req.Mode == "ask"); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"access_mode": sess.AccessMode()})
}
