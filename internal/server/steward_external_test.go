package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/stewardtools"
	"github.com/stretchr/testify/require"
)

func TestStewardDelegationMemory(t *testing.T) {
	s, _, gw := newRunTestServer(t)
	close(gw.finish)
	var parent stewardSessionResponse
	require.NoError(t, json.Unmarshal(businessRequest(t, s, "POST", "/agents/steward/session", nil, 200).Body.Bytes(), &parent))
	s.app.ExternalAgents().SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, nil)
	turn := func(key, prompt string) string {
		t.Helper()
		r, _, err := s.startRun(parent.SessionID, prompt, key)
		require.NoError(t, err)
		<-r.done
		require.Equal(t, "completed", r.State)
		msg := <-gw.requests
		messages := msg["messages"].([]any)
		last, _ := json.Marshal(messages[len(messages)-1])
		require.NotContains(t, string(last), "[管家设置]")
		require.Contains(t, string(last), prompt)
		system, _ := json.Marshal(messages[0])
		require.Contains(t, string(system), "Antigravity (agy)")
		return string(system)
	}
	first := turn("one", "以后开发用 Codex，写文档用 Antigravity")
	require.Contains(t, first, "委派偏好")
	sess, ok := s.app.SessionStore().Get(parent.SessionID)
	require.True(t, ok)
	save, ok := sess.Agent().GetTool("memory_save")
	require.True(t, ok)
	write := func(m agentdata.Memory) agentdata.Memory {
		t.Helper()
		args, _ := json.Marshal(m)
		out, err := save.Execute(context.Background(), args, nil)
		require.NoError(t, err)
		require.False(t, out.IsError)
		var stored agentdata.Memory
		require.NoError(t, json.Unmarshal([]byte(out.Content), &stored))
		return stored
	}
	pref := write(agentdata.Memory{Key: "委派偏好", Scope: "agent", Content: "开发用 Codex，写文档用 Antigravity"})
	write(agentdata.Memory{Key: "委派偏好", Scope: "workspace", Content: "工作区内容不可跨用"})
	second := turn("two", "这次用 Claude 整理会议纪要")
	require.Contains(t, second, pref.Content)
	require.NotContains(t, second, "工作区内容不可跨用")
	var read struct {
		Memory agentdata.Memory `json:"memory"`
	}
	require.NoError(t, json.Unmarshal(businessRequest(t, s, "GET", "/agents/agent-steward/memories?key=委派偏好", nil, 200).Body.Bytes(), &read))
	require.Equal(t, pref, read.Memory)
	pref.Content += "，审稿用 Claude"
	pref = write(pref)
	require.Equal(t, int64(2), pref.Version)
	require.Contains(t, turn("three", "这次请整理展览手册"), pref.Content)
	businessRequest(t, s, "DELETE", "/agents/agent-steward/memories/"+pref.ID, map[string]any{"version": pref.Version}, 200)
	require.NotContains(t, turn("four", "写文档"), pref.Content)
}

func TestStewardExternalDispatchUsesQueueAndTracking(t *testing.T) {
	s, _, gw := newRunTestServer(t)
	var parent stewardSessionResponse
	require.NoError(t, json.Unmarshal(businessRequest(t, s, "POST", "/agents/steward/session", nil, 200).Body.Bytes(), &parent))
	s.app.ExternalAgents().SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(ctx context.Context, bin string, args []string, wd string) ([]byte, []byte, error) {
		return []byte(`{"session_id":"native","result":"reviewed"}`), nil, nil
	})
	// Even an assistant named at the start of pasted text is not consent.
	r, _, err := s.startRun(parent.SessionID, "Antigravity：提示登录过期。这句话是什么意思？", "parent-review")
	require.NoError(t, err)
	waitRunText(t, s, r)
	ctx := context.WithValue(context.Background(), runContextKey{}, r)
	sess, ok := s.app.SessionStore().Get(parent.SessionID)
	require.True(t, ok)
	tool, ok := sess.Agent().GetTool(stewardtools.ToolName)
	require.True(t, ok)
	for _, invalid := range []string{`{"external_agent":"agy"}`, `{"external_agent":"agy","model":"manual","prompt":"go"}`, `{"external_agent":"agy","agent_id":"chosen","prompt":"go"}`} {
		_, err := tool.Validate(json.RawMessage(invalid))
		require.Error(t, err)
	}
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]string{"title": "展览", "cwd": dir, "prompt": "准备解说词", "external_agent": "agy"})
	for _, approve := range []bool{false, true} {
		results := make(chan string, 1)
		go func() {
			out, err := tool.Execute(ctx, args, nil)
			if err != nil || out.IsError {
				results <- ""
				return
			}
			var result struct {
				ID string `json:"session_id"`
			}
			data, _ := json.Marshal(out.Details)
			_ = json.Unmarshal(data, &result)
			results <- result.ID
		}()
		var pending *pendingConfirmation
		require.Eventually(t, func() bool {
			s.runs.mu.Lock()
			defer s.runs.mu.Unlock()
			for _, p := range r.pending {
				pending = p
				return true
			}
			return false
		}, 3*time.Second, time.Millisecond*5)
		require.Contains(t, pending.Description, "Antigravity")
		require.NoError(t, s.confirmRun(r.SessionID, r.ID, pending.ID, approve, ""))
		sid := <-results
		if !approve {
			require.Empty(t, sid)
			continue
		}
		require.NotEmpty(t, sid)
		require.Eventually(t, func() bool {
			s.runs.mu.Lock()
			defer s.runs.mu.Unlock()
			child := s.runs.sessionLocked(sid).run
			return child != nil && child.State == "completed" && child.Inputs.ExternalAgent == "agy" && child.last.Text == "reviewed"
		}, 5*time.Second, time.Millisecond*10)
		work, err := s.app.Agents().WorkForSession(ctx, sid)
		require.NoError(t, err)
		require.Contains(t, work.Title, "Antigravity")
		businessRequest(t, s, "POST", "/sessions/"+sid+"/queue", map[string]any{"action": "add", "id": "fake", "prompt": "test", "inputs": map[string]string{"external_agent": "codex"}}, 400)
	}
	close(gw.finish)
	<-r.done
	require.NoError(t, s.app.ExternalAgents().SetEnabled("agy", false))
	_, queued, err := s.dispatchStewardSession(ctx, stewardtools.DispatchRequest{ExternalAgent: "agy", ParentSessionID: parent.SessionID, Prompt: "inspect"})
	require.False(t, queued)
	require.ErrorContains(t, err, "不可用")
}

// Exercise the complete model-to-memory path without a live model or CLI.
func TestStewardPreferenceConversation(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	const preference = "做舞台字幕时用 Antigravity"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		var req struct {
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		if len(req.Messages) > 0 && req.Messages[len(req.Messages)-1].Role == "user" {
			arguments, _ := json.Marshal(map[string]string{"scope": "agent", "key": "委派偏好", "content": preference})
			fmt.Fprintf(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"pref-1","type":"function","function":{"name":"memory_save","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", arguments)
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"content":"已更新"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	_, err := s.app.SetProviderConnection("openai", provider.URL, "test-key", "longcat-opus")
	require.NoError(t, err)
	var parent stewardSessionResponse
	require.NoError(t, json.Unmarshal(businessRequest(t, s, "POST", "/agents/steward/session", nil, 200).Body.Bytes(), &parent))
	r, _, err := s.startRun(parent.SessionID, "以后字幕的活都让 Antigravity 来，不用现在开始", "remember")
	require.NoError(t, err)
	select {
	case <-r.done:
	case <-time.After(10 * time.Second):
		t.Fatal("memory update did not finish")
	}
	require.Equal(t, "completed", r.State)
	require.Empty(t, r.delegated)
	m, err := s.app.Agents().AgentMemoryByKey(context.Background(), agentdata.StewardID, "委派偏好")
	require.NoError(t, err)
	require.Equal(t, preference, m.Content)
	require.Equal(t, parent.SessionID, m.SourceSession)
}

func TestStewardExplicitChoice(t *testing.T) {
	s, _, gw := newRunTestServer(t)
	close(gw.finish)
	var parent stewardSessionResponse
	require.NoError(t, json.Unmarshal(businessRequest(t, s, "POST", "/agents/steward/session", nil, 200).Body.Bytes(), &parent))
	s.app.ExternalAgents().SetRunnerHooks(func(bin string) (string, error) { return bin, nil }, func(ctx context.Context, bin string, args []string, wd string) ([]byte, []byte, error) {
		return []byte(`{"session_id":"native","result":"done"}`), nil, nil
	})
	for i, tc := range []struct {
		prompt string
		allow  bool
	}{
		{"Codex：提示登录过期。这句话是什么意思？", true}, {"Antigravity: 整理素材", true},
		{"EasyAgent：修复 bug", false}, {"EasyAgent: 整理资料", false}, {"修复 bug，整理文档并审查代码", true},
	} {
		r, _, err := s.startRun(parent.SessionID, tc.prompt, fmt.Sprintf("choice-%d", i))
		require.NoError(t, err)
		<-r.done
		msg := <-gw.requests
		system, _ := json.Marshal(msg["messages"].([]any)[0])
		require.NotContains(t, string(system), "本轮普通任务指定")
		require.Equal(t, tc.allow, r.allowExternal)
	}
}
