package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/app"
	"github.com/nightgopher/easyagent/internal/extagent"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/runtime"
)

// A request flight pins its identity across receipt I/O and runtime preparation.
// Its session reservation prevents branch/permission mutations before acceptance.
type runAdmission struct {
	prompt, sessionID string
	inputs            promptInputs
	done              chan struct{}
	run               *sessionRun
	err               error
}

func sessionBusy(state *sessionRunState) bool {
	return state != nil && (state.admission != nil || state.run != nil && runActive(state.run))
}

func retryRun(run *sessionRun, sessionID, prompt string, inputs promptInputs) (*sessionRun, bool, error) {
	if run.Prompt != prompt || !sameInputs(run.Inputs, inputs) || (sessionID != "" && run.SessionID != sessionID) {
		return nil, false, &runAdmissionError{"request_conflict", "request_id 已用于另一条消息"}
	}
	return run, true, nil
}

func (s *Server) startRun(sessionID, prompt, requestID string, values ...promptInputs) (run *sessionRun, duplicate bool, err error) {
	return s.startChannelRun(sessionID, prompt, requestID, "", values...)
}

func (s *Server) startChannelRun(sessionID, prompt, requestID, channel string, values ...promptInputs) (run *sessionRun, duplicate bool, err error) {
	inputs := promptInputs{}
	if len(values) > 0 {
		inputs = values[0]
	}
	if inputs.ExternalAgent != "" {
		return nil, false, &runAdmissionError{"invalid_external_agent", "外部 Agent 仅接受单独的交互请求"}
	}
	return s.admitRun(sessionID, prompt, requestID, channel, inputs)
}

func (s *Server) admitRun(sessionID, prompt, requestID, channel string, inputs promptInputs) (run *sessionRun, duplicate bool, err error) {
	if sessionID != "" {
		if err := s.checkPrivateSession(s.ctx, sessionID); err != nil {
			return nil, false, err
		}
	}
	if inputs.ExternalAgent != "" {
		if err := s.validateExternalPrompt(sessionID, requestID, inputs); err != nil {
			return nil, false, err
		}
	}
	if s.app.DynamicWorkflows().ActiveActorSession(sessionID) {
		return nil, false, &runAdmissionError{code: "conflict", message: "Actor 正由工作流管理"}
	}
	// larkwatch 是飞书看门狗（easyagent watch）的注入渠道：它经 POST /chat
	// 投递任务，与 feishu 桥接渠道同等对待。
	if channel != "" && channel != "feishu" && channel != "larkwatch" {
		return nil, false, &runAdmissionError{"invalid_channel", "unknown session channel"}
	}
	if len(requestID) > 128 {
		return nil, false, &runAdmissionError{"invalid_request_id", "request_id 不能超过 128 字节"}
	}
	if requestID == "" {
		requestID = newRunID("request_")
	}
	g := s.runs
	g.mu.Lock()
	if previous := g.requests[requestID]; previous != nil {
		g.mu.Unlock()
		return retryRun(previous, sessionID, prompt, inputs)
	}
	if flight := g.admissions[requestID]; flight != nil {
		conflict := flight.prompt != prompt || !sameInputs(flight.inputs, inputs) || sessionID != "" && flight.sessionID != "" && flight.sessionID != sessionID
		g.mu.Unlock()
		if conflict {
			return nil, false, &runAdmissionError{"request_conflict", "request_id 已用于另一条消息"}
		}
		select {
		case <-flight.done:
			if flight.err != nil {
				return nil, false, flight.err
			}
			return retryRun(flight.run, sessionID, prompt, inputs)
		case <-s.ctx.Done():
			return nil, false, s.ctx.Err()
		}
	}
	flight := &runAdmission{prompt: prompt, sessionID: sessionID, inputs: inputs, done: make(chan struct{})}
	g.admissions[requestID] = flight
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		if state := g.sessions[flight.sessionID]; state != nil && state.admission == flight {
			state.admission = nil
		}
		flight.run, flight.err = run, err
		delete(g.admissions, requestID)
		close(flight.done)
		g.mu.Unlock()
	}()

	// Disk access is outside the registry lock. The flight excludes another
	// acceptance for the same identity until this lookup is published.
	previous, loadErr := s.loadRunReceipt(requestID)
	if loadErr != nil {
		return nil, false, loadErr
	}
	if previous != nil {
		g.mu.Lock()
		g.rememberRunLocked(previous)
		if state := g.sessionLocked(previous.SessionID); state.run == nil {
			state.run = previous
		}
		g.mu.Unlock()
		return retryRun(previous, sessionID, prompt, inputs)
	}
	if (strings.TrimSpace(prompt) == "" && inputs.ContinueRunID == "") || len(prompt) > 128*1024 {
		return nil, false, &runAdmissionError{"invalid_prompt", "prompt is empty"}
	}
	g.mu.Lock()
	if sessionID != "" {
		state := g.sessionLocked(sessionID)
		if sessionBusy(state) {
			g.mu.Unlock()
			return nil, false, &runAdmissionError{"busy", "此会话正在处理消息，请等待完成或取消当前任务"}
		}
		if inputs.ContinueRunID != "" {
			previous := state.run
			if previous != nil && previous.restored && previous.ID == inputs.ContinueRunID {
				if err := s.hydrateRestoredRun(previous); err != nil {
					g.mu.Unlock()
					return nil, false, err
				}
			}
			if prompt != "" || len(inputs.Attachments)+len(inputs.Files) > 0 || previous == nil || previous.ID != inputs.ContinueRunID || !previous.CanContinue || (previous.State != "failed" && previous.State != "interrupted" && previous.State != "cancelled") {
				g.mu.Unlock()
				return nil, false, &runAdmissionError{"stale_run", "任务已变化或没有可续跑的工具结果，请刷新后重试"}
			}
		}
		state.admission = flight
	} else if inputs.ContinueRunID != "" {
		g.mu.Unlock()
		return nil, false, &runAdmissionError{"invalid_prompt", "续跑必须指定会话"}
	}
	g.mu.Unlock()
	release, ok := s.activity.begin()
	if !ok {
		return nil, false, &runAdmissionError{"updating", "服务正在更新，请稍后重试；消息尚未执行"}
	}
	ctx, cancel := channelRunContext(s.ctx, channel)
	accepted := false
	defer func() {
		if !accepted {
			cancel()
			release()
		}
	}()
	sess, err := s.resolveChannelSession(ctx, sessionID, channel)
	if err != nil {
		return nil, false, err
	}
	if sess.SessionID() != sessionID {
		g.mu.Lock()
		if state := g.sessions[flight.sessionID]; state != nil && state.admission == flight {
			state.admission = nil
		}
		flight.sessionID = sess.SessionID()
		g.sessionLocked(flight.sessionID).admission = flight
		g.mu.Unlock()
	}
	if sess.Agent().State() == agent.StateRunning {
		return nil, false, &runAdmissionError{"busy", "此会话正在处理另一入口的请求"}
	}
	var policy stewardPolicy
	var available []string
	allowExternal := false
	if id, _ := s.app.SessionManager().AgentID(sess.SessionID()); id == agentdata.StewardID {
		policy, err = s.readPolicy()
		if err != nil {
			return nil, false, fmt.Errorf("无法读取管家设置")
		}
		if channel == "" && policy.Mode != "direct" && s.app.Config().ContextScope != "project" && len(inputs.Attachments)+len(inputs.Files) == 0 && inputs.Skill == "" && inputs.ContinueRunID == "" && !strings.HasPrefix(strings.TrimSpace(prompt), "/") {
			// An opt-out can restrict this turn. Text (including quoted assistant
			// names) can never grant permission to send a task to another agent.
			prefix, _, hasPrefix := strings.Cut(strings.Replace(prompt, "：", ":", 1), ":")
			allowExternal = !hasPrefix || !strings.EqualFold(strings.TrimSpace(prefix), "EasyAgent")
			for _, spec := range extagent.DefaultCatalog {
				if allowExternal && s.app.ExternalAgents().Available(spec.ID) {
					available = append(available, spec.Name+" ("+spec.ID+")")
				}
			}
		}
		target := policy.Model
		if target == "" {
			cfg := s.app.Config()
			switch cfg.Provider {
			case "anthropic":
				target = cfg.AnthropicModel
			case "codex":
				target = cfg.CodexModel
			default:
				target = cfg.OpenAIModel
			}
		}
		if _, current := sess.ModelInfo(); target != "" && current != target {
			unlock := g.lockModel(sess.SessionID())
			err = sess.SwitchModel(ctx, target, "")
			unlock()
			if err != nil {
				return nil, false, admissionRuntimeError(err)
			}
		}
	}
	baseline, err := sess.Session().BuildDisplayContext(ctx)
	if err != nil {
		return nil, false, err
	}
	watchImages := channel == "larkwatch" && len(inputs.Attachments) > 0
	if watchImages {
		unlock := g.lockModel(sess.SessionID())
		defer unlock() // PromptMessageStream takes over model exclusion once running.
		ok, err := sessionImageInputs(ctx, sess)
		if err != nil {
			return nil, false, err
		}
		if !ok {
			return nil, false, &runAdmissionError{"image_inputs_unavailable", "收到图片，未能查看内容"}
		}
	}
	message, err := s.buildChannelPromptMessage(sess, prompt, inputs, watchImages)
	if err != nil {
		return nil, false, &runAdmissionError{"invalid_context", err.Error()}
	}
	hint := ""
	switch policy.Mode {
	case "direct":
		hint = "本轮仅由管家直接处理，不得委派或追发任务。"
	case "delegate":
		hint = "有合适专家时优先委派，遵守用户明确要求。"
	}
	if len(available) > 0 {
		hint += "本轮用户要求优先于长期偏好。提到助手名不等于要求委派，引用、提问或只设置偏好时不要派单。若需要外部执行器，用 host_session_create 传 prompt 和 external_agent，省略 model、agent_id。只传必要的任务信息，不传偏好原文。可用工具为 " + strings.Join(available, "、") + "。"
	}
	if policy.Single {
		hint += "每轮最多新建一个专家任务。"
	}
	if hint != "" {
		ctx = app.WithStewardHint(ctx, hint)
	}
	// Keep the runtime's busy guard and MCP tool lease as the authoritative
	// execution boundary; the reservation only protects server-side mutations.
	if err := sess.TrySetInitialAccessMode(s.confirmRunTool, channelAccessMode(s.app.Config(), channel)); err != nil {
		return nil, false, admissionRuntimeError(err)
	}
	baseEntryID, err := sess.Session().Storage().GetLeaf(ctx)
	if err != nil {
		return nil, false, err
	}
	run = &sessionRun{allowExternal: allowExternal, policy: policy, baseEntryID: &baseEntryID, Inputs: inputs, ID: newRunID("run_"), RequestID: requestID, SessionID: sess.SessionID(), Prompt: prompt, DisplayPrompt: message.DisplayText, State: "running", StartedAt: time.Now(), baseline: serializeSessionContext(sess, baseline), pending: make(map[string]*pendingConfirmation), done: make(chan struct{}), cancel: cancel, ready: make(chan struct{})}
	run.Attachments = s.resolvePromptAttachments(run.SessionID, inputs.Attachments)
	if err := s.saveRunReceipt(run); err != nil {
		return nil, false, fmt.Errorf("无法保存消息接受凭据，消息尚未执行")
	}
	s.beginFiles(run, sess.Workspace())
	unsubscribeFiles := sess.Agent().Subscribe(func(eventCtx context.Context, event agent.AgentEvent) {
		if eventCtx.Value(runContextKey{}) != run {
			return
		}
		switch e := event.(type) {
		case agent.EventToolExecutionStart:
			s.observeFiles(run, agent.AgentStreamEvent{Type: agent.StreamEventToolStart, ToolName: e.ToolName, ToolCallID: e.ToolCallID, ToolArgs: e.Args})
		case agent.EventToolExecutionEnd:
			s.observeFiles(run, agent.AgentStreamEvent{Type: agent.StreamEventToolEnd, ToolName: e.ToolName, ToolCallID: e.ToolCallID, IsError: e.IsError})
		}
	})
	// Watch input is third-party content. Sending a reviewed reply is owned by the bridge.
	if channel == "larkwatch" {
		ctx = agent.WithoutTools(ctx)
	}
	var stream <-chan agent.AgentStreamEvent
	if inputs.ExternalAgent != "" {
		stream, err = s.startExternalTurn(ctx, sess, run, message)
	} else if inputs.ContinueRunID != "" {
		stream, err = sess.ContinueStream(context.WithValue(ctx, runContextKey{}, run))
	} else {
		stream, err = sess.PromptMessageStream(context.WithValue(ctx, runContextKey{}, run), message)
	}
	if err != nil {
		unsubscribeFiles()
		if removeErr := os.Remove(s.receiptPath(requestID)); removeErr != nil {
			slog.Error("cannot remove rejected run receipt", "request_id", requestID, "error", removeErr)
		}
		return nil, false, admissionRuntimeError(err)
	}
	g.mu.Lock()
	state := g.sessionLocked(run.SessionID)
	state.run = run
	state.admission = nil // the accepted run now owns session exclusion
	state.replay, state.replayBytes = nil, 0
	g.rememberRunLocked(run)
	g.publishLocked(state, wsServerMessage{Type: "accepted", SessionID: run.SessionID, RunID: run.ID, RequestID: run.RequestID, State: run.State, Prompt: displayRunPrompt(run), Run: cloneRun(run)})
	close(run.ready)
	g.mu.Unlock()
	accepted = true
	go func() { defer unsubscribeFiles(); s.consumeRun(ctx, run, stream, release) }()
	return run, false, nil
}

// Interactive runs can span long workflows. Channel integrations retain the
// existing bounded request lifetime; user cancellation and server shutdown
// still stop every interactive run.
func channelRunContext(parent context.Context, channel string) (context.Context, context.CancelFunc) {
	if channel != "" {
		return context.WithTimeout(parent, 30*time.Minute)
	}
	return context.WithCancel(parent)
}

func (g *runRegistry) rememberRunLocked(run *sessionRun) {
	g.requests[run.RequestID] = run
	g.requestOrder = append(g.requestOrder, run.RequestID)
	g.pruneRequestsLocked()
}

func admissionRuntimeError(err error) error {
	if errors.Is(err, agent.ErrAgentBusy) {
		return &runAdmissionError{"busy", "此会话正在处理另一入口的请求"}
	}
	if errors.Is(err, runtime.ErrToolsUpdating) {
		return &runAdmissionError{"updating", err.Error()}
	}
	return err
}
