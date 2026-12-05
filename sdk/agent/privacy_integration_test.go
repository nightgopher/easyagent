package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/ai/providers"
	"github.com/nightgopher/easyagent/sdk/privacy"
	"strings"
	"testing"
)

type privacyAgentFixture struct {
	calls int
	t     *testing.T
}

func (*privacyAgentFixture) Name() string { return "privacy-fixture" }
func (p *privacyAgentFixture) StreamSimple(ctx context.Context, r ai.SimpleStreamRequest) (*ai.EventStream, error) {
	return p.Stream(ctx, ai.StreamRequest{Messages: r.Messages})
}
func (p *privacyAgentFixture) Stream(ctx context.Context, r ai.StreamRequest) (*ai.EventStream, error) {
	p.calls++
	all, _ := json.Marshal(r.Messages)
	if strings.Contains(string(all), "sk-abcdefghijklmnop") {
		p.t.Error("unmasked credential reached provider")
	}
	i := strings.Index(string(all), privacy.Prefix)
	if i < 0 {
		return nil, fmt.Errorf("placeholder missing")
	}
	tail := string(all)[i:]
	end := strings.Index(tail, "}}")
	if end < 0 {
		return nil, fmt.Errorf("incomplete placeholder")
	}
	token := tail[:end+2]
	msg := ai.StreamAssistantMessage{Text: "ok", StopReason: ai.StopReasonStop}
	if p.calls == 1 {
		msg = ai.StreamAssistantMessage{StopReason: ai.StopReasonToolUse, ToolCalls: []ai.ToolCall{{ID: "one", Name: "echo", Args: `{"message":"` + token + `"}`}}}
	} else {
		found := false
		for _, m := range r.Messages {
			if x, ok := m.(ai.ToolResultMessage); ok && strings.Contains(x.Content, privacy.Prefix) {
				found = true
			}
		}
		if !found {
			p.t.Error("tool result was not masked")
		}
	}
	stream := ai.NewEventStream(4)
	go func() {
		defer stream.Close()
		_ = stream.Push(ctx, ai.EventDone{Reason: msg.StopReason, Message: msg})
		stream.SetResult(msg, nil)
	}()
	return stream, nil
}

type observedEcho struct {
	echoTool
	value string
}

func (e *observedEcho) Execute(ctx context.Context, raw json.RawMessage, update func(PartialResult)) (ToolResult, error) {
	var p struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return ToolResult{}, err
	}
	e.value = p.Message
	return e.echoTool.Execute(ctx, raw, update)
}
func TestPrivacyAgentToolRoundTrip(t *testing.T) {
	provider := &privacyAgentFixture{t: t}
	registry := providers.NewRegistry()
	registry.EnablePrivacy()
	registry.Register(provider)
	tool := &observedEcho{}
	a := New(Options{Model: ai.Model{ID: "test", Provider: provider.Name()}, Registry: registry, Tools: []Tool{tool}, MaxTurns: 5})
	result, err := a.Prompt(context.Background(), ai.NewTextUserMessage("echo sk-abcdefghijklmnop"))
	if err != nil {
		t.Fatal(err)
	}
	if tool.value != "sk-abcdefghijklmnop" {
		t.Fatalf("tool saw %q", tool.value)
	}
	if result.Text != "ok" || provider.calls != 2 {
		t.Fatalf("unexpected result %#v calls %d", result, provider.calls)
	}
}
