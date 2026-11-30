package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/agents/business"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/runtime"
	"github.com/stretchr/testify/require"
)

// Exercise gateway metadata -> runtime selection -> real read tool -> HTTP payload.
func TestModelImageCapabilitiesReachActualRequests(t *testing.T) {
	for _, model := range []string{"text-only", "vision", "unknown"} {
		t.Run(model, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			t.Setenv("EA_MODELS_FILE", filepath.Join(dir, "models.json"))
			var pngData bytes.Buffer
			require.NoError(t, png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "shot.png"), pngData.Bytes(), 0600))
			var mu sync.Mutex
			var payloads []string
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					_, _ = io.WriteString(w, `{"data":[{"id":"text-only","input_modalities":["text"]},{"id":"vision","supports_images":true},{"id":"unknown"}]}`)
					return
				}
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					w.WriteHeader(500)
					return
				}
				mu.Lock()
				payloads = append(payloads, string(data))
				n := len(payloads)
				mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				chunk := `{"choices":[{"index":0,"delta":{"content":"done"},"finish_reason":"stop"}]}`
				if n == 1 {
					args, _ := json.Marshal(map[string]string{"path": "shot.png"})
					chunk = fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"read-1","type":"function","function":{"name":"read","arguments":%q}}]},"finish_reason":"tool_calls"}]}`, string(args))
				}
				_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
			}))
			defer gateway.Close()
			cfg := config.Default()
			cfg.DataDir, cfg.Workspace = dir, dir
			cfg.MCPConfigPath = filepath.Join(dir, "mcp.json")
			cfg.Provider, cfg.OpenAIBaseURL, cfg.OpenAIAPIKey, cfg.OpenAIModel = "openai", gateway.URL, "test-key", model
			application, err := New(AppOptions{Config: cfg})
			require.NoError(t, err)
			defer func() { require.NoError(t, application.Close()) }()
			sess, err := application.LoadOrCreateSession(ctx, "")
			require.NoError(t, err)
			stream, err := sess.PromptMessageStream(ctx, ai.UserMessage{Content: []ai.ContentBlock{
				{Type: "text", Text: "read shot.png"}, {Type: "image", Image: &ai.ImageBlock{MediaType: "image/png", Data: pngData.Bytes()}},
			}})
			require.NoError(t, err)
			sawHint := false
			for event := range stream {
				require.NotEqual(t, agent.StreamEventError, event.Type, event.Error)
				if event.Type == agent.StreamEventToolEnd && event.ToolName == "read" {
					sawHint = bytes.Contains([]byte(fmt.Sprint(event.ToolResult)), []byte(ai.ImageUnsupportedMessage))
				}
			}
			mu.Lock()
			requests := append([]string(nil), payloads...)
			mu.Unlock()
			require.Len(t, requests, 2)
			for _, request := range requests {
				if model == "text-only" {
					require.NotContains(t, request, `"type":"image`)
					require.NotContains(t, request, "data:image/png")
					require.Contains(t, request, "vision-capable")
				} else {
					require.Contains(t, request, "data:image/png")
				}
			}
			require.Equal(t, model == "text-only", sawHint)
			history, err := sess.Session().BuildContext(ctx)
			require.NoError(t, err)
			require.Equal(t, "image", history[0].(ai.UserMessage).Content[1].Type, "stored user images remain available after switching models")
			require.NoError(t, sess.SwitchModel(ctx, "vision", "openai"))
			snapshot, err := sess.ContextSnapshot(ctx)
			require.NoError(t, err)
			require.NotNil(t, snapshot.Model.SupportsImages)
			require.True(t, *snapshot.Model.SupportsImages)
		})
	}
}

// Watch reads the target session's runtime model, not the host's model list.
func TestBusinessSessionResolvesImageSupportAfterSwitchAndRefresh(t *testing.T) {
	ctx := context.Background()
	catalog := func(sharedVision bool) (*httptest.Server, *atomic.Int32) {
		var calls atomic.Int32
		gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/v1/models" {
				t.Errorf("unexpected gateway request %s %s", r.Method, r.URL.Path)
				w.WriteHeader(404)
				return
			}
			calls.Add(1)
			fmt.Fprintf(w, `{"data":[{"id":"shared","supports_images":%t},{"id":"plain","input_modalities":["text"]},{"id":"vision-in-name-only"}]}`, sharedVision)
		}))
		t.Cleanup(gateway.Close)
		return gateway, &calls
	}
	boot, bootCalls := catalog(true)
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Workspace = t.TempDir()
	cfg.MCPConfigPath = filepath.Join(cfg.DataDir, "mcp.json")
	t.Setenv("EA_MODELS_FILE", filepath.Join(cfg.DataDir, "models.json"))
	cfg.Provider, cfg.OpenAIBaseURL, cfg.OpenAIAPIKey, cfg.OpenAIModel = "openai", boot.URL, "test-key", "plain"
	a, err := New(AppOptions{Config: cfg})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, a.Close()) })
	steward, err := a.Agents().EnsureSteward(ctx)
	require.NoError(t, err)
	role, err := a.Agents().SaveAgent(ctx, agentdata.Agent{Name: "Role", Instructions: "Help", Model: "plain"})
	require.NoError(t, err)
	makeSession := func(id string, team bool) *runtime.AgentSession {
		var deps runtime.Dependencies
		c := a.Config()
		var err error
		if team {
			c, deps, err = a.TeamSessionSetupFromSnapshot(ctx, business.TeamSnapshot{ID: "team", LeaderID: role.ID, Members: []business.TeamMemberSnapshot{{AgentID: steward.ID}}}, c)
		} else {
			c, deps, err = a.SessionSetup(ctx, "business", id, c)
		}
		require.NoError(t, err)
		sess, err := a.SessionStore().Create(ctx, runtime.AgentSessionOptions{Config: c}, deps)
		require.NoError(t, err)
		return sess
	}
	check := func(t *testing.T, sess *runtime.AgentSession, id string, want *bool) {
		t.Helper()
		require.NoError(t, sess.SwitchModel(ctx, id, "openai"))
		require.NoError(t, sess.RefreshTools(ctx))
		snap, err := sess.ContextSnapshot(ctx)
		require.NoError(t, err)
		require.Equal(t, id, snap.Model.ID)
		require.Equal(t, "openai", snap.Model.Provider)
		require.Equal(t, want, snap.Model.SupportsImages)
	}
	yes, no := true, false
	old := makeSession(steward.ID, false)
	for _, tc := range []struct {
		name string
		sess *runtime.AgentSession
	}{{"steward", old}, {"business", makeSession(role.ID, false)}, {"team leader", makeSession(role.ID, true)}} {
		t.Run(tc.name, func(t *testing.T) {
			check(t, tc.sess, "shared", &yes)
			check(t, tc.sess, "plain", &no)
			check(t, tc.sess, "vision-in-name-only", nil)
		})
	}
	require.EqualValues(t, 1, bootCalls.Load(), "reuse the boot catalog, never rediscover on every model switch or turn")
	other, otherCalls := catalog(false)
	_, err = a.SetProviderConnection("openai", other.URL, "other-test-key", "shared")
	require.NoError(t, err)
	check(t, makeSession(steward.ID, false), "shared", &no)
	require.EqualValues(t, 1, otherCalls.Load(), "new connections cannot inherit the old endpoint's capabilities")
}
