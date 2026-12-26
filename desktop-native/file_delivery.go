package main

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

// Stamped when reducing the originating connection's event or snapshot, not
// when rendering a card (old messages can still be visible during reconnect).
type deliverySource struct {
	epoch     uint64
	sessionID string
}

func (a *preview) deliveryEndpoint(s *session, m *message) string {
	l, source := a.Live, m.deliverySource
	if l == nil {
		return ""
	}
	if l.Client == nil || source.epoch == 0 || source.epoch != l.epoch || source.sessionID == "" || source.sessionID != s.RemoteID || a.current() != s {
		l.Error = "文件来源已变更，请重新连接并加载原会话"
		return ""
	}
	path := str(m.Details["path"])
	if !validDeliveryPath(path) {
		l.Error = "交付文件不是有效的工作区相对路径"
		return ""
	}
	return a.workspacePath("download", path, source.sessionID)
}

func validDeliveryPath(path string) bool {
	return fs.ValidPath(path) && path != "." && !strings.Contains(path, `\`) && filepath.IsLocal(filepath.FromSlash(path)) && strings.IndexFunc(path, unicode.IsControl) < 0
}

func previewableDelivery(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".md", ".markdown":
		return true
	}
	return false
}

func (a *preview) previewDeliveredFile(s *session, m *message) {
	endpoint := a.deliveryEndpoint(s, m)
	if endpoint == "" || !previewableDelivery(str(m.Details["path"])) {
		return
	}
	if m.Expanded {
		m.Text, m.Expanded = "", false
		return
	}
	a.previewDelivery(endpoint, func(text string) { m.Text, m.Expanded = text, true })
}

func (a *preview) previewDelivery(endpoint string, show func(string)) {
	a.run("delivery-preview", func(ctx context.Context, b *backendClient) (any, error) {
		var data []byte
		if err := b.request(ctx, http.MethodGet, endpoint, nil, &data); err != nil {
			return nil, err
		}
		if len(data) > 64<<10 || !utf8.Valid(data) {
			return nil, errors.New("仅可预览 64 KiB 以内的 UTF-8 文本，请另存查看")
		}
		text := string(data)
		for _, r := range text {
			if unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' {
				return nil, errors.New("文件不是纯文本，请另存查看")
			}
		}
		return text, nil
	}, func(v any) { show(str(v)) })
}

func (a *preview) saveDeliveredFile(s *session, m *message, choose func(mygo.SaveDialogOptions) (string, error)) {
	endpoint := a.deliveryEndpoint(s, m)
	if endpoint == "" {
		return
	}
	a.saveDelivery(endpoint, str(m.Details["path"]), choose)
}

func (a *preview) saveDelivery(endpoint, path string, choose func(mygo.SaveDialogOptions) (string, error)) {
	// Only the basename is suggested locally. The attachment never supplies a
	// URL, credentials or destination; even scripts are just saved as bytes.
	name := filepath.Base(path)
	if strings.HasPrefix(name, ".") {
		name = "download-" + name
	}
	a.run("delivery-save", func(ctx context.Context, b *backendClient) (any, error) {
		target, err := choose(mygo.SaveDialogOptions{Title: "另存交付文件", DefaultPath: name})
		if err != nil || target == "" {
			return nil, err
		}
		var data []byte
		if err := b.request(ctx, http.MethodGet, endpoint, nil, &data); err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Atomic replacement also avoids following a destination symlink or
		// inheriting executable bits from a pre-existing destination.
		f, err := os.CreateTemp(filepath.Dir(target), ".easyagent-download-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		if err := errors.Join(err, f.Close()); err != nil {
			return nil, err
		}
		return target, os.Rename(f.Name(), target)
	}, func(v any) {
		if target := str(v); target != "" {
			a.Live.Notice = "已保存到本机：" + target
		}
	})
}
