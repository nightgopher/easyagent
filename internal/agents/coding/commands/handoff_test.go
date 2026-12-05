package commands

import (
	"strings"
	"testing"
	"time"

	"github.com/nightgopher/easyagent/sdk/slashcmd"
)

func TestHandoffCommandGeneratesStructuredPrompt(t *testing.T) {
	registry := slashcmd.NewRegistry()
	RegisterBuiltins(registry)

	cmd := registry.Command("handoff")
	if cmd.Name != "handoff" {
		t.Fatal("handoff command not registered")
	}

	res, err := registry.Execute(slashcmd.Context{}, "/handoff 去公司电脑把 5 个提交 push 到 GitLab")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.ShouldQuery {
		t.Fatal("expected handoff command to set ShouldQuery=true")
	}
	for _, want := range []string{
		"交接文档",
		"动手前必须先核实",
		"严格脱敏",
		"建议加载技能",
		"去公司电脑把 5 个提交 push 到 GitLab",
	} {
		if !strings.Contains(res.QueryPrompt, want) {
			t.Fatalf("handoff prompt missing %q:\n%s", want, res.QueryPrompt)
		}
	}

	fixed := time.Date(2026, 12, 5, 1, 45, 0, 0, time.UTC)
	plain := buildHandoffPrompt(slashcmd.Context{}, "", fixed)
	if !strings.Contains(plain, "2026-12-05 01:45 UTC") {
		t.Fatalf("expected timestamp in prompt: %s", plain)
	}
	if strings.Contains(plain, "下一会话重点目标") {
		t.Fatal("focus section should be omitted when no args are given")
	}
}
