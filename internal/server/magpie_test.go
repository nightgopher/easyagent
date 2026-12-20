package server

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMagpieCatalogAndSave(t *testing.T) {
	srv, _, gateway := newCatalogRunTestServer(t, "", `{"data":[{"id":"gateway/chat"}]}`)
	original := srv.app.Config()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:12345"
		srv.Handler().ServeHTTP(w, req)
		return w
	}
	preview := "/settings/provider/models"
	w := call("POST", preview, fmt.Sprintf(`{"base_url":%q}`, original.OpenAIBaseURL))
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), "gateway/chat")
	require.Zero(t, gateway.calls.Load())
	require.False(t, srv.app.Config().Magpie)
	require.Equal(t, 400, call("POST", preview, `{"base_url":"https://changed.example/v1"}`).Code)
	require.Equal(t, 400, call("POST", preview, `{"base_url":"http://example.org","api_key":"fixture"}`).Code)
	save := "/settings/provider"
	require.Equal(t, 400, call("PUT", save, `{"provider":"magpie","base_url":"https://changed.example/v1","model":"x"}`).Code)
	require.Equal(t, original.OpenAIBaseURL, srv.app.Config().OpenAIBaseURL)
	w = call("PUT", save, fmt.Sprintf(`{"provider":"magpie","base_url":%q,"model":"gateway/chat"}`, original.OpenAIBaseURL))
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), `"provider":"magpie"`)
	require.NotContains(t, w.Body.String(), original.OpenAIAPIKey)
	fresh := original
	fresh.LoadRuntimeOverrides(original.DataDir)
	require.True(t, fresh.Magpie)
	require.Equal(t, "openai", fresh.Provider)
	require.Equal(t, "gateway/chat", fresh.OpenAIModel)
	path := filepath.Join(original.DataDir, "settings.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotContains(t, string(data), original.OpenAIAPIKey)
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Mkdir(path, 0700))
	_, err = srv.app.SetProviderConnection("openai", "https://new.example", "new-key", "other")
	require.Error(t, err)
	require.Equal(t, original.OpenAIBaseURL, srv.app.Config().OpenAIBaseURL)
	require.True(t, srv.app.Config().Magpie)
}
