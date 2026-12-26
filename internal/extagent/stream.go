package extagent

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// Step describes an observed CLI action. Never forward raw arguments,
// command output, file contents or reasoning to the UI or run receipt.
type Step struct {
	ID, Description string
	Done, Failed    bool
	Duration        time.Duration
}

type cliStream struct {
	openCode           bool
	denied             bool
	onText             func(string)
	onStep             func(Step)
	pending            []byte
	skipping           bool
	started            map[string]time.Time
	sessionID, failure string
	answers            []string
}

// Write receives arbitrary pipe chunks. Skip oversized lines without losing
// subsequent events or closing the pipe in the middle of an execution.
func (s *cliStream) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		line, rest, end := bytes.Cut(p, []byte{'\n'})
		if len(s.pending)+len(line) > 4<<20 {
			s.skipping = true
		}
		if !s.skipping {
			s.pending = append(s.pending, line...)
		}
		if end {
			s.flush()
		}
		p = rest
	}
	return n, nil
}

func (s *cliStream) flush() {
	raw := s.pending
	s.pending = nil
	if s.skipping {
		s.skipping = false
		return
	}
	var row map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &row) != nil {
		return
	}
	if s.openCode {
		s.consumeOpenCode(row)
	} else {
		s.consume(row)
	}
}

// OpenCode's JSON events include tool inputs, output and reasoning. Only
// forward text parts, never the raw event stream as a fallback answer.
func (s *cliStream) consumeOpenCode(row frame) {
	if id := firstString(row, "sessionID", "session_id"); id != "" {
		s.sessionID = id
	}
	switch row["type"] {
	case "text":
		text, _ := fields(row["part"])["text"].(string)
		if text == "" {
			text = firstString(row, "text")
		}
		s.addAnswer(text)
		s.delta(text)
	case "error":
		info := fields(row["error"])
		s.failure = firstString(info, "message")
		if s.failure == "" {
			s.failure = firstString(fields(info["data"]), "message")
		}
		if s.failure == "" {
			s.failure = "本轮 OpenCode 任务未完成"
		}
	case "result", nil:
		s.addAnswer(firstString(row, "result", "text", "content"))
	}
}

func (s *cliStream) consume(row frame) {
	if id := firstString(row, "thread_id", "session_id"); id != "" {
		s.sessionID = id
	}
	switch firstString(row, "type") {
	case "turn.failed":
		info, _ := row["error"].(map[string]any)
		s.failure = firstString(info, "message")
		if s.failure == "" {
			s.failure = "Codex 未能完成本轮任务"
		}
	case "item.started", "item.completed":
		item, _ := row["item"].(map[string]any)
		id := firstString(item, "id")
		done := row["type"] == "item.completed"
		failed := item["status"] == "failed" || item["status"] == "declined"
		switch firstString(item, "type") {
		case "agent_message", "message":
			if done {
				s.addAnswer(firstString(item, "text", "content"))
			}
		case "command_execution":
			code, _ := item["exit_code"].(float64)
			s.step(id, "运行命令", done, failed || code != 0)
		case "file_change":
			changes, _ := item["changes"].([]any)
			var path string
			if len(changes) > 0 {
				f, _ := changes[0].(map[string]any)
				path = firstString(f, "path")
			}
			s.step(id, fileAction("修改文件", path), done, failed)
		case "mcp_tool_call":
			s.step(id, "调用外部工具", done, failed)
		case "web_search":
			s.step(id, "搜索网页", done, failed)
		}
	case "assistant", "user":
		msg, _ := row["message"].(map[string]any)
		blocks, _ := msg["content"].([]any)
		for _, b := range blocks {
			block, _ := b.(map[string]any)
			switch firstString(block, "type") {
			case "tool_use":
				args, _ := block["input"].(map[string]any)
				desc := "调用工具"
				switch firstString(block, "name") {
				case "Read":
					desc = fileAction("读取文件", firstString(args, "file_path"))
				case "Write", "Edit", "MultiEdit":
					desc = fileAction("修改文件", firstString(args, "file_path"))
				case "Bash":
					desc = "运行命令"
				case "Glob", "Grep":
					desc = "搜索文件"
				case "WebSearch", "WebFetch":
					desc = "检索网页"
				}
				s.step(firstString(block, "id"), desc, false, false)
			case "tool_result":
				s.step(firstString(block, "tool_use_id"), "", true, block["is_error"] == true)
			}
		}
	case "result", "":
		text := firstString(row, "result", "response", "text", "output", "content")
		if row["is_error"] == true {
			s.failure = text
			if text == "" {
				s.failure = "外部 Agent 未能完成本轮任务"
			}
			return
		}
		// CLI policy can deny a tool without issuing a control_request.
		// Treat the final denial like an interactive refusal, even on exit 0.
		if denied, _ := row["permission_denials"].([]any); len(denied) > 0 {
			s.denied = true
		}
		s.addAnswer(text)
	}
}

func (s *cliStream) addAnswer(text string) {
	if text != "" {
		s.answers = append(s.answers, text)
	}
}

func fileAction(action, path string) string {
	if path == "" {
		return action
	}
	name := filepath.Base(strings.ReplaceAll(path, "\\", "/"))
	if len(name) > 255 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return action
	}
	return action + " · " + name
}

func (s *cliStream) step(id, description string, done, failed bool) {
	if s.onStep == nil || id == "" || len(id) > 128 {
		return
	}
	if s.started == nil {
		s.started = map[string]time.Time{}
	}
	start, seen := s.started[id]
	if !seen {
		// Codex can report a file change only on completion.
		if description == "" {
			return
		}
		start = time.Now()
		s.started[id] = start
		s.onStep(Step{ID: id, Description: description})
	}
	if done && !start.IsZero() {
		s.started[id] = time.Time{}
		s.onStep(Step{ID: id, Done: true, Failed: failed, Duration: time.Since(start)})
	}
}
