package stewardtools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestHostSessionSendValidation(t *testing.T) {
	tool := SendTool{send: func(context.Context, string, string) (bool, error) { return true, nil }}
	invalid := []string{
		`null`,
		`{}`,
		`{"session_id":"","prompt":"hi"}`,
		`{"session_id":"../escape","prompt":"hi"}`,
		`{"session_id":"s1","prompt":"   "}`,
		`{"session_id":"s1","prompt":"hi","extra":1}`,
	}
	for _, raw := range invalid {
		if _, err := tool.Validate(json.RawMessage(raw)); err == nil {
			t.Fatalf("expected validation error for %s", raw)
		}
	}
	if _, err := tool.Validate(json.RawMessage(`{"session_id":"s1","prompt":"continue with tests"}`)); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

func TestHostSessionSendExecute(t *testing.T) {
	var gotSID, gotPrompt string
	tool := SendTool{send: func(_ context.Context, sid, prompt string) (bool, error) {
		gotSID, gotPrompt = sid, prompt
		return true, nil
	}}
	res, err := tool.Execute(context.Background(), json.RawMessage(`{"session_id":"task-42","prompt":"请补充单测"}`), nil)
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if res.IsError || gotSID != "task-42" || gotPrompt != "请补充单测" {
		t.Fatalf("unexpected execute outcome: res=%+v sid=%q prompt=%q", res, gotSID, gotPrompt)
	}
	if !strings.Contains(res.Content, "easyagent://session/task-42") {
		t.Fatalf("expected session link in content, got %q", res.Content)
	}

	failTool := SendTool{send: func(context.Context, string, string) (bool, error) {
		return false, errors.New("session archived")
	}}
	failRes, err := failTool.Execute(context.Background(), json.RawMessage(`{"session_id":"task-42","prompt":"hi"}`), nil)
	if err != nil || !failRes.IsError || !strings.Contains(failRes.Content, "session archived") {
		t.Fatalf("expected tool error result, got res=%+v err=%v", failRes, err)
	}
}
