package larkwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nightgopher/easyagent/internal/triage"
)

// Observation runs after relay, with a separate short deadline. It never logs
// message contents, server-provided text, credentials, URLs, or transport errors.
const defaultTriageTimeout = 25 * time.Second

// Observation is best effort: never queue messages behind a slow observer.
// Only Run supplies a lifetime context; standalone Poll does not start work.
func (w *Watch) scheduleObservation(ctx context.Context, items []sighting) {
	if ctx == nil || ctx.Err() != nil || strings.TrimSpace(w.cfg.APIKey) == "" {
		return
	}
	w.observeMu.Lock()
	defer w.observeMu.Unlock()
	if w.observeDone != nil || ctx.Err() != nil {
		return
	}
	done := make(chan struct{})
	w.observeDone = done
	go func() {
		defer func() {
			w.observeMu.Lock()
			w.observeDone = nil
			close(done)
			w.observeMu.Unlock()
		}()
		w.observeTriage(ctx, items)
	}()
}

func (w *Watch) waitObservation() {
	w.observeMu.Lock()
	done := w.observeDone
	w.observeMu.Unlock()
	if done != nil {
		<-done
	}
}

func (w *Watch) observeTriage(ctx context.Context, items []sighting) {
	if strings.TrimSpace(w.cfg.APIKey) == "" {
		return
	}
	u, err := url.Parse(w.cfg.CoreURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		w.log.Warn("triage observation unavailable", "cause", "invalid endpoint")
		return
	}
	timeout := w.cfg.TriageTimeout
	if timeout <= 0 {
		timeout = defaultTriageTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	settings, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(w.cfg.CoreURL, "/")+"/settings/model-services", nil)
	if err != nil {
		w.log.Warn("triage observation unavailable", "cause", "settings request")
		return
	}
	settings.Header.Set("Authorization", "Bearer "+w.cfg.APIKey)
	resp, err := client.Do(settings)
	if err != nil {
		w.log.Warn("triage observation unavailable", "cause", "settings request failed")
		return
	}
	var config struct {
		Enabled *bool `json:"jev_observe_triage"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&config)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || decodeErr != nil || config.Enabled == nil {
		w.log.Warn("triage observation unavailable", "cause", "settings response")
		return
	}
	if !*config.Enabled {
		return
	}
	type message struct {
		From    string `json:"from"`
		Chat    string `json:"chat"`
		Content string `json:"content"`
	}
	var payload struct {
		Messages []message `json:"messages"`
	}
	for _, s := range items {
		chat := s.chat.Name
		if chat == "" {
			chat = s.chat.ChatID
		}
		for _, m := range s.msgs {
			payload.Messages = append(payload.Messages, message{From: senderLabel(m), Chat: chat, Content: m.Content})
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		w.log.Warn("triage observation unavailable", "cause", "encode")
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(w.cfg.CoreURL, "/")+"/triage", bytes.NewReader(body))
	if err != nil {
		w.log.Warn("triage observation unavailable", "cause", "request")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+w.cfg.APIKey)
	// Never forward messages or credentials to a redirect target.
	resp, err = client.Do(req)
	if err != nil {
		w.log.Warn("triage observation unavailable", "cause", "request failed")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		w.log.Warn("triage observation unavailable", "cause", "http status", "status", resp.StatusCode)
		return
	}
	var result struct {
		NeedsOwner *float64 `json:"needs_owner"`
		Confidence *float64 `json:"confidence"`
		Category   string   `json:"category"`
		Reason     string   `json:"reason"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		w.log.Warn("triage observation unavailable", "cause", "invalid response")
		return
	}
	if result.Reason != "" {
		w.log.Warn("triage observation unavailable", "cause", "judge unavailable", "event", requestID(items))
		return
	}
	if result.NeedsOwner == nil || *result.NeedsOwner <= 0 || *result.NeedsOwner > 1 || result.Confidence == nil || *result.Confidence < 0 || *result.Confidence > 1 {
		w.log.Warn("triage observation unavailable", "cause", "invalid response", "event", requestID(items))
		return
	}
	category := result.Category
	switch category {
	case "work", "approval", "question", "routine", "unknown":
	default:
		category = "unknown"
	}
	w.log.Info("triage observation only; relay unchanged", "event", requestID(items), "needs_owner", *result.NeedsOwner, "threshold", triage.Threshold, "below_threshold", *result.NeedsOwner < triage.Threshold, "category", category, "confidence", *result.Confidence, "messages", len(payload.Messages))
}
