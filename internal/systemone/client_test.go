package systemone

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The response shape is taken from the gateway's own protocol test, so this
// pins the fields a triage step reads.
const sample = `{"model":"jev-1.13.0","answers":{"urgent":{"type":"noul","noul":0.93},"team":{"type":"choice","choice":"billing","probabilities":{"billing":0.7,"technical":0.3}}},"usage":{"input_tokens":21}}`

func TestJudgeSendsTypedQuestionsAndParsesAnswers(t *testing.T) {
	var got Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/systemone" {
			t.Errorf("path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("auth: %q", r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(w, sample)
	}))
	defer srv.Close()

	c := Client{BaseURL: srv.URL + "/", APIKey: "k"}
	out, err := c.Judge(context.Background(), Request{
		State: map[string]any{"from": "boss", "text": "sign this"},
		Questions: map[string]Question{
			"urgent": {Type: "noul", Instructions: "Does this need the owner?"},
			"team":   {Type: "choice", Criteria: map[string]string{"billing": "money", "technical": "software"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != DefaultModel {
		t.Errorf("model defaulted to %q", got.Model)
	}
	if out.Answers["urgent"].Noul != 0.93 || out.Answers["team"].Choice != "billing" || out.Answers["team"].Probabilities["technical"] != 0.3 {
		t.Errorf("answers: %+v", out.Answers)
	}
}

func TestJudgeBaseURLPaths(t *testing.T) {
	for _, tc := range []struct {
		base string
		want string
	}{
		{"", "/v1/systemone"},
		{"/", "/v1/systemone"},
		{"/v1", "/v1/systemone"},
		{"/v1/", "/v1/systemone"},
		{"/gateway", "/gateway/v1/systemone"},
		{"/gateway/v1/", "/gateway/v1/systemone"},
		{"/gatewayv1", "/gatewayv1/v1/systemone"},
	} {
		t.Run(tc.base, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.want {
					t.Errorf("path = %q, want %q", r.URL.Path, tc.want)
				}
				_, _ = io.WriteString(w, `{"answers":{}}`)
			}))
			defer srv.Close()
			if _, err := (Client{BaseURL: srv.URL + tc.base}).Judge(context.Background(), Request{}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestJudgeReportsSpentQuotaWithoutRetrying(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "52")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"free usage limit"}`)
	}))
	defer srv.Close()

	_, err := Client{BaseURL: srv.URL, Model: "jev-1.13-free"}.Judge(context.Background(), Request{State: "x", Questions: map[string]Question{"q": {Type: "noul"}}})
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != 429 || httpErr.RetryAfter != "52" {
		t.Fatalf("want 429 with Retry-After, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("a 429 must not be retried or escalated to a paid model: %d calls", calls)
	}
}

func TestJudgeFailsWhenNotConfigured(t *testing.T) {
	_, err := Client{}.Judge(context.Background(), Request{State: "x", Questions: map[string]Question{"q": {Type: "noul"}}})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}

func TestJudgeRejectsIncompleteAndInvalidAnswers(t *testing.T) {
	cases := []string{
		`{"answers":{}}`,
		`{"answers":{"q":{"type":"noul"}}}`,
		`{"answers":{"q":{"type":"noul","noul":null}}}`,
		`{"answers":{"q":{"type":"choice","noul":0.1}}}`,
		`{"answers":{"q":{"type":"noul","noul":-0.1}}}`,
		`{"answers":{"q":{"type":"noul","noul":1.1}}}`,
	}
	for _, body := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, body) }))
		_, err := Client{BaseURL: srv.URL}.Judge(context.Background(), Request{Questions: map[string]Question{"q": {Type: "noul"}}})
		srv.Close()
		if err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestJudgeChoiceValidation(t *testing.T) {
	for _, body := range []string{
		`{"answers":{"q":{"type":"choice","choice":"x"}}}`,
		`{"answers":{"q":{"type":"choice","choice":"x","probabilities":{"x":null}}}}`,
		`{"answers":{"q":{"type":"choice","choice":"x","probabilities":{"x":0.2,"y":2}}}}`,
		`{"answers":{"q":{"type":"choice","choice":"z","probabilities":{"z":0.2}}}}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, body) }))
		_, err := Client{BaseURL: srv.URL}.Judge(context.Background(), Request{Questions: map[string]Question{"q": {Type: "choice", Criteria: map[string]string{"x": "X"}}}})
		srv.Close()
		if err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestJudgeNoRedirectOrSensitiveErrors(t *testing.T) {
	leaked := false
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer dest.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", dest.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
		_, _ = io.WriteString(w, "secret-response")
	}))
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }
	_, err := (Client{BaseURL: srv.URL, APIKey: "secret-key", HTTP: client}).Judge(context.Background(), Request{State: "secret-message"})
	if err == nil || leaked || strings.Contains(err.Error(), "secret") {
		t.Fatalf("redirect or leak: %v, %v", leaked, err)
	}
	if client.CheckRedirect == nil {
		t.Fatal("mutated caller client")
	}
	for _, endpoint := range []string{"http://user:secret@localhost:1234", "http://example.com", "://secret"} {
		_, err = (Client{BaseURL: endpoint}).Judge(context.Background(), Request{})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("endpoint leaked: %v", err)
		}
	}
}

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("secret-transport")
}

func TestJudgeTransportErrorsAreRedacted(t *testing.T) {
	_, err := (Client{BaseURL: "https://example.com/private-secret", HTTP: &http.Client{Transport: failingTransport{}}}).Judge(context.Background(), Request{State: "secret-state"})
	if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "example.com") {
		t.Fatalf("transport error leaked details: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = (Client{BaseURL: "https://example.com", HTTP: &http.Client{Transport: failingTransport{}}}).Judge(ctx, Request{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestJudgeScoreValidation(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"answers":{"q":{"type":"score","score":1.43,"probabilities":{"1":0.57,"2":0.43}}}}`, true},
		{`{"answers":{"q":{"type":"score"}}}`, false},
		{`{"answers":{"q":{"type":"score","score":1,"probabilities":{"1":-1}}}}`, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, tc.body) }))
		_, err := (Client{BaseURL: srv.URL}).Judge(context.Background(), Request{Questions: map[string]Question{"q": {Type: "score"}}})
		srv.Close()
		if (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.body, err)
		}
	}
}

func TestJudgeResponseLimitAndRedaction(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status int
	}{
		{strings.Repeat(" ", maxResponse+1), 200},
		{`secret-response`, 200},
		{`secret-response`, 500},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		_, err := (Client{BaseURL: srv.URL}).Judge(context.Background(), Request{})
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "secret-response") {
			t.Fatalf("response leaked: %v", err)
		}
		var he *HTTPError
		if errors.As(err, &he) && he.Body != "" {
			t.Fatal("HTTPError contains response body")
		}
	}
}

func TestJudgeRejectsResponsesWithoutAnswers(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `not json`, `{"answers":null}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, body) }))
		_, err := Client{BaseURL: srv.URL}.Judge(context.Background(), Request{State: "x", Questions: map[string]Question{"q": {Type: "noul"}}})
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "unexpected response") {
			t.Errorf("%q: want unexpected response error, got %v", body, err)
		}
	}
}
