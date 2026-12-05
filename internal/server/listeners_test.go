package server

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func reservedAddr(t *testing.T, host string) (net.Listener, string) {
	t.Helper()
	listener, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	return listener, listener.Addr().String()
}

func okServer() *http.Server {
	return &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "ok") }), ReadHeaderTimeout: 5 * time.Second}
}

func getBody(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	return string(body), err
}

func TestServeListenersRetriesAdditionalAddress(t *testing.T) {
	optionalListenRetry = 10 * time.Millisecond
	t.Cleanup(func() { optionalListenRetry = 3 * time.Second })

	srv := okServer()
	t.Cleanup(func() { _ = srv.Close() })
	primaryReservation, primary := reservedAddr(t, "127.0.0.1")
	if err := primaryReservation.Close(); err != nil {
		t.Fatal(err)
	}
	// 额外地址先被占住，模拟网卡地址尚未就绪（同一条 net.Listen 失败路径）。
	blocker, additional := reservedAddr(t, "127.0.0.1")
	t.Cleanup(func() { _ = blocker.Close() })

	exited, err := serveListeners(context.Background(), srv, primary, []string{additional})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if body, err := getBody(ctx, "http://"+primary); err != nil || body != "ok" {
		t.Fatalf("primary listener: body=%q err=%v", body, err)
	}
	probe, cancelProbe := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancelProbe()
	if _, err := getBody(probe, "http://"+additional); err == nil {
		t.Fatal("additional listener served while its address was unavailable")
	}

	if err := blocker.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		body, err := getBody(ctx, "http://"+additional)
		if err == nil {
			if body != "ok" {
				t.Fatalf("additional listener: body=%q", body)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("additional listener never bound: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-exited; !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("primary exit: %v", err)
	}
}

func TestServeListenersFailsWhenPrimaryUnavailable(t *testing.T) {
	blocker, primary := reservedAddr(t, "127.0.0.1")
	t.Cleanup(func() { _ = blocker.Close() })
	srv := okServer()
	t.Cleanup(func() { _ = srv.Close() })
	if _, err := serveListeners(context.Background(), srv, primary, nil); err == nil {
		t.Fatal("expected the primary bind error")
	}
}

func TestListenWhenReadyStopsWhenCancelled(t *testing.T) {
	blocker, addr := reservedAddr(t, "127.0.0.1")
	t.Cleanup(func() { _ = blocker.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if listener := listenWhenReady(ctx, addr, time.Hour); listener != nil {
		t.Fatal("cancelled wait returned a listener")
	}
}
