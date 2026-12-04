package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/companions"
)

func (s *Server) companionsStatus(w http.ResponseWriter, r *http.Request) {
	prober := companions.Prober{}
	if s.companionProber != nil {
		prober = *s.companionProber
	}
	if len(prober.SkillDirs) == 0 && prober.HomeDir == "" {
		prober.SkillDirs = s.app.GlobalSkillDirs()
	}
	snap := prober.Probe(r.Context())
	if len(snap.QuietFolders) > 0 {
		existingPaths := map[string]bool{}
		if sources, err := s.app.Agents().ListSources(r.Context()); err == nil {
			for _, src := range sources {
				existingPaths[cleanHostPath(src.Path)] = true
			}
		}
		for i := range snap.QuietFolders {
			if existingPaths[cleanHostPath(snap.QuietFolders[i].Path)] {
				snap.QuietFolders[i].AlreadyAdded = true
			}
		}
	}
	writeJSON(w, snap)
}

func cleanHostPath(p string) string {
	cleaned := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		return resolved
	}
	return cleaned
}

func (s *Server) builtinAgentPresets(w http.ResponseWriter, r *http.Request) {
	items, err := s.app.Agents().ListBuiltinPresetStatuses(r.Context())
	if err != nil {
		agentDataError(w, err)
		return
	}
	writeJSON(w, map[string]any{"presets": items})
}

func (s *Server) installBuiltinAgentPreset(w http.ResponseWriter, r *http.Request) {
	presetID := r.PathValue("preset")
	var opts agentdata.InstallBuiltinPresetOptions
	if r.Body != nil {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024))
		d.DisallowUnknownFields()
		if err := d.Decode(&opts); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid configuration JSON")
			return
		}
	}
	agent, err := s.app.Agents().InstallBuiltinPreset(r.Context(), presetID, opts)
	if err != nil {
		agentDataError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(agent)
}
