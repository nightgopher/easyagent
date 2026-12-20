package extagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// RunRequest invokes an external CLI coding agent, optionally resuming a stored
// or explicit native session so multi-turn context is preserved.
type RunRequest struct {
	AgentID         string `json:"agent_id"`
	Prompt          string `json:"prompt"`
	Workspace       string `json:"workspace,omitempty"`
	SessionKey      string `json:"session_key,omitempty"`
	NativeSessionID string `json:"native_session_id,omitempty"`
	ContextSummary  string `json:"context_summary,omitempty"`
	Reset           bool   `json:"reset,omitempty"`
}

// RunResult holds the normalized output and native session ID returned by an external CLI.
type RunResult struct {
	AgentID         string `json:"agent_id"`
	NativeSessionID string `json:"native_session_id,omitempty"`
	Resumed         bool   `json:"resumed"`
	Output          string `json:"output"`
	Stderr          string `json:"stderr,omitempty"`
	DurationMS      int64  `json:"duration_ms"`
}

// Run executes a prompt against the requested external CLI agent, automatically
// resuming the prior native session when SessionKey (or NativeSessionID) matches.
func (m *Manager) Run(ctx context.Context, req RunRequest) (RunResult, error) {
	spec, ok := m.Spec(req.AgentID)
	if !ok {
		return RunResult{}, fmt.Errorf("unknown external agent %q", req.AgentID)
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return RunResult{}, errors.New("prompt is required")
	}

	binPath, err := m.lookPath(spec.Binary)
	if err != nil || binPath == "" {
		return RunResult{}, fmt.Errorf("%s (%s) 未安装，请先安装后再使用", spec.Name, spec.Binary)
	}
	if !m.IsEnabled(spec.ID, true) {
		return RunResult{}, fmt.Errorf("%s 当前已禁用，请先在「外部 Agent」设置中启用", spec.Name)
	}

	nativeID := strings.TrimSpace(req.NativeSessionID)
	sessionKey := strings.TrimSpace(req.SessionKey)
	if req.Reset && sessionKey != "" {
		_ = m.ResetSession(spec.ID, sessionKey)
		nativeID = ""
	}
	if nativeID == "" && sessionKey != "" {
		m.mu.Lock()
		if rec, exists := m.sessions[compositeSessionKey(spec.ID, sessionKey)]; exists {
			nativeID = rec.NativeSessionID
		}
		m.mu.Unlock()
	}

	resumed := nativeID != ""
	effectivePrompt := prompt
	if !resumed && strings.TrimSpace(req.ContextSummary) != "" {
		effectivePrompt = "[Context Handoff]\n" + strings.TrimSpace(req.ContextSummary) + "\n\n[Task]\n" + prompt
	}

	args := buildCLIArgs(spec.ID, effectivePrompt, req.Workspace, nativeID)
	start := time.Now()
	stdout, stderr, runErr := m.execCmd(ctx, binPath, args, strings.TrimSpace(req.Workspace))
	durationMS := time.Since(start).Milliseconds()

	parsedOutput, returnedID := parseCLIOutput(spec.ID, stdout)
	if returnedID == "" {
		returnedID = nativeID
	}

	res := RunResult{
		AgentID:         spec.ID,
		NativeSessionID: returnedID,
		Resumed:         resumed,
		Output:          strings.TrimSpace(parsedOutput),
		Stderr:          strings.TrimSpace(string(stderr)),
		DurationMS:      durationMS,
	}

	if runErr != nil {
		detail := res.Stderr
		if detail == "" {
			detail = res.Output
		}
		if detail == "" {
			detail = runErr.Error()
		}
		return res, fmt.Errorf("%s 执行失败: %s", spec.Name, detail)
	}

	if sessionKey != "" && returnedID != "" {
		m.mu.Lock()
		key := compositeSessionKey(spec.ID, sessionKey)
		turns := m.sessions[key].Turns + 1
		m.sessions[key] = SessionRecord{
			AgentID:         spec.ID,
			SessionKey:      sessionKey,
			Workspace:       strings.TrimSpace(req.Workspace),
			NativeSessionID: returnedID,
			Turns:           turns,
			UpdatedAt:       time.Now().UTC(),
		}
		_ = m.saveSessionsLocked()
		m.mu.Unlock()
	}

	return res, nil
}

func buildCLIArgs(agentID, prompt, workspace, nativeSessionID string) []string {
	switch agentID {
	case "claude":
		args := []string{"-p", "--output-format", "json"}
		if nativeSessionID != "" {
			args = append(args, "--resume", nativeSessionID)
		}
		return append(args, prompt)
	case "codex":
		if nativeSessionID != "" {
			return []string{"exec", "resume", nativeSessionID, "--json", prompt}
		}
		args := []string{"exec", "--json", "--skip-git-repo-check"}
		if strings.TrimSpace(workspace) != "" {
			args = append(args, "-C", strings.TrimSpace(workspace))
		}
		return append(args, prompt)
	case "agy":
		args := []string{"--print", "--output-format", "json"}
		if nativeSessionID != "" {
			args = append(args, "--resume", nativeSessionID)
		}
		return append(args, prompt)
	case "opencode":
		args := []string{"run", "--format", "json"}
		if nativeSessionID != "" {
			args = append(args, "--session", nativeSessionID)
		}
		return append(args, prompt)
	default:
		return []string{prompt}
	}
}

func parseCLIOutput(agentID string, raw []byte) (output string, sessionID string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", ""
	}
	switch agentID {
	case "codex":
		return parseCodexJSONL(trimmed)
	case "opencode":
		return parseGenericJSONL(trimmed)
	default:
		// claude & agy both emit single JSON objects or NDJSON lines.
		if text, sid, ok := parseSingleJSON(trimmed); ok {
			return text, sid
		}
		return parseGenericJSONL(trimmed)
	}
}

func parseSingleJSON(data []byte) (string, string, bool) {
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return "", "", false
	}
	sid := firstString(obj, "session_id", "conversation_id", "thread_id", "sessionId", "sessionID")
	text := firstString(obj, "result", "text", "output", "response", "content")
	if text == "" {
		if msg, ok := obj["message"].(map[string]any); ok {
			text = firstString(msg, "content", "text")
		}
	}
	if text == "" && sid == "" {
		return "", "", false
	}
	return text, sid, true
}

func parseCodexJSONL(data []byte) (string, string) {
	var sessionID string
	var messages []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var evt map[string]any
		if err := json.Unmarshal(line, &evt); err != nil {
			continue
		}
		if sid := firstString(evt, "thread_id", "session_id"); sid != "" {
			sessionID = sid
		}
		if item, ok := evt["item"].(map[string]any); ok {
			if itemType, _ := item["type"].(string); itemType == "agent_message" || itemType == "message" {
				if text := firstString(item, "text", "content"); text != "" {
					messages = append(messages, text)
				}
			}
		}
		if text := firstString(evt, "result", "response"); text != "" {
			messages = append(messages, text)
		}
	}
	if len(messages) > 0 {
		return strings.Join(messages, "\n"), sessionID
	}
	return string(data), sessionID
}

func parseGenericJSONL(data []byte) (string, string) {
	var sessionID string
	var parts []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(line, &obj); err != nil {
			continue
		}
		if sid := firstString(obj, "session_id", "conversation_id", "thread_id", "sessionID", "sessionId"); sid != "" {
			sessionID = sid
		}
		if text := firstString(obj, "result", "text", "delta", "content"); text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n"), sessionID
	}
	return string(data), sessionID
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
