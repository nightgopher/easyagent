package larkwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// deliveryError values are also the desktop status protocol. Never include upstream text.
type deliveryError string

func (e deliveryError) Error() string { return string(e) }

const (
	ErrRelayUnavailable deliveryError = "bridge_unavailable"
	errUnsupportedCore  deliveryError = "unsupported_core"
	errNotAdmitted      deliveryError = "not_admitted"
	errRelayFailed      deliveryError = "relay_failed"
	errState            deliveryError = "state_error"
	errTargetChanged    deliveryError = "target_changed"
)

// Injector 只向核心进程内的绑定桥接投递。lark-cli 不参与发送。
type Injector struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// RelayRequest 是托付给飞书桥接的一次任务，字段与核心 POST /feishu/relay 一致。
type RelayRequest struct {
	SessionID string `json:"session_id"`
	Prompt    string `json:"prompt"`
	RequestID string `json:"request_id,omitempty"`
	Title     string `json:"title,omitempty"`
	Preview   string `json:"preview,omitempty"`
}

// Relay 返回核心已受理的状态，不解释或回显服务端自由文本。
func (i *Injector) Relay(ctx context.Context, req RelayRequest) (string, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return "", errRelayFailed
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(i.BaseURL, "/")+"/feishu/relay", bytes.NewReader(body))
	if err != nil {
		return "", errRelayFailed
	}
	r.Header.Set("Content-Type", "application/json")
	if i.APIKey != "" {
		r.Header.Set("Authorization", "Bearer "+i.APIKey)
	}
	client := http.Client{Timeout: 10 * time.Minute}
	if i.HTTP != nil {
		client = *i.HTTP
	}
	// A redirect is not a bound bridge: never forward prompts or credentials to it.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(r)
	if err != nil {
		return "", errRelayFailed
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return "", errUnsupportedCore
	}
	var out struct {
		Status string `json:"status"`
		Code   string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", errRelayFailed
	}
	switch {
	case resp.StatusCode == http.StatusOK:
		// failed means the task was admitted, then failed (the bridge owns its card).
		switch out.Status {
		case "accepted", "completed", "steered", "failed":
			return out.Status, nil
		}
	case resp.StatusCode == http.StatusServiceUnavailable && out.Code == "bridge_unavailable":
		return "", ErrRelayUnavailable
	case resp.StatusCode == http.StatusConflict && out.Code == "not_admitted":
		return "", errNotAdmitted
	}
	return "", errRelayFailed
}
