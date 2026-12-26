package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/nightgopher/easyagent/internal/app"
	"github.com/nightgopher/easyagent/internal/profile"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/stretchr/testify/require"
)

func TestEditProfileFactDoesNotOverwriteAnotherChange(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir, cfg.Workspace, cfg.HooksDir = t.TempDir(), t.TempDir(), t.TempDir()
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"data":[]}`)) }))
	t.Cleanup(catalog.Close)
	cfg.Provider, cfg.OpenAIAPIKey, cfg.OpenAIBaseURL = "openai", "fixture", catalog.URL
	path := filepath.Join(cfg.DataDir, "profile.json")
	store := profile.NewStore(path)
	store.Record(profile.CategoryGeneral, "语言", "中文", "conversation")
	application, err := app.New(app.AppOptions{Config: cfg, Profile: store})
	require.NoError(t, err)
	t.Cleanup(func() { application.Close() })
	s := New(application, nil)
	t.Cleanup(s.cancel)
	get := func() profileFactJSON {
		var data profileResponse
		require.NoError(t, json.Unmarshal(businessRequest(t, s, "GET", "/profile", nil, 200).Body.Bytes(), &data))
		require.Equal(t, 1, data.TotalFacts)
		return data.Categories[0].Facts[0]
	}
	change := map[string]any{"category": "general", "key": "语言", "value": "中文，保留英文术语"}
	businessRequest(t, s, "PUT", "/profile", change, 400)
	change["updated"] = get().Updated
	businessRequest(t, s, "PUT", "/profile", change, 200)
	corrected := get()
	require.Equal(t, change["value"], corrected.Value)
	require.Equal(t, "user", corrected.Source)
	require.Equal(t, corrected.Value, profile.NewStore(path).GetFacts("general")[0].Value)
	change["value"] = "过期的修改"
	businessRequest(t, s, "PUT", "/profile", change, 409)
	businessRequest(t, s, "DELETE", "/profile", change, 409)
	require.Equal(t, corrected.Value, get().Value)
	change["updated"] = corrected.Updated
	businessRequest(t, s, "DELETE", "/profile", change, 200)
	businessRequest(t, s, "PUT", "/profile", change, 409)
	require.Empty(t, profile.NewStore(path).GetFacts("general"))
}
