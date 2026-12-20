package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/nightgopher/easyagent/internal/extagent"
)

func (s *Server) listExternalAgents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"agents": s.app.ExternalAgents().List(r.Context()),
	})
}

func (s *Server) updateExternalAgent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if err := s.app.ExternalAgents().SetEnabled(id, body.Enabled); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status, err := s.app.ExternalAgents().Check(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, status)
}

func (s *Server) checkExternalAgent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	status, err := s.app.ExternalAgents().Check(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, status)
}

func (s *Server) runExternalAgent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req extagent.RunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	req.AgentID = id
	res, err := s.app.ExternalAgents().Run(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, res)
}
