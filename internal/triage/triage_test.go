package triage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nightgopher/easyagent/internal/systemone"
)

func reply(need float64, category string, confidence float64) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"answers":{"needs_owner":{"type":"noul","noul":%.2f},`+
			`"category":{"type":"choice","choice":%q,"probabilities":{%q:%.2f}}}}`, need, category, category, confidence)
	}
}

var batch = []Message{{From: "boss", Chat: "boss", Content: "sign this contract today"}}

func TestDecideWakesAboveThresholdAndLabelsCategory(t *testing.T) {
	srv := httptest.NewServer(reply(0.91, "approval", 0.9))
	defer srv.Close()
	d := Judge{Client: &systemone.Client{BaseURL: srv.URL}}.Decide(context.Background(), batch)
	if !d.Wake || d.Category != CategoryApproval || d.NeedsOwner != 0.91 || d.Confidence != 0.9 || d.Skipped {
		t.Fatalf("decision: %+v", d)
	}
}

func TestDecideDoesNotSkipBelowThreshold(t *testing.T) {
	srv := httptest.NewServer(reply(0.05, "routine", 0.95))
	defer srv.Close()
	d := Judge{Client: &systemone.Client{BaseURL: srv.URL}}.Decide(context.Background(), batch)
	if !d.Wake || d.Skipped || d.Category != CategoryRoutine || d.NeedsOwner != 0.05 {
		t.Fatalf("decision: %+v", d)
	}
}

func TestDecideAcceptsZeroProbabilityWithoutSkipping(t *testing.T) {
	srv := httptest.NewServer(reply(0, "routine", 0))
	defer srv.Close()
	d := Judge{Client: &systemone.Client{BaseURL: srv.URL}}.Decide(context.Background(), batch)
	if !d.Wake || d.Skipped || d.Reason != "" || d.Category != CategoryRoutine || d.NeedsOwner != 0 || d.Confidence != 0 {
		t.Fatalf("decision: %+v", d)
	}
}

// Every way the model can be unusable must end in Wake. A batch that cannot
// be judged goes to the steward exactly as it would without triage.
func TestDecideFailsOpen(t *testing.T) {
	cases := []struct {
		name   string
		judge  Judge
		reason string
	}{
		{"no client", Judge{}, "not configured"},
		{"empty endpoint", Judge{Client: &systemone.Client{}}, "not configured"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := tc.judge.Decide(context.Background(), batch)
			if !d.Wake || d.Skipped || d.Category != CategoryUnknown || !strings.Contains(d.Reason, tc.reason) {
				t.Fatalf("decision: %+v", d)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		handle http.HandlerFunc
	}{
		{"quota spent", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }},
		{"upstream error", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }},
		{"empty answers", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{}`) }},
		{"garbage", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `not json`) }},
		{"missing needs_owner", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"answers":{"category":{"type":"choice","choice":"routine"}}}`)
		}},
		{"unknown category", reply(0.9, "banana", 0.5)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handle)
			defer srv.Close()
			d := Judge{Client: &systemone.Client{BaseURL: srv.URL}}.Decide(context.Background(), batch)
			if !d.Wake || d.Skipped {
				t.Fatalf("must fail open: %+v", d)
			}
		})
	}
}

func TestDecideEmptyBatchPassesThroughWithoutCalling(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { t.Error("must not call") }))
	defer srv.Close()
	d := Judge{Client: &systemone.Client{BaseURL: srv.URL}}.Decide(context.Background(), nil)
	if !d.Wake || d.Skipped || d.Reason != "empty batch" {
		t.Fatalf("decision: %+v", d)
	}
}

func TestStateCarriesMessagesNotIdentifiers(t *testing.T) {
	var got systemone.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		reply(0.9, "work", 0.9)(w, r)
	}))
	defer srv.Close()
	long := make([]byte, 3000)
	for i := range long {
		long[i] = 'x'
	}
	Judge{Client: &systemone.Client{BaseURL: srv.URL}}.Decide(context.Background(), []Message{{From: "a", Chat: "b", Content: string(long)}})
	state, _ := got.State.(map[string]any)
	items, _ := state["messages"].([]any)
	first, _ := items[0].(map[string]any)
	if content, _ := first["content"].(string); len(content) > 2000+3 {
		t.Errorf("content not truncated: %d", len(content))
	}
	if len(got.Questions) != 2 || got.Questions["needs_owner"].Type != "noul" || got.Questions["category"].Type != "choice" {
		t.Errorf("questions: %+v", got.Questions)
	}
}
