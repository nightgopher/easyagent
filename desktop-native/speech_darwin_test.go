//go:build darwin

package main

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestDarwinSpeechLifecycleAndCleanup(t *testing.T) {
	if !platformSpeechAvailable() {
		t.Fatal("expected platformSpeechAvailable() to be true on darwin")
	}
	origCmd := darwinCommandFunc
	t.Cleanup(func() {
		darwinCommandFunc = origCmd
		_ = platformStopSpeech(context.Background())
	})

	var capturedFile string
	darwinCommandFunc = func(_ string, args ...string) *exec.Cmd {
		if len(args) > 0 && args[0] != "--" {
			capturedFile = args[0]
		}
		return exec.Command("/bin/sleep", "5")
	}

	if err := platformPlaySpeech(context.Background(), []byte("fake-mp3-bytes")); err != nil {
		t.Fatalf("platformPlaySpeech failed: %v", err)
	}
	if capturedFile == "" {
		t.Fatal("expected temporary audio file path")
	}
	if _, err := os.Stat(capturedFile); err != nil {
		t.Fatalf("expected temp audio file to exist while playing: %v", err)
	}
	playing, err := platformSpeechPlaying(context.Background())
	if err != nil || !playing {
		t.Fatalf("expected playing=true, got playing=%v err=%v", playing, err)
	}
	if err := platformStopSpeech(context.Background()); err != nil {
		t.Fatalf("platformStopSpeech failed: %v", err)
	}
	playing, err = platformSpeechPlaying(context.Background())
	if err != nil || playing {
		t.Fatalf("expected playing=false after stop, got playing=%v err=%v", playing, err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(capturedFile); os.IsNotExist(err) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(capturedFile); !os.IsNotExist(err) {
		t.Fatalf("expected temp audio file %q to be removed on stop", capturedFile)
	}
}
