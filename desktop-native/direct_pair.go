package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/skip2/go-qrcode"
)

// EA1|ip|service port|claim port|ticket|key. Only the ticket travels over
// HTTP. AES-GCM binds the sealed credential to the exact QR contents.
type directPair struct {
	server *http.Server
	timer  *time.Timer
	bitmap *ui.Bitmap
	state  atomic.Int32
}

const (
	pairWaiting int32 = iota
	pairClaimed
	pairClosed
)

func (p *directPair) close() {
	if p == nil {
		return
	}
	p.state.CompareAndSwap(pairWaiting, pairClosed)
	if p.timer != nil {
		p.timer.Stop()
	}
	_ = p.server.Close()
}

func startDirectPair(cfg directAccessConfig, token string, ttl time.Duration) (*directPair, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort(cfg.Address, "0"))
	if err != nil {
		return nil, err
	}
	p := &directPair{server: &http.Server{ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 4096}}
	ok := false
	defer func() {
		if !ok {
			_ = ln.Close()
		}
	}()
	secret := make([]byte, 64)
	if _, err = rand.Read(secret); err != nil {
		return nil, err
	}
	ticket := base64.StdEncoding.EncodeToString(secret[:32])
	raw := fmt.Sprintf("EA1|%s|%d|%d|%s|%s", cfg.Address, cfg.Port, ln.Addr().(*net.TCPAddr).Port, ticket, base64.StdEncoding.EncodeToString(secret[32:]))
	block, err := aes.NewCipher(secret[32:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(token), []byte(raw))
	png, err := qrcode.Encode(raw, qrcode.Medium, 500)
	if err != nil {
		return nil, err
	}
	p.bitmap, err = ui.DecodeBitmap(png)
	if err != nil {
		return nil, err
	}
	expires := time.Now().Add(ttl)
	p.server.SetKeepAlivesEnabled(false)
	p.server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/pair" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-EA-Ticket")), []byte(ticket)) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !time.Now().Before(expires) || !p.state.CompareAndSwap(pairWaiting, pairClaimed) {
			w.WriteHeader(http.StatusGone)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(sealed)
		go p.server.Shutdown(context.Background())
	})
	ok = true
	p.timer = time.AfterFunc(ttl, func() { p.state.CompareAndSwap(pairWaiting, pairClosed); _ = p.server.Shutdown(context.Background()) })
	go func() { _ = p.server.Serve(ln); p.state.CompareAndSwap(pairWaiting, pairClosed) }()
	return p, nil
}

func (a *preview) cancelDirectPair() {
	l := a.Live
	l.DirectPair.close()
	l.DirectPair = nil
	l.DirectPairNote = ""
}
func (a *preview) beginDirectPair() {
	l := a.Live
	cfg := l.Config.DirectAccess
	if !a.Settings.host().Local || !l.Connected || cfg == nil || !cfg.Enabled || cfg.validate() != nil || l.Direct.Token == "" || l.Loading[directAccessLoading] || (l.Core != nil && l.Core.DirectStatus() != "") {
		return
	}
	a.clearRemotePair()
	p, err := startDirectPair(*cfg, l.Direct.Token, 5*time.Minute)
	if err != nil {
		l.DirectPairNote = "无法生成二维码。请检查网络，或使用手动连接。"
		return
	}
	l.DirectPair = p
}

func (a *preview) updateDirectPair() bool {
	l := a.Live
	p := l.DirectPair
	if p == nil {
		return false
	}
	if !a.Settings.Open || a.Settings.Tab != "remote-access" || !a.Settings.host().Local || !l.Connected {
		a.cancelDirectPair()
		return true
	}
	switch p.state.Load() {
	case pairWaiting:
		return false
	case pairClaimed:
		l.DirectPairNote = "配对码已领取，请在手机上确认连接。"
	default:
		l.DirectPairNote = "二维码已失效，请重新生成。"
	}
	p.timer.Stop()
	l.DirectPair = nil
	return true
}
