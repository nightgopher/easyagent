package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/privacy"
)

// PrivacyProvider masks credentials for each request, keeping its reversible
// mapping isolated from all other requests and provider instances.
type PrivacyProvider struct{ Inner Provider }

func (p *PrivacyProvider) Name() string { return p.Inner.Name() }
func (p *PrivacyProvider) StreamSimple(ctx context.Context, req ai.SimpleStreamRequest) (*ai.EventStream, error) {
	return p.stream(ctx, ai.StreamRequest{Model: req.Model, Messages: req.Messages, System: req.System, Tools: req.Tools, MaxTokens: req.MaxTokens, Temperature: req.Temperature}, true)
}
func decodePrivacyJSON(raw string, value *any) error {
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(value); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}
func maskJSON(s *privacy.Session, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return raw, nil
	}
	var value any
	if err := decodePrivacyJSON(raw, &value); err != nil {
		return "", fmt.Errorf("privacy: invalid tool arguments: %w", err)
	}
	var walk func(any) (any, error)
	walk = func(v any) (any, error) {
		switch x := v.(type) {
		case string:
			return s.Mask(x)
		case []any:
			for i := range x {
				v, e := walk(x[i])
				if e != nil {
					return nil, e
				}
				x[i] = v
			}
		case map[string]any:
			result := make(map[string]any, len(x))
			for k, v := range x {
				key, e := s.Mask(k)
				if e != nil {
					return nil, e
				}
				value, e := walk(v)
				if e != nil {
					return nil, e
				}
				if _, exists := result[key]; exists {
					return nil, errors.New("privacy: duplicate JSON key after masking")
				}
				result[key] = value
			}
			return result, nil
		}
		return v, nil
	}
	value, err := walk(value)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(value)
	return string(b), err
}
func restoreJSON(s *privacy.Session, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return raw, nil
	}
	var value any
	if err := decodePrivacyJSON(raw, &value); err != nil {
		return "", fmt.Errorf("privacy: invalid tool arguments: %w", err)
	}
	var walk func(any) (any, error)
	walk = func(v any) (any, error) {
		switch x := v.(type) {
		case string:
			return s.Restore(x)
		case []any:
			for i := range x {
				v, e := walk(x[i])
				if e != nil {
					return nil, e
				}
				x[i] = v
			}
		case map[string]any:
			result := make(map[string]any, len(x))
			for k, v := range x {
				key, e := s.Restore(k)
				if e != nil {
					return nil, e
				}
				value, e := walk(v)
				if e != nil {
					return nil, e
				}
				if _, exists := result[key]; exists {
					return nil, errors.New("privacy: duplicate JSON key after restoration")
				}
				result[key] = value
			}
			return result, nil
		}
		return v, nil
	}
	value, err := walk(value)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(value)
	return string(b), err
}
func maskRequest(s *privacy.Session, req ai.StreamRequest) (ai.StreamRequest, error) {
	var err error
	req.System, err = s.Mask(req.System)
	if err != nil {
		return req, err
	}
	messages := make([]ai.Message, len(req.Messages))
	for i, m := range req.Messages {
		switch x := m.(type) {
		case *ai.UserMessage:
			if x == nil {
				return req, errors.New("privacy: nil message")
			}
			m = *x
		case *ai.ToolResultMessage:
			if x == nil {
				return req, errors.New("privacy: nil message")
			}
			m = *x
		case *ai.AssistantMessage:
			if x == nil {
				return req, errors.New("privacy: nil message")
			}
			m = *x
		}
		switch x := m.(type) {
		case ai.UserMessage:
			x.Content = append([]ai.ContentBlock(nil), x.Content...)
			for j := range x.Content {
				if x.Content[j].Type == "text" {
					x.Content[j].Text, err = s.Mask(x.Content[j].Text)
					if err != nil {
						return req, err
					}
				}
			}
			messages[i] = x
		case ai.ToolResultMessage:
			x.Content, err = s.Mask(x.Content)
			if err != nil {
				return req, err
			}
			messages[i] = x
		case ai.AssistantMessage:
			// Signed reasoning cannot be rewritten without invalidating the provider signature.
			for _, block := range x.ThinkingBlocks {
				for _, value := range []string{block.Thinking, block.Signature, block.Data} {
					masked, e := s.Mask(value)
					if e != nil {
						return req, e
					}
					if masked != value {
						return req, errors.New("privacy: credential in signed reasoning cannot be safely masked")
					}
				}
			}
			x.Text, err = s.Mask(x.Text)
			if err != nil {
				return req, err
			}
			x.Thinking, err = s.Mask(x.Thinking)
			if err != nil {
				return req, err
			}
			x.ToolCalls = append([]ai.ToolCall(nil), x.ToolCalls...)
			for j := range x.ToolCalls {
				x.ToolCalls[j].Args, err = maskJSON(s, x.ToolCalls[j].Args)
				if err != nil {
					return req, err
				}
			}
			messages[i] = x
		default:
			return req, errors.New("privacy: unsupported message type")
		}
	}
	req.Messages = messages
	return req, nil
}
func restoreMessage(s *privacy.Session, m ai.StreamAssistantMessage) (ai.StreamAssistantMessage, error) {
	var err error
	for _, block := range m.ThinkingBlocks {
		if strings.Contains(block.Thinking, privacy.Prefix) || strings.Contains(block.Data, privacy.Prefix) || strings.Contains(block.Signature, privacy.Prefix) {
			return m, errors.New("privacy: placeholder in signed reasoning cannot be safely restored")
		}
	}
	m.Text, err = s.Restore(m.Text)
	if err != nil {
		return m, err
	}
	m.Thinking, err = s.Restore(m.Thinking)
	if err != nil {
		return m, err
	}
	m.ErrorMsg, err = s.Restore(m.ErrorMsg)
	if err != nil {
		return m, err
	}
	m.ToolCalls = append([]ai.ToolCall(nil), m.ToolCalls...)
	for i := range m.ToolCalls {
		if strings.Contains(m.ToolCalls[i].ID, privacy.Prefix) || strings.Contains(m.ToolCalls[i].Name, privacy.Prefix) {
			return m, privacy.ErrUnresolved
		}
		m.ToolCalls[i].Args, err = restoreJSON(s, m.ToolCalls[i].Args)
		if err != nil {
			return m, err
		}
	}
	return m, nil
}

// restorePartial processes a cumulative snapshot without exposing a token
// fragment; the next snapshot supplies any withheld suffix.
func restorePartial(s *privacy.Session, m ai.StreamAssistantMessage) (ai.StreamAssistantMessage, error) {
	restore := func(value string, jsonFragment bool) (string, error) {
		r := s.Stream(jsonFragment)
		return r.Write(value)
	}
	var err error
	m.Text, err = restore(m.Text, false)
	if err != nil {
		return m, err
	}
	m.Thinking, err = restore(m.Thinking, false)
	if err != nil {
		return m, err
	}
	m.ErrorMsg, err = restore(m.ErrorMsg, false)
	if err != nil {
		return m, err
	}
	m.ToolCalls = append([]ai.ToolCall(nil), m.ToolCalls...)
	for i := range m.ToolCalls {
		if strings.Contains(m.ToolCalls[i].ID, privacy.Prefix) || strings.Contains(m.ToolCalls[i].Name, privacy.Prefix) {
			return m, privacy.ErrUnresolved
		}
		m.ToolCalls[i].Args, err = restore(m.ToolCalls[i].Args, true)
		if err != nil {
			return m, err
		}
	}
	for _, b := range m.ThinkingBlocks {
		if strings.Contains(b.Thinking, privacy.Prefix) || strings.Contains(b.Data, privacy.Prefix) || strings.Contains(b.Signature, privacy.Prefix) {
			return m, errors.New("privacy: placeholder in signed reasoning cannot be safely restored")
		}
	}
	return m, nil
}

func (p *PrivacyProvider) Stream(ctx context.Context, req ai.StreamRequest) (*ai.EventStream, error) {
	return p.stream(ctx, req, false)
}
func (p *PrivacyProvider) stream(ctx context.Context, req ai.StreamRequest, simple bool) (*ai.EventStream, error) {
	s := privacy.NewSession()
	// Discover values across the entire request before producing the wire copy.
	// A value first identified by a later Bearer context can appear earlier
	// without its identifying prefix.
	if _, err := maskRequest(s, req); err != nil {
		return nil, err
	}
	masked, err := maskRequest(s, req)
	if err != nil {
		return nil, err
	}
	child, cancel := context.WithCancel(ctx)
	var in *ai.EventStream
	if simple {
		in, err = p.Inner.StreamSimple(child, ai.SimpleStreamRequest{Model: masked.Model, Messages: masked.Messages, System: masked.System, Tools: masked.Tools, MaxTokens: masked.MaxTokens, Temperature: masked.Temperature})
	} else {
		in, err = p.Inner.Stream(child, masked)
	}
	if err != nil {
		cancel()
		return nil, err
	}
	out := ai.NewEventStream(32)
	go func() {
		defer cancel()
		defer out.Close()
		textStreams := map[int]*privacy.Restorer{}
		toolStreams := map[int]*privacy.Restorer{}
		var failure error
		thinking := s.Stream(false)
		fail := func(err error) {
			failure = err
			cancel()
			_ = out.Push(ctx, ai.EventError{Reason: "privacy", Error: err.Error()})
		}
		for ev := range in.Events() {
			if failure != nil {
				continue
			}
			switch e := ev.(type) {
			case ai.EventTextDelta:
				r := textStreams[e.ContentIndex]
				if r == nil {
					r = s.Stream(false)
					textStreams[e.ContentIndex] = r
				}
				e.Delta, err = r.Write(e.Delta)
				if err != nil {
					fail(err)
					continue
				}
				e.Partial, err = restorePartial(s, e.Partial)
				if err != nil {
					fail(err)
					continue
				}
				ev = e
			case ai.EventToolCallDelta:
				r := toolStreams[e.ContentIndex]
				if r == nil {
					r = s.Stream(true)
					toolStreams[e.ContentIndex] = r
				}
				e.Delta, err = r.Write(e.Delta)
				if err != nil {
					fail(err)
					continue
				}
				e.Partial, err = restorePartial(s, e.Partial)
				if err != nil {
					fail(err)
					continue
				}
				ev = e
			case ai.EventTextEnd:
				if r := textStreams[e.ContentIndex]; r != nil {
					tail, x := r.Finish()
					if x != nil {
						fail(x)
						continue
					}
					if tail != "" {
						_ = out.Push(ctx, ai.EventTextDelta{ContentIndex: e.ContentIndex, Delta: tail})
					}
				}
				e.Text, err = s.Restore(e.Text)
				if err != nil {
					fail(err)
					continue
				}
				e.Partial, err = restorePartial(s, e.Partial)
				if err != nil {
					fail(err)
					continue
				}
				ev = e
			case ai.EventToolCallEnd:
				if strings.Contains(e.ToolCall.ID, privacy.Prefix) || strings.Contains(e.ToolCall.Name, privacy.Prefix) {
					fail(privacy.ErrUnresolved)
					continue
				}
				if r := toolStreams[e.ContentIndex]; r != nil {
					tail, x := r.Finish()
					if x != nil {
						fail(x)
						continue
					}
					if tail != "" {
						_ = out.Push(ctx, ai.EventToolCallDelta{ContentIndex: e.ContentIndex, Delta: tail})
					}
				}
				e.ToolCall.Args, err = restoreJSON(s, e.ToolCall.Args)
				if err != nil {
					fail(err)
					continue
				}
				e.Partial, err = restorePartial(s, e.Partial)
				if err != nil {
					fail(err)
					continue
				}
				ev = e
			case ai.EventStart:
				e.Partial, err = restorePartial(s, e.Partial)
				if err != nil {
					fail(err)
					continue
				}
				ev = e
			case ai.EventTextStart:
				e.Partial, err = restorePartial(s, e.Partial)
				if err != nil {
					fail(err)
					continue
				}
				ev = e
			case ai.EventToolCallStart:
				e.Partial, err = restorePartial(s, e.Partial)
				if err != nil {
					fail(err)
					continue
				}
				ev = e
			case ai.EventThinkingDelta:
				e.Delta, err = thinking.Write(e.Delta)
				if err != nil {
					fail(err)
					continue
				}
				ev = e
			case ai.EventDone:
				for index, r := range textStreams {
					tail, x := r.Finish()
					if x != nil {
						fail(x)
						break
					}
					if tail != "" {
						_ = out.Push(ctx, ai.EventTextDelta{ContentIndex: index, Delta: tail})
					}
				}
				if failure != nil {
					continue
				}
				for index, r := range toolStreams {
					tail, x := r.Finish()
					if x != nil {
						fail(x)
						break
					}
					if tail != "" {
						_ = out.Push(ctx, ai.EventToolCallDelta{ContentIndex: index, Delta: tail})
					}
				}
				if failure != nil {
					continue
				}
				tail, x := thinking.Finish()
				if x != nil {
					fail(x)
					continue
				}
				if tail != "" {
					_ = out.Push(ctx, ai.EventThinkingDelta{Delta: tail})
				}
				e.Message, err = restoreMessage(s, e.Message)
				if err != nil {
					fail(err)
					continue
				}
				ev = e
			case ai.EventError:
				if strings.Contains(e.Error, privacy.Prefix) {
					fail(privacy.ErrUnresolved)
					continue
				}
			}
			if err := out.Push(ctx, ev); err != nil {
				failure = err
				cancel()
			}
		}
		result, sourceErr := in.Result()
		if failure == nil {
			result, failure = restoreMessage(s, result)
		}
		if failure != nil {
			result = ai.StreamAssistantMessage{}
		}
		if failure == nil {
			failure = sourceErr
		}
		out.SetResult(result, failure)
	}()
	return out, nil
}
