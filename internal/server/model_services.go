package server

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/nightgopher/easyagent/sdk/config"
)

type modelServicesView struct {
	JevModel         string `json:"jev_model"`
	JevBaseURL       string `json:"jev_base_url"`
	JevAPIKeySet     bool   `json:"jev_api_key_set"`
	ASRModel         string `json:"asr_model"`
	ASRBaseURL       string `json:"asr_base_url"`
	ASRAPIKeySet     bool   `json:"asr_api_key_set"`
	JevObserveTriage bool   `json:"jev_observe_triage"`
}

type modelServicesUpdate struct {
	JevModel       *string `json:"jev_model"`
	JevBaseURL     *string `json:"jev_base_url"`
	JevAPIKey      *string `json:"jev_api_key"`
	ClearJevAPIKey bool    `json:"clear_jev_api_key"`
	ASRModel       *string `json:"asr_model"`
	ASRBaseURL     *string `json:"asr_base_url"`
	ASRAPIKey      *string `json:"asr_api_key"`
	ClearASRAPIKey bool    `json:"clear_asr_api_key"`
	// True explicitly consents to sending observed messages to the configured Jev upstream.
	JevObserveTriage *bool `json:"jev_observe_triage"`
}

func modelServicesResponse(m config.ModelServices) modelServicesView {
	return modelServicesView{m.JevModel, m.JevBaseURL, m.JevAPIKey != "", m.ASRModel, m.ASRBaseURL, m.ASRAPIKey != "", m.JevObserveTriage}
}

// Service credentials may be sent only over HTTPS or to a loopback HTTP server.
// Reject URL userinfo, queries and fragments so settings cannot hide credentials.
func validModelServiceURL(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

// modelServicesSettings handles both GET and PUT; route registration is kept in server.go.
func (s *Server) modelServicesSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, modelServicesResponse(s.app.ModelServices()))
		return
	}
	if r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var input modelServicesUpdate
	if !decodeAgentJSON(w, r, &input) {
		return
	}
	bad := errors.New("invalid model service settings")
	if input.JevBaseURL != nil {
		*input.JevBaseURL = strings.TrimSpace(*input.JevBaseURL)
		if !validModelServiceURL(*input.JevBaseURL) {
			writeError(w, http.StatusBadRequest, bad.Error())
			return
		}
	}
	if input.ASRBaseURL != nil {
		*input.ASRBaseURL = strings.TrimSpace(*input.ASRBaseURL)
		if !validModelServiceURL(*input.ASRBaseURL) {
			writeError(w, http.StatusBadRequest, bad.Error())
			return
		}
	}
	if (input.ClearJevAPIKey && input.JevAPIKey != nil && *input.JevAPIKey != "") || (input.ClearASRAPIKey && input.ASRAPIKey != nil && *input.ASRAPIKey != "") {
		writeError(w, http.StatusBadRequest, bad.Error())
		return
	}
	cfg, err := s.app.UpdateModelServices(func(m *config.ModelServices) error {
		if input.JevModel != nil {
			m.JevModel = strings.TrimSpace(*input.JevModel)
		}
		if input.ASRModel != nil {
			m.ASRModel = strings.TrimSpace(*input.ASRModel)
		}
		if input.JevBaseURL != nil && *input.JevBaseURL != m.JevBaseURL {
			m.JevBaseURL = *input.JevBaseURL
			m.JevAPIKey = ""
		}
		if input.ASRBaseURL != nil && *input.ASRBaseURL != m.ASRBaseURL {
			m.ASRBaseURL = *input.ASRBaseURL
			m.ASRAPIKey = ""
		}
		if input.JevAPIKey != nil && *input.JevAPIKey != "" {
			m.JevAPIKey = *input.JevAPIKey
		}
		if input.ASRAPIKey != nil && *input.ASRAPIKey != "" {
			m.ASRAPIKey = *input.ASRAPIKey
		}
		if input.ClearJevAPIKey {
			m.JevAPIKey = ""
		}
		if input.ClearASRAPIKey {
			m.ASRAPIKey = ""
		}
		if input.JevObserveTriage != nil {
			m.JevObserveTriage = *input.JevObserveTriage
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save model service settings")
		return
	}
	writeJSON(w, modelServicesResponse(cfg.ModelServices))
}
