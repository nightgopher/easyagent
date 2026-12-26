package runtime

import (
	"context"
	"strings"

	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/ai"
)

// PromptTextTurn records one user/assistant exchange with a caller-supplied
// text executor. It shares prompt exclusion and history with PromptMessageStream,
// without running the model loop or interpreting the reply as tool calls.
func (s *AgentSession) PromptTextTurn(ctx context.Context, input ai.UserMessage, execute func(context.Context, func(agent.AgentStreamEvent)) (string, error)) (<-chan agent.AgentStreamEvent, error) {
	if _, err := s.preparePrompt(ctx); err != nil {
		return nil, err
	}
	out := make(chan agent.AgentStreamEvent, 2)
	go func() {
		defer close(out)
		defer s.finishPrompt()
		send := func(event agent.AgentStreamEvent) {
			select {
			case out <- event:
			case <-ctx.Done():
			}
		}
		if err := s.Session().AppendMessage(ctx, input); err != nil {
			send(agent.AgentStreamEvent{Type: agent.StreamEventError, Error: err.Error()})
			return
		}
		// Progress is transient. Only the final answer belongs in model history.
		var streamed strings.Builder
		text, err := execute(ctx, func(event agent.AgentStreamEvent) {
			if event.Type == agent.StreamEventTextDelta {
				streamed.WriteString(event.TextDelta)
			}
			send(event)
		})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			send(agent.AgentStreamEvent{Type: agent.StreamEventError, Error: err.Error()})
			return
		}
		if text == "" {
			text = streamed.String()
		}
		msg := ai.AssistantMessage{Text: text, StopReason: ai.StopReasonStop}
		if err := s.Session().AppendMessage(ctx, msg); err != nil {
			send(agent.AgentStreamEvent{Type: agent.StreamEventError, Error: err.Error()})
			return
		}
		if tail, ok := strings.CutPrefix(text, streamed.String()); ok && tail != "" {
			send(agent.AgentStreamEvent{Type: agent.StreamEventTextDelta, TextDelta: tail})
		}
		send(agent.AgentStreamEvent{Type: agent.StreamEventDone, FinalMessage: msg})
	}()
	return out, nil
}
