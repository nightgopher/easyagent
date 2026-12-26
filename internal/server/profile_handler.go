package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/nightgopher/easyagent/internal/profile"
)

// ── JSON Response Types ───────────────────────────────────────────────────

type profileFactJSON struct {
	Key         string    `json:"key"`
	Value       string    `json:"value"`
	Source      string    `json:"source"`
	Updated     time.Time `json:"updated"`
	AccessCount int       `json:"access_count"`
}

type profileCategoryJSON struct {
	Name  string            `json:"name"`
	Label string            `json:"label"`
	Count int               `json:"count"`
	Facts []profileFactJSON `json:"facts"`
}

type profileResponse struct {
	Categories []profileCategoryJSON `json:"categories"`
	Summary    string                `json:"summary"`
	TotalFacts int                   `json:"total_facts"`
}

// categoryLabels maps internal category names to human-readable labels.
var categoryLabels = map[string]string{
	profile.CategoryCoding:  "开发",
	profile.CategoryMusic:   "音乐",
	profile.CategoryGeneral: "通用",
}

// ── Route Registration ────────────────────────────────────────────────────

// registerProfileRoutes adds user profile endpoints to the given mux.
func (s *Server) registerProfileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /profile", s.profileGet)
	mux.HandleFunc("PUT /profile", s.profileEdit)
	mux.HandleFunc("DELETE /profile", s.profileEdit)
}

// ── Handlers ──────────────────────────────────────────────────────────────

func (s *Server) profileGet(w http.ResponseWriter, r *http.Request) {
	ps := s.app.Profile()
	if ps == nil {
		writeJSON(w, profileResponse{
			Categories: []profileCategoryJSON{},
			Summary:    "",
			TotalFacts: 0,
		})
		return
	}

	allFacts := ps.AllFacts()
	var categories []profileCategoryJSON
	total := 0

	// Use a deterministic order: coding, music, general, then any others
	order := []string{profile.CategoryCoding, profile.CategoryMusic, profile.CategoryGeneral}
	seen := make(map[string]bool)
	for _, cat := range order {
		seen[cat] = true
		if facts, ok := allFacts[cat]; ok {
			categories = append(categories, buildCategoryJSON(cat, facts))
			total += len(facts)
		}
	}
	for cat, facts := range allFacts {
		if !seen[cat] {
			categories = append(categories, buildCategoryJSON(cat, facts))
			total += len(facts)
		}
	}

	writeJSON(w, profileResponse{
		Categories: categories,
		Summary:    ps.Summary(),
		TotalFacts: total,
	})
}

func (s *Server) profileEdit(w http.ResponseWriter, r *http.Request) {
	ps := s.app.Profile()
	if ps == nil {
		writeError(w, http.StatusServiceUnavailable, "profile store not configured")
		return
	}

	var body struct {
		Category string    `json:"category"`
		Key      string    `json:"key"`
		Updated  time.Time `json:"updated"`
		Value    string    `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if body.Category == "" || body.Key == "" {
		writeError(w, http.StatusBadRequest, "category and key are required")
		return
	}

	var value *string
	if r.Method == http.MethodPut {
		body.Value = strings.TrimSpace(body.Value)
		if body.Value == "" || body.Updated.IsZero() {
			writeError(w, http.StatusBadRequest, "value and updated are required")
			return
		}
		value = &body.Value
	} else if body.Updated.IsZero() {
		// Older clients did not send a revision on deletion.
		ps.Remove(body.Category, body.Key)
		writeJSON(w, map[string]string{"status": "ok"})
		return
	}
	switch err := ps.EditFact(body.Category, body.Key, body.Updated, value); err {
	case profile.ErrFactChanged:
		writeError(w, http.StatusConflict, "这条记忆有变化，请刷新后再修改")
	case nil:
		writeJSON(w, map[string]string{"status": "ok"})
	default:
		writeError(w, http.StatusInternalServerError, "未能保存记忆，请重试")
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────

func buildCategoryJSON(cat string, facts []profile.Fact) profileCategoryJSON {
	label := categoryLabels[cat]
	if label == "" {
		label = cat
	}

	jsonFacts := make([]profileFactJSON, len(facts))
	for i, f := range facts {
		jsonFacts[i] = profileFactJSON{
			Key:         f.Key,
			Value:       f.Value,
			Source:      f.Source,
			Updated:     f.Updated,
			AccessCount: f.AccessCount,
		}
	}

	return profileCategoryJSON{
		Name:  cat,
		Label: label,
		Count: len(facts),
		Facts: jsonFacts,
	}
}
