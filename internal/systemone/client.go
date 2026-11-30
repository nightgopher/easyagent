// Package systemone speaks Jev's structured-judgement protocol (POST
// /v1/systemone). It is a JSON request, not chat: the answer comes back as
// typed probabilities, which is what a triage step needs.
package systemone

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultModel is the anonymous free tier a gateway serves without a key.
const DefaultModel = "jev-1.13-free"

// Question is one judgement asked about a State. Exactly one of Noul, Choice
// or Score is sent, matching the type.
type Question struct {
	// Type is "noul" (yes/no probability), "choice" (classify) or "score".
	Type string `json:"type"`
	// Instructions tells the model what to judge, in plain language.
	Instructions any `json:"instructions,omitempty"`
	// Criteria names the options. For choice it is an object keyed by option;
	// for score it is the legend from low to high.
	Criteria any `json:"criteria,omitempty"`
}

// Request is the body of one judgement call.
type Request struct {
	Model     string              `json:"model"`
	State     any                 `json:"state"`
	Questions map[string]Question `json:"questions"`
}

// Answer is one resolved question.
type Answer struct {
	Type          string             `json:"type"`
	Noul          float64            `json:"noul,omitempty"`
	Choice        string             `json:"choice,omitempty"`
	Score         float64            `json:"score,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
}

// Response is the body of a successful judgement call.
type Response struct {
	Model   string            `json:"model"`
	Answers map[string]Answer `json:"answers"`
}

// Client calls one System One endpoint.
type Client struct {
	// BaseURL is the service root, e.g. http://127.0.0.1:4001. Empty means
	// Jev is not configured and every call fails with ErrUnavailable.
	BaseURL string
	APIKey  string
	Model   string
	HTTP    *http.Client
}

// ErrUnavailable reports that Jev is not configured on this host. Callers
// treat every failure as "cannot judge" and continue without the answer, so
// this is distinguished only to be described accurately in logs.
var ErrUnavailable = fmt.Errorf("systemone: not configured")

const (
	maxRequest  = 1 << 20
	maxResponse = 2 << 20
	timeout     = 20 * time.Second
)

// Judge sends one request and returns the typed answers.
func (c Client) Judge(ctx context.Context, req Request) (*Response, error) {
	if strings.TrimSpace(c.BaseURL) == "" {
		return nil, ErrUnavailable
	}
	if req.Model == "" {
		req.Model = c.Model
	}
	if req.Model == "" {
		req.Model = DefaultModel
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("systemone: invalid request")
	}
	if len(body) > maxRequest {
		return nil, fmt.Errorf("systemone: request exceeds %d bytes", maxRequest)
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("systemone: invalid endpoint")
	}
	// Plain HTTP is only safe for a local gateway; remote gateways must use TLS.
	ip := net.ParseIP(u.Hostname())
	if u.Scheme == "http" && u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, fmt.Errorf("systemone: remote endpoint requires HTTPS")
	}
	basePath := strings.TrimRight(u.Path, "/")
	if strings.HasSuffix(basePath, "/v1") {
		u.Path = basePath + "/systemone"
	} else {
		u.Path = basePath + "/v1/systemone"
	}
	u.RawPath = ""
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("systemone: invalid endpoint")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if c.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	client := http.Client{}
	if c.HTTP != nil {
		client = *c.HTTP
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("systemone: request canceled: %w", ctx.Err())
		}
		return nil, fmt.Errorf("systemone: request failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("systemone: read response failed")
	}
	if len(data) > maxResponse {
		return nil, fmt.Errorf("systemone: response exceeds %d bytes", maxResponse)
	}
	// The free tier's quota is enforced upstream and surfaces as 429. Report
	// it as-is; a caller that falls back to a paid model on 429 would spend
	// money the user did not choose to.
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retryAfter := resp.Header.Get("Retry-After")
		if n, err := strconv.ParseUint(retryAfter, 10, 32); err == nil {
			retryAfter = strconv.FormatUint(n, 10)
		} else if t, err := http.ParseTime(retryAfter); err == nil {
			retryAfter = t.UTC().Format(http.TimeFormat)
		} else {
			retryAfter = ""
		}
		return nil, &HTTPError{Status: resp.StatusCode, RetryAfter: retryAfter}
	}
	var out Response
	var raw struct {
		Answers map[string]json.RawMessage `json:"answers"`
	}
	if json.Unmarshal(data, &out) != nil || json.Unmarshal(data, &raw) != nil || raw.Answers == nil {
		return nil, fmt.Errorf("systemone: unexpected response")
	}
	for name, question := range req.Questions {
		var a struct {
			Type          string              `json:"type"`
			Noul          *float64            `json:"noul"`
			Choice        *string             `json:"choice"`
			Score         *float64            `json:"score"`
			Probabilities map[string]*float64 `json:"probabilities"`
		}
		if json.Unmarshal(raw.Answers[name], &a) != nil || a.Type != question.Type {
			return nil, fmt.Errorf("systemone: unexpected response")
		}
		validProbability := func(p *float64) bool { return p != nil && !math.IsNaN(*p) && !math.IsInf(*p, 0) && *p >= 0 && *p <= 1 }
		for _, p := range a.Probabilities {
			if !validProbability(p) {
				return nil, fmt.Errorf("systemone: unexpected response")
			}
		}
		switch a.Type {
		case "noul":
			if !validProbability(a.Noul) {
				return nil, fmt.Errorf("systemone: unexpected response")
			}
		case "choice":
			if a.Choice == nil || *a.Choice == "" || !validProbability(a.Probabilities[*a.Choice]) {
				return nil, fmt.Errorf("systemone: unexpected response")
			}
			if question.Criteria != nil {
				encoded, err := json.Marshal(question.Criteria)
				var options map[string]json.RawMessage
				if err != nil || json.Unmarshal(encoded, &options) != nil || options[*a.Choice] == nil {
					return nil, fmt.Errorf("systemone: unexpected response")
				}
			}
		case "score":
			if a.Score == nil || math.IsNaN(*a.Score) || math.IsInf(*a.Score, 0) {
				return nil, fmt.Errorf("systemone: unexpected response")
			}
		default:
			return nil, fmt.Errorf("systemone: unexpected response")
		}
	}
	return &out, nil
}

// HTTPError is a non-2xx reply. Status 429 means the free quota is spent.
type HTTPError struct {
	Status     int
	RetryAfter string
	Body       string
}

func (e *HTTPError) Error() string {
	if e.Status == http.StatusTooManyRequests {
		return "systemone: rate limited (429), free quota may be spent"
	}
	return fmt.Sprintf("systemone: status %d", e.Status)
}
