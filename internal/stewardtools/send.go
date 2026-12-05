package stewardtools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/nightgopher/easyagent/sdk/agent"
)

// SendToolName is the steward-only follow-up dispatch tool for sending a
// prompt into an existing task session's queue.
const SendToolName = "host_session_send"

// Sender enqueues a follow-up prompt into an existing non-steward task session
// and reports whether it was accepted into the queue.
type Sender func(ctx context.Context, sessionID, prompt string) (queued bool, err error)

type SendTool struct{ send Sender }

// SendTools returns the steward follow-up send tool, or nil when no sender is
// available (e.g. CLI/TUI runs without a server).
func SendTools(send Sender) []agent.Tool {
	if send == nil {
		return nil
	}
	return []agent.Tool{SendTool{send}}
}

func (t SendTool) Name() string                           { return SendToolName }
func (t SendTool) IsConcurrencySafe(json.RawMessage) bool { return false }

func (t SendTool) Description() string {
	return "Send a follow-up task message into an existing independent task session's queue on this host. Verify the target session_id via host_work_search or host_session_search first. Never target archived sessions or the steward itself."
}

func (t SendTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"session_id": map[string]any{"type": "string", "minLength": 1, "maxLength": 128, "description": "target task session id"},
			"prompt":     map[string]any{"type": "string", "minLength": 1, "maxLength": 65536, "description": "follow-up instruction or context to enqueue into the target session"},
		},
		"required":             []string{"session_id", "prompt"},
		"additionalProperties": false,
	}
}

type sendArguments struct {
	SessionID string `json:"session_id"`
	Prompt    string `json:"prompt"`
}

func (t SendTool) Validate(p json.RawMessage) (json.RawMessage, error) {
	var args sendArguments
	d := json.NewDecoder(strings.NewReader(string(p)))
	d.DisallowUnknownFields()
	if err := d.Decode(&args); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("expected one argument object")
	}
	if len(p) == 0 || strings.TrimSpace(string(p)) == "null" {
		return nil, fmt.Errorf("expected an argument object")
	}
	sid, ok := clean(args.SessionID, 128)
	if !ok || sid == "" || strings.ContainsAny(sid, `/\`) {
		return nil, fmt.Errorf("invalid session_id")
	}
	prompt, ok := clean(args.Prompt, 65536)
	if !ok || prompt == "" {
		return nil, fmt.Errorf("invalid prompt")
	}
	return p, nil
}

func (t SendTool) Execute(ctx context.Context, p json.RawMessage, _ func(agent.PartialResult)) (agent.ToolResult, error) {
	if _, err := t.Validate(p); err != nil {
		return agent.ToolResult{}, err
	}
	var args sendArguments
	if err := json.Unmarshal(p, &args); err != nil {
		return agent.ToolResult{}, err
	}
	sid := strings.TrimSpace(args.SessionID)
	prompt := strings.TrimSpace(args.Prompt)
	queued, err := t.send(ctx, sid, prompt)
	if err != nil {
		return agent.ToolResult{Content: err.Error(), IsError: true}, nil
	}
	link := fmt.Sprintf("easyagent://session/%s", sid)
	result := map[string]any{
		"session_id":   sid,
		"session_link": link,
		"queued":       queued,
	}
	content := fmt.Sprintf("已向任务会话 %s（%s）投递追发消息，会话将在空闲时继续执行。", sid, link)
	if !queued {
		content = fmt.Sprintf("未能向任务会话 %s（%s）投递追发消息（队列被暂停或已满）。", sid, link)
	}
	data, err := json.Marshal(result)
	if err != nil {
		data = []byte("{}")
	}
	return agent.ToolResult{Content: content, UserFacing: content, Details: json.RawMessage(data)}, nil
}
