package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestWatchDeliveryAcceptsOnlyCompleteKnownSignals(t *testing.T) {
	var status watchDelivery
	w := watchDeliveryStream{status: &status}
	write := func(text string) { _, _ = w.Write([]byte(text)) }
	write("unknown legacy output\nwatch.delivery=bridge_unav")
	if status.takeChange() || status.current() != "" {
		t.Fatal("partial signal changed initial state")
	}
	write("ailable\n")
	pending := status.current()
	if !status.takeChange() || !strings.Contains(pending, "消息待发") || !strings.Contains(pending, "外部桥接不能代发") {
		t.Fatal("missing bound bridge guidance")
	}
	write("watch.delivery=bridge_unavailable\nwatch.delivery=unknown\nwatch.delivery=clear SECRET\n" + strings.Repeat("x", 8192) + "watch.delivery=clear\n")
	write("prefix watch.delivery=clear\nwatch.delivery=clear")
	if status.takeChange() || status.current() != pending {
		t.Fatal("duplicate, unknown, truncated or malformed output changed pending state")
	}
	write("\n")
	if !status.takeChange() || status.current() != "" {
		t.Fatal("explicit recovery did not clear pending state")
	}
	for _, reason := range []string{"unsupported_core", "not_admitted", "relay_failed", "state_error", "target_changed"} {
		write("watch.delivery=" + reason + "\n")
		if status.current() == "" || status.current() == pending || !status.takeChange() {
			t.Fatalf("incorrect notice for %s", reason)
		}
	}
}

func TestWatchDeliveryStartErrorIsSanitizedAndClears(t *testing.T) {
	m := &localBackend{watchOn: true, watchErr: "SECRET_PATH"}
	if _, _, detail := m.LarkWatchStatus(); detail != "看门狗启动失败，请检查本机配置。" {
		t.Fatal("expected sanitized startup error")
	}
	m.ApplyLarkWatch(false, "", "")
	if _, _, detail := m.LarkWatchStatus(); detail != "" {
		t.Fatal("disabled watch retained startup error")
	}
}

// Exercise the real child wiring with a local fixture, not a core or bridge.
func TestManagedWatchDeliverySettingsAndRecovery(t *testing.T) {
	a := alignmentPreview(t)
	m := a.Live.Core
	m.dir = t.TempDir()
	m.client = &backendClient{URL: "http://127.0.0.1:1"}
	coreHome := filepath.Join(m.dir, "core-home")
	if err := os.Mkdir(coreHome, 0700); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(m.dir, "stub-core")
	if err := os.WriteFile(stub, []byte(`#!/bin/sh
[ "$*" = 'watch serve' ] && [ "$EA_LARKWATCH_INTERVAL" = 45s ] && [ "$EA_LARKWATCH_STATUS" = 1 ] && [ "$EA_LARKWATCH_LOCAL_CORE_ID" = "$EA_HOME" ] || exit 2
printf 'watch.delivery=bridge_unavailable\n'
printf 'watch.delivery=clear\nSECRET_STDERR\n%s\n' '`+observationLog+`' >&2
while [ ! -f "$EA_HOME/recover" ]; do sleep 0.02; done
printf 'watch.delivery=clear\n'
while [ ! -f "$EA_HOME/exit" ]; do sleep 0.02; done
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EASYAGENT_NATIVE_CORE", stub)
	t.Setenv("EA_LARKWATCH_LOCAL_CORE_ID", "inherited-wrong-target")
	withLarkLookup(t, func(string) (string, error) { return stub, nil })
	a.Settings.Preferences.LarkWatch = true
	a.Settings.Open, a.Settings.Tab = true, "feishu"
	a.Live.Data["feishu"] = map[string]any{"managed": true}
	tt := ui.NewTester(func() { ui.ScrollView().Style(s.Grow(1)).Children(func() { a.liveFeishuSettings() }) }, 900, 1500)
	if !tt.HasText("当前状态：未运行") {
		t.Fatal("initial watch state not displayed")
	}
	m.ApplyLarkWatch(true, "", "45")
	if m.watchCmd == nil {
		t.Fatal("fixture watch not started")
	}
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(coreHome, "recover"), nil, 0600)
		_ = os.WriteFile(filepath.Join(coreHome, "exit"), nil, 0600)
		m.ApplyLarkWatch(false, "", "")
	})
	await := func(check func() bool) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if check() {
				return
			}
		}
		t.Fatal("timeout waiting for fixture status")
	}
	await(func() bool { return m.watchDelivery.current() != "" && len(m.LarkWatchObservations()) == 1 })
	observation := m.LarkWatchObservations()[0]
	pending, _ := watchDeliveryNotice("watch.delivery=bridge_unavailable")
	if !a.liveTick() {
		t.Fatal("open settings did not invalidate after delivery update")
	}
	touch()
	tt.Frame()
	if !tt.HasText(pending) || !tt.HasText("当前状态：运行中") {
		t.Fatal("running watch did not display pending delivery")
	}
	if !tt.HasText(observation) || tt.HasText("SECRET_STDERR") {
		t.Fatal("pending delivery hid the filtered observation or exposed stderr")
	}
	a.Settings.Hosts = append(a.Settings.Hosts[:1], demoHost{ID: "remote"})
	a.Settings.Host = 1
	touch()
	tt.Frame()
	if tt.HasText(pending) || tt.HasText(observation) || tt.HasText("收件箱看门狗（本机）") || tt.HasText("当前状态：运行中") {
		t.Fatal("local delivery state or observation shown on remote host")
	}
	a.Settings.Host = 0
	touch()
	tt.Frame()
	if !tt.HasText(pending) || !tt.HasText(observation) {
		t.Fatal("local watch information not restored after switching back")
	}
	if err := os.WriteFile(filepath.Join(coreHome, "recover"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	await(func() bool { return m.watchDelivery.current() == "" })
	if !a.liveTick() {
		t.Fatal("open settings did not invalidate after recovery")
	}
	touch()
	tt.Frame()
	if tt.HasText(pending) || !tt.HasText("当前状态：运行中") {
		t.Fatal("recovery left a stale warning")
	}
	if err := os.WriteFile(filepath.Join(coreHome, "exit"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	await(func() bool { _, running, _ := m.LarkWatchStatus(); return !running })
	_, _, detail := m.LarkWatchStatus()
	if detail != "看门狗已退出，请检查本机配置。" {
		t.Fatal("exit exposed raw stderr or a stale pending signal")
	}
	m.ApplyLarkWatch(false, "", "")
	if _, _, detail := m.LarkWatchStatus(); detail != "" {
		t.Fatal("stopped watch has stale detail")
	}
}

func TestWatchDeliveryTickWithoutLocalBackend(t *testing.T) {
	a := alignmentPreview(t)
	core := a.Live.Core
	a.Live.Core = nil
	defer func() { a.Live.Core = core }()
	a.Settings.Open, a.Settings.Tab = true, "feishu"
	if a.liveTick() {
		touch()
	}
}
