package providers

import (
	"context"
	"encoding/json"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/privacy"
	"strconv"
	"strings"
	"testing"
)

type privacyFixture struct{ received ai.StreamRequest }

func (*privacyFixture) Name() string { return "fixture" }
func (f *privacyFixture) StreamSimple(ctx context.Context, r ai.SimpleStreamRequest) (*ai.EventStream, error) {
	return f.Stream(ctx, ai.StreamRequest{Messages: r.Messages})
}
func (f *privacyFixture) Stream(ctx context.Context, r ai.StreamRequest) (*ai.EventStream, error) {
	f.received = r
	text := r.Messages[0].(ai.UserMessage).Content[0].Text
	i := strings.Index(text, privacy.Prefix)
	token := text[i : strings.Index(text[i:], "}}")+i+2]
	raw := `{"path":"` + token + `"}`
	msg := ai.StreamAssistantMessage{Text: token, ToolCalls: []ai.ToolCall{{ID: "1", Name: "read", Args: raw}}, StopReason: ai.StopReasonToolUse}
	s := ai.NewEventStream(16)
	go func() {
		defer s.Close()
		for _, part := range []string{token[:5], token[5:18], token[18:]} {
			_ = s.Push(ctx, ai.EventTextDelta{Delta: part})
		}
		_ = s.Push(ctx, ai.EventTextEnd{Text: token})
		_ = s.Push(ctx, ai.EventToolCallDelta{Delta: raw})
		_ = s.Push(ctx, ai.EventToolCallEnd{ToolCall: msg.ToolCalls[0]})
		_ = s.Push(ctx, ai.EventDone{Message: msg, Reason: msg.StopReason})
		s.SetResult(msg, nil)
	}()
	return s, nil
}
func TestPrivacyProviderMasksAndRestores(t *testing.T) {
	f := &privacyFixture{}
	p := &PrivacyProvider{Inner: f}
	secret := "sk-abcdefghijklmnop"
	original := ai.NewTextUserMessage("test " + secret)
	stream, err := p.Stream(context.Background(), ai.StreamRequest{Messages: []ai.Message{original}})
	if err != nil {
		t.Fatal(err)
	}
	var delta string
	var done ai.StreamAssistantMessage
	for ev := range stream.Events() {
		switch e := ev.(type) {
		case ai.EventTextDelta:
			delta += e.Delta
		case ai.EventDone:
			done = e.Message
		case ai.EventError:
			t.Fatalf("unexpected error %s", e.Error)
		}
	}
	if strings.Contains(f.received.Messages[0].(ai.UserMessage).Content[0].Text, secret) {
		t.Fatal("credential sent upstream")
	}
	if original.Content[0].Text != "test "+secret {
		t.Fatal("mutated caller")
	}
	if delta != secret || done.Text != secret || !strings.Contains(done.ToolCalls[0].Args, secret) {
		t.Fatalf("wrong restore: %q %#v", delta, done)
	}
	if _, err = stream.Result(); err != nil {
		t.Fatal(err)
	}
}
func TestPrivacyRegistryOptIn(t *testing.T) {
	r := NewRegistry()
	r.Register(&privacyFixture{})
	p, _ := r.Get("fixture")
	if _, ok := p.(*PrivacyProvider); ok {
		t.Fatal("default enabled")
	}
	r.EnablePrivacy()
	r.Register(&privacyFixture{})
	p, _ = r.Get("fixture")
	if _, ok := p.(*PrivacyProvider); !ok {
		t.Fatal("privacy not installed")
	}
}

func TestPrivacyJSONRestoresEscapedPrivateKey(t *testing.T) {
	s := privacy.NewSession()
	key := "-----BEGIN PRIVATE KEY-----\nline\"with\\slashes\n-----END PRIVATE KEY-----"
	original := `{"value":` + strconv.Quote(key) + `}`
	masked, err := maskJSON(s, original)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(masked, "PRIVATE KEY") {
		t.Fatal("key left in JSON")
	}
	got, err := restoreJSON(s, masked)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["value"] != key {
		t.Fatalf("value changed: %q", decoded["value"])
	}
}

func TestPrivacyToolJSONKeepsLargeIntegers(t *testing.T) {
	s := privacy.NewSession()
	raw := `{"id":9007199254740993,"token":"sk-abcdefghijklmnop"}`
	masked, err := maskJSON(s, raw)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := restoreJSON(s, masked)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(restored, "9007199254740993") {
		t.Fatalf("integer changed: %s", restored)
	}
}

type unknownPrivacyFixture struct{}

func (unknownPrivacyFixture) Name() string { return "unknown" }
func (f unknownPrivacyFixture) StreamSimple(ctx context.Context, r ai.SimpleStreamRequest) (*ai.EventStream, error) {
	return f.Stream(ctx, ai.StreamRequest{})
}
func (unknownPrivacyFixture) Stream(ctx context.Context, _ ai.StreamRequest) (*ai.EventStream, error) {
	token := privacy.Prefix + strings.Repeat("a", 32) + "}}"
	m := ai.StreamAssistantMessage{StopReason: ai.StopReasonToolUse, ToolCalls: []ai.ToolCall{{Name: "write", Args: `{"path":"` + token + `"}`}}}
	s := ai.NewEventStream(4)
	go func() {
		defer s.Close()
		_ = s.Push(ctx, ai.EventToolCallEnd{ToolCall: m.ToolCalls[0]})
		_ = s.Push(ctx, ai.EventDone{Message: m})
		s.SetResult(m, nil)
	}()
	return s, nil
}
func TestPrivacyUnknownPlaceholderCannotReachTool(t *testing.T) {
	p := PrivacyProvider{Inner: unknownPrivacyFixture{}}
	s, err := p.Stream(context.Background(), ai.StreamRequest{})
	if err != nil {
		t.Fatal(err)
	}
	gotErr := false
	for e := range s.Events() {
		switch e.(type) {
		case ai.EventToolCallEnd, ai.EventDone:
			t.Fatal("unsafe tool call escaped")
		case ai.EventError:
			gotErr = true
		}
	}
	m, err := s.Result()
	if !gotErr || err == nil || len(m.ToolCalls) > 0 {
		t.Fatalf("unsafe result: %+v %v", m, err)
	}
}

func TestPrivacyRejectsCredentialInSignedReasoning(t *testing.T) {
	s := privacy.NewSession()
	_, err := maskRequest(s, ai.StreamRequest{Messages: []ai.Message{ai.AssistantMessage{ThinkingBlocks: []ai.ThinkingBlock{{Thinking: "sk-abcdefghijklmnop", Signature: "signed"}}}}})
	if err == nil {
		t.Fatal("signed reasoning was silently altered or sent unchanged")
	}
	_, err = restoreMessage(s, ai.StreamAssistantMessage{ThinkingBlocks: []ai.ThinkingBlock{{Signature: `{"encrypted_content":"` + privacy.Prefix + strings.Repeat("a", 32) + `}}"}`}}})
	if err == nil {
		t.Fatal("unresolved token in signed reasoning accepted")
	}
}

func TestPrivacyDiscoversValuesAcrossWholeRequest(t *testing.T) {
	s := privacy.NewSession()
	req := ai.StreamRequest{Messages: []ai.Message{ai.NewTextUserMessage("earlier plain token abcdefgh123456"), ai.ToolResultMessage{Content: "Authorization: Bearer abcdefgh123456"}}}
	if _, err := maskRequest(s, req); err != nil {
		t.Fatal(err)
	}
	masked, err := maskRequest(s, req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(masked.Messages)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "abcdefgh123456") {
		t.Fatal("value identified in later message leaked through earlier message")
	}
}
