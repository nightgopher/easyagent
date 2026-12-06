package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/nightgopher/easyagent/sdk/ai"
)

// DefaultOpenAIResponsesBaseURL is the default endpoint root for the standard
// OpenAI Responses API (/v1/responses).
const DefaultOpenAIResponsesBaseURL = "https://api.openai.com/v1"

// OpenAIResponsesProvider calls any standard OpenAI Responses API endpoint
// (/v1/responses) using a Bearer API key and optional custom Base URL.
// It shares the Responses wire format and SSE parser with CodexProvider.
type OpenAIResponsesProvider struct {
	thinking ThinkingOptions
	apiKey   string
	baseURL  string
	client   *http.Client
}

// NewOpenAIResponsesProvider builds a universal OpenAI Responses API provider.
func NewOpenAIResponsesProvider(apiKey, baseURL string, options ...ThinkingOptions) *OpenAIResponsesProvider {
	baseURL = sanitizeURL(strings.TrimSpace(baseURL))
	if baseURL == "" {
		baseURL = DefaultOpenAIResponsesBaseURL
	}
	var thinking ThinkingOptions
	if len(options) > 0 {
		thinking = options[0]
	}
	return &OpenAIResponsesProvider{
		thinking: thinking,
		apiKey:   apiKey,
		baseURL:  baseURL,
		client:   newStreamHTTPClient(),
	}
}

func (p *OpenAIResponsesProvider) Name() string { return "openai-responses" }

func (p *OpenAIResponsesProvider) StreamSimple(ctx context.Context, req ai.SimpleStreamRequest) (*ai.EventStream, error) {
	return p.Stream(ctx, ai.StreamRequest{
		Model: req.Model, Messages: req.Messages, System: req.System,
		Tools: req.Tools, MaxTokens: req.MaxTokens, Temperature: req.Temperature,
	})
}

// responsesURL resolves the target /responses endpoint from baseURL:
//   - https://api.openai.com         -> https://api.openai.com/v1/responses
//   - https://api.openai.com/v1      -> https://api.openai.com/v1/responses
//   - https://example.com/v1/responses -> https://example.com/v1/responses
func (p *OpenAIResponsesProvider) responsesURL() string {
	base := strings.TrimRight(p.baseURL, "/")
	if strings.HasSuffix(base, "/responses") {
		return base
	}
	if versionedAPIBase.MatchString(base) {
		return base + "/responses"
	}
	return base + "/v1/responses"
}

func buildOpenAIResponsesRequest(req ai.StreamRequest, thinking ThinkingOptions) (map[string]any, error) {
	// Reuse the Responses wire-format builder from codex.go, then adjust
	// optional reasoning / max_output_tokens fields for general endpoints.
	body, err := buildCodexRequest(req, thinking.Effort)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.System) == "" {
		delete(body, "instructions")
	}
	if len(req.Tools) == 0 {
		delete(body, "tools")
	}
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		body["max_output_tokens"] = *req.MaxTokens
	}
	// Only send reasoning parameters when explicitly enabled or effort is set,
	// so non-reasoning models on /v1/responses do not reject the request.
	if thinking.Mode == "disabled" || (thinking.Effort == "" && thinking.Mode != "enabled") {
		delete(body, "reasoning")
		delete(body, "include")
	} else {
		effort := thinking.Effort
		if effort == "" {
			effort = "medium"
		}
		body["reasoning"] = map[string]any{"effort": effort, "summary": "auto"}
		body["include"] = []string{"reasoning.encrypted_content"}
	}
	return body, nil
}

func (p *OpenAIResponsesProvider) Stream(ctx context.Context, req ai.StreamRequest) (*ai.EventStream, error) {
	if err := p.thinking.Validate(p.Name()); err != nil {
		return nil, err
	}
	idle, err := configuredStreamIdleTimeout()
	if err != nil {
		return nil, err
	}
	maxRetries, err := configuredModelMaxRetries()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.apiKey) == "" {
		return nil, errors.New("OPENAI_API_KEY is empty")
	}

	payload, err := buildOpenAIResponsesRequest(req, p.thinking)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	stream := ai.NewEventStream(128)
	targetURL := p.responsesURL()

	go func() {
		defer stream.Close()
		partial := ai.StreamAssistantMessage{}
		_ = stream.Push(ctx, ai.EventStart{Partial: partial})

		retriesMade := 0
		fail := func(err error) {
			if retriesMade > 0 && ctx.Err() == nil {
				err = fmt.Errorf("模型请求自动重试 %d 次后仍失败: %w", retriesMade, err)
			}
			partial.StopReason = ai.StopReasonError
			partial.ErrorMsg = err.Error()
			_ = stream.Push(context.Background(), ai.EventError{Reason: "error", Error: err.Error()})
			stream.SetResult(partial, err)
		}

		httpRetries := 0
		for attempt := 1; ; attempt++ {
			streamCtx, cancel := context.WithCancel(ctx)
			httpReq, err := http.NewRequestWithContext(streamCtx, http.MethodPost, targetURL, bytes.NewReader(body))
			if err != nil {
				cancel()
				fail(fmt.Errorf("create request: %w", err))
				return
			}
			httpReq.Header.Set("Content-Type", "application/json")
			httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
			httpReq.Header.Set("Accept", "text/event-stream")

			resp, err := p.client.Do(httpReq)
			if err != nil {
				cancel()
				if ctx.Err() == nil && retryableTransportError(err) && httpRetries < maxRetries {
					httpRetries++
					slog.Warn("model request transport error, retrying",
						"provider", p.Name(), "attempt", attempt, "retries", httpRetries, "err", err)
					if _, ok := waitModelRetry(ctx, httpRetries, 0, reportModelRetry(ctx, stream, httpRetries, maxRetries, nil)); ok {
						retriesMade++
						continue
					}
				}
				fail(err)
				return
			}
			if resp.StatusCode != http.StatusOK {
				statusErr := modelHTTPError(resp, p.Name(), p.apiKey)
				_ = resp.Body.Close()
				cancel()
				if statusErr.Retryable() && ctx.Err() == nil && httpRetries < maxRetries {
					httpRetries++
					slog.Warn("model request failed, retrying",
						"provider", p.Name(), "attempt", attempt, "retries", httpRetries,
						"status", resp.StatusCode, "retry_after", statusErr.RetryAfter)
					if _, ok := waitModelRetry(ctx, httpRetries, statusErr.RetryAfter, reportModelRetry(ctx, stream, httpRetries, maxRetries, statusErr)); ok {
						retriesMade++
						continue
					}
					if ctx.Err() != nil {
						fail(ctx.Err())
						return
					}
				}
				fail(statusErr)
				return
			}

			wd := startStreamWatchdog(streamCtx, idle, cancel)
			received, err := handleResponsesSSE(streamCtx, p.Name(), stream, watchedReader{resp.Body, wd}, &partial, wd)
			_ = time.Millisecond
			resp.Body.Close()
			cancel()
			if wd.Tripped() {
				err = wd.idleError(idle, attempt, time.Now(), time.Now())
			}
			if err == nil && received {
				return
			}
			if err == nil {
				err = errors.New("openai-responses 返回了空流")
			}
			fail(err)
			return
		}
	}()

	return stream, nil
}
