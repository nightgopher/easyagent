package extagent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceResumeBoundary(t *testing.T) {
	root := t.TempDir()
	a, b := t.TempDir(), t.TempDir()
	run := func(key, dir, id string, reset bool) (RunResult, error) {
		m := NewManager(root)
		m.SetRunnerHooks(func(string) (string, error) { return "codex", nil }, func(_ context.Context, _ string, args []string, wd string) ([]byte, []byte, error) {
			want := "first"
			if wd == b {
				want = "second"
			}
			if args[1] == "resume" && args[2] != want {
				t.Errorf("cross-workspace resume: %v", args)
			}
			return []byte(fmt.Sprintf(`{"type":"thread.started","thread_id":"%s"}`, want)), nil, nil
		})
		return m.Run(context.Background(), RunRequest{AgentID: "codex", SessionKey: key, Workspace: dir, Prompt: "go", NativeSessionID: id, Reset: reset})
	}
	for _, step := range []struct {
		dir    string
		resume bool
	}{{a, false}, {b, false}, {a + string(filepath.Separator) + ".", true}, {b, true}} {
		r, err := run("chat", step.dir, "", false)
		if err != nil || r.Resumed != step.resume {
			t.Errorf("resume=%v, want %v: %v", r.Resumed, step.resume, err)
		}
	}
	if _, err := run("chat", b, "first", false); err == nil {
		t.Error("explicit foreign ID accepted")
	}
	if _, err := run("chat", a, "second", false); err == nil {
		t.Error("wrong explicit ID ignored")
	}
	if r, err := run("chat", b, "first", true); err != nil || r.Resumed {
		t.Errorf("reset: %+v %v", r, err)
	}
	if r, err := run("chat", a, "", false); err != nil || !r.Resumed {
		t.Error("reset lost other workspace")
	}
	for i := 0; i < 2; i++ {
		if r, err := run("desktop-1", a, "", false); err != nil || r.Resumed {
			t.Error("reused transient numeric key")
		}
	}
}

func TestLegacySessionMappingStaysInWorkspace(t *testing.T) {
	d := t.TempDir()
	m := NewManager(d)
	dir := t.TempDir()
	m.sessions[compositeSessionKey("codex", "chat")] = SessionRecord{AgentID: "codex", SessionKey: "chat", Workspace: dir, NativeSessionID: "existing"}
	if err := m.saveSessionsLocked(); err != nil {
		t.Fatal(err)
	}
	m = NewManager(d)
	m.SetRunnerHooks(func(string) (string, error) { return "codex", nil }, func(_ context.Context, _ string, args []string, wd string) ([]byte, []byte, error) {
		if strings.Contains(strings.Join(args, " "), "resume existing") != (wd == dir) {
			t.Errorf("unexpected resume: %v", args)
		}
		return []byte(`{"type":"thread.started","thread_id":"fresh"}`), nil, nil
	})
	for _, workspace := range []string{t.TempDir(), dir} {
		if _, err := m.Run(context.Background(), RunRequest{AgentID: "codex", Prompt: "ok", SessionKey: "chat", Workspace: workspace}); err != nil {
			t.Fatal(err)
		}
	}
}
