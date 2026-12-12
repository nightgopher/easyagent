package server

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/stewardtools"
	"github.com/nightgopher/easyagent/sdk/sessionmgr"
	"github.com/stretchr/testify/require"
)

type stewardSessionResponse struct {
	SessionID string `json:"session_id"`
	Created   bool   `json:"created"`
}

func TestStewardSessionResolveCreateReuseAndConsolidate(t *testing.T) {
	s, _, _ := newRunTestServer(t)

	// 首次调用：创建管家会话。
	w := businessRequest(t, s, "POST", "/agents/steward/session", nil, 200)
	var first stewardSessionResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &first))
	require.True(t, first.Created)
	require.NotEmpty(t, first.SessionID)

	// 复用：再次调用返回同一会话，不新建。
	w = businessRequest(t, s, "POST", "/agents/steward/session", nil, 200)
	var again stewardSessionResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &again))
	require.False(t, again.Created)
	require.Equal(t, first.SessionID, again.SessionID)

	// 历史遗留的第二个管家会话（白盒直建）被收敛归档，返回最新的那个。
	stray, err := s.createSessionRecord(context.Background(), "business", agentdata.StewardID, "", "")
	require.NoError(t, err)
	require.NotEqual(t, first.SessionID, stray)
	w = businessRequest(t, s, "POST", "/agents/steward/session", nil, 200)
	var third stewardSessionResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &third))
	require.False(t, third.Created)
	require.Equal(t, stray, third.SessionID)

	sessions, err := s.app.SessionManager().List(context.Background())
	require.NoError(t, err)
	archived := map[string]bool{}
	for _, info := range sessions {
		if info.AgentID == agentdata.StewardID {
			archived[info.ID] = info.Archived
		}
	}
	require.Equal(t, map[string]bool{first.SessionID: true, stray: false}, archived)

	// 会话身份正确落在管家 agent 上。
	id, err := s.app.SessionManager().AgentID(third.SessionID)
	require.NoError(t, err)
	require.Equal(t, agentdata.StewardID, id)
}

func TestCreateSessionRejectsManagedStewardAgent(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	w := businessRequest(t, s, "POST", "/sessions", map[string]any{"agent_id": agentdata.StewardID}, 409)
	require.Contains(t, w.Body.String(), "/agents/steward/session")
	// 空会话没有因为守卫失败而落盘。
	sessions, err := s.app.SessionManager().List(context.Background())
	require.NoError(t, err)
	for _, info := range sessions {
		require.NotEqual(t, agentdata.StewardID, info.AgentID)
	}
}

func TestStewardSessionEndpointRejectsDisabledSteward(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	w := businessRequest(t, s, "POST", "/agents/steward", map[string]any{}, 200)
	var steward agentdata.Agent
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &steward))
	steward.Disabled = true
	businessRequest(t, s, "PUT", "/agents/"+steward.ID, steward, 200)
	w = businessRequest(t, s, "POST", "/agents/steward/session", nil, 409)
	require.Contains(t, w.Body.String(), "disabled")
}

func TestStewardDispatchAutoTracksWorkAndSendFollowUp(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	ctx := context.Background()

	// Ensure steward session exists for self-target rejection check.
	w := businessRequest(t, s, "POST", "/agents/steward/session", nil, 200)
	var stewardResp struct {
		SessionID string `json:"session_id"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &stewardResp))

	// Dispatch a task session (without prompt so no model turn runs) and confirm auto-tracking in /work.
	taskSID, _, err := s.dispatchStewardSession(ctx, stewardtools.DispatchRequest{
		Title: "排查支付回调",
	})
	require.NoError(t, err)
	workItem, err := s.app.Agents().WorkForSession(ctx, taskSID)
	require.NoError(t, err)
	require.Equal(t, "排查支付回调", workItem.Title)
	require.Equal(t, "active", workItem.State)

	// Reject self-send to steward.
	_, err = s.sendStewardSession(ctx, stewardResp.SessionID, "hi")
	require.Error(t, err)

	// Reject missing session.
	_, err = s.sendStewardSession(ctx, "does-not-exist", "hi")
	require.Error(t, err)

	// Reject archived session.
	archived := true
	require.NoError(t, s.app.SessionManager().UpdatePreferences(taskSID, sessionmgr.PreferencePatch{Archived: &archived}))
	_, err = s.sendStewardSession(ctx, taskSID, "继续检查")
	require.Error(t, err)
}

func TestStewardReviewKeepsOriginalDeliveryAndFailure(t *testing.T) {
	srv, _, gateway := newRunTestServer(t)
	close(gateway.finish)
	ctx := context.Background()
	parent, err := srv.createSessionRecord(ctx, "coding", "", "", "")
	require.NoError(t, err)
	id, _, err := srv.dispatchStewardSession(ctx, stewardtools.DispatchRequest{ParentSessionID: parent, Title: "文稿"})
	require.NoError(t, err)
	done := make(chan struct{})
	close(done)
	first := &sessionRun{SessionID: id, State: "completed", done: done}
	first.last.Text = "第一稿"
	newer := &sessionRun{SessionID: id, State: "completed", done: done}
	newer.last.Text = "后续修改"
	failed := &sessionRun{SessionID: id, State: "failed", done: done}
	failed.last.Text = "不应作为交付"
	batch := &sessionRun{SessionID: parent, State: "completed", ID: "batch", done: done, delegated: []delegatedTask{{id, "original", "文稿"}, {id, "failed", "校验"}}}
	srv.runs.mu.Lock()
	srv.runs.requests["original"] = first
	srv.runs.requests["failed"] = failed
	srv.runs.requests["batch"] = batch
	srv.runs.sessionLocked(id).run = newer
	srv.runs.mu.Unlock()
	require.Equal(t, "第一稿", srv.readDelivery(ctx, batch.delegated[0]).Reply)
	require.Empty(t, srv.readDelivery(ctx, batch.delegated[1]).Reply)
	srv.reviewDelegation(batch)
	require.Equal(t, int32(1), gateway.calls.Load())
	req := <-gateway.requests
	require.Empty(t, req["tools"])
	payload, err := json.Marshal(req["messages"])
	require.NoError(t, err)
	require.Contains(t, string(payload), "第一稿")
	require.NotContains(t, string(payload), "后续修改")
	require.NotContains(t, string(payload), "不应作为交付")
	w := businessRequest(t, srv, "GET", "/sessions/"+parent+"/review?request_id=batch", nil, 200)
	require.Contains(t, w.Body.String(), "收到 1/2")
	w = businessRequest(t, srv, "GET", "/sessions/"+id+"/review?request_id=batch", nil, 200)
	require.NotContains(t, w.Body.String(), "收到")
}

func TestStewardPolicyPersistsAndGuardsTools(t *testing.T) {
	s, _, gateway := newRunTestServer(t)
	close(gateway.finish)
	businessRequest(t, s, "PUT", "/settings/steward", map[string]any{"mode": "direct", "quiet": true, "model": "steward-test"}, 200)
	businessRequest(t, s, "PUT", "/settings/steward", map[string]any{"recipient": "unknown"}, 400)
	businessRequest(t, s, "PUT", "/settings/steward", map[string]any{"mode": "bad"}, 400)
	businessRequest(t, s, "PUT", "/settings/steward", map[string]any{"single": true}, 200)
	p, err := s.readPolicy()
	require.NoError(t, err)
	require.True(t, p.Quiet && p.Single)
	require.Equal(t, "direct", p.Mode)
	var parent stewardSessionResponse
	require.NoError(t, json.Unmarshal(businessRequest(t, s, "POST", "/agents/steward/session", nil, 200).Body.Bytes(), &parent))
	run, _, err := s.startRun(parent.SessionID, "给我建议", "policy-run")
	require.NoError(t, err)
	<-run.done
	require.Equal(t, p, run.policy)
	msg := <-gateway.requests
	require.Equal(t, "steward-test", msg["model"])
	ctx := context.WithValue(context.Background(), runContextKey{}, run)
	_, _, err = s.dispatchStewardSession(ctx, stewardtools.DispatchRequest{ParentSessionID: parent.SessionID, Prompt: "测试"})
	require.ErrorContains(t, err, "禁止委派")
	_, err = s.sendStewardSession(ctx, "test", "任务")
	require.ErrorContains(t, err, "禁止追发")
	single := &sessionRun{policy: stewardPolicy{Single: true}, delegated: []delegatedTask{{}}}
	_, _, err = s.dispatchStewardSession(context.WithValue(context.Background(), runContextKey{}, single), stewardtools.DispatchRequest{ParentSessionID: parent.SessionID, Prompt: "测试"})
	require.ErrorContains(t, err, "只能派发一个")
}
