package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var errDirectCode = errors.New("直连二维码无效，请重新扫码")

type directCode struct {
	raw, address, endpoint, ticket string
	key                            []byte
}

func parseDirectCode(raw string) (directCode, error) {
	f := strings.SplitN(raw, "|", 7)
	if len(f) != 6 || f[0] != "EA1" {
		return directCode{}, errDirectCode
	}
	port, err := strconv.Atoi(f[2])
	cfg := directAccessConfig{Address: f[1], Port: port}
	if err != nil || cfg.validate() != nil {
		return directCode{}, errDirectCode
	}
	service := "http://" + cfg.listen()
	cfg.Port, err = strconv.Atoi(f[3])
	if err != nil || cfg.validate() != nil {
		return directCode{}, errDirectCode
	}
	ticket, e := base64.StdEncoding.DecodeString(f[4])
	key, err := base64.StdEncoding.DecodeString(f[5])
	if e != nil || err != nil || len(key) != 32 || len(ticket) != 32 {
		return directCode{}, errDirectCode
	}
	return directCode{raw, service, "http://" + cfg.listen() + "/pair", f[4], key}, nil
}

func (d directCode) claim(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", d.endpoint, nil)
	if err != nil {
		return "", errDirectCode
	}
	req.Header.Set("X-EA-Ticket", d.ticket)
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", errDirectCode
	}
	buf, err := io.ReadAll(io.LimitReader(resp.Body, 93))
	if err != nil || len(buf) != 92 {
		return "", errDirectCode
	}
	block, err := aes.NewCipher(d.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	token, err := gcm.Open(nil, buf[:12], buf[12:], []byte(d.raw))
	if err != nil {
		return "", err
	}
	if _, err = hex.DecodeString(string(token)); err != nil {
		return "", errDirectCode
	}
	return string(token), nil
}

func (a *preview) claimDirectCode(raw string) {
	d, err := parseDirectCode(raw)
	l := a.Live
	if err != nil {
		l.Error = err.Error()
		return
	}
	epoch := l.epoch
	l.Loading["host-save"] = true
	go func() {
		token, err := d.claim(l.ctx)
		a.post(epoch, func() {
			l.Loading["host-save"] = false
			if err != nil {
				l.Error = "直连失败，请确认手机与电脑在同一网络并重新生成二维码。"
				return
			}
			a.PhonePair.Code = ""
			a.PhonePair.Pending = &phonePairPending{DirectURL: d.address, Token: token}
			a.savePhonePair()
		})
	}()
}
