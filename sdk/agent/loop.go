package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/ai/models"
	"github.com/nightgopher/easyagent/sdk/compaction"
)

type textOnlyKey struct{}

// WithoutTools restricts a single run to model output, leaving the shared session unchanged.
func WithoutTools(ctx context.Context) context.Context {
	return context.WithValue(ctx, textOnlyKey{}, true)
}

func (a *Agent) requestForRun(ctx context.Context, history []ai.Message) ai.StreamRequest {
	req := a.llmRequest(history)
	if ctx.Value(textOnlyKey{}) == true {
		req.Tools = nil
	}
	return req
}

// consumeStreamFunc 定义如何消费 LLM 事件流。
// 不同的调用者（RunLoop vs PromptStream）提供不同的实现。
type consumeStreamFunc func(stream *ai.EventStream) (ai.StreamAssistantMessage, error)

type streamProvider interface {
	Stream(ctx context.Context, req ai.StreamRequest) (*ai.EventStream, error)
}

// toolBatch 表示一组可一起执行的工具调用。
type toolBatch struct {
	safe  bool          // true = 批次内可并行执行
	calls []ai.ToolCall // 批次内的工具调用
}

// turnAction 表示一轮处理后的动作。
type turnAction int

const (
	actionContinue turnAction = iota // 继续内层循环（有 tool call）
	actionFollowUp                   // 有 follow-up 消息，继续外层循环
	actionDone                       // 对话完成
)

// turnResult 表示一轮处理的结果。
type turnResult struct {
	assistant ai.AssistantMessage
	action    turnAction
	followUp  []ai.Message // action == actionFollowUp 时有值
	reminders []ai.Message // injected after tool results and before the next request
	goalDone  bool         // true = Agent 明确表示目标已完成
}

// RunLoop 实现双层 Agent 循环。
// 外层循环处理 followUp 消息，内层循环处理 tool call + steering 消息。
func RunLoop(ctx context.Context, a *Agent) (ai.AssistantMessage, error) {
	provider, err := a.provider()
	if err != nil {
		return ai.AssistantMessage{}, err
	}

	// RunLoop 的 stream consumer：只关注 EventDone 和 EventError
	consume := func(stream *ai.EventStream) (ai.StreamAssistantMessage, error) {
		var streamMsg ai.StreamAssistantMessage
		var streamErr error
		for event := range stream.Events() {
			switch e := event.(type) {
			case ai.EventDone:
				streamMsg = e.Message
			case ai.EventError:
				streamErr = fmt.Errorf("llm error: %s", e.Error)
			}
		}
		return streamConsumptionResult(ctx, stream, streamMsg, streamErr)
	}

	return runAgentLoop(ctx, a, provider, consume)
}

// runAgentLoop 是共享的 Agent 循环核心逻辑。
// RunLoop 和 PromptStream 都调用此函数，通过不同的 consume 回调区分行为。
func runAgentLoop(ctx context.Context, a *Agent, provider interface {
	Stream(ctx context.Context, req ai.StreamRequest) (*ai.EventStream, error)
}, consume consumeStreamFunc) (ai.AssistantMessage, error) {
	pending := a.steeringQueue.Drain()
	turns := 0
	var lastAssistant ai.AssistantMessage

	goalLog("[goal-debug] runAgentLoop started: goal=%q maxTurns=%d\n", a.goal, a.maxTurns)

	// 确定有效 maxTurns：如果有 active goal，取消轮次上限
	// 由 LLM 评估器决定何时停止，而不是硬性 maxTurns
	effectiveMaxTurns := a.maxTurns
	if a.goal != "" {
		effectiveMaxTurns = 0 // 0 = 无限制
		slog.Info("goal-driven loop active", "goal", a.goal, "originalMaxTurns", a.maxTurns)
		goalLog("[goal-debug] goal-driven mode: effectiveMaxTurns=0 (unlimited)\n")
	}

	history := make([]ai.Message, 0, 32)

	// 如果有 session storage，从 session 恢复历史
	if a.session != nil {
		sessionHistory, err := a.session.BuildContext(ctx)
		if err != nil {
			return lastAssistant, fmt.Errorf("build session context: %w", err)
		}
		history = sessionHistory
	}

	var recoveryErr error
	history, recoveryErr = recoverPendingToolResults(ctx, a, history)
	if recoveryErr != nil {
		return lastAssistant, recoveryErr
	}

	for {
		if err := ctx.Err(); err != nil {
			return lastAssistant, err
		}
		if effectiveMaxTurns > 0 && turns >= effectiveMaxTurns {
			return lastAssistant, nil
		}
		// Steering received during a tool or model call takes effect at the next
		// complete tool-result boundary, after any internal reminder.
		pending = append(pending, a.steeringQueue.Drain()...)
		turns++
		a.emit(ctx, EventTurnStart{})

		result, updatedHistory, err := processTurn(ctx, a, provider, consume, history, pending)
		if err != nil {
			err = fmt.Errorf("第 %d 轮请求: %w", turns, err)
			if result.assistant.StopReason != "" {
				return result.assistant, err
			}
			return lastAssistant, err
		}

		history = updatedHistory
		lastAssistant = result.assistant
		pending = nil

		switch result.action {
		case actionContinue:
			// 内层循环继续（tool call 后继续）
			pending = result.reminders
		case actionFollowUp:
			pending = result.followUp
		// 外层循环继续
		case actionDone:
			// A user may have steered while the final model response was streaming.
			// Give that message a turn instead of leaving it for a later prompt.
			if steering := a.steeringQueue.Drain(); len(steering) > 0 {
				pending = steering
				continue
			}
			// Goal-driven loop：如果有活跃目标且未被标记完成，注入 follow-up 继续
			goalLog("[goal-debug] actionDone: goal=%q goalDone=%v turns=%d\n", a.goal, result.goalDone, turns)
			if a.goal != "" && !result.goalDone {
				slog.Info("goal-driven: injecting follow-up", "goal", a.goal, "turns", turns)
				goalLog("[goal-debug] Injecting follow-up, continuing loop\n")
				pending = []ai.Message{ai.NewTextUserMessage(
					fmt.Sprintf("Reminder: your current goal is \"%s\". Continue working on it.", a.goal),
				)}
				// 继续外层循环（不走 return）
			} else {
				if result.goalDone {
					slog.Info("goal-driven: goal completed, stopping", "turns", turns)
				}
				goalLog("[goal-debug] Loop ending: goalDone=%v goal=%q\n", result.goalDone, a.goal)
				return lastAssistant, nil
			}
		}
	}
}

// recoverPendingToolResults closes an interrupted last turn before accepting a new
// prompt. It records uncertainty, never retries commands or assumes they failed.
func recoverPendingToolResults(ctx context.Context, a *Agent, history []ai.Message) ([]ai.Message, error) {
	completed := make(map[string]bool)
	for i := len(history) - 1; i >= 0; i-- {
		switch msg := history[i].(type) {
		case ai.ToolResultMessage:
			completed[msg.ToolCallID] = true
		case ai.AssistantMessage:
			for _, call := range msg.ToolCalls {
				if completed[call.ID] {
					continue
				}
				result := ai.ToolResultMessage{ToolCallID: call.ID, IsError: true, Content: "Execution interrupted; no result was saved. The command may have produced side effects. Check its state before retrying."}
				if a.session != nil {
					if err := a.session.AppendMessage(ctx, result); err != nil {
						return history, fmt.Errorf("recover interrupted tool: %w", err)
					}
				}
				history = append(history, result)
			}
			return history, nil
		default:
			return history, nil
		}
	}
	return history, nil
}

// processTurn 处理一个 Agent 轮次。
// 返回轮次结果、更新后的历史和可能的错误。
func processTurn(ctx context.Context, a *Agent, provider interface {
	Stream(ctx context.Context, req ai.StreamRequest) (*ai.EventStream, error)
}, consume consumeStreamFunc, history []ai.Message, pending []ai.Message) (turnResult, []ai.Message, error) {
	if len(pending) == 0 && len(history) == 0 {
		pending = []ai.Message{ai.NewTextUserMessage("hello")}
	}

	// 将 pending 消息追加到历史
	history = append(history, pending...)

	// 只保存本轮新增的 pending 消息到 session（避免 O(n²)）
	if a.session != nil {
		for _, msg := range pending {
			if err := a.session.AppendMessage(ctx, msg); err != nil {
				return turnResult{}, history, fmt.Errorf("persist pending message: %w", err)
			}
		}
	}

	// 检查是否需要 compaction
	history = a.maybeCompact(ctx, history)

	// 用完整历史调用 LLM
	request := a.requestForRun(ctx, history)
	if err := a.validateRequestBudget(request); err != nil {
		return turnResult{}, history, err
	}
	a.emitContextUsage(ctx, request, latestRequestUsage(history))
	stream, err := provider.Stream(ctx, request)
	if err != nil {
		return turnResult{}, history, err
	}

	// 消费事件流
	streamMsg, streamErr := consume(stream)

	message, err := a.handleAssistantMessage(streamMsg)
	if err != nil {
		return turnResult{}, history, err
	}
	defer func() { a.emit(ctx, EventUsage{Usage: message.Usage}) }()
	if streamErr != nil {
		message.StopReason = ai.StopReasonError
		if errors.Is(streamErr, context.Canceled) || errors.Is(streamErr, context.DeadlineExceeded) {
			message.StopReason = ai.StopReasonAborted
		}
		message.ErrorMsg = streamErr.Error()
		// 断流中的工具声明尚未被接受，也未执行，不能作为正式 tool-call
		// 进入下次请求；保留已收到的文本、思考与用量供展示和核算。
		message.ToolCalls = nil
		if err := a.persistPartialAssistant(ctx, message); err != nil {
			streamErr = errors.Join(streamErr, err)
		}
		return turnResult{assistant: message}, history, streamErr
	}

	if err := reasoningExhaustedError(message, a.model); err != nil {
		message.StopReason = ai.StopReasonError
		message.ErrorMsg = err.Error()
		if persistErr := a.persistPartialAssistant(ctx, message); persistErr != nil {
			err = errors.Join(err, persistErr)
		}
		return turnResult{assistant: message}, history, err
	}

	message = autoContinueMessage(ctx, a, provider, consume, history, message)

	a.emitContextUsage(ctx, a.llmRequest(append(append([]ai.Message{}, history...), message)), message.Usage)

	// 将 assistant message 追加到历史
	history = append(history, message)

	// 保存到 session
	if a.session != nil {
		// 有副作用的工具必须等 assistant 调用记录成功落盘后才能执行。
		if err := a.session.AppendMessage(ctx, message); err != nil {
			return turnResult{assistant: message}, history, fmt.Errorf("persist assistant message: %w", err)
		}
	}

	// 如果 LLM 返回 error/aborted，终止循环
	if message.StopReason == ai.StopReasonError || message.StopReason == ai.StopReasonAborted {
		return turnResult{assistant: message, action: actionDone}, history, nil
	}

	// 执行 tool calls（如果有的话）
	toolResults, err := executeToolCalls(ctx, a, message.ToolCalls)
	if err != nil {
		return turnResult{assistant: message}, history, err
	}

	// Evaluate every call, including calls after the first detected repeat in a
	// parallel batch. Deliver a single soft reminder after all results are closed.
	var reminders []ai.Message
	if a.loopDetectSettings.Enabled && len(message.ToolCalls) > 0 {
		for _, tc := range message.ToolCalls {
			exact := a.loopDetect.observe(a.loopDetectSettings.Threshold, tc.Name, tc.Args)
			exploration := a.loopDetect.observeExploration(tc.Name, tc.Args)
			if len(reminders) > 0 {
				continue
			}
			if exact && a.loopDetect.repeatCount%a.loopDetectSettings.Threshold == 0 {
				a.emit(ctx, EventLoopDetected{ToolName: tc.Name, RepeatCount: a.loopDetect.repeatCount, Kind: LoopDetectionExact})
				reminder := renderReminder(a.loopDetectSettings.ReminderTemplate, tc.Name, tc.Args, a.loopDetect.repeatCount)
				reminders = append(reminders, ai.NewTextUserMessage(reminder))
				slog.Info("loop detected", "tool", tc.Name, "repeat", a.loopDetect.repeatCount)
			} else if exploration {
				a.emit(ctx, EventLoopDetected{ToolName: tc.Name, RepeatCount: a.loopDetect.readOnlyCalls, Kind: LoopDetectionExploration})
				reminders = append(reminders, ai.NewTextUserMessage("Several recent file reads overlap and no other action has occurred. Check what specific information is still missing. If the user's task calls for changes and the next step is clear, proceed with that change; otherwise continue the necessary investigation or explain the blocker."))
				slog.Info("repeated exploration detected", "calls", a.loopDetect.readOnlyCalls)
			}
		}
	}

	// 如果有 tool calls，将 tool results 追加到历史并继续内层循环
	if message.StopReason == ai.StopReasonToolUse && len(toolResults) > 0 {
		// A canceled request must still close its persisted tool-call records.
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		for i, tr := range toolResults {
			result, isResult := tr.(ai.ToolResultMessage)
			search := isResult && a.isDiscoveryCall(message.ToolCalls, result.ToolCallID)
			if search {
				result = a.admitDiscovery(history, result)
				tr = result
				toolResults[i] = result
			}
			if a.session != nil {
				if err := a.session.AppendMessage(saveCtx, tr); err != nil {
					if search {
						a.emit(saveCtx, EventToolExecutionEnd{ToolCallID: result.ToolCallID, ToolName: SearchToolsName, Result: "Could not save discovery result; loading was not confirmed.", IsError: true})
					}
					return turnResult{assistant: message}, history, fmt.Errorf("persist tool result: %w", err)
				}
			}
			history = append(history, tr)
			if search {
				a.emit(saveCtx, EventToolExecutionEnd{ToolCallID: result.ToolCallID, ToolName: SearchToolsName, Result: result.Content, Details: result.Details, IsError: result.IsError})
			}
		}
		a.emit(ctx, EventTurnEnd{Message: message, ToolResults: toolResults})
		a.emitContextUsage(ctx, a.llmRequest(history), message.Usage)
		if err := ctx.Err(); err != nil {
			return turnResult{assistant: message}, history, err
		}
		return turnResult{assistant: message, action: actionContinue, reminders: reminders}, history, nil
	}
	a.emit(ctx, EventTurnEnd{Message: message, ToolResults: toolResults})

	// 内层循环结束（无 tool call），检查 follow-up
	if next := a.followUpQueue.Drain(); len(next) > 0 {
		return turnResult{assistant: message, action: actionFollowUp, followUp: next}, history, nil
	}

	// Goal-driven：用 LLM 评估目标是否已完成
	isGoalDone := false
	if a.goal != "" && message.StopReason == ai.StopReasonStop {
		goalLog("[goal-debug] Evaluating goal completion (responseLen=%d, stopReason=%s)\n", len(message.Text), message.StopReason)
		done, reason := evaluateGoalCompletion(ctx, a.registry, a.model, message.Text, a.goal)
		goalLog("[goal-debug] Evaluator result: done=%v reason=%q\n", done, reason)
		if done {
			isGoalDone = true
			clearedGoal := a.goal
			a.goal = "" // 清除 goal，下一轮正常停止
			a.emit(ctx, EventGoalCompleted{Goal: clearedGoal})
			slog.Info("goal evaluated as completed", "goal", clearedGoal, "reason", reason)
		}
	}

	if a.goal != "" && message.StopReason != ai.StopReasonStop {
		goalLog("[goal-debug] Goal active but StopReason=%s, NOT evaluating (textLen=%d)\n", message.StopReason, len(message.Text))
	}
	return turnResult{assistant: message, action: actionDone, goalDone: isGoalDone}, history, nil
}

// maybeCompact 检查是否需要压缩上下文，如果需要则执行压缩并返回新的历史。
// 完整请求达到深度压缩阈值时直接摘要；低水位才批量清理旧工具输出。
func (a *Agent) maybeCompact(ctx context.Context, history []ai.Message) []ai.Message {
	if !a.compactionSettings.Enabled {
		return history
	}

	// 与桌面上下文用量使用同一估算，包含系统提示词和工具定义。
	requestUsage := estimateContext(a.llmRequest(history), ai.Usage{})
	contextTokens := requestUsage.EstimatedTokens
	contextWindow := a.model.ContextWindow
	if contextWindow <= 0 {
		contextWindow = 128000
	}
	if a.discovery != nil && a.discovery.deferred > 0 {
		contextWindow = max(1, requestInputBudget(a.llmRequest(history)))
	}

	// 一旦到达高水位，微压缩不得用少量节省延后深度压缩。
	fullCompact := a.summarizeFunc != nil && compaction.ShouldCompact(contextTokens, contextWindow, a.compactionSettings)
	if !fullCompact && compaction.ShouldMicroCompact(contextTokens, contextWindow, a.compactionSettings) {
		keepTokens := min(a.compactionSettings.MicroKeepTokens, contextWindow/4)
		newHistory, cleared := compaction.MicroCompactWithBudget(append([]ai.Message(nil), history...), a.compactionSettings.MicroKeepRecent, keepTokens)
		if cleared > 0 {
			tokensAfter := estimateContext(a.llmRequest(newHistory), ai.Usage{}).EstimatedTokens
			savings := contextTokens - tokensAfter
			minSavings := a.compactionSettings.MinSavingsTokens
			if minSavings <= 0 {
				minSavings = compaction.DefaultSettings().MinSavingsTokens
			}
			// 只有节省达到阈值才进行持久化和通知；极小的几十 token 局部清理不值得反复落盘和刷屏，
			// 避免每次工具调用都产生挤牙膏式的微压缩干扰。
			if savings >= minSavings {
				if a.session != nil {
					if err := a.session.AppendMicroCompaction(ctx, newHistory); err != nil {
						a.emit(ctx, EventCompactionFailed{Error: "persist micro-compaction: " + err.Error()})
						return history
					}
				}
				clearedIDs := make([]string, 0, cleared)
				for i, before := range history {
					old, ok := before.(ai.ToolResultMessage)
					if !ok {
						continue
					}
					after := newHistory[i].(ai.ToolResultMessage)
					if old.Content != after.Content || len(old.Images) != len(after.Images) {
						clearedIDs = append(clearedIDs, old.ToolCallID)
					}
				}
				a.emit(ctx, EventMicroCompacted{ClearedResults: cleared, TokensBefore: contextTokens, TokensAfter: tokensAfter, ClearedToolCallIDs: clearedIDs})
				history = newHistory
				contextTokens = tokensAfter // 重算：Micro 后可能降到全量阈值以下
			}
		}
	}

	// 第二级：全量 AutoCompact（需 summarizeFunc 才能做 LLM 摘要）
	if !fullCompact {
		return history
	}

	// 执行压缩
	historyPart, recentPart := compaction.SplitMessagesForModel(history, a.compactionSettings.KeepRecentTokens, a.model)
	if len(historyPart) == 0 {
		return history
	}

	// PreCompress hook：观察型，确认要压缩时触发。不能阻止或修改压缩。
	runPreCompressHooks(ctx, a.lifecycleHooks.PreCompress, PreCompressEvent{
		ContextTokens: contextTokens,
		ContextWindow: contextWindow,
		MessageCount:  len(historyPart),
	})

	summary, err := compaction.Compact(ctx, historyPart, recentPart, "", a.summarizeFunc)
	if err != nil {
		// 压缩失败，继续使用完整历史
		a.emit(ctx, EventCompactionFailed{Error: err.Error()})
		return history
	}

	info := compactionInfo("automatic", "", history, summary, recentPart, a.model)
	// Persist compaction entry to session storage so it survives across prompts.
	if a.session != nil {
		if pErr := a.session.AppendCompactionKeeping(ctx, summary, recentPart, info); pErr != nil {
			a.emit(ctx, EventCompactionFailed{Error: "persist compaction: " + pErr.Error()})
			return history
		}
	}

	a.emit(ctx, EventCompacted{
		Info:        info,
		Summary:     summary,
		TrimmedFrom: len(history),
		TrimmedTo:   len(recentPart) + 1,
	})

	// 替换历史：summary + recent
	newHistory := make([]ai.Message, 0, len(recentPart)+1)
	newHistory = append(newHistory, ai.NewTextUserMessage("Context summary from previous conversation:\n\n"+summary))
	newHistory = append(newHistory, recentPart...)

	return newHistory
}

func executeToolCalls(ctx context.Context, a *Agent, calls []ai.ToolCall) ([]ai.Message, error) {
	if len(calls) == 0 {
		return nil, nil
	}

	if ctx.Value(textOnlyKey{}) == true {
		return nil, errors.New("当前任务仅允许生成回复，不执行工具")
	}
	batches := partitionToolCalls(ctx, a, calls)
	var allResults []ai.Message

	for i, batch := range batches {
		// 批次开始事件
		names := make([]string, 0, len(batch.calls))
		for _, c := range batch.calls {
			names = append(names, c.Name)
		}
		a.emit(ctx, EventToolBatchStart{
			BatchIndex: i,
			Safe:       batch.safe,
			ToolNames:  names,
		})

		var results []ai.Message
		var err error

		if batch.safe {
			results, err = executeToolCallsParallel(ctx, a, batch.calls)
		} else {
			results, err = executeToolCallsSequential(ctx, a, batch.calls)
		}

		if err != nil {
			// 返回已执行的结果（支持未来 continueOnError 扩展）
			return allResults, err
		}
		allResults = append(allResults, results...)
	}

	return allResults, nil
}

// partitionToolCalls 将工具调用按并发安全性分区为有序的批次。
//
// 分区规则：
//  1. 查找每个 call 对应的 tool
//  2. 若 tool 实现了 ConcurrencySafeChecker 且 IsConcurrencySafe(params) == true → safe
//     若 tool 实现了 ToolWithMode 且 ExecutionMode() == Sequential → unsafe（保守策略）
//     两者都不满足 → unsafe（保守策略）
//  3. 连续的 safe call 合入同一并行批次
//  4. 每个 unsafe call 独占一个串行批次
//
// 注：此处直接将 call.Args（string）转为 json.RawMessage 传给 IsConcurrencySafe，
// 无需先 validate。对只读工具而言 IsConcurrencySafe 始终返回 true，不依赖参数内容。
// 参数预留用于未来可能的动态判断。
func partitionToolCalls(ctx context.Context, a *Agent, calls []ai.ToolCall) []toolBatch {
	var batches []toolBatch
	var currentBatch *toolBatch

	for _, call := range calls {
		safe := isToolCallSafe(a, call)

		if safe {
			if currentBatch == nil || !currentBatch.safe {
				// 开始新的并行批次
				batches = append(batches, toolBatch{safe: true})
				currentBatch = &batches[len(batches)-1]
			}
			currentBatch.calls = append(currentBatch.calls, call)
		} else {
			// 不安全：独占串行批次
			batches = append(batches, toolBatch{safe: false, calls: []ai.ToolCall{call}})
			currentBatch = nil
		}
	}

	return batches
}

// isToolCallSafe 判断单个 tool call 是否可安全并发执行。
func isToolCallSafe(a *Agent, call ai.ToolCall) bool {
	tool, ok := a.tools[call.Name]
	if !ok {
		return false // 未知工具，保守策略
	}

	// 优先级 1: ToolWithMode.Sequential → 保守不安全
	if tm, ok := tool.(ToolWithMode); ok && tm.ExecutionMode() == ExecutionModeSequential {
		return false
	}

	// 优先级 2: ConcurrencySafeChecker
	if csc, ok := tool.(ConcurrencySafeChecker); ok {
		return csc.IsConcurrencySafe(json.RawMessage(call.Args))
	}

	// 默认不安全
	return false
}

// maxParallelToolCalls 限制单个并行批次的最大并发数。并行批次常包含 task
// 子代理，不设上限时一次派发 N 个子代理就是 N 路同时打开的 LLM 流，容易触发
// provider 限流；读取类工具批次也一并按此限流，代价可忽略。
const maxParallelToolCalls = 4

func executeToolCallsParallel(ctx context.Context, a *Agent, calls []ai.ToolCall) ([]ai.Message, error) {
	results := make([]ai.Message, len(calls))
	var wg sync.WaitGroup
	sem := make(chan struct{}, maxParallelToolCalls)
	for i, call := range calls {
		wg.Add(1)
		go func(idx int, call ai.ToolCall) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			defer func() {
				if r := recover(); r != nil {
					results[idx] = ai.ToolResultMessage{
						ToolCallID: call.ID,
						Content:    fmt.Sprintf("tool panic: %v", r),
						IsError:    true,
					}
				}
			}()
			results[idx] = executeOneTool(ctx, a, call)
		}(i, call)
	}
	wg.Wait()
	return results, nil
}

func executeToolCallsSequential(ctx context.Context, a *Agent, calls []ai.ToolCall) ([]ai.Message, error) {
	results := make([]ai.Message, len(calls))
	for i, call := range calls {
		func(idx int, call ai.ToolCall) {
			defer func() {
				if r := recover(); r != nil {
					results[idx] = ai.ToolResultMessage{
						ToolCallID: call.ID,
						Content:    fmt.Sprintf("tool panic: %v", r),
						IsError:    true,
					}
				}
			}()
			results[idx] = executeOneTool(ctx, a, call)
		}(i, call)
	}
	return results, nil
}

func executeOneTool(ctx context.Context, a *Agent, call ai.ToolCall) (result ai.Message) {
	started := time.Now()
	defer func() {
		if message, ok := result.(ai.ToolResultMessage); ok {
			message.DurationMS = time.Since(started).Milliseconds()
			result = message
		}
	}()
	if err := ctx.Err(); err != nil {
		return ai.ToolResultMessage{ToolCallID: call.ID, Content: "tool not started: " + err.Error(), IsError: true}
	}

	// 1. Find tool
	tool, ok := a.tools[call.Name]
	if !ok {
		return ai.ToolResultMessage{ToolCallID: call.ID, Content: fmt.Sprintf("tool %q not found", call.Name), IsError: true}
	}

	// Search completion is published only after admission and durable commit.
	emitEnd := func(event EventToolExecutionEnd) {
		if _, control := tool.(*searchTools); !control {
			a.emit(ctx, event)
		}
	}

	// 2. Emit start (with raw args for UI display)
	a.emit(ctx, EventToolExecutionStart{ToolCallID: call.ID, ToolName: call.Name, Args: string(call.Args)})

	// 3. Validate args
	validated, err := a.decodeToolArgs(call.Args, tool)
	if err != nil {
		emitEnd(EventToolExecutionEnd{ToolCallID: call.ID, ToolName: call.Name, Result: err.Error(), IsError: true})
		return ai.ToolResultMessage{ToolCallID: call.ID, Content: err.Error(), IsError: true}
	}

	// 4. Optional PrepareArguments
	args := validated
	if preparer, ok := tool.(ToolWithPrepareArguments); ok {
		prepared, err := preparer.PrepareArguments(ctx, validated)
		if err != nil {
			emitEnd(EventToolExecutionEnd{ToolCallID: call.ID, ToolName: call.Name, Result: err.Error(), IsError: true})
			return ai.ToolResultMessage{ToolCallID: call.ID, Content: err.Error(), IsError: true}
		}
		args = prepared
	}

	// Build call context for hooks
	callCtx := ToolCallContext{
		ToolCallID: call.ID,
		ToolName:   call.Name,
		RawArgs:    json.RawMessage(call.Args),
		Args:       args,
	}

	// 5. Run before hooks
	if a.hookSystem != nil {
		callCtx, err = a.hookSystem.RunBefore(ctx, a.lifecycleHooks.Before, callCtx)
	} else {
		for _, hook := range a.lifecycleHooks.Before {
			callCtx, err = hook(ctx, callCtx)
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		// Before hook blocked execution — emit end with error
		emitEnd(EventToolExecutionEnd{ToolCallID: call.ID, ToolName: call.Name, Result: err.Error(), IsError: true})
		return ai.ToolResultMessage{ToolCallID: call.ID, Content: err.Error(), IsError: true}
	}
	args = callCtx.Args

	var confirmationDecision ConfirmDecision
	// 5.5 Confirmation gate: 危险工具执行前向用户确认（若工具声明需要且注入了 ConfirmFunc）
	if confirmer, ok := tool.(ToolWithConfirmation); ok {
		if desc, needConfirm := confirmer.RequiresConfirmation(args); needConfirm {
			a.emit(ctx, EventConfirmationRequest{
				ToolCallID:  call.ID,
				ToolName:    call.Name,
				Description: desc,
			})

			// 未注入 ConfirmFunc（serve/feishu 单向流）→ 默认放行。
			approved := true
			reason := ""
			gate, gated := tool.(ToolRequiringConfirmation)
			requiresApproval := gated && gate.RequiresConfirmationAvailable()
			mandatory, hasMandatory := tool.(ToolWithMandatoryConfirmation)
			forceConfirmation := hasMandatory && mandatory.RequiresInteractiveConfirmation()
			requiresApproval = requiresApproval || forceConfirmation
			if requiresApproval && a.confirmFunc == nil {
				approved = false
				reason = "this tool requires an interactive approval or explicit server trust"
			}
			if a.confirmFunc != nil {
				decision := a.confirmFunc(ctx, ConfirmationRequest{
					RequiresApproval:  requiresApproval,
					ForceConfirmation: forceConfirmation,
					ToolCallID:        call.ID,
					ToolName:          call.Name,
					Args:              args,
					Description:       desc,
				})
				confirmationDecision = decision
				approved = decision.Approved
				reason = decision.Reason
			}
			a.emit(ctx, EventConfirmationResult{
				ToolCallID: call.ID,
				Approved:   approved,
				Reason:     reason,
			})

			if !approved {
				// 用户拒绝：阻断执行，把"用户拒绝"回告 LLM。
				// IsError=false——避免 Agent 误判为系统错误而重试；内容明确告知被拒。
				msg := "user declined this action"
				if reason != "" {
					msg = fmt.Sprintf("user declined this action: %s", reason)
				}
				details := map[string]any{"approval": "declined"}
				emitEnd(EventToolExecutionEnd{ToolCallID: call.ID, ToolName: call.Name, Result: msg, Details: details, IsError: false})
				return ai.ToolResultMessage{ToolCallID: call.ID, Content: msg, Details: details, IsError: false}
			}
		}
	}

	// 6. Build onUpdate callback
	onUpdate := func(pr PartialResult) {
		a.emit(ctx, EventToolExecutionUpdate{
			ToolCallID:    call.ID,
			ToolName:      call.Name,
			Args:          string(args),
			PartialResult: pr,
		})
	}

	// 7. Execute tool
	var rawResult ToolResult
	if interactive, ok := tool.(ToolWithConfirmedExecution); ok {
		rawResult, err = interactive.ExecuteConfirmed(ctx, args, confirmationDecision, onUpdate)
	} else {
		rawResult, err = tool.Execute(ctx, args, onUpdate)
	}
	if err != nil {
		// Some tools (e.g. bash) return both a result with output and an error.
		// Prefer the result content (actual command output/error) over err.Error()
		// which may be a generic message like "command exited with code 127".
		content := err.Error()
		if rawResult.Content != "" {
			content = rawResult.Content
		}
		emitEnd(EventToolExecutionEnd{ToolCallID: call.ID, ToolName: call.Name, Result: content, IsError: true})
		return ai.ToolResultMessage{ToolCallID: call.ID, Content: content, IsError: true, SubagentUsage: rawResult.SubagentUsage}
	}

	// 8. Run after hooks
	preHookResult := rawResult
	var discoveryDetails []byte
	if _, control := tool.(*searchTools); control {
		discoveryDetails, _ = json.Marshal(rawResult.Details)
	}
	if a.hookSystem != nil {
		rawResult, err = a.hookSystem.RunAfter(ctx, a.lifecycleHooks.After, callCtx, rawResult)
	} else {
		for _, hook := range a.lifecycleHooks.After {
			rawResult, err = hook(ctx, callCtx, rawResult)
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		// After hook failed — treat as execution failure.
		// Wrap with AfterHookError to preserve pre-hook result for debugging.
		hookErr := NewAfterHookError(err, preHookResult)
		errMsg := fmt.Sprintf("%s (original result: %s)", hookErr.Error(), preHookResult.Content)
		emitEnd(EventToolExecutionEnd{ToolCallID: call.ID, ToolName: call.Name, Result: errMsg, IsError: true})
		return ai.ToolResultMessage{ToolCallID: call.ID, Content: errMsg, IsError: true, SubagentUsage: preHookResult.SubagentUsage}
	}

	// Accounting belongs to execution, independent of display/content hooks.
	rawResult.SubagentUsage = preHookResult.SubagentUsage
	if discoveryDetails != nil {
		// A hook may replace or mutate Details. Loading facts belong to the
		// control tool, not to display/synopsis hooks.
		rawResult.Details = nil
		if !rawResult.IsError && !preHookResult.IsError {
			var record discoveryRecord
			if json.Unmarshal(discoveryDetails, &record) == nil && record.Kind == "tool_discovery" {
				rawResult.Details = record
			}
		}
	}
	if a.model.ImagesUnsupported() && len(rawResult.Images) > 0 {
		rawResult.Images = nil
		rawResult.Content += "\n" + ai.ImageUnsupportedMessage
		if rawResult.UserFacing != "" {
			rawResult.UserFacing += "\n" + ai.ImageUnsupportedMessage
		}
	}
	// 9. Emit end
	// Result 给 UI 展示，优先 UserFacing（给用户看的更详细内容）；回填 LLM 用 Content（见 appendToolResult）。
	emitEnd(EventToolExecutionEnd{ToolCallID: call.ID, ToolName: call.Name, Result: rawResult.DisplayText(), Details: rawResult.Details, IsError: rawResult.IsError})
	return a.appendToolResult(call, rawResult)
}

func marshalArgs(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// persistPartialAssistant saves an assistant message that ended without a
// usable answer, keeping its text, reasoning and usage for display.
func (a *Agent) persistPartialAssistant(ctx context.Context, message ai.AssistantMessage) error {
	if a.session == nil || (message.Text == "" && message.Thinking == "" && message.Usage == (ai.Usage{})) {
		return nil
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := a.session.AppendMessage(saveCtx, message); err != nil {
		return fmt.Errorf("persist partial assistant: %w", err)
	}
	return nil
}

// reasoningExhaustedError reports an output limit that was spent before any
// answer was produced. A continuation request carries neither the reasoning
// nor the missing answer, so the model would think it through again and hit
// the same limit; the turn should fail with the cause instead.
func reasoningExhaustedError(message ai.AssistantMessage, model ai.Model) error {
	if message.StopReason != ai.StopReasonLength || len(message.ToolCalls) > 0 || strings.TrimSpace(message.Text) != "" {
		return nil
	}
	limit := model.MaxTokens
	if limit <= 0 {
		limit = 4096 // provider fallback
	}
	return fmt.Errorf("模型输出达到上限（%d token）且全部用于思考，没有产生回答；请调大 max_output_tokens，或改用输出上限更大的模型", limit)
}

func checkTruncation(msg ai.AssistantMessage, modelID string, reqMaxTokens int) (isLength bool, isSuspected bool) {
	if msg.StopReason == ai.StopReasonLength {
		return true, false
	}
	maxTokens := reqMaxTokens
	if maxTokens <= 0 {
		maxTokens = models.MaxOutput(modelID)
	}
	if msg.StopReasonMissing && maxTokens > 0 {
		outTokens := msg.Usage.OutputTokens
		if outTokens == 0 && len(msg.Text) > 0 {
			outTokens = len(msg.Text) / 3
		}
		if outTokens >= int(float64(maxTokens)*0.95) {
			return false, true
		}
	}
	return false, false
}

func isAutoContinueEnabled() bool {
	v := strings.TrimSpace(os.Getenv("EA_AUTO_CONTINUE"))
	if strings.EqualFold(v, "false") || v == "0" {
		return false
	}
	v2 := strings.TrimSpace(os.Getenv("EA_STREAM_AUTO_CONTINUE"))
	if strings.EqualFold(v2, "false") || v2 == "0" {
		return false
	}
	return true
}

func autoContinueMessage(
	ctx context.Context,
	a *Agent,
	provider streamProvider,
	consume consumeStreamFunc,
	history []ai.Message,
	message ai.AssistantMessage,
) ai.AssistantMessage {
	if len(message.ToolCalls) > 0 {
		return message
	}

	maxTokens := 0
	if a.model.MaxTokens > 0 {
		maxTokens = a.model.MaxTokens
	}
	isLength, isSuspected := checkTruncation(message, a.model.ID, maxTokens)
	if !isLength && !isSuspected {
		return message
	}

	if !isAutoContinueEnabled() {
		if isSuspected || isLength {
			message.Text += "\n\n[回复可能被截断]"
		}
		return message
	}

	const maxContinues = 3
	continues := 0
	accumulatedText := message.Text

	for (isLength || isSuspected) && continues < maxContinues {
		continues++
		slog.Info("auto-continue request", "attempt", continues, "stop_reason", message.StopReason, "suspected", isSuspected)
		a.emit(ctx, EventAutoContinued{Attempt: continues, Suspected: isSuspected})

		contContext := append(append([]ai.Message{}, history...),
			ai.AssistantMessage{Text: accumulatedText},
			ai.NewTextUserMessage("请继续未完成的输出，直接从截断处继续输出。"),
		)
		contReq := a.requestForRun(ctx, contContext)
		if a.validateRequestBudget(contReq) != nil {
			break
		}
		stream, err := provider.Stream(ctx, contReq)
		if err != nil {
			slog.Warn("auto-continue request failed", "err", err)
			break
		}
		nextStreamMsg, nextErr := consume(stream)
		message.Usage.Add(nextStreamMsg.Usage)
		if nextErr != nil {
			slog.Warn("auto-continue stream failed", "err", nextErr)
			break
		}
		nextMsg, _ := a.handleAssistantMessage(nextStreamMsg)
		accumulatedText += nextMsg.Text
		message.StopReason = nextMsg.StopReason
		message.StopReasonMissing = nextMsg.StopReasonMissing

		isLength, isSuspected = checkTruncation(message, a.model.ID, maxTokens)
	}

	if continues > 0 {
		message.Text = accumulatedText + "\n\n[已自动续写]"
	} else if isSuspected || isLength {
		message.Text = accumulatedText + "\n\n[回复可能被截断]"
	} else {
		message.Text = accumulatedText
	}

	return message
}
