package server

import (
	"net/http"
	"path/filepath"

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
