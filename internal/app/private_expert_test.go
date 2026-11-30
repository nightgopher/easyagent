package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/agents/business"
	"github.com/nightgopher/easyagent/sdk/expertmarket"
	"github.com/nightgopher/easyagent/sdk/expertmarket/markettest"
	"github.com/nightgopher/easyagent/sdk/runtime"
	"github.com/stretchr/testify/require"
)

func TestPrivateExpertRevocationBlocksCachedSessionAndTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("EA_HOME", home)
	t.Setenv("EA_DESKTOP_ACCOUNT_HOME", "")
	t.Setenv("EA_SHARED_ACCOUNT_HOME", "")
	var allowed atomic.Bool
	allowed.Store(true)
	t.Setenv("EA_EASYCODE_BASE_URL", "")
	market := markettest.Client(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/private-experts" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if allowed.Load() && r.Header.Get("Authorization") == "Bearer test-account-a" {
			_, _ = w.Write([]byte(`{"items":[{"id":"private-site","kind":"expert","category":"office","icon":"edit","name":{"zh":"官网","en":"Website"},"description":{"zh":"内容","en":"Content"},"instructions":{"zh":"维护","en":"Maintain"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[]}`))
	})
	dir := filepath.Join(home, "easycode")
	require.NoError(t, os.MkdirAll(dir, 0700))
	setToken := func(token string) {
		data, err := json.Marshal(map[string]any{"accessToken": token, "expiresAt": time.Now().Add(time.Hour).UnixMilli()})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "credentials.json"), data, 0600))
	}
	setToken("test-account-a")
	workspace := t.TempDir()
	profileDir := filepath.Join(home, "private-expert-profiles")
	require.NoError(t, os.MkdirAll(profileDir, 0700))
	profile := fmt.Sprintf("strict_config: true\ncontext_scope: project\nworkspace: %q\nenable_bash: false\nfile_policy:\n  write_allow: ['src/content/**']\n", workspace)
	require.NoError(t, os.WriteFile(filepath.Join(profileDir, "private-site.yaml"), []byte(profile), 0600))
	a := guardProfileApp(t, nil)
	expertmarket.WithHTTPClient(market)(a.ExpertMarket())
	ctx := context.Background()
	definition, err := a.Agents().SaveAgent(ctx, agentdata.Agent{Name: "Private", Instructions: "test", PrivateTemplateID: "private-site", Workspace: workspace, Tools: []string{"read", "write"}})
	require.NoError(t, err)
	cfg, deps, err := a.SessionSetup(ctx, "", definition.ID, a.Config())
	require.NoError(t, err)
	sess, err := a.SessionStore().Create(ctx, runtime.AgentSessionOptions{Config: cfg}, deps)
	require.NoError(t, err)
	require.NoError(t, a.SessionManager().SaveAgentMeta(sess.SessionID(), sess.Workspace(), definition.ID))
	_, err = a.LoadSession(ctx, sess.SessionID())
	require.NoError(t, err)
	changed := fmt.Sprintf("strict_config: true\ncontext_scope: project\nworkspace: %q\nenable_bash: false\nfile_policy:\n  write_allow: ['src/data/**']\n", workspace)
	require.NoError(t, os.WriteFile(filepath.Join(profileDir, "private-site.yaml"), []byte(changed), 0600))
	require.ErrorContains(t, sess.RefreshTools(ctx), "policy changed")
	require.NoError(t, os.WriteFile(filepath.Join(profileDir, "private-site.yaml"), []byte(profile), 0600))
	require.NoError(t, sess.RefreshTools(ctx))
	current, err := deps.RefreshApplication(ctx)
	require.NoError(t, err)
	businessApp := current.(business.Application).WithRuntimeOverrides(cfg).(business.Application)
	var writeToolFound bool
	for _, tool := range businessApp.BuildTools(runtime.ToolBuildOptions{Workspace: workspace}) {
		if tool.Name() != "write" {
			continue
		}
		writeToolFound = true
		allowed.Store(false)
		_, err = tool.Execute(ctx, json.RawMessage(`{"path":"src/content/test.md","content":"test"}`), nil)
		require.ErrorContains(t, err, "access denied")
		_, err = os.Stat(filepath.Join(workspace, "src/content/test.md"))
		require.True(t, os.IsNotExist(err))
	}
	require.True(t, writeToolFound)
	allowed.Store(false)
	_, err = a.LoadSession(ctx, sess.SessionID())
	require.ErrorContains(t, err, "access denied")
	require.ErrorContains(t, sess.RefreshTools(ctx), "access denied")
	allowed.Store(true)
	setToken("test-account-b")
	_, err = a.LoadSession(ctx, sess.SessionID())
	require.ErrorContains(t, err, "access denied")
	require.ErrorContains(t, sess.RefreshTools(ctx), "access denied")
}

func TestPrivateExpertsSkipCustomLoginService(t *testing.T) {
	home := t.TempDir()
	t.Setenv("EA_HOME", home)
	t.Setenv("EA_DESKTOP_ACCOUNT_HOME", "")
	t.Setenv("EA_SHARED_ACCOUNT_HOME", "")
	t.Setenv("EA_EASYCODE_BASE_URL", "https://custom-login.invalid")
	a := guardProfileApp(t, nil)
	dir := filepath.Join(home, "easycode")
	require.NoError(t, os.MkdirAll(dir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "credentials.json"), []byte(`{"accessToken":"fake-other-account","expiresAt":4102444800000}`), 0600))
	expertmarket.WithHTTPClient(markettest.Client(func(http.ResponseWriter, *http.Request) {
		t.Fatal("custom login account must not be used for the official market")
	}))(a.ExpertMarket())
	items, err := a.PrivateExperts(context.Background())
	require.NoError(t, err)
	require.Empty(t, items)
	require.NoFileExists(t, filepath.Join(dir, ".lock"))
}

func TestPrivateExpertProfileRejectsUnsafeSubmit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("EA_HOME", home)
	dir := filepath.Join(home, "private-expert-profiles")
	require.NoError(t, os.MkdirAll(dir, 0700))
	workspace := t.TempDir()
	prefix := fmt.Sprintf("strict_config: true\ncontext_scope: project\nworkspace: %q\nenable_bash: false\nfile_policy:\n  write_allow: ['src/content/**']\n", workspace)
	a := guardProfileApp(t, nil)
	path := filepath.Join(dir, "site.yaml")
	write := func(extra string) { require.NoError(t, os.WriteFile(path, []byte(prefix+extra), 0600)) }
	write("submit:\n  gate: ['true']\n  include: ['src/content/**']\n  push: true\n")
	_, err := a.PrivateExpertProfile("site")
	require.ErrorContains(t, err, "must not push")
	write("submit:\n  gate: ['true']\n  include: ['src/components/**']\n  push: false\n")
	_, err = a.PrivateExpertProfile("site")
	require.ErrorContains(t, err, "must match write policy")
	write("submit:\n  gate: ['true']\n  include: ['src/content/**']\n  push: false\n")
	_, err = a.PrivateExpertProfile("site")
	require.NoError(t, err)
}
