//go:build darwin

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
)

type darwinSpeechPlayer struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	tempFile string
	seq      uint64
}

var (
	macSpeech         = &darwinSpeechPlayer{}
	darwinAfplayBin   = "/usr/bin/afplay"
	darwinSayBin      = "/usr/bin/say"
	darwinCommandFunc = func(name string, args ...string) *exec.Cmd {
		return exec.Command(name, args...) // #nosec G204 -- fixed macOS system binaries (/usr/bin/afplay, /usr/bin/say)
	}
)

func platformSpeechAvailable() bool { return true }

func platformSystemSpeech(ctx context.Context, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("没有可朗读的内容")
	}
	return macSpeech.start(darwinCommandFunc(darwinSayBin, "--", text), "")
}

func platformPlaySpeech(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(data) == 0 {
		return errors.New("音频内容为空")
	}
	f, err := os.CreateTemp("", "easyagent-tts-*.mp3")
	if err != nil {
		return err
	}
	name := f.Name()
	if err = os.Chmod(name, 0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return err
	}
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return err
	}
	if err = f.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err = macSpeech.start(darwinCommandFunc(darwinAfplayBin, name), name); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func platformSpeechPlaying(context.Context) (bool, error) {
	macSpeech.mu.Lock()
	defer macSpeech.mu.Unlock()
	return macSpeech.cmd != nil, nil
}

func platformStopSpeech(context.Context) error {
	macSpeech.stop()
	return nil
}

func (p *darwinSpeechPlayer) start(cmd *exec.Cmd, tempFile string) error {
	p.stop()
	if err := cmd.Start(); err != nil {
		return err
	}
	p.mu.Lock()
	p.seq++
	seq := p.seq
	p.cmd = cmd
	p.tempFile = tempFile
	p.mu.Unlock()

	go func() {
		_ = cmd.Wait()
		p.mu.Lock()
		if p.seq == seq {
			p.cmd = nil
			if p.tempFile != "" {
				_ = os.Remove(p.tempFile)
				p.tempFile = ""
			}
		}
		p.mu.Unlock()
	}()
	return nil
}

func (p *darwinSpeechPlayer) stop() {
	p.mu.Lock()
	cmd := p.cmd
	tempFile := p.tempFile
	p.seq++
	p.cmd = nil
	p.tempFile = ""
	p.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if tempFile != "" {
		_ = os.Remove(tempFile)
	}
}
