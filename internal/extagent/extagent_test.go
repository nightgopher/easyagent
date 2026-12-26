package extagent

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestManagerListAndEnablePersistence(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	m.homeDir = t.TempDir()
	m.lookPath = func(bin string) (string, error) {
		if bin == "claude" || bin == "codex" || bin == "agy" {
			return "/usr/local/bin/" + bin, nil
		}
		return "", errors.New("not found")
	}
	m.execCmd = func(_ context.Context, binary string, args []string, _ string) ([]byte, []byte, error) {
		if len(args) == 1 && args[0] == "--version" {
			return []byte("1.2.3\n"), nil, nil
		}
		return nil, nil, nil
	}

	statuses := m.List(context.Background())
	if len(statuses) != len(DefaultCatalog) {
		t.Fatalf("got %d agents, want %d", len(statuses), len(DefaultCatalog))
	}
	var claude, opencode Status
	for _, st := range statuses {
		if st.ID == "claude" {
			claude = st
		}
		if st.ID == "opencode" {
			opencode = st
		}
	}
	if !claude.Installed || !claude.Enabled || claude.Version != "1.2.3" {
		t.Fatalf("unexpected claude status: %+v", claude)
	}
	if opencode.Installed || opencode.Enabled {
		t.Fatalf("unexpected opencode status: %+v", opencode)
	}

	if err := m.SetEnabled("claude", false); err != nil {
		t.Fatal(err)
	}
	reloaded := NewManager(dir)
	if reloaded.IsEnabled("claude", true) {
		t.Fatal("disabled state did not persist")
	}
}

func TestManagerRunMaintainsMultiTurnContextAndHandoff(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	m.lookPath = func(bin string) (string, error) {
		return "/usr/local/bin/" + bin, nil
	}

	var calls [][]string
	m.execCmd = func(_ context.Context, _ string, args []string, _ string) ([]byte, []byte, error) {
		calls = append(calls, append([]string(nil), args...))
		if len(calls) == 1 {
			return []byte(`{"type":"thread.started","thread_id":"thr-100"}` + "\n" + `{"type":"item.completed","item":{"type":"agent_message","text":"first reply"}}`), nil, nil
		}
		return []byte(`{"type":"item.completed","item":{"type":"agent_message","text":"second reply"}}`), nil, nil
	}

	r1, err := m.Run(context.Background(), RunRequest{
		AgentID:        "codex",
		Prompt:         "inspect auth",
		Workspace:      "/tmp/repo",
		SessionKey:     "sess-1",
		ContextSummary: "user wants OAuth cleanup",
	})
	if err != nil {
		t.Fatal(err)
	}
	if r1.Resumed || r1.NativeSessionID != "thr-100" || r1.Output != "first reply" {
		t.Fatalf("unexpected first result: %+v", r1)
	}
	if !strings.Contains(calls[0][len(calls[0])-1], "[Context Handoff]") {
		t.Fatalf("expected context handoff in first prompt, got %v", calls[0])
	}

	// Second turn with the same SessionKey must resume thr-100 without repeating handoff.
	r2, err := m.Run(context.Background(), RunRequest{
		AgentID:        "codex",
		Prompt:         "now write tests",
		Workspace:      "/tmp/repo",
		SessionKey:     "sess-1",
		ContextSummary: "should not repeat",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Resumed || r2.NativeSessionID != "thr-100" || r2.Output != "second reply" {
		t.Fatalf("unexpected second result: %+v", r2)
	}
	if len(calls[1]) < 4 || calls[1][0] != "exec" || calls[1][1] != "resume" || calls[1][2] != "thr-100" {
		t.Fatalf("expected codex exec resume thr-100, got %v", calls[1])
	}
	if strings.Contains(calls[1][len(calls[1])-1], "[Context Handoff]") {
		t.Fatalf("resumed turn must not repeat handoff, got %v", calls[1])
	}

	// Reload from disk and verify session mapping persisted.
	reloaded := NewManager(dir)
	if reloaded.countSessions("codex") != 1 {
		t.Fatalf("expected 1 persisted session, got %d", reloaded.countSessions("codex"))
	}
}

func TestManagerRunSupportsClaudeAndAgyResume(t *testing.T) {
	for _, tc := range []struct {
		id     string
		stdout string
		wantID string
	}{
		{"claude", `{"session_id":"cl-42","result":"done from claude"}`, "cl-42"},
		{"agy", `{"conversation_id":"agy-99","result":"done from agy"}`, "agy-99"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			m := NewManager(t.TempDir())
			m.lookPath = func(bin string) (string, error) { return "/bin/" + bin, nil }
			var lastArgs []string
			m.execCmd = func(_ context.Context, _ string, args []string, _ string) ([]byte, []byte, error) {
				lastArgs = args
				return []byte(tc.stdout), nil, nil
			}
			r1, err := m.Run(context.Background(), RunRequest{AgentID: tc.id, Prompt: "hi", SessionKey: "k1"})
			if err != nil || r1.NativeSessionID != tc.wantID {
				t.Fatalf("turn 1 failed: %+v %v", r1, err)
			}
			r2, err := m.Run(context.Background(), RunRequest{AgentID: tc.id, Prompt: "next", SessionKey: "k1"})
			if err != nil || !r2.Resumed {
				t.Fatalf("turn 2 did not resume: %+v %v", r2, err)
			}
			joined := strings.Join(lastArgs, " ")
			flag := "--resume"
			if tc.id == "agy" {
				flag = "--conversation"
			}
			if !strings.Contains(joined, flag+" "+tc.wantID) {
				t.Fatalf("expected %s %s, got %q", flag, tc.wantID, joined)
			}
		})
	}
}

func TestAntigravityPrintTakesThePromptAsItsValue(t *testing.T) {
	const prompt = "--会议纪要\n保留原文中的空格 和 引号 \""
	for _, id := range []string{"", "demo"} {
		args := buildCLIArgs("agy", prompt, "", id)
		want := []string{"--output-format", "json"}
		if id != "" {
			want = append(want, "--conversation", id)
		}
		if !slices.Equal(args, append(want, "--print="+prompt)) {
			t.Errorf("unexpected arguments: %q", args)
		}
	}
}

func TestCodexLoginProbe(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "unrelated-model-service")
	t.Setenv("CODEX_API_KEY", "")
	m := NewManager(t.TempDir())
	m.lookPath = func(string) (string, error) { return "/fake/codex", nil }
	for _, tc := range []struct {
		output string
		err    error
		want   string
	}{
		{"Logged in using ChatGPT", nil, "configured"},
		{"Logged in using an API key - private-marker", nil, "configured"},
		{"Not logged in", errors.New("exit 1"), "login_required"},
		{"unknown subcommand login", errors.New("exit 2"), "unknown"},
		{"", context.DeadlineExceeded, "unknown"},
	} {
		m.execCmd = func(ctx context.Context, path string, args []string, dir string) ([]byte, []byte, error) {
			if strings.Join(args, " ") == "--version" {
				return []byte("1.0"), nil, nil
			}
			if _, ok := ctx.Deadline(); !ok || path != "/fake/codex" || strings.Join(args, " ") != "login status" || dir != "" {
				t.Fatal("unexpected status probe")
			}
			return nil, []byte(tc.output), tc.err
		}
		st, err := m.Check(context.Background(), "codex")
		if err != nil || st.AuthStatus != tc.want || strings.Contains(st.AuthDetail, "private-marker") {
			t.Errorf("got %q, want %q", st.AuthStatus, tc.want)
		}
	}
}
