package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/nightgopher/easyagent/internal/feishu"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/runtime"
)

// feishuRelay 把看门狗托付的任务交给进程内飞书桥接：结果以扫码绑定机器人
// 的流式卡片发给主人，而不是由看门狗用另一个应用发纯文本。桥接未在本进程
// 运行时返回 503 bridge_unavailable，看门狗保留待发批次。
func (s *Server) feishuRelay(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	relay := s.localBridge.relayer()
	if relay == nil {
		writeCodedError(w, http.StatusServiceUnavailable, "bridge_unavailable", "飞书桥接未在本进程运行")
		return
	}
	var req feishu.RelayRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF {
		writeCodedError(w, http.StatusBadRequest, "invalid_request", "请求格式无效")
		return
	}
	if r.URL.Path == "/feishu/relay/images" && req.ImageCount <= 0 {
		writeCodedError(w, http.StatusBadRequest, "invalid_request", "image_count must be positive")
		return
	}
	if req.HasImages() {
		if s.imageRelaySession(w, r, req.SessionID) == nil {
			return
		}
	}
	result, err := relay(r.Context(), req)
	switch {
	case errors.Is(err, feishu.ErrRelayUnavailable):
		writeCodedError(w, http.StatusServiceUnavailable, "bridge_unavailable", "飞书桥接没有可投递的对话（主人未配对）")
	case errors.Is(err, feishu.ErrRelayImageInputsUnavailable):
		writeCodedError(w, http.StatusConflict, "image_inputs_unavailable", err.Error())
	case errors.Is(err, feishu.ErrRelayNotAdmitted):
		writeCodedError(w, http.StatusConflict, "not_admitted", err.Error())
	case err != nil:
		writeCodedError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeJSON(w, result)
	}
}

// Old relay servers silently ignore unknown JSON fields. This read-only,
// authenticated endpoint lets watch negotiate before downloading or uploading.
func (s *Server) feishuRelayCapabilities(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.URL.Query().Get("session_id")
	sess := s.imageRelaySession(w, r, id)
	if sess == nil {
		return
	}
	ok, err := sessionImageInputs(r.Context(), sess)
	if err != nil {
		writeCodedError(w, 409, "not_admitted", "无法读取当前会话模型，请稍后重试")
		return
	}
	writeJSON(w, map[string]bool{"image_inputs": ok})
}

func (s *Server) imageRelaySession(w http.ResponseWriter, r *http.Request, id string) *runtime.AgentSession {
	if !s.localBridge.canRelayImages(id) {
		writeCodedError(w, 503, "bridge_unavailable", "飞书桥接没有可安全投递的主人私聊")
		return nil
	}
	if !s.app.SessionManager().Exists(id) || s.checkPrivateSession(r.Context(), id) != nil || s.app.DynamicWorkflows().ActiveActorSession(id) {
		writeCodedError(w, 409, "not_admitted", "目标会话不可用")
		return nil
	}
	sess, err := s.app.LoadSession(r.Context(), id)
	if err != nil {
		writeCodedError(w, http.StatusConflict, "not_admitted", "目标会话不可用")
		return nil
	}
	return sess
}

func sessionImageInputs(ctx context.Context, sess *runtime.AgentSession) (bool, error) {
	snapshot, err := sess.ContextSnapshot(ctx)
	if errors.Is(err, agent.ErrAgentBusy) {
		return false, admissionRuntimeError(err)
	}
	flag := snapshot.Model.SupportsImages
	return flag != nil && *flag, err
}

func writeCodedError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg, "code": code})
}
