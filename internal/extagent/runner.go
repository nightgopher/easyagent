package extagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// CLI diagnostics can echo a proxy URL even on successful requests.
var proxyUserinfo = regexp.MustCompile(`(?i)((?:https?|socks5h?)://)[^/\s?#]+@`)

func redactProxyUserinfo(s string) string {
	return proxyUserinfo.ReplaceAllString(s, "${1}[redacted]@")
}

// RunRequest invokes an external CLI coding agent, optionally resuming a native
// session bound to this agent, session key and workspace.
type RunRequest struct {
	Approve         func(Approval) bool `json:"-"`
	OnText          func(string)        `json:"-"`
	OnStep          func(Step)          `json:"-"`
	AgentID         string              `json:"agent_id"`
	Prompt          string              `json:"prompt"`
	Workspace       string              `json:"workspace,omitempty"`
	SessionKey      string              `json:"session_key,omitempty"`
	NativeSessionID string              `json:"native_session_id,omitempty"`
	ContextSummary  string              `json:"context_summary,omitempty"`
	Reset           bool                `json:"reset,omitempty"`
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
// resuming a matching prior session. An explicit native ID must match that binding.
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

	workspace, err := filepath.Abs(strings.TrimSpace(req.Workspace))
	if err != nil {
		return RunResult{}, fmt.Errorf("无法确定外部 Agent 工作区: %w", err)
	}
	if strings.TrimSpace(req.Workspace) != "" {
		// A relative -C would otherwise be applied twice, once by cmd.Dir.
		req.Workspace = workspace
	}
	if resolved, err := filepath.EvalSymlinks(workspace); err == nil {
		workspace = resolved
	}
	sessionKey := strings.TrimSpace(req.SessionKey)
	key := workspaceSessionKey(spec.ID, sessionKey, workspace)
	nativeID, err := m.resumeID(req, key, sessionKey)
	if err != nil {
		return RunResult{}, err
	}

	resumed := nativeID != ""
	effectivePrompt := prompt
	if !resumed && strings.TrimSpace(req.ContextSummary) != "" {
		effectivePrompt = "[Context Handoff]\n" + strings.TrimSpace(req.ContextSummary) + "\n\n[Task]\n" + prompt
	}

	args := buildCLIArgs(spec.ID, effectivePrompt, req.Workspace, nativeID)
	start := time.Now()
	var parsedOutput, returnedID string
	var stderr []byte
	var runErr error
	if spec.ID == "codex" || spec.ID == "claude" || spec.ID == "opencode" {
		stream := cliStream{onStep: req.OnStep, onText: req.OnText, openCode: spec.ID == "opencode"}
		if !stream.openCode && req.Approve != nil && m.execCmd == nil {
			runErr = stream.interactive(ctx, binPath, spec.ID, effectivePrompt, nativeID, req)
		} else {
			stderr, runErr = m.execute(ctx, binPath, args, strings.TrimSpace(req.Workspace), &stream)
			stream.flush()
		}
		returnedID = stream.sessionID
		if stream.denied {
			runErr = errors.New("有操作未获批准，任务未完整交付。请核对已执行的步骤和文件变更")
			stderr = nil
		} else if stream.failure != "" {
			runErr = errors.New(stream.failure)
			stderr = nil
		} else if runErr == nil && stream.openCode {
			parsedOutput = strings.Join(stream.answers, "")
		} else if runErr == nil {
			parsedOutput = strings.Join(stream.answers, "\n")
		}
	} else {
		var stdout bytes.Buffer
		stderr, runErr = m.execute(ctx, binPath, args, strings.TrimSpace(req.Workspace), &stdout)
		parsedOutput, returnedID = parseAntigravityOutput(stdout.Bytes())
	}
	durationMS := time.Since(start).Milliseconds()
	if returnedID == "" {
		returnedID = nativeID
	}

	res := RunResult{
		AgentID:         spec.ID,
		NativeSessionID: returnedID,
		Resumed:         resumed,
		Output:          strings.TrimSpace(parsedOutput),
		Stderr:          redactProxyUserinfo(strings.TrimSpace(string(stderr))),
		DurationMS:      durationMS,
	}

	if runErr != nil {
		res.Output = redactProxyUserinfo(res.Output)
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		detail := res.Stderr
		if detail == "" {
			detail = res.Output
		}
		if detail == "" {
			detail = redactProxyUserinfo(runErr.Error())
		}
		// Diagnostics also travel in snapshots and persisted run receipts.
		if r := []rune(detail); len(r) > 2048 {
			detail = string(r[:2048]) + "…"
		}
		return res, fmt.Errorf("%s 执行失败: %s", spec.Name, detail)
	}

	if sessionKey != "" && returnedID != "" {
		m.mu.Lock()
		turns := m.sessions[key].Turns + 1
		m.sessions[key] = SessionRecord{
			AgentID:         spec.ID,
			SessionKey:      sessionKey,
			Workspace:       workspace,
			NativeSessionID: returnedID,
			Turns:           turns,
			UpdatedAt:       time.Now().UTC(),
		}
		_ = m.saveSessionsLocked()
		m.mu.Unlock()
	}

	return res, nil
}

func workspaceSessionKey(agentID, sessionKey, workspace string) string {
	return compositeSessionKey(agentID, sessionKey) + "\x00" + workspace
}

func (m *Manager) resumeID(req RunRequest, key, sessionKey string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, found := m.sessions[key]
	if req.Reset {
		if found {
			delete(m.sessions, key)
			return "", m.saveSessionsLocked()
		}
		return "", nil
	}
	if id := strings.TrimSpace(req.NativeSessionID); id != "" {
		if !found || rec.NativeSessionID != id {
			return "", errors.New("外部会话与当前工作区或会话不匹配，请新建会话")
		}
		return id, nil
	}
	// Older desktops reuse desktop-1, desktop-2, ... after every launch.
	// Their follow-up turns carry an explicit native ID.
	if suffix, ok := strings.CutPrefix(sessionKey, "desktop-"); ok {
		if _, err := strconv.ParseUint(suffix, 10, 64); err == nil {
			return "", nil
		}
	}
	return rec.NativeSessionID, nil
}

func buildCLIArgs(agentID, prompt, workspace, nativeSessionID string) []string {
	switch agentID {
	case "claude":
		args := []string{"-p", "--output-format", "stream-json", "--verbose"}
		if nativeSessionID != "" {
			args = append(args, "--resume", nativeSessionID)
		}
		return append(args, prompt)
	case "codex":
		if nativeSessionID != "" {
			return []string{"exec", "resume", nativeSessionID, "--json", "--skip-git-repo-check", prompt}
		}
		args := []string{"exec", "--json", "--skip-git-repo-check"}
		if strings.TrimSpace(workspace) != "" {
			args = append(args, "-C", strings.TrimSpace(workspace))
		}
		return append(args, prompt)
	case "agy":
		args := []string{"--output-format", "json"}
		if nativeSessionID != "" {
			args = append(args, "--conversation", nativeSessionID)
		}
		// agy consumes the value of --print, even if it looks like a flag.
		return append(args, "--print="+prompt)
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

func parseAntigravityOutput(raw []byte) (output string, sessionID string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", ""
	}
	// agy emits single JSON objects or NDJSON lines.
	if text, sid, ok := parseSingleJSON(trimmed); ok {
		return text, sid
	}
	return parseGenericJSONL(trimmed)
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
