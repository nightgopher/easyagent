package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFormatHandoffDraftIncludesProvenanceAndDisclaimer(t *testing.T) {
	got := formatHandoffDraft("家用 Mac", "/Users/weijian/Projects/demo", "## 交接\n已完成 5 个提交。")
	for _, want := range []string{"家用 Mac", "/Users/weijian/Projects/demo", "核实当前主机", "已完成 5 个提交"} {
		if !strings.Contains(got, want) {
			t.Fatalf("handoff draft missing %q:\n%s", want, got)
		}
	}
	if formatHandoffDraft("Mac", "/tmp", "   ") != "" {
		t.Fatal("empty content should produce empty handoff draft")
	}
}

func TestHandoffCommandAppearsInCompletion(t *testing.T) {
	a := alignmentPreview(t)
	matches := a.commandMatches("/hand")
	found := false
	for _, m := range matches {
		if m.Name == "/handoff" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected /handoff in native command completions, got %+v", matches)
	}
}

func TestHandoffModalDefaultsToOtherHostAndRenders(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Config.ActiveHost = "local"
	a.Live.Config.Hosts = []hostConfig{
		{ID: "local", Name: "家用 Mac", Local: true},
		{ID: "corp", Name: "公司电脑", URL: "http://100.64.0.2:60042"},
	}
	a.Settings.Host = 0
	s := a.current()
	s.Workspace = "/Users/weijian/Projects/demo"
	s.Messages = []*message{
		{User: true, Text: "/handoff"},
		{Text: "## 交接摘要\n5 个提交待 push"},
	}

	a.openHandoffModal("")
	if !a.Live.Handoff.Open {
		t.Fatal("expected handoff modal to open")
	}
	if a.Live.Handoff.HostIndex != 1 {
		t.Fatalf("expected default target host to be other host (index 1), got %d", a.Live.Handoff.HostIndex)
	}
	if !strings.Contains(a.Live.Handoff.Content, "5 个提交待 push") {
		t.Fatalf("expected latest assistant reply prefilled, got %q", a.Live.Handoff.Content)
	}

	tt := ui.NewTester(a.View, 1240, 820)
	for _, want := range []string{"跨主机 / 新会话接力", "公司电脑", "复制交接单", "切换到目标主机并新建会话"} {
		if !tt.HasText(want) {
			t.Fatalf("handoff modal missing %q", want)
		}
	}
}
