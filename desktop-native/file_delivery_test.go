package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestNativeCoreRemoteHelloDelivery(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	host, _, workspace, _ := nativeCoreFixture(t)
	// A second desktop is a remote client of the ephemeral loopback core.
	a := newConnectedPreview(t.TempDir())
	a.Live.Config.Hosts = []hostConfig{{ID: "fixture", Name: "fixture", URL: host.Live.Client.URL, HasToken: true}}
	a.Live.Config.ActiveHost = "fixture"
	a.Live.Secrets = &memorySecrets{values: map[string]string{"host/fixture": host.Live.Client.Token}}
	a.syncSettingsConfig()
	a.connectLive()
	t.Cleanup(a.closeLive)
	waitNative(t, a, func() bool { return a.Live.Connected })
	a.createLiveSessionIn("", workspace, "")
	waitNative(t, a, func() bool { return a.current().RemoteID != "" })
	s := a.current()
	s.Draft = "fixture_hello_delivery"
	a.submitLive()
	waitNative(t, a, func() bool {
		if len(s.Confirmations) != 0 {
			switch s.Confirmations[0].ToolName {
			case "write", "send_file":
				a.confirmLive(true)
			default:
				t.Fatalf("unexpected fixture tool: %s", s.Confirmations[0].ToolName)
			}
		}
		return s.Run != nil && !s.Running
	})
	card := func() *message {
		t.Helper()
		for _, m := range s.Messages {
			if m.Kind == "file" && m.Details["path"] == "hello.txt" && number(m.Details["size"]) == float64(len("hello from the fixture\n")) {
				return m
			}
		}
		t.Fatal("missing structured hello.txt card")
		return nil
	}
	liveCard := card()
	tt := ui.NewTester(func() { a.conversationMessage(s, 0, liveCard, func() bool { return false }) }, 600, 320)
	tt.Frame()
	if err := tt.Click("预览文本"); err != nil {
		t.Fatal(err)
	}
	waitNative(t, a, func() bool { return !a.Live.Loading["delivery-preview"] })
	if !liveCard.Expanded || liveCard.Text != "hello from the fixture\n" {
		t.Fatalf("in-app preview failed: %s", a.Live.Error)
	}
	tt.Frame()
	if !tt.HasText(liveCard.Text) {
		t.Fatal("preview text not rendered")
	}
	unauthorized, err := newBackendClient(a.Live.Client.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := unauthorized.request(context.Background(), "GET", a.deliveryEndpoint(s, liveCard), nil, nil); err != errUnauthorized {
		t.Fatalf("expected denied download without credentials: %v", err)
	}
	// A later turn puts the delivery in the stored baseline rather than the
	// last run's replay buffer, just as it would be on a cold history load.
	firstRun := s.runID()
	s.Draft = "fixture_next_turn"
	a.submitLive()
	waitNative(t, a, func() bool { return s.runID() != firstRun && !s.Running })
	// Rebuild from the server's persisted history, not tool arguments or a
	// surviving in-memory card. Then save via exactly the card's click handler.
	var snap envelope
	if err := a.Live.Client.request(context.Background(), "GET", sessionPath(s.RemoteID)+"/run", nil, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Type != "snapshot" || len(snap.Messages) == 0 {
		t.Fatal("no stored snapshot")
	}
	s.Messages = nil
	a.receive(snap)
	target := filepath.Join(t.TempDir(), "hello.txt")
	// An explicit overwrite must not inherit an old executable bit.
	if err := os.WriteFile(target, []byte("old fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	a.saveDeliveredFile(s, card(), func(o mygo.SaveDialogOptions) (string, error) {
		if o.DefaultPath != "hello.txt" {
			t.Errorf("suggested path = %q", o.DefaultPath)
		}
		return target, nil
	})
	waitNative(t, a, func() bool { return !a.Live.Loading["delivery-save"] })
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "hello from the fixture\n" || !strings.Contains(a.Live.Notice, target) {
		t.Fatalf("save failed: %v, %s", err, a.Live.Error)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("saved bytes should be private and non-executable")
	}
}

func TestDeliveryRejectsRedirectAndStaleSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var foreignHits, originHits atomic.Int32
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { foreignHits.Add(1) }))
	defer foreign.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originHits.Add(1)
		if r.Header.Get("Authorization") != "Bearer fixture" || r.URL.Path != "/workspace/download" || r.URL.Query().Get("session_id") != "session" || r.URL.Query().Get("path") != "docs & reports/hello.txt" {
			t.Error("incorrect source, scope or authorization")
		}
		http.Redirect(w, r, foreign.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	a := newConnectedPreview(t.TempDir())
	a.Live.Client, _ = newBackendClient(origin.URL, "fixture")
	s := a.current()
	s.RemoteID = "session"
	m := &message{deliverySource: deliverySource{a.Live.epoch, s.RemoteID}, Details: map[string]any{"path": "docs & reports/hello.txt", "url": foreign.URL}}
	target := filepath.Join(t.TempDir(), "hello.txt")
	choose := func(mygo.SaveDialogOptions) (string, error) { return target, nil }
	a.saveDeliveredFile(s, m, choose)
	select {
	case r := <-a.Live.results:
		r.apply()
	case <-t.Context().Done():
		t.Fatal("download did not finish")
	}
	if !strings.Contains(a.Live.Error, "307") || foreignHits.Load() != 0 || originHits.Load() != 1 {
		t.Fatalf("redirect not refused: %s", a.Live.Error)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("failed download created a file")
	}
	for _, path := range []string{foreign.URL + "/hello.txt", "../hello.txt", "/remote/hello.txt"} {
		m.Details["path"] = path
		a.saveDeliveredFile(s, m, choose)
		if !strings.Contains(a.Live.Error, "相对路径") {
			t.Fatalf("did not reject %q", path)
		}
	}
	m.Details["path"] = "hello.txt"
	a.Live.epoch++
	a.previewDeliveredFile(s, m)
	if !strings.Contains(a.Live.Error, "来源") || a.Live.Loading["delivery-preview"] {
		t.Fatal("stale preview was not refused")
	}
	a.saveDeliveredFile(s, m, choose)
	if !strings.Contains(a.Live.Error, "来源") || originHits.Load() != 1 {
		t.Fatal("old card used new connection")
	}
}

func TestDeliveryPreviewTypes(t *testing.T) {
	for path, want := range map[string]bool{"hello.txt": true, "hello.MD": true, "hello.markdown": true, "hello.sh": false, "hello.txt.command": false, "hello.html": false} {
		if previewableDelivery(path) != want {
			t.Errorf("previewableDelivery(%q) != %v", path, want)
		}
	}
}
