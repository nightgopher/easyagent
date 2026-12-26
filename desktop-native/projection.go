package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type runInfo struct {
	Deliveries     []map[string]any `json:"deliveries,omitempty"`
	Anchors        []storedMessage  `json:"message_anchors"`
	CanContinue    bool             `json:"can_continue"`
	Inputs         map[string]any   `json:"inputs"`
	ID             string           `json:"run_id"`
	RequestID      string           `json:"request_id"`
	State          string           `json:"state"`
	Prompt         string           `json:"prompt"`
	DisplayPrompt  string           `json:"display_prompt"`
	UserEntry      string           `json:"user_entry_id"`
	AssistantEntry string           `json:"assistant_entry_id"`
	Error          string           `json:"error"`
	Attachments    []map[string]any `json:"attachments"`
}

func (r *runInfo) active() bool {
	return r != nil && (r.State == "running" || r.State == "waiting_confirmation")
}

type confirmation struct {
	ID          string `json:"confirmation_id"`
	ToolCallID  string `json:"tool_call_id"`
	ToolName    string `json:"tool_name"`
	Description string `json:"description"`
	Args        any    `json:"args"`
}
type queueItem struct {
	ID, Prompt string
	Inputs     map[string]any
}
type messageQueue struct {
	Items    []queueItem
	Paused   bool
	Revision uint64
}
type storedMessage struct {
	DeliveryRun string           `json:"delivery_run_id"`
	Deliveries  []map[string]any `json:"deliveries"`
	ContentHash string           `json:"content_hash"`
	DurationMS  float64          `json:"duration_ms"`
	Role        string           `json:"role"`
	Content     any              `json:"content"`
	Thinking    string           `json:"thinking"`
	EntryID     string           `json:"entry_id"`
	ToolID      string           `json:"tool_call_id"`
	Error       bool             `json:"is_error"`
	StopReason  string           `json:"stop_reason"`
	ToolCalls   []struct {
		ID, Name string
		Args     any
	} `json:"tool_calls"`
	Compaction map[string]any `json:"compaction"`
	Details    map[string]any `json:"tool_details"`
	Images     []messageImage `json:"images"`
}
type agentEvent struct {
	Retry      *modelRetry    `json:"retry"`
	DurationMS float64        `json:"duration_ms"`
	Type       string         `json:"type"`
	Text       string         `json:"text_delta"`
	ToolID     string         `json:"tool_call_id"`
	ToolName   string         `json:"tool_name"`
	Args       any            `json:"tool_args"`
	Result     any            `json:"tool_result"`
	Partial    any            `json:"partial_result"`
	Details    map[string]any `json:"tool_details"`
	Error      bool           `json:"is_error"`
	ErrorText  string         `json:"error"`
	Summary    string         `json:"summary"`
	Usage      map[string]any `json:"context_usage"`
	Final      struct {
		Text    string
		Content any
	} `json:"final_message"`
}
type envelope struct {
	Code           string            `json:"code"`
	Type           string            `json:"type"`
	SessionID      string            `json:"session_id"`
	RequestID      string            `json:"request_id"`
	RunID          string            `json:"run_id"`
	Seq            uint64            `json:"seq"`
	Reset          bool              `json:"reset"`
	State          string            `json:"state"`
	Streaming      bool              `json:"streaming"`
	Prompt         string            `json:"prompt"`
	Message        string            `json:"message"`
	Error          string            `json:"error"`
	Run            *runInfo          `json:"run"`
	Messages       []storedMessage   `json:"messages"`
	Events         []json.RawMessage `json:"events"`
	Event          *agentEvent       `json:"event"`
	Confirmation   *confirmation     `json:"confirmation"`
	ConfirmationID string            `json:"confirmation_id"`
	Confirmations  []confirmation    `json:"pending_confirmations"`
	Queue          *messageQueue     `json:"queue"`
}

func displayText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, p := range v {
			if obj, ok := p.(map[string]any); ok {
				if str(obj["type"]) == "image" {
					b.WriteString("[图片]")
				} else {
					b.WriteString(displayText(obj["text"]))
				}
			} else {
				b.WriteString(displayText(p))
			}
		}
		return b.String()
	case map[string]any:
		for _, key := range []string{"UserFacing", "user_facing", "Content", "content", "text"} {
			if v[key] != nil {
				return displayText(v[key])
			}
		}
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}
func str(v any) string { s, _ := v.(string); return s }
func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}
func list(v any) []any   { s, _ := v.([]any); return s }
func boolean(v any) bool { b, _ := v.(bool); return b }
func toolArguments(args any) any {
	if encoded, ok := args.(string); ok {
		var decoded any
		if json.Unmarshal([]byte(encoded), &decoded) == nil {
			return decoded
		}
	}
	return args
}
func number(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

// messageViewKey identifies a projected message across non-reset snapshots.
// Messages without a stable server identifier deliberately do not match.
func messageViewKey(m *message) string {
	if m.CallID != "" {
		return "call/" + m.Kind + "/" + m.CallID
	}
	if m.EntryID != "" {
		return fmt.Sprintf("entry/%t/%s/%s/%s", m.User, m.Kind, m.Tool, m.EntryID)
	}
	return ""
}

func (s *session) history(records []storedMessage) {
	s.Messages = nil
	s.Plan = nil
	tools := map[string]*message{}
	for _, m := range records {
		switch m.Role {
		case "user":
			s.Messages = append(s.Messages, &message{User: true, Text: displayText(m.Content), EntryID: m.EntryID, Images: m.Images})
		case "assistant":
			if m.DeliveryRun != "" {
				s.Messages = append(s.Messages, s.externalCards(m.DeliveryRun, m.Deliveries)...)
			}
			if m.Thinking != "" {
				s.Messages = append(s.Messages, &message{Tool: "思考过程", Text: m.Thinking, Kind: "thought", EntryID: m.EntryID})
			}
			if text := displayText(m.Content); text != "" {
				status := ""
				if m.StopReason == "error" || m.StopReason == "aborted" || m.StopReason == "length" {
					status = "未完成"
				}
				s.Messages = append(s.Messages, &message{Text: text, EntryID: m.EntryID, Status: status})
			}
			for _, call := range m.ToolCalls {
				args := toolArguments(call.Args)
				tool := &message{Tool: call.Name, CallID: call.ID, Args: args, Text: displayText(args), Kind: "tool", EntryID: m.EntryID, Status: "未完成"}
				tools[call.ID] = tool
				s.Messages = append(s.Messages, tool)
				// send_message 的播报正文只保留在 tool_calls 的 args 里；历史重载时
				// 补一条独立气泡，与运行时投影一致（TUI 不做此重导，属桌面有意差异）。
				if call.Name == "send_message" {
					if body := strings.TrimSpace(str(object(args)["message"])); body != "" {
						s.Messages = append(s.Messages, &message{Kind: "broadcast", CallID: call.ID, Text: body})
					}
				}
			}
		case "tool":
			if tool := tools[m.ToolID]; tool != nil {
				tool.Result = displayText(m.Content)
				if !m.Error {
					s.updatePlan(tool.Tool, tool.Args)
				}
				tool.Details = m.Details
				tool.DurationMS = m.DurationMS
				tool.Status = "完成"
				if m.Error {
					tool.Status = "失败"
				}
				if str(m.Details["approval"]) == "declined" {
					tool.Status = "已拒绝"
				}
				if tool.Status == "完成" && tool.Tool == "send_file" {
					s.addFileCard(tool, m.Details)
				}
			}
		case "compaction":
			s.Messages = append(s.Messages, &message{Tool: "上下文压缩", Text: str(m.Compaction["summary"]), Kind: "compaction"})
		}
	}
}
func (s *session) event(e agentEvent) {
	switch e.Type {
	case "text_delta", "thinking_delta", "tool_start", "turn_end", "context_usage", "error", "done":
		s.ModelRetry = nil
	}
	if e.Usage != nil {
		s.Usage = e.Usage
	}
	switch e.Type {
	case "model_retry":
		s.ModelRetry = e.Retry
		s.removeWaiting()
	case "text_delta", "thinking_delta":
		kind := ""
		if e.Type == "thinking_delta" {
			kind = "thought"
		}
		var m *message
		if len(s.Messages) > 0 {
			last := s.Messages[len(s.Messages)-1]
			if kind == "thought" && last.Kind == "" && last.Text == "" && last.Tool == "" && last.RunID == s.runID() {
				last.Kind, last.Tool = "thought", "思考过程"
			}
			if !last.User && last.Kind == kind && last.RunID == s.runID() && last.Tool == "" {
				m = last
			}
			if kind == "thought" && last.Kind == kind && last.RunID == s.runID() {
				m = last
			}
		}
		if m == nil {
			m = &message{Kind: kind, RunID: s.runID()}
			if kind == "thought" {
				m.Tool = "思考过程"
			}
			s.Messages = append(s.Messages, m)
		}
		m.Text += e.Text
	case "thinking_end":
		for i := len(s.Messages) - 1; i >= 0; i-- {
			if m := s.Messages[i]; m.Kind == "thought" && m.RunID == s.runID() {
				m.DurationMS = e.DurationMS
				break
			}
		}
	case "context_usage":
		s.ensureWaiting()
	case "tool_start":
		s.removeWaiting()

		for _, m := range s.Messages {
			if m.CallID == e.ToolID && m.RunID == s.runID() {
				return
			}
		}
		args := toolArguments(e.Args)
		s.Messages = append(s.Messages, &message{Tool: e.ToolName, CallID: e.ToolID, RunID: s.runID(), Kind: "tool", Status: "执行中", Args: args, Text: displayText(args)})
	case "tool_update", "tool_end":
		for i, m := range s.Messages {
			if m.CallID == e.ToolID && m.RunID == s.runID() {
				result := e.Partial
				if e.Type == "tool_end" {
					result = e.Result
					m.Status = "完成"
					m.DurationMS = e.DurationMS
					if !e.Error {
						s.updatePlan(m.Tool, m.Args)
					}
					if e.Error {
						m.Status = "失败"
						m.Expanded = true
					}
					if str(e.Details["approval"]) == "declined" {
						m.Status = "已拒绝"
					}
				}
				m.Result = displayText(result)
				if (m.Tool == "task" || m.Tool == "team_delegate") && e.Type == "tool_update" && m.Result != "" && (len(m.Steps) == 0 || m.Steps[len(m.Steps)-1] != m.Result) && len(m.Steps) < 200 {
					m.Steps = append(m.Steps, m.Result)
				}
				if e.Details != nil {
					m.Details = e.Details
				}
				if m.Tool == "create_workflow" {
					if id := conversationWorkflowID(m); id != "" {
						m.WorkflowID = id
					}
				}
				// send_message 主动播报：正文作为独立气泡紧贴工具行上屏（与 TUI
				// 行为一致）；CallID 去重防止 snapshot 回放叠加。
				if e.Type == "tool_end" && m.Tool == "send_message" && !e.Error {
					if body := displayText(result); body != "" && !s.hasBroadcast(e.ToolID) {
						rest := make([]*message, 0, len(s.Messages)-i)
						rest = append(rest, &message{Kind: "broadcast", CallID: e.ToolID, RunID: s.runID(), Text: body})
						rest = append(rest, s.Messages[i+1:]...)
						s.Messages = append(s.Messages[:i+1], rest...)
					}
				}
				if e.Type == "tool_end" && m.Tool == "send_file" && m.Status == "完成" {
					s.addFileCard(m, e.Details)
				}
				return
			}
		}
	case "compacted":
		s.Messages = append(s.Messages, &message{Tool: "上下文压缩", Text: e.Summary, Kind: "compaction"})
	case "error", "compaction_failed":
		s.removeWaiting()
		s.Messages = append(s.Messages, &message{Text: e.ErrorText, Kind: "error"})
	case "done":
		text := e.Final.Text
		if text == "" {
			text = displayText(e.Final.Content)
		}
		if s.Run != nil && str(s.Run.Inputs["external_agent"]) != "" && text != "" {
			// A CLI may interleave answer fragments with tool calls. Replace the
			// transient fragments with its one authoritative terminal message.
			s.Messages = slices.DeleteFunc(s.Messages, func(m *message) bool {
				return m.RunID == s.runID() && m.Kind == "" && m.Tool == "" && !m.User
			})
			s.Messages = append(s.Messages, &message{RunID: s.runID(), Text: text})
			break
		}
		has := false
		for _, m := range s.Messages {
			if m.RunID == s.runID() && m.Kind == "" && !m.User {
				if m.Text == "" {
					m.Text = text
				}
				has = true
			}
		}
		if !has && text != "" {
			s.Messages = append(s.Messages, &message{Text: text, RunID: s.runID()})
		}
	}
}
func (s *session) runID() string {
	if s.Run == nil {
		return ""
	}
	return s.Run.ID
}
func (s *session) reduce(e envelope) {
	if e.Queue != nil && e.Queue.Revision >= s.Queue.Revision {
		s.Queue = *e.Queue
	}
	if e.Type == "snapshot" {
		if !e.Reset && e.Seq < s.Seq {
			return
		}
		s.ModelRetry = nil
		previous := make(map[string]*message)
		if !e.Reset {
			for _, item := range s.Messages {
				if key := messageViewKey(item); key != "" {
					previous[key] = item
				}
			}
		}
		s.history(e.Messages)
		for _, item := range s.Messages {
			if old := previous[messageViewKey(item)]; old != nil {
				item.Expanded, item.ExpansionTouched = old.Expanded, old.ExpansionTouched
				item.toolGroup, item.processGroup = old.toolGroup, old.processGroup
				item.Markdown = old.Markdown
			}
		}
		s.Run = e.Run
		s.Seq = e.Seq
		s.Confirmations = e.Confirmations
		if e.Run != nil && e.Run.Prompt != "" {
			found := false
			for _, m := range s.Messages {
				if e.Run.UserEntry != "" && m.EntryID == e.Run.UserEntry {
					found = true
				}
			}
			if !found {
				text := e.Run.DisplayPrompt
				if text == "" {
					text = e.Run.Prompt
				}
				s.Messages = append(s.Messages, &message{User: true, Text: text, EntryID: e.Run.UserEntry, RunID: e.Run.ID})
			}
		}
		for _, raw := range e.Events {
			var event agentEvent
			if json.Unmarshal(raw, &event) == nil {
				s.event(event)
			}
		}
	} else if e.Type == "replay" {
		if e.Seq < s.Seq {
			return
		}
		if s.Run == nil && e.Run != nil {
			copy := *e.Run
			copy.State = "running"
			s.Run = &copy
		}
		for _, raw := range e.Events {
			var next envelope
			if json.Unmarshal(raw, &next) == nil {
				s.reduce(next)
			}
		}
		s.Run = e.Run
		s.Seq = max(s.Seq, e.Seq)
		s.Confirmations = e.Confirmations
	} else if e.Type == "accepted" {
		if e.Seq > 0 && e.Seq <= s.Seq {
			return
		}
		s.Seq = max(s.Seq, e.Seq)
		if s.runID() != e.RunID {
			s.ModelRetry = nil
			s.Run = &runInfo{ID: e.RunID, RequestID: e.RequestID, State: e.State, Prompt: e.Prompt}
			if e.Prompt != "" {
				s.Messages = append(s.Messages, &message{User: true, Text: e.Prompt, RunID: e.RunID})
			}
		}
		s.ensureWaiting()
	} else {
		if e.Seq > 0 && e.Seq <= s.Seq {
			return
		}
		if e.RunID != "" && s.runID() != "" && e.RunID != s.runID() {
			return
		}
		s.Seq = max(s.Seq, e.Seq)
		switch e.Type {
		case "event":
			if e.Event != nil {
				s.event(*e.Event)
			}
		case "confirmation":
			s.ModelRetry = nil
			if e.Confirmation != nil {
				found := false
				for _, p := range s.Confirmations {
					if p.ID == e.Confirmation.ID {
						found = true
					}
				}
				if !found {
					s.Confirmations = append(s.Confirmations, *e.Confirmation)
				}
			}
		case "confirmed":
			var pending []confirmation
			for _, p := range s.Confirmations {
				if p.ID != e.ConfirmationID {
					pending = append(pending, p)
				}
			}
			s.Confirmations = pending
		case "status":
			if e.Run != nil {
				s.Run = e.Run
			}
			if s.Run != nil {
				s.Run.State = e.State
				if e.State == "" {
					s.Run.State = "completed"
					if e.Streaming {
						s.Run.State = "running"
					}
				}
			}
		case "error":
			s.Messages = append(s.Messages, &message{Kind: "error", Text: e.Message + e.Error})
		}
	}
	if e.Type == "snapshot" && s.Run.active() && len(e.Events) == 0 {
		s.ensureWaiting()
	}
	if !s.externalChoice && s.Run != nil && (e.Type == "snapshot" || e.Type == "replay") {
		s.ExternalAgent = str(s.Run.Inputs["external_agent"])
	}
	s.Running = s.Run.active()
	s.Pending = len(s.Confirmations) > 0
	// The approval card replaces the empty "generating" placeholder.
	if s.Pending && s.Running {
		s.removeWaiting()
	} else if e.Type == "confirmed" && !s.Pending && len(s.Messages) != 0 && s.Messages[len(s.Messages)-1].User {
		s.ensureWaiting()
	}
	if s.Run != nil && !s.Run.active() {
		s.ModelRetry = nil
		s.removeWaiting()
		s.syncAnchors(s.Run.Anchors)
		s.addExternalDeliveries()
		s.Confirmations = nil
		s.Pending = false
		for _, m := range s.Messages {
			if m.RunID == s.Run.ID && m.Kind == "tool" && m.Status == "执行中" {
				m.Status = "未完成"
			}
		}
		for i := len(s.Messages) - 1; i >= 0; i-- {
			m := s.Messages[i]
			if m.RunID == s.Run.ID && !m.User && m.Kind == "" && m.Tool == "" {
				if s.Run.State == "completed" && s.Run.AssistantEntry != "" {
					m.EntryID = s.Run.AssistantEntry
				}
				break
			}
		}
	}
}
func (s *session) statusText() string {
	if s.Sending {
		return "正在提交"
	}
	if s.Pending {
		return "等待审批"
	}
	if s.Running {
		if s.ModelRetry != nil {
			if time.Now().UnixMilli() < s.ModelRetry.RetryAt {
				return "等待重试"
			}
			return "正在重试"
		}
		return "生成中"
	}
	if s.Run != nil && s.Run.State == "failed" {
		return "任务失败"
	}
	if s.Run != nil && s.Run.State == "interrupted" {
		return "任务已中断"
	}
	return "就绪"
}
func pretty(v any) string      { b, _ := json.MarshalIndent(v, "", "  "); return string(b) }
func formatCount(v any) string { return fmt.Sprintf("%.0f", number(v)) }

func (s *session) updatePlan(name string, args any) {
	if name != "todo_write" && name != "update_plan" {
		return
	}
	entries := list(object(args)["todos"])
	if entries == nil {
		entries = list(object(args)["plan"])
	}
	s.Plan = nil
	for _, raw := range entries {
		entry := object(raw)
		content := str(entry["content"])
		if content == "" {
			content = str(entry["step"])
		}
		s.Plan = append(s.Plan, nativePlanEntry{content, str(entry["status"])})
	}
}

func (s *session) canForkMessage(m *message) bool {
	return m.EntryID != "" && (!s.Running || m.RunID != s.runID())
}

func (s *session) ensureWaiting() {
	if s.Run == nil || !s.Run.active() {
		return
	}
	if len(s.Messages) > 0 {
		m := s.Messages[len(s.Messages)-1]
		if !m.User && m.RunID == s.runID() && (m.Kind == "" || m.Kind == "thought") {
			return
		}
	}
	s.Messages = append(s.Messages, &message{RunID: s.runID(), WaitingSince: time.Now()})
}
func (s *session) removeWaiting() {
	kept := s.Messages[:0]
	for _, m := range s.Messages {
		if !m.User && m.Tool == "" && m.Kind == "" && m.Text == "" && m.RunID == s.runID() {
			continue
		}
		kept = append(kept, m)
	}
	s.Messages = kept
}

// hasBroadcast reports whether a send_message broadcast bubble for the given
// tool call is already on screen; guards against snapshot replay double-insert.
func (s *session) hasBroadcast(callID string) bool {
	for _, m := range s.Messages {
		if m.Kind == "broadcast" && m.CallID == callID {
			return true
		}
	}
	return false
}

// Only the successful result is an attachment; arguments are just a request.
func (s *session) addFileCard(tool *message, details map[string]any) {
	if tool.CallID == "" || str(details["kind"]) != "file" || str(details["path"]) == "" {
		return
	}
	i := slices.Index(s.Messages, tool)
	if i < 0 || i+1 < len(s.Messages) && s.Messages[i+1].Kind == "file" && s.Messages[i+1].CallID == tool.CallID {
		return
	}
	card := &message{Kind: "file", CallID: tool.CallID, RunID: tool.RunID, Details: details, deliverySource: s.deliverySource}
	s.Messages = slices.Insert(s.Messages, i+1, card)
}

func (s *session) syncAnchors(records []storedMessage) {
	byKey := map[string][]*message{}
	for _, m := range s.Messages {
		if m.RunID != s.runID() {
			continue
		}
		role := "assistant"
		if m.User {
			role = "user"
		} else if m.Kind != "" && m.Kind != "tool" {
			continue
		}
		key := role + fmt.Sprintf("%x", sha256.Sum256([]byte(m.Text)))
		if m.Kind == "tool" {
			key = "tool/" + m.CallID
		}
		byKey[key] = append(byKey[key], m)
	}
	for _, r := range records {
		hash := r.ContentHash
		if hash == "" {
			hash = fmt.Sprintf("%x", sha256.Sum256([]byte(displayText(r.Content))))
		}
		key := r.Role + hash
		if r.Role == "tool" {
			key = "tool/" + r.ToolID
		}
		if queue := byKey[key]; len(queue) > 0 {
			queue[0].EntryID = r.EntryID
			byKey[key] = queue[1:]
		}
	}
}

// humanFileSize renders a byte count from tool details as a compact size
// label; "" when absent or not a number.
func humanFileSize(v any) string {
	var n int64
	switch size := v.(type) {
	case int64:
		n = size
	case int:
		n = int64(size)
	case float64:
		n = int64(size)
	default:
		return ""
	}
	if n <= 0 {
		return ""
	}
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// Place file cards ahead of the final answer, outside the collapsed tool group.
func (s *session) addExternalDeliveries() {
	r := s.Run
	if r.State != "completed" || len(r.Deliveries) == 0 || str(r.Inputs["external_agent"]) == "" {
		return
	}
	at := len(s.Messages)
	for i, m := range s.Messages {
		if m.Kind == "file" && m.RunID == r.ID && strings.HasPrefix(m.CallID, "external-delivery/") {
			return
		}
		if !m.User && m.Kind == "" && m.Tool == "" && (m.RunID == r.ID || r.AssistantEntry != "" && m.EntryID == r.AssistantEntry) {
			at = i
		}
	}
	s.Messages = slices.Insert(s.Messages, at, s.externalCards(r.ID, r.Deliveries)...)
}

func (s *session) externalCards(id string, deliveries []map[string]any) []*message {
	var cards []*message
	for _, d := range deliveries {
		path := str(d["path"])
		if path == "" {
			continue
		}
		caption := "任务期间新增"
		if str(d["kind"]) == "modified" {
			caption = "任务期间修改"
		}
		cards = append(cards, &message{Kind: "file", RunID: id, CallID: "external-delivery/" + id + "/" + path, Details: map[string]any{"kind": "file", "path": path, "size": d["size"], "caption": caption}, deliverySource: s.deliverySource})
	}
	return cards
}
