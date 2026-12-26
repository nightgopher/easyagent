package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/stretchr/testify/require"
)

func TestPromptTextTurnCancellationReleasesBlockedFinalEvent(t *testing.T) {
	s, provider := newSteerTestSession(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := s.PromptTextTurn(ctx, ai.NewTextUserMessage("go"), func(_ context.Context, emit func(agent.AgentStreamEvent)) (string, error) {
		emit(agent.AgentStreamEvent{Type: agent.StreamEventTextDelta, TextDelta: "a"})
		emit(agent.AgentStreamEvent{Type: agent.StreamEventTextDelta, TextDelta: "b"})
		return "abc", nil
	})
	require.NoError(t, err)
	defer func() {
		for range stream {
		}
	}()
	// The consumer disconnects after the answer has been saved, with
	// the event buffer still full. No reader remains to accept the tail.
	require.Eventually(t, func() bool {
		history, err := s.Session().BuildContext(t.Context())
		return err == nil && len(history) == 2
	}, 3*time.Second, 5*time.Millisecond)
	cancel()
	require.Eventually(t, func() bool { return !s.IsBusy() }, time.Second, 5*time.Millisecond)
	require.Zero(t, provider.callCount())
}

func TestPromptTextTurnRecordsOnlyTheFinalAnswer(t *testing.T) {
	s, provider := newSteerTestSession(t)
	stream, err := s.PromptTextTurn(t.Context(), ai.NewTextUserMessage("go"), func(_ context.Context, emit func(agent.AgentStreamEvent)) (string, error) {
		emit(agent.AgentStreamEvent{Type: agent.StreamEventToolStart, ToolCallID: "progress"})
		emit(agent.AgentStreamEvent{Type: agent.StreamEventTextDelta, TextDelta: "已"})
		return "已完成", nil
	})
	require.NoError(t, err)
	var text, final string
	for e := range stream {
		text += e.TextDelta
		if e.Type == agent.StreamEventDone {
			final = e.FinalMessage.Text
		}
	}
	require.Equal(t, "已完成", text)
	require.Equal(t, text, final)
	history, err := s.Session().BuildContext(t.Context())
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.Equal(t, "go", steerUserText(history[0]))
	require.Equal(t, final, history[1].(ai.AssistantMessage).Text)
	require.False(t, s.IsBusy())
	require.Zero(t, provider.callCount())
}
