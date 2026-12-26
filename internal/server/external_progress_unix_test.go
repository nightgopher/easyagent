//go:build unix

package server

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExternalProgressBeforeExitAndFileReview(t *testing.T) {
	s, ts, gw := newRunTestServer(t)
	cwd := t.TempDir()
	id := createSkillsSession(t, s, cwd)
	script := filepath.Join(t.TempDir(), "cli")
	require.NoError(t, os.WriteFile(script, []byte(`#!/bin/sh
read -r line
echo '{"id":1,"result":{}}'
read -r line
read -r line
echo '{"id":2,"result":{"thread":{"id":"t1"}}}'
read -r line
echo '{"id":3,"result":{"turn":{"id":"turn"}}}'
echo '{"method":"item/started","params":{"threadId":"t1","item":{"type":"commandExecution","id":"step1","command":"echo PRIVATE_COMMAND"}}}'
echo '{"method":"item/agentMessage/delta","params":{"threadId":"t1","itemId":"msg","delta":"report "}}'
echo '{"id":0,"method":"item/commandExecution/requestApproval","params":{"threadId":"t1","itemId":"step1","command":"generate report.md"}}'
read -r decision
case "$decision" in *'"decision":"accept"'*) echo 'synthetic report' > report.md ;; *) exit 1 ;; esac
echo '{"method":"item/completed","params":{"threadId":"t1","item":{"type":"commandExecution","id":"step1","aggregatedOutput":"PRIVATE_OUTPUT","exitCode":0,"status":"completed"}}}'
echo '{"method":"item/agentMessage/delta","params":{"threadId":"t1","itemId":"msg","delta":"ready"}}'
echo '{"method":"item/completed","params":{"threadId":"t1","item":{"type":"agentMessage","id":"msg","text":"report ready"}}}'
echo '{"method":"turn/completed","params":{"threadId":"t1","turn":{"id":"turn","status":"completed"}}}'
`), 0700))
	s.app.ExternalAgents().SetRunnerHooks(func(string) (string, error) { return script, nil }, nil)
	c := dialRunWS(t, ts)
	require.NoError(t, c.WriteJSON(map[string]string{"type": "external_prompt", "external_agent": "codex", "session_id": id, "request_id": "progress", "prompt": "make a report"}))
	ack := readRunMessage(t, c, "accepted")
	runID := ack["run_id"].(string)
	defer func() { _ = s.cancelRun(id, runID) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		require.True(t, time.Now().Before(deadline), "no progress while CLI was running")
		require.NoError(t, c.WriteJSON(wsClientMessage{Type: "subscribe", SessionID: id, RunID: runID}))
		snapshot := readRunMessage(t, c, "snapshot")
		if snapshot["run"].(map[string]any)["state"] == "waiting_confirmation" {
			require.Contains(t, fmt.Sprint(snapshot["events"]), "tool_start")
			require.NotContains(t, fmt.Sprint(snapshot["events"]), "PRIVATE_COMMAND")
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	c.Close()
	c2 := dialRunWS(t, ts)
	require.NoError(t, c2.WriteJSON(wsClientMessage{Type: "subscribe", SessionID: id, RunID: runID}))
	snap := readRunMessage(t, c2, "snapshot")
	require.Contains(t, fmt.Sprint(snap["events"]), "tool_start")
	require.Equal(t, "waiting_confirmation", snap["run"].(map[string]any)["state"])
	require.Contains(t, fmt.Sprint(snap["events"]), "report ")
	require.NoFileExists(t, filepath.Join(cwd, "report.md"))
	pending := snap["pending_confirmations"].([]any)[0].(map[string]any)
	confirmation := pending["confirmation_id"].(string)
	require.Error(t, s.confirmRun(id, "old", confirmation, true, ""))
	require.NoError(t, s.confirmRun(id, runID, confirmation, true, ""))
	s.runs.mu.Lock()
	run := s.runs.requests["progress"]
	s.runs.mu.Unlock()
	select {
	case <-run.done:
	case <-time.After(4 * time.Second):
		t.Fatal("CLI did not finish")
	}
	require.Equal(t, "completed", run.State)
	require.Equal(t, "report ready", run.last.Text)
	require.NoError(t, c2.WriteJSON(wsClientMessage{Type: "subscribe", SessionID: id, RunID: runID}))
	completed := readRunMessage(t, c2, "snapshot")
	require.Contains(t, fmt.Sprint(completed["run"].(map[string]any)["deliveries"]), "report.md")
	events := fmt.Sprint(completed["events"])
	var answer string
	for _, event := range runProjection(run) {
		answer += event.TextDelta
	}
	require.Equal(t, "report ready", answer)
	require.Contains(t, events, "tool_end")
	require.NotContains(t, events, "PRIVATE_OUTPUT")
	f, err := s.loadFiles(id, runID)
	require.NoError(t, err)
	var found bool
	for _, change := range s.changes(f) {
		if change.Path == "report.md" {
			found = true
			require.Equal(t, "observed", change.Attribution)
			require.False(t, change.CanUndo)
		}
	}
	require.True(t, found)
	list := businessRequest(t, s, "GET", "/sessions/"+id+"/run-files", nil, 200)
	require.Contains(t, list.Body.String(), "report.md")
	download := businessRequest(t, s, "GET", "/workspace/download?session_id="+id+"&path=report.md", nil, 200)
	require.Equal(t, "synthetic report\n", download.Body.String())
	require.Zero(t, gw.calls.Load())
	saved, err := s.loadRunReceipt("progress")
	require.NoError(t, err)
	require.Len(t, saved.Deliveries, 1)
	require.Equal(t, "report.md", saved.Deliveries[0].Path)
	// A user may decide to track a conversation only after seeing its result.
	require.NotContains(t, businessRequest(t, s, "GET", "/work", nil, 200).Body.String(), id)
	tracked := businessRequest(t, s, "POST", "/work", map[string]any{"session_id": id, "title": "准备周会"}, 201)
	require.Contains(t, tracked.Body.String(), "report.md")
	close(gw.finish)
	next, _, err := s.startRun(id, "next", "next-run")
	require.NoError(t, err)
	<-next.done
	history, err := s.runSnapshot(id, 0, "", nil)
	require.NoError(t, err)
	var matched int
	for _, row := range history.Messages {
		if row["delivery_run_id"] == runID {
			matched++
			require.Equal(t, run.AssistantEntryID, row["entry_id"])
			require.Contains(t, fmt.Sprint(row["deliveries"]), "report.md")
		}
	}
	require.Equal(t, 1, matched)
	// Files must still be discoverable after a later text-only turn and restart.
	for _, srv := range []*Server{s, {app: s.app, runs: newRunRegistry()}} {
		if srv != s {
			srv.restoreRunReceipts()
		}
		page, err := srv.readWorkItems(t.Context(), "REPORT.MD", "open", id, 30, 0)
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.Empty(t, page.Items[0].Artifacts, "observed changes must not be registered on the user's behalf")
		require.Equal(t, "active", page.Items[0].State)
	}
}
