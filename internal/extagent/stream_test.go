package extagent

import (
	"context"
	"strings"
	"testing"
)

func TestCodexResumeOutsideRepository(t *testing.T) {
	for _, id := range []string{"", "thread-1"} {
		args := buildCLIArgs("codex", "again", t.TempDir(), id)
		if !strings.Contains(strings.Join(args, " "), "--skip-git-repo-check") {
			t.Fatalf("missing workspace flag: %v", args)
		}
	}
}

func TestExternalStructuredFailureCannotBecomeAnswer(t *testing.T) {
	for _, tc := range []struct{ agent, out string }{
		{"codex", `{"type":"turn.failed","error":{"message":"synthetic failure"}}`},
		{"claude", `{"type":"result","is_error":true,"result":"synthetic failure"}`},
	} {
		m := NewManager(t.TempDir())
		m.SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(context.Context, string, []string, string) ([]byte, []byte, error) {
			return []byte(tc.out), nil, nil
		})
		res, err := m.Run(context.Background(), RunRequest{AgentID: tc.agent, Prompt: "go"})
		if err == nil || !strings.Contains(err.Error(), "synthetic failure") || res.Output != "" {
			t.Errorf("%s misleading answer: %q, %v", tc.agent, res.Output, err)
		}
	}
}

func TestExternalCLIPartialLinesAndDuplicateSteps(t *testing.T) {
	var steps []Step
	stream := cliStream{onStep: func(s Step) { steps = append(steps, s) }}
	lines := []string{
		`{"type":"system","session_id":"native"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"r","name":"Read","input":{"file_path":"/private/work/简报.md"}},{"type":"thinking","thinking":"hidden"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"r","content":"PRIVATE_OUTPUT","is_error":true}]}}`,
		`{"type":"item.completed","item":{"id":"f","type":"file_change","changes":[{"path":"docs/报告.md"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"完成"}]}}`,
		`{"type":"result","result":"完成","is_error":false}`,
	}
	data := []byte(strings.Join([]string{lines[0], lines[1], lines[1], lines[2], lines[2], lines[3], lines[3], lines[4], lines[5]}, "\r\n"))
	for _, v := range data {
		_, _ = stream.Write([]byte{v})
	}
	stream.flush()
	if stream.sessionID != "native" || len(stream.answers) != 1 || stream.answers[0] != "完成" {
		t.Fatalf("unexpected final result: %+v", stream.answers)
	}
	if len(steps) != 4 || steps[0].Description != "读取文件 · 简报.md" || !steps[1].Done || !steps[1].Failed || steps[2].Description != "修改文件 · 报告.md" || !steps[3].Done {
		t.Fatalf("steps: %+v", steps)
	}
}

func TestExternalLargeToolLineDoesNotHideAnswer(t *testing.T) {
	var s cliStream
	_, _ = s.Write([]byte(strings.Repeat("x", 4<<20)))
	_, _ = s.Write([]byte("overflow\n" + `{"type":"item.completed","item":{"type":"agent_message","text":"kept"}}` + "\n"))
	if len(s.answers) != 1 || s.answers[0] != "kept" {
		t.Fatal("lost answer after oversized event")
	}
}

func TestExternalDeniedActionDoesNotLookLikeUnqualifiedSuccess(t *testing.T) {
	var s cliStream
	_, _ = s.Write([]byte(`{"type":"result","result":"a partial answer","is_error":false,"permission_denials":[{"tool_name":"Write","tool_input":{"content":"PRIVATE_TEXT"}}]}`))
	s.flush()
	output := strings.Join(s.answers, "\n")
	if !s.denied || !strings.Contains(output, "a partial answer") || strings.Contains(output, "PRIVATE_TEXT") {
		t.Fatalf("unexpected answer: %s", output)
	}
}

func TestExternalReportedDenialFailsRun(t *testing.T) {
	m := NewManager(t.TempDir())
	m.SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(context.Context, string, []string, string) ([]byte, []byte, error) {
		return []byte(`{"type":"result","session_id":"denied","is_error":false,"result":"done","permission_denials":[{"tool_name":"Write","tool_input":{"content":"PRIVATE_TEXT"}}]}`), nil, nil
	})
	result, err := m.Run(t.Context(), RunRequest{AgentID: "claude", Prompt: "write", SessionKey: "a"})
	if err == nil || !strings.Contains(err.Error(), "未获批准") || strings.Contains(err.Error(), "PRIVATE_TEXT") || result.Output != "" || m.countSessions("claude") != 0 {
		t.Fatalf("denied write accepted as a successful handoff: %+v, %v", result, err)
	}
}

func TestOpenCodeUserFacingOutputAndResume(t *testing.T) {
	m := NewManager(t.TempDir())
	var argv []string
	out := strings.Join([]string{
		`{"type":"step_start","sessionID":"ses_demo","part":{"type":"step-start"}}`,
		`{"type":"reasoning","sessionID":"ses_demo","part":{"text":"PRIVATE_REASONING"}}`,
		`{"type":"tool_use","sessionID":"ses_demo","part":{"state":{"output":"PRIVATE_OUTPUT"}}}`,
		`{"type":"text","sessionID":"ses_demo","part":{"id":"p","type":"text","text":"会议"}}`,
		`{"type":"text","sessionID":"ses_demo","part":{"id":"p","type":"text","text":"纪要"}}`,
		`{"type":"step_finish","sessionID":"ses_demo","part":{"type":"step-finish"}}`,
	}, "\n")
	m.SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(_ context.Context, _ string, args []string, _ string) ([]byte, []byte, error) {
		argv = args
		return []byte(out), nil, nil
	})
	req := RunRequest{AgentID: "opencode", SessionKey: "chat", Prompt: "go"}
	reply, err := m.Run(t.Context(), req)
	if err != nil || reply.Output != "会议纪要" || reply.NativeSessionID != "ses_demo" {
		t.Fatalf("expected just the visible answer, got %+v, %v", reply, err)
	}
	out = `{"type":"error","sessionID":"ses_demo","error":{"message":"synthetic failure","data":{"debug":"PRIVATE_DATA"}}}`
	reply, err = m.Run(t.Context(), req)
	if err == nil || !strings.Contains(err.Error(), "synthetic failure") || strings.Contains(err.Error(), "PRIVATE_DATA") || reply.Output != "" || !strings.Contains(strings.Join(argv, " "), "--session ses_demo") {
		t.Fatalf("unexpected resumed error: %+v %v, args %q", reply, err, argv)
	}
}
