package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/nightgopher/easyagent/internal/extagent"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/runtime"
)

func (s *Server) listExternalAgents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"agents": s.app.ExternalAgents().List(r.Context()),
	})
}

func (s *Server) updateExternalAgent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if err := s.app.ExternalAgents().SetEnabled(id, body.Enabled); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status, err := s.app.ExternalAgents().Check(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, status)
}

func (s *Server) checkExternalAgent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	status, err := s.app.ExternalAgents().Check(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, status)
}

func (s *Server) runExternalAgent(w http.ResponseWriter, r *http.Request) {
	if s.app.Config().ContextScope == "project" {
		writeError(w, http.StatusForbidden, "受限项目主机不支持外部 Agent")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req extagent.RunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	req.AgentID = id
	res, err := s.app.ExternalAgents().Run(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, res)
}

func (s *Server) validateExternalPrompt(sessionID, requestID string, inputs promptInputs) error {
	// External processes do not implement the host's project file policy.
	if s.app.Config().ContextScope == "project" {
		return &runAdmissionError{"invalid_external_session", "受限项目主机不支持外部 Agent"}
	}
	if sessionID == "" || strings.TrimSpace(requestID) == "" || inputs.ContinueRunID != "" || inputs.Skill != "" || len(inputs.Attachments)+len(inputs.Files) > 0 {
		return &runAdmissionError{"invalid_external_prompt", "外部 Agent 需要独立会话、请求编号和纯文本消息"}
	}
	if _, ok := s.app.ExternalAgents().Spec(inputs.ExternalAgent); !ok {
		return &runAdmissionError{"invalid_external_agent", "未知的外部 Agent"}
	}
	manager := s.app.SessionManager()
	id, err := manager.AgentID(sessionID)
	if err != nil {
		return &runAdmissionError{"invalid_external_session", "无法确认会话所属，请重新打开会话"}
	}
	_, application := manager.Metadata(sessionID)
	if id != "" || (application != "" && application != "coding") {
		return &runAdmissionError{"invalid_external_session", "请在普通对话中使用外部 Agent"}
	}
	return nil
}

func (s *Server) startExternalTurn(ctx context.Context, sess *runtime.AgentSession, run *sessionRun, input ai.UserMessage) (<-chan agent.AgentStreamEvent, error) {
	req := extagent.RunRequest{
		AgentID: run.Inputs.ExternalAgent, Prompt: run.Prompt, Workspace: sess.Workspace(),
		ContextSummary: externalHandoff(run.baseline),
	}
	manager := s.app.ExternalAgents()
	spec, _ := manager.Spec(req.AgentID)
	return sess.PromptTextTurn(ctx, input, func(ctx context.Context, emit func(agent.AgentStreamEvent)) (string, error) {
		// PromptTextTurn has appended the user message. The first live entry
		// stays stable across turns and changes on a clear or compaction, even
		// when the user switches assistants before returning to this one.
		ids, err := sess.Session().BuildContextEntryIDs(ctx)
		if err != nil {
			return "", err
		}
		if len(ids) > 0 && ids[0] != "" {
			req.SessionKey = "direct/" + run.SessionID + "/" + ids[0]
		}
		req.Approve = func(a extagent.Approval) bool {
			data, err := json.Marshal(a.Details)
			if err != nil || len(data) > 16<<10 {
				return false
			}
			approval := agent.ConfirmationRequest{ToolName: "external_" + spec.ID, ToolCallID: newRunID("ext_"), Args: data, Description: a.Action, ForceConfirmation: true}
			return s.confirmRunTool(context.WithValue(ctx, runContextKey{}, run), approval).Approved
		}
		req.OnText = func(text string) { emit(agent.AgentStreamEvent{Type: agent.StreamEventTextDelta, TextDelta: text}) }
		req.OnStep = func(step extagent.Step) {
			event := agent.AgentStreamEvent{ToolCallID: "ext-" + step.ID, ToolName: spec.Name}
			if step.Done {
				event.Type = agent.StreamEventToolEnd
				event.IsError = step.Failed
				event.DurationMS = step.Duration.Milliseconds()
				event.ToolResult = "已完成"
				if step.Failed {
					event.ToolResult = "执行失败"
				}
			} else {
				event.Type = agent.StreamEventToolStart
				event.ToolArgs = map[string]string{"description": step.Description}
			}
			emit(event)
		}
		result, err := manager.Run(ctx, req)
		if err != nil {
			return "", err
		}
		if result.Output == "" {
			return "（外部 Agent 未返回文本输出）", nil
		}
		return result.Output, nil
	})
}

// Preserve the desktop's bounded first-turn handoff. Resumes use the CLI's own history.
func externalHandoff(history []map[string]any) string {
	var lines []string
	for _, row := range history[max(0, len(history)-6):] {
		role, _ := row["role"].(string)
		body, _ := row["content"].(string)
		body = strings.TrimSpace(body)
		if (role != "user" && role != "assistant") || body == "" {
			continue
		}
		if r := []rune(body); len(r) > 400 {
			body = string(r[:400]) + "…"
		}
		lines = append(lines, role+": "+body)
	}
	return strings.Join(lines, "\n")
}
