package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDirectPairRoundTrip(t *testing.T) {
	token := strings.Repeat("a", 64)
	cfg := directAccessConfig{Enabled: true, Address: "127.0.0.1", Port: 41000}
	p, err := startDirectPair(cfg, token, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	tt := ui.NewTester(func() {
		ui.Image(p.bitmap).Style(style.Width(500), style.Height(500))
	}, 500, 500)
	raw, err := decodePairImage(tt.Image())
	if err != nil || strings.Contains(raw, token) {
		t.Fatal("QR could not be decoded or exposed the token", err)
	}
	if _, err := parseDirectCode(raw); err == nil {
		t.Fatal("loopback allowed")
	}
	// Exercise the actual claim on loopback without opening a LAN port.
	d, err := parseDirectCode(strings.Replace(raw, "127.0.0.1", "192.168.1.10", 1))
	if err != nil {
		t.Fatal(err)
	}
	d.raw = raw
	d.endpoint = strings.Replace(d.endpoint, "192.168.1.10", "127.0.0.1", 1)
	bad := d
	bad.ticket = "invalid"
	if _, err = bad.claim(context.Background()); err == nil {
		t.Fatal("bad ticket accepted")
	}
	got, err := d.claim(context.Background())
	if err != nil || got != token {
		t.Fatal("claim failed", err)
	}
	if _, err = d.claim(context.Background()); err == nil {
		t.Fatal("replayed")
	}
	if p.state.Load() != pairClaimed {
		t.Fatal("missing claim status")
	}
}

func TestDirectPairStops(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		p, err := startDirectPair(directAccessConfig{Address: "127.0.0.1", Port: 41000}, strings.Repeat("a", 64), 30*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if cancel {
			p.close()
		}
		deadline := time.Now().Add(time.Second)
		for p.state.Load() == pairWaiting && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if p.state.Load() != pairClosed {
			t.Fatal("still active")
		}
		p.close()
	}
}

func TestDirectPairSettingsLifecycle(t *testing.T) {
	a := alignmentPreview(t)
	a.Settings.Hosts = []demoHost{{ID: "local", Name: "此 Mac", Local: true}}
	a.Settings.Host = 0
	a.Settings.Open, a.Settings.Tab = true, "remote-access"
	l := a.Live
	l.Connected = true
	l.Config.DirectAccess = &directAccessConfig{Enabled: true, Address: "192.168.1.1", Port: 41000}
	l.Direct.Token = strings.Repeat("a", 64)
	tt := ui.NewTester(a.View, 1100, 1600)
	if !tt.HasText("生成直连二维码") {
		t.Fatal("missing action")
	}
	p, err := startDirectPair(directAccessConfig{Address: "127.0.0.1", Port: 41000}, l.Direct.Token, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	l.DirectPair = p
	touch()
	tt.Frame()
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "direct-scan.png"))
	}
	click(t, tt, "取消扫码配对")
	if l.DirectPair != nil || p.state.Load() != pairClosed {
		t.Fatal("cancel failed")
	}
}
