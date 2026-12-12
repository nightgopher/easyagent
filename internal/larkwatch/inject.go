package larkwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// deliveryError values are also the desktop status protocol. Never include upstream text.
type deliveryError string

func (e deliveryError) Error() string { return string(e) }

const (
	ErrRelayUnavailable       deliveryError = "bridge_unavailable"
	errUnsupportedCore        deliveryError = "unsupported_core"
	errImageInputsUnavailable deliveryError = "image_inputs_unavailable"
	errNotAdmitted            deliveryError = "not_admitted"
	errRelayFailed            deliveryError = "relay_failed"
	errState                  deliveryError = "state_error"
	errTargetChanged          deliveryError = "target_changed"
)

// Injector 只向核心进程内的绑定桥接投递。lark-cli 不参与发送。
type Injector struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// RelayRequest 是托付给飞书桥接的一次任务，字段与核心 POST /feishu/relay 一致。
type RelayRequest struct {
	WatchUser     string         `json:"watch_user,omitempty"`
	ReplyChats    map[int]string `json:"reply_chats,omitempty"`
	SessionID     string         `json:"session_id"`
	Prompt        string         `json:"prompt"`
	RequestID     string         `json:"request_id,omitempty"`
	Title         string         `json:"title,omitempty"`
	Preview       string         `json:"preview,omitempty"`
	AttachmentIDs []string       `json:"attachment_ids,omitempty"`
	ImageCount    int            `json:"image_count,omitempty"`
	ImageOnly     bool           `json:"image_only,omitempty"`
}

// Relay 返回核心已受理的状态，不解释或回显服务端自由文本。
func (i *Injector) Relay(ctx context.Context, req RelayRequest) (string, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return "", errRelayFailed
	}
	route := "/feishu/relay"
	if req.ImageCount > 0 {
		if strings.TrimSpace(i.APIKey) == "" {
			return "", errUnsupportedCore
		}
		route += "/images"
	} else if req.ImageOnly || len(req.AttachmentIDs) > 0 {
		return "", errState
	}
	resp, err := i.do(ctx, http.MethodPost, route, body)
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
	case resp.StatusCode == http.StatusBadRequest && req.WatchUser != "" && out.Code == "invalid_request":
		// Older cores reject the draft metadata. Do not downgrade to a tool-enabled run.
		return "", errUnsupportedCore
	case resp.StatusCode == http.StatusOK:
		// failed means the task was admitted, then failed (the bridge owns its card).
		switch out.Status {
		case "accepted", "completed", "steered", "failed":
			return out.Status, nil
		}
	case resp.StatusCode == http.StatusServiceUnavailable && out.Code == "bridge_unavailable":
		return "", ErrRelayUnavailable
	case resp.StatusCode == http.StatusConflict && out.Code == string(errImageInputsUnavailable):
		return "", errImageInputsUnavailable
	case resp.StatusCode == http.StatusConflict && out.Code == "not_admitted":
		return "", errNotAdmitted
	}
	return "", errRelayFailed
}

// do pins all three operations to the configured core. Never follow even same-origin redirects.
func (i *Injector) do(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(i.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, errRelayFailed
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if i.APIKey != "" {
		r.Header.Set("Authorization", "Bearer "+i.APIKey)
	}
	client := http.Client{Timeout: 10 * time.Minute}
	if i.HTTP != nil {
		client = *i.HTTP
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(r)
}

func (i *Injector) imageInputs(ctx context.Context, session string) (bool, deliveryError) {
	if strings.TrimSpace(i.APIKey) == "" {
		return false, errUnsupportedCore
	}
	resp, err := i.do(ctx, http.MethodGet, "/feishu/relay/capabilities?session_id="+url.QueryEscape(session), nil)
	if err != nil {
		return false, errRelayFailed
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return false, errUnsupportedCore
	case http.StatusConflict:
		return false, errNotAdmitted
	case http.StatusServiceUnavailable:
		return false, ErrRelayUnavailable
	case http.StatusOK:
		var out struct {
			ImageInputs *bool `json:"image_inputs"`
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
		if err != nil {
			return false, errRelayFailed
		}
		if len(body) <= 4096 && json.Unmarshal(body, &out) == nil && out.ImageInputs != nil {
			return *out.ImageInputs, ""
		}
		return false, errUnsupportedCore
	}
	return false, errRelayFailed
}

var attachmentIDPattern = regexp.MustCompile(`^att_[a-f0-9]{32}$`)

func (i *Injector) uploadImage(ctx context.Context, session, name string, data []byte) (string, deliveryError) {
	if i.APIKey == "" || session == "." || session == ".." || strings.ContainsAny(session, `/\`) {
		return "", errTargetChanged
	}
	body, err := json.Marshal(struct {
		Name string `json:"name"`
		Data []byte `json:"data"`
	}{name, data})
	if err != nil {
		return "", errRelayFailed
	}
	resp, err := i.do(ctx, http.MethodPost, "/sessions/"+url.PathEscape(session)+"/attachments", body)
	if err != nil {
		return "", errRelayFailed
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusRequestEntityTooLarge || resp.StatusCode == http.StatusUnsupportedMediaType {
		return "", ""
	} // content rejected, report it as unseen
	var out struct {
		ID string `json:"id"`
	}
	if resp.StatusCode != http.StatusCreated || json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&out) != nil || !attachmentIDPattern.MatchString(out.ID) {
		return "", errRelayFailed
	}
	return out.ID, ""
}
