package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/nightgopher/easyagent/sdk/slashcmd"
)

func TestAsyncSlashCommandShouldQueryStartsAgentStream(t *testing.T) {
	m, _ := newSlashCmdTestModel(t, func(ctx slashcmd.Context, args string) (slashcmd.CommandResult, error) {
		return slashcmd.CommandResult{
			ShouldQuery: true,
			QueryPrompt: "/workflow " + strings.TrimSpace(args),
		}, nil
	})
	m.slashCmds.Register(slashcmd.Command{
		Name:        "workflow",
		Description: "test workflow command",
		Handler: func(ctx slashcmd.Context, args string) (slashcmd.CommandResult, error) {
			return slashcmd.CommandResult{
				ShouldQuery: true,
				QueryPrompt: "/workflow " + strings.TrimSpace(args),
			}, nil
		},
	})

	next, _ := m.handleSlashCommand("/workflow 随便帮我做个工作流")
	m = next.(*TuiModel)
	if !m.slashCmdBusy {
		t.Fatal("expected async slash command to mark slashCmdBusy")
	}
	id := m.streamID

	updated, cmd := m.Update(SlashCmdDoneMsg{
		Input:       "/workflow 随便帮我做个工作流",
		ShouldQuery: true,
		QueryPrompt: "/workflow 随便帮我做个工作流",
		StreamID:    id,
	})
	m = updated.(*TuiModel)
	if m.slashCmdBusy {
		t.Fatal("slashCmdBusy should be cleared")
	}
	if !m.agentBusy {
		t.Fatal("expected ShouldQuery async slash command to start agent run (agentBusy=true)")
	}
	if cmd == nil {
		t.Fatal("expected non-nil tea.Cmd to launch agent stream")
	}
	userCount := 0
	for _, msg := range m.messages {
		if msg.Role == "user" {
			userCount++
		}
	}
	if userCount != 1 {
		t.Fatalf("expected exactly 1 echoed user message without duplication, got %d", userCount)
	}
}

func TestToolPanelWorkflowSummaryAndPrettyJSON(t *testing.T) {
	tp := NewToolPanel(ToolCallInfo{
		Name:      "create_workflow",
		Args:      `{"name":"代码体检","script":"export default async () => {}"}`,
		Result:    `{"run_id":"dw-0123456789abcdef01234567","status":"running"}`,
		Streaming: true,
		Collapsed: false,
	}, 100)
	rendered := ansi.Strip(strings.Join(tp.Render(), "\n"))
	if !strings.Contains(rendered, "代码体检 · running · dw-012345678…") {
		t.Fatalf("expected clean workflow summary header, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "  \"name\": \"代码体检\"") {
		t.Fatalf("expected pretty-printed JSON arguments, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "  \"run_id\": \"dw-0123456789abcdef01234567\"") {
		t.Fatalf("expected pretty-printed JSON output, got:\n%s", rendered)
	}
}

func TestStatusBarShowsContextPctAndThinking(t *testing.T) {
	sb := NewStatusBar()
	wide := ansi.Strip(sb.Render(120, "ready", 0, "openai", "gpt-5", "/tmp/demo", false, 1200, 300, "auto", "ctx 42%", "think:high"))
	for _, want := range []string{"ctx 42%", "think:high", "demo"} {
		if !strings.Contains(wide, want) {
			t.Fatalf("wide status bar missing %q: %q", want, wide)
		}
	}
	narrow := ansi.Strip(sb.Render(40, "ready", 0, "openai", "gpt-5", "/tmp/demo", false, 1200, 300, "auto", "ctx 42%", "think:high"))
	if strings.Contains(narrow, "\n") {
		t.Fatalf("narrow status bar must stay single-line: %q", narrow)
	}
}
