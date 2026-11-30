package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/stretchr/testify/require"
)

func TestTriageRequiresExplicitObservationConsent(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"answers":{"needs_owner":{"type":"noul","noul":0.8},"category":{"type":"choice","choice":"work","probabilities":{"work":1}}}}`))
	}))
	defer upstream.Close()
	application := newTestAppWithWorkspace(t, t.TempDir())
	_, err := application.UpdateModelServices(func(s *config.ModelServices) error {
		s.JevBaseURL = upstream.URL
		return nil
	})
	require.NoError(t, err)
	srv := New(application, nil)
	srv.SetAPIKey("test-token")
	request := func(token string) *httptest.ResponseRecorder {
		r := localReq(http.MethodPost, "/triage", bytes.NewBufferString(`{"messages":[{"content":"hello"}]}`))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, r)
		return w
	}
	require.Equal(t, http.StatusUnauthorized, request("").Code)
	require.Equal(t, http.StatusOK, request("test-token").Code)
	require.EqualValues(t, 0, calls.Load())
	_, err = application.UpdateModelServices(func(s *config.ModelServices) error {
		s.JevObserveTriage = true
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, request("test-token").Code)
	require.EqualValues(t, 1, calls.Load())
}
