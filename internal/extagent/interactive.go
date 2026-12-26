package extagent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"
)

// Approval is scoped to a single request from one CLI process. Never pass
// updated permissions, approval rules, or permission suggestions back to it.
type Approval struct {
	Action  string
	Details map[string]any
}

type frame = map[string]any

func fields(v any) frame { f, _ := v.(frame); return f }

// Use bidirectional pipes only for callers that own an approval channel.
// A failed handshake must never replay an operation via a second transport.
func (s *cliStream) interactive(ctx context.Context, bin, id, prompt, native string, req RunRequest) error {
	args := []string{"app-server"}
	if id == "claude" {
		args = []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--include-partial-messages", "--permission-prompt-tool", "stdio", "--permission-mode", "default"}
		if native != "" {
			args = append(args, "--resume", native)
		}
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = req.Workspace
	isolateAgent(cmd)
	cmd.WaitDelay = 2 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	// Close the read side even if an orphan inherited the descriptor.
	closeRead := context.AfterFunc(ctx, func() { _ = out.Close() })
	defer closeRead()
	err = s.exchange(ctx, id, prompt, native, req, out, in)
	_ = in.Close()
	if err != nil {
		stop()
	}
	timer := time.AfterFunc(3*time.Second, stop)
	defer timer.Stop()
	// After a terminal result, only drain shutdown messages. Do not wait
	// forever for a daemon or a descendant holding stdout.
	if err == nil {
		_, _ = io.Copy(io.Discard, out)
	}
	waitErr := cmd.Wait()
	if err != nil {
		return err
	}
	if waitErr != nil && ctx.Err() == nil {
		return waitErr
	}
	return nil
}

func (s *cliStream) exchange(ctx context.Context, id, prompt, native string, req RunRequest, out io.Reader, in io.Writer) error {
	send := json.NewEncoder(in).Encode
	var err error
	if id == "codex" {
		err = send(frame{"id": 1, "method": "initialize", "params": frame{"clientInfo": frame{"name": "easyagent", "version": "1.0"}}})
	} else {
		err = send(frame{"type": "user", "message": frame{"role": "user", "content": prompt}})
	}
	if err != nil {
		return err
	}
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	files := map[string][]string{}
	for scan.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var row frame
		if json.Unmarshal(scan.Bytes(), &row) != nil {
			continue
		}
		if id == "claude" {
			switch row["type"] {
			case "control_request":
				reply := claudeDecision(req, row)
				if fields(fields(reply["response"])["response"])["behavior"] != "allow" {
					s.denied = true
				}
				if err := send(reply); err != nil {
					return err
				}
			case "stream_event":
				event := fields(row["event"])
				delta := fields(event["delta"])
				if event["type"] == "content_block_delta" && delta["type"] == "text_delta" {
					s.delta(delta["text"])
				}
			default:
				s.consume(row)
				if row["type"] == "result" {
					return nil
				}
			}
			continue
		}
		method := firstString(row, "method")
		params := fields(row["params"])
		if method == "" {
			if e := fields(row["error"]); e != nil {
				return fmt.Errorf("请求 Codex 失败：%s", firstString(e, "message"))
			}
			switch row["id"] {
			case float64(1):
				if err := send(frame{"method": "initialized"}); err != nil {
					return err
				}
				op := "thread/start"
				p := frame{"cwd": req.Workspace, "approvalPolicy": "untrusted"}
				if native != "" {
					op = "thread/resume"
					p["threadId"] = native
				}
				if err := send(frame{"id": 2, "method": op, "params": p}); err != nil {
					return err
				}
			case float64(2):
				thread := fields(fields(row["result"])["thread"])
				s.sessionID = firstString(thread, "id")
				if s.sessionID == "" || native != "" && s.sessionID != native {
					return errors.New("返回的 Codex 会话与请求不匹配")
				}
				if err := send(frame{"id": 3, "method": "turn/start", "params": frame{"threadId": s.sessionID, "input": []frame{{"type": "text", "text": prompt}}}}); err != nil {
					return err
				}
			}
			continue
		}
		if rid, ok := row["id"]; ok {
			reply := codexDecision(req, rid, method, params, s.sessionID, files)
			if fields(reply["result"])["decision"] != "accept" {
				s.denied = true
			}
			if err := send(reply); err != nil {
				return err
			}
			continue
		}
		if params["threadId"] != s.sessionID || s.sessionID == "" {
			continue
		}
		switch method {
		case "item/agentMessage/delta":
			s.delta(params["delta"])
		case "item/started", "item/completed":
			item := fields(params["item"])
			key := firstString(item, "id")
			done := method == "item/completed"
			failed := item["status"] == "failed" || item["status"] == "declined"
			switch item["type"] {
			case "agentMessage":
				if done {
					s.addAnswer(firstString(item, "text"))
				}
			case "commandExecution":
				code, _ := item["exitCode"].(float64)
				s.step(key, "运行命令", done, failed || code != 0)
			case "fileChange":
				var paths []string
				changes, _ := item["changes"].([]any)
				for _, ch := range changes {
					if path := firstString(fields(ch), "path"); path != "" {
						paths = append(paths, path)
					}
				}
				label := "修改文件"
				if len(paths) > 0 {
					files[key] = paths
					label = fileAction(label, paths[0])
				}
				s.step(key, label, done, failed)
			case "mcpToolCall":
				s.step(key, "调用外部工具", done, failed)
			case "webSearch":
				s.step(key, "搜索网页", done, failed)
			}
		case "turn/completed":
			turn := fields(params["turn"])
			if turn["status"] != "completed" {
				return fmt.Errorf("本轮 Codex 任务未完成：%s %s", firstString(turn, "status"), firstString(fields(turn["error"]), "message"))
			}
			return nil
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	return errors.New("外部 Agent 在返回结果前断开，请检查 CLI 版本和登录状态")
}

func (s *cliStream) delta(v any) {
	if text, ok := v.(string); ok && text != "" && !s.denied && s.onText != nil {
		s.onText(text)
	}
}

func codexDecision(req RunRequest, id any, method string, p frame, thread string, files map[string][]string) frame {
	a := Approval{Details: frame{"cwd": p["cwd"], "reason": p["reason"]}}
	switch method {
	case "item/commandExecution/requestApproval":
		if command := firstString(p, "command"); command != "" {
			a.Action = "Codex 请求执行命令，允许后可能在沙箱外运行"
			a.Details["command"] = command
		}
	case "item/fileChange/requestApproval":
		if paths := files[firstString(p, "itemId")]; len(paths) > 0 {
			a.Action = "Codex 请求修改文件"
			a.Details["paths"] = paths
		}
	default:
		return frame{"id": id, "error": frame{"code": -32601, "message": "unsupported request"}}
	}
	decision := "decline"
	if thread != "" && p["threadId"] == thread && a.Action != "" && p["additionalPermissions"] == nil && p["grantRoot"] == nil && req.Approve != nil && req.Approve(a) {
		decision = "accept"
	}
	return frame{"id": id, "result": frame{"decision": decision}}
}

func claudeDecision(req RunRequest, row frame) frame {
	r := fields(row["request"])
	name := firstString(r, "tool_name")
	input := fields(r["input"])
	result := frame{"behavior": "deny", "message": "本次操作未获授权"}
	if r["subtype"] == "can_use_tool" && name != "" && input != nil && req.Approve != nil {
		details := frame{"cwd": req.Workspace}
		for _, key := range []string{"command", "file_path", "path", "url", "pattern", "description"} {
			if x, ok := input[key].(string); ok {
				details[key] = x
			}
		}
		target := map[string]string{"Read": "file_path", "Write": "file_path", "Edit": "file_path", "MultiEdit": "file_path", "Bash": "command", "WebFetch": "url", "Grep": "pattern", "Glob": "pattern"}[name]
		if target != "" && firstString(input, target) != "" && req.Approve(Approval{Action: "Claude Code 请求使用 " + name, Details: details}) {
			result = frame{"behavior": "allow", "updatedInput": input}
		}
	}
	return frame{"type": "control_response", "response": frame{"subtype": "success", "request_id": row["request_id"], "response": result}}
}
