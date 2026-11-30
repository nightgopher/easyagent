package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/stretchr/testify/require"
)

func modelServicesRequest(s *Server, method, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/settings/model-services", strings.NewReader(body))
	w := httptest.NewRecorder()
	s.modelServicesSettings(w, r)
	return w
}

func TestModelServicesSettings(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	get := modelServicesRequest(s, http.MethodGet, "")
	require.Equal(t, 200, get.Code)
	var initial modelServicesView
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &initial))
	require.False(t, initial.JevObserveTriage)

	put := modelServicesRequest(s, http.MethodPut, `{"jev_model":"jev","jev_base_url":"https://jev.example/v1","jev_api_key":"SECRETJEV","asr_model":"speech","asr_base_url":"https://asr.example","asr_api_key":"SECRETASR","jev_observe_triage":true}`)
	require.Equal(t, 200, put.Code, put.Body.String())
	require.NotContains(t, put.Body.String(), "SECRET")
	get = modelServicesRequest(s, http.MethodGet, "")
	require.NotContains(t, get.Body.String(), "SECRET")
	var view modelServicesView
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &view))
	require.True(t, view.JevAPIKeySet)
	require.True(t, view.ASRAPIKeySet)
	require.True(t, view.JevObserveTriage)

	put = modelServicesRequest(s, http.MethodPut, `{"jev_model":"updated"}`)
	require.Equal(t, 200, put.Code)
	require.Equal(t, "SECRETJEV", s.app.ModelServices().JevAPIKey)
	require.Equal(t, "speech", s.app.ModelServices().ASRModel)

	put = modelServicesRequest(s, http.MethodPut, `{"jev_base_url":"https://other.example","clear_asr_api_key":true}`)
	require.Equal(t, 200, put.Code)
	require.Empty(t, s.app.ModelServices().JevAPIKey)
	require.Empty(t, s.app.ModelServices().ASRAPIKey)
	var fresh config.Config
	fresh.LoadRuntimeOverrides(s.app.Config().DataDir)
	require.Equal(t, "updated", fresh.ModelServices.JevModel)
	require.True(t, fresh.ModelServices.JevObserveTriage)
}

func TestModelServicesValidation(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	for _, body := range []string{
		`{"jev_base_url":"https://user:secret@example.com"}`,
		`{"jev_base_url":"https://example.com/?key=secret"}`,
		`{"jev_base_url":"https://example.com/#secret"}`,
		`{"asr_base_url":"http://example.com"}`,
		`{"asr_base_url":"file:///etc/passwd"}`,
		`{"jev_api_key":"key","clear_jev_api_key":true}`,
		`{"unknown":1}`,
		`{} {}`,
	} {
		t.Run(body, func(t *testing.T) {
			before := s.app.ModelServices()
			res := modelServicesRequest(s, http.MethodPut, body)
			require.Equal(t, 400, res.Code)
			require.Equal(t, before, s.app.ModelServices())
		})
	}
	for _, u := range []string{"", "https://example.com/v1", "http://localhost:1234", "http://127.0.0.1:1234", "http://[::1]:1234"} {
		require.True(t, validModelServiceURL(u), u)
	}
}

func TestModelServicesConcurrentPartialUpdates(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	var wg sync.WaitGroup
	for _, body := range []string{`{"jev_model":"new-jev"}`, `{"asr_model":"new-asr"}`} {
		wg.Add(1)
		go func(body string) {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodPut, "/settings/model-services", bytes.NewBufferString(body))
			w := httptest.NewRecorder()
			s.modelServicesSettings(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("update failed: %d %s", w.Code, w.Body.String())
			}
		}(body)
	}
	wg.Wait()
	require.Equal(t, "new-jev", s.app.ModelServices().JevModel)
	require.Equal(t, "new-asr", s.app.ModelServices().ASRModel)
}
