package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nightgopher/easyagent/internal/feishu"
	"github.com/stretchr/testify/require"
)

func relayRequest(t *testing.T, s *Server, body string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	s.feishuRelay(w, httptest.NewRequest(http.MethodPost, "/feishu/relay", strings.NewReader(body)))
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// 桥接不在本进程运行时，明确告知看门狗当前不可投递。
func TestFeishuRelayWithoutBridge(t *testing.T) {
	code, out := relayRequest(t, &Server{}, `{"session_id":"s","prompt":"p"}`)
	if code != http.StatusServiceUnavailable || out["code"] != "bridge_unavailable" {
		t.Fatalf("want 503 bridge_unavailable, got %d %v", code, out)
	}
}

// 入口随桥接代的生命周期失效；结果与错误映射到对应的状态码。
func TestFeishuRelayRoutesToLiveBridge(t *testing.T) {
	s := &Server{}
	ctx, cancel := context.WithCancel(context.Background())
	var got feishu.RelayRequest
	var fail error
	s.localBridge.mu.Lock()
	s.localBridge.relay = func(_ context.Context, req feishu.RelayRequest) (feishu.RelayResult, error) {
		got = req
		return feishu.RelayResult{Status: "accepted"}, fail
	}
	s.localBridge.relayCtx = ctx
	s.localBridge.mu.Unlock()

	code, out := relayRequest(t, s, `{"session_id":"sess","prompt":"hi","title":"🐕","preview":"p"}`)
	if code != http.StatusOK || out["status"] != "accepted" || got.SessionID != "sess" || got.Title != "🐕" {
		t.Fatalf("relay not forwarded: %d %v %+v", code, out, got)
	}

	fail = fmt.Errorf("%w: agent stream HTTP 404", feishu.ErrRelayNotAdmitted)
	if code, out := relayRequest(t, s, `{"session_id":"sess","prompt":"hi"}`); code != http.StatusConflict || out["code"] != "not_admitted" {
		t.Fatalf("want 409 not_admitted, got %d %v", code, out)
	}

	cancel()
	if code, out := relayRequest(t, s, `{"session_id":"sess","prompt":"hi"}`); code != http.StatusServiceUnavailable || out["code"] != "bridge_unavailable" {
		t.Fatalf("ended bridge generation must not accept relays, got %d %v", code, out)
	}
}

func TestWatchImageCapabilitiesAdmissionAndNativeRequest(t *testing.T) {
	t.Setenv("EA_MODELS_FILE", filepath.Join(t.TempDir(), "models.json"))
	s, _, gateway := newCatalogRunTestServer(t, "", `{"data":[{"id":"text","supports_images":false},{"id":"eyes","input_modalities":["text","image"]}]}`)
	ctx := context.Background()
	sess, err := s.resolveSession(ctx, "")
	require.NoError(t, err)
	id := sess.SessionID()
	s.SetAPIKey("secret")
	router := s.Handler()
	capabilities := func(auth bool) (int, map[string]any) {
		req := httptest.NewRequest("GET", "/feishu/relay/capabilities?session_id="+id, nil)
		if auth {
			req.Header.Set("Authorization", "Bearer secret")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var result map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		return w.Code, result
	}
	code, _ := capabilities(false)
	require.Equal(t, 401, code)
	code, res := capabilities(true)
	require.Equal(t, 503, code)
	require.Equal(t, "bridge_unavailable", res["code"])
	s.localBridge.relayCtx = ctx
	s.localBridge.imageRoute = func(s string) bool { return s == id }
	for _, tc := range []struct {
		id string
		ok bool
	}{{"vision-like-but-unknown", false}, {"text", false}, {"eyes", true}} {
		require.NoError(t, sess.SwitchModel(ctx, tc.id, "openai"))
		code, res := capabilities(true)
		require.Equal(t, 200, code)
		require.Equal(t, map[string]any{"image_inputs": tc.ok}, res)
	}
	var pngData bytes.Buffer
	require.NoError(t, png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	att := uploadInput(t, s, id, "shot.png", pngData.Bytes(), 201)
	inputs := promptInputs{Attachments: []string{att.ID}}
	require.NoError(t, sess.SwitchModel(ctx, "text", "openai"))
	_, _, err = s.startChannelRun(id, "inspect", "stable", "larkwatch", inputs)
	var notAdmitted *runAdmissionError
	require.ErrorAs(t, err, &notAdmitted)
	require.Equal(t, "image_inputs_unavailable", notAdmitted.code)
	require.Zero(t, gateway.calls.Load())
	require.NoError(t, sess.SwitchModel(ctx, "eyes", "openai"))
	run, dup, err := s.startChannelRun(id, "inspect", "stable", "larkwatch", inputs)
	require.NoError(t, err)
	require.False(t, dup)
	select {
	case payload := <-gateway.requests:
		messages := payload["messages"].([]any)
		parts := messages[len(messages)-1].(map[string]any)["content"].([]any)
		require.Len(t, parts, 2)
		require.Equal(t, "image_url", parts[1].(map[string]any)["type"])
		require.Equal(t, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngData.Bytes()), parts[1].(map[string]any)["image_url"].(map[string]any)["url"])
	case <-time.After(3 * time.Second):
		t.Fatal("no provider request")
	}
	code, res = capabilities(true)
	require.Equal(t, 409, code)
	require.Equal(t, "not_admitted", res["code"])
	close(gateway.finish)
	_, err = s.waitRun(ctx, run)
	require.NoError(t, err)
	require.NoError(t, sess.SwitchModel(ctx, "text", "openai"))
	replay, dup, err := s.startChannelRun(id, "inspect", "stable", "larkwatch", inputs)
	require.NoError(t, err)
	require.True(t, dup)
	require.Equal(t, run.ID, replay.ID)
	require.EqualValues(t, 1, gateway.calls.Load())
}

func TestWatchAttachmentIsOnlyAnUploadedImageInThisSession(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	ctx := context.Background()
	sess, err := s.resolveSession(ctx, "")
	require.NoError(t, err)
	other, err := s.resolveSession(ctx, "")
	require.NoError(t, err)
	var data bytes.Buffer
	require.NoError(t, png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	valid := uploadInput(t, s, sess.SessionID(), "shot.png", data.Bytes(), 201)
	foreign := uploadInput(t, s, other.SessionID(), "foreign.png", data.Bytes(), 201)
	notImage := uploadInput(t, s, sess.SessionID(), "looks.png", []byte("private-canary"), 201)
	for _, inputs := range []promptInputs{{Attachments: []string{foreign.ID}}, {Attachments: []string{notImage.ID}}, {Attachments: []string{"https://invalid.example/shot.png"}}, {Attachments: []string{valid.Path}}, {Attachments: []string{valid.ID, valid.ID}}, {Attachments: []string{valid.ID}, Files: []fileReference{{Path: valid.Path}}}} {
		_, err := s.buildChannelPromptMessage(sess, "inspect", inputs, true)
		require.Error(t, err)
	}
	// Even an in-workspace link to another valid upload is not this attachment.
	require.NoError(t, os.Remove(valid.Path))
	require.NoError(t, os.Symlink(foreign.Path, valid.Path))
	_, err = s.buildChannelPromptMessage(sess, "inspect", promptInputs{Attachments: []string{valid.ID}}, true)
	require.Error(t, err)
}
