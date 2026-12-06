package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nightgopher/easyagent/sdk/ai"
)

func TestOpenAIResponsesURL(t *testing.T) {
	cases := []struct {
		base string
		want string
	}{
		{"", "https://api.openai.com/v1/responses"},
		{"https://api.openai.com", "https://api.openai.com/v1/responses"},
		{"https://api.openai.com/v1", "https://api.openai.com/v1/responses"},
		{"https://api.openai.com/v1/", "https://api.openai.com/v1/responses"},
		{"https://example.com/proxy/v1/responses", "https://example.com/proxy/v1/responses"},
	}
	for _, tc := range cases {
		p := NewOpenAIResponsesProvider("sk-test", tc.base)
		if got := p.responsesURL(); got != tc.want {
			t.Errorf("base=%q: got %q, want %q", tc.base, got, tc.want)
		}
	}
}

func TestOpenAIResponsesStreamTextAndToolCall(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: response.output_text.delta\n")
		fmt.Fprint(w, `data: {"type":"response.output_text.delta","delta":"hello "}`+"\n\n")
		fmt.Fprint(w, "event: response.output_text.delta\n")
		fmt.Fprint(w, `data: {"type":"response.output_text.delta","delta":"world"}`+"\n\n")
		fmt.Fprint(w, "event: response.completed\n")
		fmt.Fprint(w, `data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}`+"\n\n")
	}))
	defer srv.Close()

	p := NewOpenAIResponsesProvider("sk-my-key", srv.URL)
	stream, err := p.Stream(context.Background(), ai.StreamRequest{
		Model:    ai.Model{ID: "gpt-5.2", Provider: "openai-responses"},
		System:   "be concise",
		Messages: []ai.Message{ai.UserMessage{Content: []ai.ContentBlock{{Type: "text", Text: "hi"}}}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	for range stream.Events() {
	}
	res, err := stream.Result()
	if err != nil {
		t.Fatalf("Result: %v", err)
	}
	if gotAuth != "Bearer sk-my-key" {
		t.Fatalf("auth=%q", gotAuth)
	}
	if gotPath != "/v1/responses" {
		t.Fatalf("path=%q", gotPath)
	}
	if _, hasReasoning := gotBody["reasoning"]; hasReasoning {
		t.Fatalf("expected no reasoning field when thinking is unset, got %v", gotBody["reasoning"])
	}
	if res.Text != "hello world" {
		t.Fatalf("text=%q, want hello world", res.Text)
	}
	if res.Usage.InputTokens != 10 || res.Usage.OutputTokens != 5 {
		t.Fatalf("unexpected usage: %+v", res.Usage)
	}
}
