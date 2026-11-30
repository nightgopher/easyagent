package larkwatch

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTriageObservationDoesNotAffectRelay(t *testing.T) {
	for _, tc := range []struct {
		name, settings, response  string
		triageStatus, relayStatus int
		wantCalls                 int
		wantLog                   string
	}{
		{"disabled", `{"jev_observe_triage":false}`, "", 200, 200, 0, ""},
		{"missing setting", `{}`, "", 200, 200, 0, "settings response"},
		{"invalid setting", `secret-response`, "", 200, 200, 0, "settings response"},
		{"low score", `{"jev_observe_triage":true}`, `{"wake":true,"skipped":false,"needs_owner":0.1,"confidence":0.8,"category":"routine"}`, 200, 200, 1, "below_threshold=true"},
		{"high score", `{"jev_observe_triage":true}`, `{"wake":true,"skipped":false,"needs_owner":0.9,"confidence":0.8,"category":"question"}`, 200, 200, 1, "below_threshold=false"},
		{"untrusted category", `{"jev_observe_triage":true}`, `{"needs_owner":0.5,"confidence":0.8,"category":"secret-category"}`, 200, 200, 1, "category=unknown"},
		{"judge unavailable", `{"jev_observe_triage":true}`, `{"reason":"secret-reason"}`, 200, 200, 1, "judge unavailable"},
		{"bad response", `{"jev_observe_triage":true}`, `secret-response`, 200, 200, 1, "invalid response"},
		{"http failure", `{"jev_observe_triage":true}`, `secret-response`, 500, 200, 1, "http status"},
		{"relay failure", `{"jev_observe_triage":true}`, `{"needs_owner":0.1,"confidence":0.8,"category":"routine"}`, 200, 500, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer secret-key" {
					t.Error("missing authentication")
				}
				if r.Method == "GET" && r.URL.Path == "/settings/model-services" {
					fmt.Fprint(w, tc.settings)
					return
				}
				calls.Add(1)
				if r.Method != "POST" || r.URL.Path != "/triage" {
					t.Error("unexpected request")
				}
				var body struct {
					Messages []struct{ From, Chat, Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 1 || body.Messages[0].From != "王伟" || body.Messages[0].Chat != "王伟" || body.Messages[0].Content != "secret-message" {
					t.Errorf("unexpected payload or decoding error: %v", err)
				}
				w.WriteHeader(tc.triageStatus)
				fmt.Fprint(w, tc.response)
			}))
			defer server.Close()
			lark := standardLark(msgJSON("id", 11, "2026-11-12 09:30", "peer", "王伟", "secret-message"), 11)
			watch, rec := newTestWatchWithRelay(t, lark, func(string, map[string]string) (int, string) { return 200, "ok" }, func(map[string]string) (int, string) { return tc.relayStatus, `{"status":"accepted"}` })
			var logs strings.Builder
			watch.log = slog.New(slog.NewTextHandler(&logs, nil))
			watch.cfg.CoreURL, watch.cfg.APIKey = server.URL, "secret-key"
			if err := watch.init(context.Background()); err != nil {
				t.Fatal(err)
			}
			rewind(watch, testPeerChat, 10)
			err := watch.poll(context.Background(), context.Background())
			watch.waitObservation()
			if (err != nil) != (tc.relayStatus != 200) {
				t.Fatalf("relay error = %v", err)
			}
			if len(rec.byPath("relay")) != 1 {
				t.Fatal("relay not called")
			}
			wantPos := int64(11)
			if tc.relayStatus != 200 {
				wantPos = 10
			}
			if watch.state.Position(testPeerChat) != wantPos {
				t.Fatalf("position = %d, want %d", watch.state.Position(testPeerChat), wantPos)
			}
			if int(calls.Load()) != tc.wantCalls {
				t.Fatalf("triage calls = %d", calls.Load())
			}
			if tc.wantLog != "" && !strings.Contains(logs.String(), tc.wantLog) {
				t.Fatalf("missing observation log: %s", logs.String())
			}
			for _, secret := range []string{"secret-key", "secret-message", "secret-response", "secret-reason", "secret-category", server.URL} {
				if strings.Contains(logs.String(), secret) {
					t.Fatalf("log leaked %q", secret)
				}
			}
		})
	}
}

func TestTriageTimeoutAndRedirect(t *testing.T) {
	for _, scenario := range []string{"settings timeout", "triage timeout", "settings redirect", "triage redirect"} {
		t.Run(scenario, func(t *testing.T) {
			var redirectCalls atomic.Int32
			destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirectCalls.Add(1) }))
			defer destination.Close()
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				settings := r.URL.Path == "/settings/model-services"
				if (settings && scenario == "settings redirect") || (!settings && scenario == "triage redirect") {
					http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
					return
				}
				if (settings && scenario == "settings timeout") || (!settings && scenario == "triage timeout") {
					<-release
					return
				}
				fmt.Fprint(w, `{"jev_observe_triage":true}`)
			}))
			defer server.Close()
			defer close(release)
			lark := standardLark(msgJSON("id", 11, "2026-11-12 09:30", "peer", "王伟", "hello"), 11)
			watch, rec := newTestWatchWithRelay(t, lark, func(string, map[string]string) (int, string) { return 200, "ok" }, func(map[string]string) (int, string) { return 200, `{"status":"accepted"}` })
			watch.cfg.CoreURL, watch.cfg.APIKey = server.URL, "key"
			watch.cfg.TriageTimeout = 100 * time.Millisecond
			if err := watch.init(context.Background()); err != nil {
				t.Fatal(err)
			}
			rewind(watch, testPeerChat, 10)
			start := time.Now()
			if err := watch.poll(context.Background(), context.Background()); err != nil {
				t.Fatal(err)
			}
			watch.waitObservation()
			if time.Since(start) > watch.cfg.TriageTimeout+time.Second {
				t.Fatal("observation exceeded deadline")
			}
			if len(rec.byPath("relay")) != 1 || watch.state.Position(testPeerChat) != 11 || redirectCalls.Load() != 0 {
				t.Fatal("observation changed relay/position or followed redirect")
			}
		})
	}
}

func TestTriageReadsLiveSetting(t *testing.T) {
	var enabled atomic.Bool
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/settings/model-services" {
			fmt.Fprintf(w, `{"jev_observe_triage":%t}`, enabled.Load())
			return
		}
		calls.Add(1)
		fmt.Fprint(w, `{"needs_owner":0.5,"confidence":0.8,"category":"work"}`)
	}))
	defer server.Close()
	w := &Watch{cfg: Config{CoreURL: server.URL, APIKey: "key"}, log: slog.Default()}
	items := []sighting{{chat: P2PChat{Name: "chat"}, msgs: []Message{{Content: "hello"}}}}
	w.observeTriage(context.Background(), items)
	enabled.Store(true)
	w.observeTriage(context.Background(), items)
	enabled.Store(false)
	w.observeTriage(context.Background(), items)
	if calls.Load() != 1 {
		t.Fatalf("triage calls = %d, want 1", calls.Load())
	}
}

func TestTriageHonorsCancellation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}))
	defer server.Close()
	defer close(release)
	w := &Watch{cfg: Config{CoreURL: server.URL, APIKey: "key"}, log: slog.Default()}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.observeTriage(ctx, nil); close(done) }()
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("observation ignored cancellation")
	}
}

func TestBlockedObservationDoesNotBlockPollOrRetry(t *testing.T) {
	started := make(chan struct{})
	var settingsCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		settingsCalls.Add(1)
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	var relayStatus atomic.Int32
	relayStatus.Store(200)
	lark := standardLark(msgJSON("id", 11, "2026-11-12 09:30", "peer", "王伟", "hello"), 11)
	watch, rec := newTestWatchWithRelay(t, lark, func(string, map[string]string) (int, string) { return 200, "ok" }, func(map[string]string) (int, string) { return int(relayStatus.Load()), `{"status":"accepted"}` })
	watch.cfg.CoreURL, watch.cfg.APIKey = server.URL, "key"
	if err := watch.init(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rewind(watch, testPeerChat, 10)
	if err := watch.poll(context.Background(), ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("observation did not start")
	}
	// A failed relay must return immediately and leave its position for retry.
	rewind(watch, testPeerChat, 10)
	relayStatus.Store(500)
	if err := watch.poll(context.Background(), ctx); err == nil || watch.state.Position(testPeerChat) != 10 {
		t.Fatalf("failed relay: error=%v position=%d", err, watch.state.Position(testPeerChat))
	}
	relayStatus.Store(200)
	if err := watch.poll(context.Background(), ctx); err != nil || watch.state.Position(testPeerChat) != 11 {
		t.Fatalf("retry: error=%v position=%d", err, watch.state.Position(testPeerChat))
	}
	if len(rec.byPath("relay")) != 3 || settingsCalls.Load() != 1 {
		t.Fatal("relay or bounded observation count incorrect")
	}
	cancel()
	done := make(chan struct{})
	go func() { watch.waitObservation(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("observation did not stop on cancellation")
	}
}

func TestOneShotCancelsObservationOnExit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	lark := standardLark(msgJSON("id", 11, "2026-11-12 09:30", "peer", "王伟", "hello"), 11)
	original := lark.handler
	var reads atomic.Int32
	lark.handler = func(args []string) (string, error) {
		joined := strings.Join(args, " ")
		if strings.HasPrefix(joined, "im +chat-messages-list") && strings.Contains(joined, testPeerChat) && reads.Add(1) == 1 {
			return `{"ok":true,"data":{"messages":[]}}`, nil
		}
		return original(args)
	}
	watch, rec := newTestWatchWithRelay(t, lark, func(string, map[string]string) (int, string) { return 200, "ok" }, func(map[string]string) (int, string) { return 200, `{"status":"accepted"}` })
	watch.cfg.CoreURL, watch.cfg.APIKey, watch.cfg.OneShot = server.URL, "key", true
	var logs strings.Builder
	watch.log = slog.New(slog.NewTextHandler(&logs, nil))
	done := make(chan error, 1)
	go func() { done <- watch.Run(context.Background()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("one-shot waited for observation")
	}
	if len(rec.byPath("relay")) != 1 || watch.state.Position(testPeerChat) != 11 {
		t.Fatal("one-shot delivery failed")
	}
	if strings.Contains(logs.String(), "triage observation only; relay unchanged") {
		t.Fatal("unfinished observation reported as completed")
	}
	watch.observeMu.Lock()
	defer watch.observeMu.Unlock()
	if watch.observeDone != nil {
		t.Fatal("observation survived one-shot exit")
	}
}

func TestPollWithoutRunDoesNotObserve(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	lark := standardLark(msgJSON("id", 11, "2026-11-12 09:30", "peer", "王伟", "hello"), 11)
	watch, _ := newTestWatchWithRelay(t, lark, func(string, map[string]string) (int, string) { return 200, "ok" }, func(map[string]string) (int, string) { return 200, `{"status":"accepted"}` })
	watch.cfg.CoreURL, watch.cfg.APIKey = server.URL, "key"
	if err := watch.init(context.Background()); err != nil {
		t.Fatal(err)
	}
	rewind(watch, testPeerChat, 10)
	if err := watch.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	watch.waitObservation()
	if calls.Load() != 0 {
		t.Fatal("standalone Poll started observation")
	}
}

func TestTriageNoKeyNeverRequests(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	w := &Watch{cfg: Config{CoreURL: server.URL}, log: slog.Default()}
	w.observeTriage(context.Background(), nil)
	if calls.Load() != 0 {
		t.Fatal("unauthenticated request")
	}
}
