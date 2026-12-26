package extagent

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestInteractiveApprovalIsScopedToOneCall(t *testing.T) {
	calls := 0
	req := RunRequest{Approve: func(a Approval) bool {
		calls++
		if _, ok := a.Details["content"]; ok {
			t.Fatal("raw contents in approval")
		}
		return calls == 1
	}}
	p := frame{"command": "build", "threadId": "a"}
	for i, want := range []string{"accept", "decline"} {
		reply := codexDecision(req, i, "item/commandExecution/requestApproval", p, "a", nil)
		if reply["id"] != i || fields(reply["result"])["decision"] != want {
			t.Fatal(reply)
		}
	}
	for _, method := range []string{"item/commandExecution/requestApproval", "item/fileChange/requestApproval", "item/permissions/requestApproval"} {
		reply := codexDecision(req, 4, method, p, "other", nil)
		if fields(reply["result"])["decision"] == "accept" {
			t.Fatal("cross-thread approval")
		}
	}
	p["additionalPermissions"] = frame{"network": true}
	codexDecision(req, 4, "item/commandExecution/requestApproval", p, "a", nil)
	if calls != 2 {
		t.Fatalf("unexpected approval calls %d", calls)
	}
}

func TestInteractiveClaudeProtocol(t *testing.T) {
	transcript := strings.Join([]string{
		`{"type":"system","session_id":"a"}`,
		`{"type":"control_request","request_id":"one","request":{"subtype":"can_use_tool","tool_name":"Write","input":{"file_path":"report.md","content":"private"},"permission_suggestions":[{"type":"allow"}]}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"private"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"first "}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"second"}}}`,
		`{"type":"result","result":"first second","is_error":false}`,
	}, "\n")
	for _, approve := range []bool{true, false} {
		var buf bytes.Buffer
		var text []string
		s := cliStream{onText: func(v string) { text = append(text, v) }}
		req := RunRequest{Approve: func(a Approval) bool {
			if a.Details["file_path"] != "report.md" || a.Details["content"] != nil {
				t.Fatal(a)
			}
			return approve
		}}
		if err := s.exchange(context.Background(), "claude", "go", "", req, strings.NewReader(transcript), &buf); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		var row frame
		if len(lines) != 2 || json.Unmarshal([]byte(lines[1]), &row) != nil {
			t.Fatal("control response missing")
		}
		r := fields(row["response"])
		decision := fields(r["response"])
		if r["request_id"] != "one" || decision["updatedPermissions"] != nil || s.denied == approve {
			t.Fatal("request identity or approval scope")
		}
		if approve {
			if decision["behavior"] != "allow" || len(text) != 2 || strings.Join(text, "") != "first second" {
				t.Fatal("incremental output missing")
			}
		} else if decision["behavior"] != "deny" || decision["updatedInput"] != nil || len(text) != 0 {
			t.Fatal("denied action appeared successful")
		}
	}
}
