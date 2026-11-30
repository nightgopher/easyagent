package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/nightgopher/easyagent/internal/systemone"
	"github.com/nightgopher/easyagent/internal/triage"
)

// triageRequest is one batch of new messages for the watchdog.
type triageRequest struct {
	Messages []struct {
		From    string `json:"from"`
		Chat    string `json:"chat"`
		Content string `json:"content"`
	} `json:"messages"`
}

// triageResponse reports whether to wake the steward, and with what label.
type triageResponse struct {
	Wake       bool    `json:"wake"`
	NeedsOwner float64 `json:"needs_owner"`
	Category   string  `json:"category"`
	Confidence float64 `json:"confidence"`
	Skipped    bool    `json:"skipped"`
	Reason     string  `json:"reason,omitempty"`
}

// handleTriage lets the watchdog ask whether a batch is worth the steward's
// attention. It reads the live Jev settings, so a model saved from the
// settings page is used by the next poll without a restart. It never fails
// the request: an unusable judge answers wake=true, which is the pre-triage
// behaviour.
func (s *Server) handleTriage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req triageRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid triage request")
		return
	}
	svc := s.app.Config().ModelServices
	if !svc.JevObserveTriage {
		writeJSON(w, triageResponse{Wake: true, Category: string(triage.CategoryUnknown), Reason: "triage disabled"})
		return
	}
	judge := triage.Judge{
		Client: &systemone.Client{BaseURL: svc.JevBaseURL, APIKey: svc.JevAPIKey, Model: svc.JevModel},
		Log:    slog.Default().With("component", "triage"),
	}
	msgs := make([]triage.Message, 0, len(req.Messages))
	for _, m := range req.Messages {
		msgs = append(msgs, triage.Message{From: m.From, Chat: m.Chat, Content: m.Content})
	}
	d := judge.Decide(r.Context(), msgs)
	writeJSON(w, triageResponse{
		Wake:       d.Wake,
		NeedsOwner: d.NeedsOwner,
		Category:   string(d.Category),
		Confidence: d.Confidence,
		Skipped:    d.Skipped,
		Reason:     d.Reason,
	})
}
