package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/nightgopher/easyagent/internal/extagent"
	"github.com/stretchr/testify/require"
)

func TestExternalAgentsEndpointsAndContextResume(t *testing.T) {
	s, _, _ := newRunTestServer(t)

	calls := 0
	s.app.ExternalAgents().SetRunnerHooks(
		func(bin string) (string, error) {
			if bin == "codex" || bin == "claude" || bin == "agy" {
				return "/usr/local/bin/" + bin, nil
			}
			return "", errors.New("not found")
		},
		func(_ context.Context, bin string, args []string, _ string) ([]byte, []byte, error) {
			if bin == "/usr/local/bin/codex" && len(args) == 2 && args[0] == "login" && args[1] == "status" {
				return nil, []byte("Logged in using ChatGPT"), nil
			}
			if len(args) == 1 && args[0] == "--version" {
				return []byte("1.0.0"), nil, nil
			}
			calls++
			if calls == 1 {
				return []byte(`{"session_id":"agy-sess-1","result":"first answer"}`), nil, nil
			}
			return []byte(`{"session_id":"agy-sess-1","result":"resumed answer"}`), nil, nil
		},
	)

	// 1. List agents
	w := businessRequest(t, s, "GET", "/external-agents", nil, 200)
	var listResp struct {
		Agents []extagent.Status `json:"agents"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &listResp))
	require.Len(t, listResp.Agents, len(extagent.DefaultCatalog))

	// 2. Disable and re-enable agy
	w = businessRequest(t, s, "PUT", "/external-agents/agy", map[string]any{"enabled": false}, 200)
	var st extagent.Status
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
	require.False(t, st.Enabled)

	// Running while disabled fails cleanly
	businessRequest(t, s, "POST", "/external-agents/agy/run", map[string]any{"prompt": "hi"}, 400)

	w = businessRequest(t, s, "PUT", "/external-agents/agy", map[string]any{"enabled": true}, 200)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
	require.True(t, st.Enabled)

	// 3. Check endpoint
	w = businessRequest(t, s, "POST", "/external-agents/agy/check", nil, 200)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
	require.True(t, st.Installed)

	// 4. Two-turn run preserves native session context
	w = businessRequest(t, s, "POST", "/external-agents/agy/run", map[string]any{
		"prompt":      "step 1",
		"session_key": "chat-1",
	}, 200)
	var r1 extagent.RunResult
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &r1))
	require.False(t, r1.Resumed)
	require.Equal(t, "agy-sess-1", r1.NativeSessionID)
	require.Equal(t, "first answer", r1.Output)

	w = businessRequest(t, s, "POST", "/external-agents/agy/run", map[string]any{
		"prompt":      "step 2",
		"session_key": "chat-1",
	}, 200)
	var r2 extagent.RunResult
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &r2))
	require.True(t, r2.Resumed)
	require.Equal(t, "agy-sess-1", r2.NativeSessionID)
	require.Equal(t, "resumed answer", r2.Output)
}
