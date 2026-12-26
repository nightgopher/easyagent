package server

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExternalRunSurvivesDisconnect(t *testing.T) {
	s, ts, gateway := newRunTestServer(t)
	cwd := t.TempDir()
	id := createSkillsSession(t, s, cwd)
	var calls atomic.Int32
	started := make(chan string, 2)
	finish := make(chan struct{})
	s.app.ExternalAgents().SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(ctx context.Context, _ string, args []string, dir string) ([]byte, []byte, error) {
		calls.Add(1)
		started <- dir
		select {
		case <-finish:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		return []byte(`{"session_id":"native-1","result":"done"}`), nil, nil
	})
	msg := map[string]string{"type": "external_prompt", "external_agent": "claude", "session_id": id, "request_id": "external-1", "prompt": "work"}
	c := dialRunWS(t, ts)
	require.NoError(t, c.WriteJSON(msg))
	ack := readRunMessage(t, c, "accepted")
	runID := ack["run_id"].(string)
	select {
	case dir := <-started:
		require.Equal(t, cwd, dir)
	case <-time.After(2 * time.Second):
		t.Fatal("not started")
	}
	c.Close()
	c2 := dialRunWS(t, ts)
	require.NoError(t, c2.WriteJSON(wsClientMessage{Type: "subscribe", SessionID: id, RunID: runID}))
	snap := readRunMessage(t, c2, "snapshot")
	require.Equal(t, "running", snap["run"].(map[string]any)["state"])
	require.NoError(t, c2.WriteJSON(msg))
	duplicate := readRunMessage(t, c2, "accepted")
	require.Equal(t, true, duplicate["duplicate"])
	require.Equal(t, runID, duplicate["run_id"])
	msg["external_agent"] = "codex"
	require.NoError(t, c2.WriteJSON(msg))
	require.Equal(t, "request_conflict", readRunMessage(t, c2, "error")["code"])
	s.runs.mu.Lock()
	run := s.runs.requests["external-1"]
	s.runs.mu.Unlock()
	close(finish)
	select {
	case <-run.done:
	case <-time.After(3 * time.Second):
		t.Fatal("run stuck")
	}
	require.Equal(t, "completed", run.State)
	require.Equal(t, "done", run.last.Text)
	require.NotEmpty(t, run.UserEntryID)
	require.NotEmpty(t, run.AssistantEntryID)
	saved, err := s.loadRunReceipt("external-1")
	require.NoError(t, err)
	require.Equal(t, "done", saved.last.Text)
	require.Equal(t, "claude", saved.Inputs.ExternalAgent)
	require.NoError(t, c2.WriteJSON(wsClientMessage{Type: "subscribe", SessionID: id}))
	completed := readRunMessage(t, c2, "snapshot")
	require.Equal(t, "completed", completed["run"].(map[string]any)["state"])
	require.Contains(t, fmt.Sprint(completed["events"]), "done")
	require.EqualValues(t, 1, calls.Load())
	require.Zero(t, gateway.calls.Load())
}

func TestExternalRunCancelUsesRunID(t *testing.T) {
	s, ts, _ := newRunTestServer(t)
	id := createSkillsSession(t, s, t.TempDir())
	started := make(chan struct{})
	stopped := make(chan struct{})
	s.app.ExternalAgents().SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(ctx context.Context, _ string, _ []string, _ string) ([]byte, []byte, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, nil, ctx.Err()
	})
	c := dialRunWS(t, ts)
	msg := map[string]string{"type": "external_prompt", "external_agent": "codex", "session_id": id, "request_id": "stop", "prompt": "work"}
	require.NoError(t, c.WriteJSON(msg))
	ack := readRunMessage(t, c, "accepted")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("no process")
	}
	require.Error(t, s.cancelRun(id, "wrong"))
	require.NoError(t, s.cancelRun(id, ack["run_id"].(string)))
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("CLI not stopped")
	}
	s.runs.mu.Lock()
	run := s.runs.requests["stop"]
	s.runs.mu.Unlock()
	select {
	case <-run.done:
	case <-time.After(3 * time.Second):
		t.Fatal("no terminal receipt")
	}
	require.Equal(t, "cancelled", run.State)
	require.False(t, strings.Contains(run.Error, "执行失败"))
}

func TestExternalInterruptedReceiptDoesNotRepeat(t *testing.T) {
	s, ts, gateway := newRunTestServer(t)
	id := createSkillsSession(t, s, t.TempDir())
	r := &sessionRun{SessionID: id, RequestID: "ext-restart", ID: "run_1", State: "running", Prompt: "work", StartedAt: time.Now(), Inputs: promptInputs{ExternalAgent: "codex"}}
	require.NoError(t, s.saveRunReceipt(r))
	var calls atomic.Int32
	s.app.ExternalAgents().SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(context.Context, string, []string, string) ([]byte, []byte, error) {
		calls.Add(1)
		return nil, nil, nil
	})
	c := dialRunWS(t, ts)
	require.NoError(t, c.WriteJSON(map[string]string{"type": "external_prompt", "session_id": id, "request_id": r.RequestID, "external_agent": "codex", "prompt": "work"}))
	ack := readRunMessage(t, c, "accepted")
	require.Equal(t, true, ack["duplicate"])
	require.Equal(t, "interrupted", ack["state"])
	require.Zero(t, calls.Load())
	require.Zero(t, gateway.calls.Load())
}

func TestExternalWrongRouteRejected(t *testing.T) {
	s, ts, gw := newRunTestServer(t)
	id := createSkillsSession(t, s, t.TempDir())
	c := dialRunWS(t, ts)
	for _, frame := range []map[string]any{
		{"type": "external_prompt", "external_agent": "unknown"},
		{"type": "external_prompt", "external_agent": "codex", "inputs": map[string]any{"files": []map[string]string{{"path": "note.txt"}}}},
		{"type": "prompt", "inputs": map[string]any{"external_agent": "codex"}},
		{"type": "prompt", "external_agent": "codex"},
	} {
		frame["session_id"] = id
		frame["request_id"] = "bad"
		frame["prompt"] = "hello"
		require.NoError(t, c.WriteJSON(frame))
		require.NotEmpty(t, readRunMessage(t, c, "error")["code"])
	}
	require.Zero(t, gw.calls.Load())
}

func TestExternalAgentUnavailableOnProjectHost(t *testing.T) {
	s, _ := newProjectScopeServer(t, "project", false)
	id := createProjectScopeSession(t, s, CreateSessionRequest{})
	_, _, err := s.admitRun(id, "hello", "external-restricted", "", promptInputs{ExternalAgent: "codex"})
	require.ErrorContains(t, err, "受限项目")
	response := projectScopeRequest(t, s, "POST", "/external-agents/codex/run", map[string]string{"prompt": "hello"})
	require.Equal(t, 403, response.Code)
}

func TestExternalFollowUpAndFailureReceipt(t *testing.T) {
	s, _, gw := newRunTestServer(t)
	id := createSkillsSession(t, s, t.TempDir())
	var args [][]string
	s.app.ExternalAgents().SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(_ context.Context, _ string, argv []string, _ string) ([]byte, []byte, error) {
		args = append(args, argv)
		if len(args) == 2 {
			return nil, []byte("proxy https://fake-user:fake-password@localhost failed"), fmt.Errorf("exit 1")
		}
		return []byte(`{"session_id":"thread-a","result":"reply"}`), nil, nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for i, prompt := range []string{"first", "next", "retry manually"} {
		key := fmt.Sprintf("turn-%d", i)
		r, duplicate, err := s.admitRun(id, prompt, key, "", promptInputs{ExternalAgent: "claude"})
		require.NoError(t, err)
		require.False(t, duplicate)
		result, err := s.waitRun(ctx, r)
		if i == 1 {
			require.ErrorContains(t, err, "执行失败")
			receipt, loadErr := s.loadRunReceipt(key)
			require.NoError(t, loadErr)
			require.Equal(t, "failed", receipt.State)
			require.NotContains(t, receipt.Error, "fake-password")
			require.Contains(t, receipt.Error, "[redacted]")
		} else {
			require.NoError(t, err)
			require.Equal(t, "reply", result.Text)
		}
		require.Len(t, args, i+1)
		if i == 0 {
			require.NotContains(t, args[i], "--resume")
		} else {
			require.Contains(t, strings.Join(args[i], " "), "--resume thread-a")
			require.Equal(t, prompt, args[i][len(args[i])-1])
		}
	}
	require.Zero(t, gw.calls.Load())
}

func TestExternalClearContextStartsFreshAcrossAssistants(t *testing.T) {
	s, _, gateway := newRunTestServer(t)
	id := createSkillsSession(t, s, t.TempDir())
	var calls [][]string
	s.app.ExternalAgents().SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(_ context.Context, _ string, args []string, _ string) ([]byte, []byte, error) {
		calls = append(calls, args)
		return fmt.Appendf(nil, `{"session_id":"thread-%d","result":"done"}`, len(calls)), nil, nil
	})
	turn := func(executor, prompt string) []string {
		t.Helper()
		run, _, err := s.admitRun(id, prompt, prompt, "", promptInputs{ExternalAgent: executor})
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, err = s.waitRun(ctx, run)
		require.NoError(t, err)
		return calls[len(calls)-1]
	}
	turn("claude", "private-before-clear")
	turn("codex", "old-topic")
	businessRequest(t, s, "POST", "/sessions/"+id+"/clear-context", map[string]any{}, 200)
	after := turn("codex", "start-again")
	require.NotContains(t, after, "resume")
	require.Equal(t, "start-again", after[len(after)-1])
	after = turn("claude", "switch-assistant")
	require.NotContains(t, after, "--resume")
	require.NotContains(t, strings.Join(after, " "), "private-before-clear")
	require.Contains(t, strings.Join(after, " "), "start-again")
	require.Contains(t, strings.Join(turn("claude", "same-thread"), " "), "--resume thread-4")
	require.Zero(t, gateway.calls.Load())
}
