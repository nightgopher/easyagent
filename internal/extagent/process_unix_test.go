//go:build unix

package extagent

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExternalCancelStopsChildHoldingOutput(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		// Both shell and child own the pipe. Killing only the shell would
		// leave Wait blocked until WaitDelay expires.
		_, err := new(Manager).execute(ctx, "/bin/sh", []string{"-c", "sleep 10 & echo ready > ready; wait"}, dir, io.Discard)
		done <- err
	}()
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("launcher exited early: %v", err)
		case <-ctx.Done():
			t.Fatal("launcher never ready")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled process returned success")
		}
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("child still holding output")
	}
}
