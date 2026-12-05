package providers

import (
	"context"
	"fmt"
	"github.com/nightgopher/easyagent/sdk/ai"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestPrivacyRealProviderWire(t *testing.T) {
	for _, kind := range []string{"openai", "anthropic", "codex", "deepv"} {
		t.Run(kind, func(t *testing.T) {
			secret := "sk-abcdefghijklmnop"
			saw := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, _ := io.ReadAll(r.Body)
				if strings.Contains(string(data), secret) {
					t.Error("credential reached provider")
				}
				token := regexp.MustCompile(`\{\{EA_SECRET_[0-9a-f]{32}\}\}`).FindString(string(data))
				if token == "" {
					t.Errorf("placeholder missing from %s", data)
					w.WriteHeader(500)
					return
				}
				saw = true
				w.Header().Set("Content-Type", "text/event-stream")
				switch kind {
				case "openai":
					fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", textChunk(token), finishChunk("stop"))
				case "anthropic":
					fmt.Fprintf(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":1}}}\n\nevent: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":%q}}\n\nevent: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", token)
				case "codex":
					for _, e := range []codexEvent{{"response.created", `{"type":"response.created","response":{"id":"r"}}`}, textStartEvent("msg_1"), textDeltaEvent(token), textDoneEvent(token), messageDoneEvent(token), responseCompletedEvent()} {
						fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Event, e.Data)
					}
				case "deepv":
					fmt.Fprintf(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":%q}]},\"finishReason\":\"STOP\"}]}\n\ndata: [DONE]\n\n", token)
				}
			}))
			defer srv.Close()
			var inner Provider
			switch kind {
			case "openai":
				inner = NewOpenAIProvider("fixture", srv.URL)
			case "anthropic":
				inner = NewAnthropicProvider("fixture", srv.URL)
			case "codex":
				p := NewCodexProvider("account", &codexTokenSource{token: "fixture"})
				p.baseURL = srv.URL
				inner = p
			case "deepv":
				inner = NewDeepVProvider(srv.URL, &deepVTestTokens{token: "fixture"})
			}
			stream, err := (&PrivacyProvider{Inner: inner}).Stream(context.Background(), ai.StreamRequest{Model: ai.Model{ID: "test"}, Messages: []ai.Message{ai.NewTextUserMessage("private " + secret)}})
			if err != nil {
				t.Fatal(err)
			}
			for e := range stream.Events() {
				if ev, ok := e.(ai.EventError); ok {
					t.Errorf("event error %s", ev.Error)
				}
			}
			msg, err := stream.Result()
			if err != nil {
				t.Fatal(err)
			}
			if !saw || msg.Text != secret {
				t.Fatalf("wrong response: saw=%v text=%q", saw, msg.Text)
			}
		})
	}
}
