package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func withLarkLookup(t *testing.T, lookPath func(string) (string, error)) {
	t.Helper()
	origLook, origStat := larkLookPath, larkStat
	larkLookPath = lookPath
	t.Cleanup(func() { larkLookPath, larkStat = origLook, origStat })
}

func TestResolveLarkCLIPrefersPath(t *testing.T) {
	withLarkLookup(t, func(string) (string, error) { return "/usr/bin/lark-cli", nil })
	if got := resolveLarkCLI(t.TempDir()); got != "/usr/bin/lark-cli" {
		t.Fatalf("got %q", got)
	}
}

func TestResolveLarkCLIFallsBackToInstallLocations(t *testing.T) {
	withLarkLookup(t, func(string) (string, error) { return "", errors.New("not found") })
	home := t.TempDir()
	npm := filepath.Join(home, ".npm-global", "bin", "lark-cli")
	if err := os.MkdirAll(filepath.Dir(npm), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(npm, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveLarkCLI(home); got != npm {
		t.Fatalf("got %q", got)
	}
}

func TestResolveLarkCLIMissing(t *testing.T) {
	withLarkLookup(t, func(string) (string, error) { return "", errors.New("not found") })
	if got := resolveLarkCLI(t.TempDir()); got != "" {
		t.Fatalf("want empty, got %q", got)
	}
}

func TestLarkWatchStatusAndStop(t *testing.T) {
	m := &localBackend{}
	if _, running, _ := m.LarkWatchStatus(); running {
		t.Fatal("want not running without process")
	}
	stderr := newRingBuffer(512)
	cmd := exec.Command("sh", "-c", "printf 'private watch stderr\\n' >&2; exec sleep 30")
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	m.mu.Lock()
	m.watchCmd, m.watchDone, m.watchStderr = cmd, done, stderr
	m.mu.Unlock()

	if _, running, _ := m.LarkWatchStatus(); !running {
		t.Fatal("want running with live process")
	}
	// 即使 watchCmd 尚未清理，也只显示固定退出提示。
	_ = cmd.Process.Kill()
	<-done
	if _, running, detail := m.LarkWatchStatus(); running || detail != "看门狗已退出，请检查本机配置。" {
		t.Fatal("expected sanitized exit notice")
	}
	// 手动停止：清理字段，状态干净无尾部。
	m.stopLarkWatch()
	if _, running, detail := m.LarkWatchStatus(); running || detail != "" {
		t.Fatalf("want clean stop, got running=%v detail=%q", running, detail)
	}
}

const observationLog = `time=2026-11-29T12:34:56.123+08:00 level=INFO msg="triage observation only; relay unchanged" event=larkwatch-0123456789abcdef needs_owner=0.35 threshold=0.5 below_threshold=true category=question confidence=0.9 messages=2`

func TestLarkWatchObservationsStrictFiltering(t *testing.T) {
	secret := "SECRET_MESSAGE_TOKEN"
	input := "error " + secret + "\n" + observationLog + "\n" +
		observationLog + " extra=" + secret + "\n" +
		strings.Replace(observationLog, "category=question", "category="+secret, 1) + "\n" +
		strings.Replace(observationLog, "level=INFO", "level=ERROR", 1) + "\n" +
		strings.Replace(observationLog, "needs_owner=0.35", "needs_owner=999", 1) + "\n" +
		observationLog // incomplete final line must be ignored
	got := filteredWatchObservations(input)
	if len(got) != 1 || !strings.Contains(got[0], "类型 question") || strings.Contains(got[0], secret) || strings.Contains(got[0], "larkwatch-") {
		t.Fatalf("unexpected filtered records: %#v", got)
	}
	many := filteredWatchObservations(strings.Repeat(observationLog+"\n", 25))
	if len(many) != 20 {
		t.Fatalf("expected bounded records, got %d", len(many))
	}
	if got := filteredWatchObservations("partial " + observationLog + "\n"); len(got) != 0 {
		t.Fatalf("truncated line accepted: %#v", got)
	}
}

func TestLarkWatchObservationLocalUIAndRemoteIsolation(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Data["feishu"] = map[string]any{"managed": true}
	a.Live.Core.watchStderr = newRingBuffer(8192)
	_, _ = fmt.Fprintln(a.Live.Core.watchStderr, observationLog)
	_, _ = fmt.Fprintln(a.Live.Core.watchStderr, "SECRET_MESSAGE_TOKEN")
	tt := ui.NewTester(func() { ui.ScrollView().Style(s.Grow(1)).Children(func() { a.liveFeishuSettings() }) }, 900, 1500)
	if !tt.HasText("判断观察记录（本机）") || !tt.HasText("2026-11-29T12:34:56+08:00 · 类型 question · 需主人 0.350 · 阈值 0.500 · 低于阈值 true · 置信度 0.900 · 消息数 2") {
		t.Fatal("local observation record not displayed")
	}
	if tt.HasText("SECRET_MESSAGE_TOKEN") {
		t.Fatal("raw stderr displayed")
	}
	a.Settings.Hosts = append(a.Settings.Hosts[:1], demoHost{ID: "remote", Name: "remote"})
	a.Settings.Host = 1
	touch()
	tt.Frame()
	if tt.HasText("判断观察记录（本机）") || tt.HasText("2026-11-29T12:34:56+08:00 · 类型 question · 需主人 0.350 · 阈值 0.500 · 低于阈值 true · 置信度 0.900 · 消息数 2") || !tt.HasText("判断观察记录仅可在托管看门狗的本机桌面查看，手机及远程主机不可在此查看。") {
		t.Fatal("remote host must not show local observations")
	}
}

func TestStopLarkWatchForceKillsOnHang(t *testing.T) {
	m := &localBackend{}
	cmd := exec.Command("sh", "-c", "trap '' INT; sleep 30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	m.mu.Lock()
	m.watchCmd, m.watchDone = cmd, done
	m.mu.Unlock()

	started := time.Now()
	m.stopLarkWatch()
	if time.Since(started) > watchStopGrace+5*time.Second {
		t.Fatalf("stop took too long: %v", time.Since(started))
	}
	if _, running, _ := m.LarkWatchStatus(); running {
		t.Fatal("want stopped after force kill")
	}
}

func TestResolveNodeDirPrefersPath(t *testing.T) {
	origLook := nodeLookPath
	nodeLookPath = func(string) (string, error) { return "/opt/homebrew/bin/node", nil }
	t.Cleanup(func() { nodeLookPath = origLook })
	if got := resolveNodeDir(t.TempDir()); got != "/opt/homebrew/bin" {
		t.Fatalf("got %q", got)
	}
}

func TestResolveNodeDirFallsBackToKnownLocations(t *testing.T) {
	origLook, origStat := nodeLookPath, larkStat
	nodeLookPath = func(string) (string, error) { return "", errors.New("not found") }
	home := t.TempDir()
	larkStat = func(path string) bool { return os.PathSeparator != 0 && strings.HasPrefix(path, home) }
	t.Cleanup(func() { nodeLookPath, larkStat = origLook, origStat })
	nvmBin := filepath.Join(home, ".nvm", "versions", "node", "v26.13.0", "bin")
	if err := os.MkdirAll(nvmBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveNodeDir(home); got != nvmBin {
		t.Fatalf("got %q", got)
	}
}

func TestResolveNodeDirMissing(t *testing.T) {
	origLook, origStat := nodeLookPath, larkStat
	nodeLookPath = func(string) (string, error) { return "", errors.New("not found") }
	larkStat = func(string) bool { return false }
	t.Cleanup(func() { nodeLookPath, larkStat = origLook, origStat })
	if got := resolveNodeDir(t.TempDir()); got != "" {
		t.Fatalf("want empty, got %q", got)
	}
}

func TestLarkWatchPreferencesRestoreOnStartup(t *testing.T) {
	dir := t.TempDir()
	a := newConnectedPreview(dir)
	a.Settings.Preferences.LarkWatch = true
	a.Settings.Preferences.LarkWatchGroups = "oc_one,oc_two"
	a.Settings.Preferences.LarkWatchSeconds = "45"
	if !a.Settings.savePreferences() {
		t.Fatal(a.Settings.Error)
	}
	restored := newConnectedPreview(dir)
	if restored.Live.Core.watchInterval != "45s" {
		t.Fatal("interval not restored")
	}
	if !restored.Live.Core.watchOn || restored.Live.Core.watchGroups != "oc_one,oc_two" {
		t.Fatalf("preferences not restored: enabled=%v groups=%q", restored.Live.Core.watchOn, restored.Live.Core.watchGroups)
	}
}

func TestWatchSeconds(t *testing.T) {
	for in, want := range map[string]string{"": "30", " 10 ": "10", "60": "60", "9": "", "0": "", "-2": "", "30s": "", "1.5": "", "999999999999999": ""} {
		got, ok := watchSeconds(in)
		if ok != (want != "") || ok && got != want {
			t.Errorf("%q => %q, %v", in, got, ok)
		}
	}
}
