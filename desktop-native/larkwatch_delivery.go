package main

import "sync"

// watchDelivery is local to the managed watch process. Only fixed UI copy is
// retained; stdout is a machine signal, never a user-facing diagnostic.
type watchDelivery struct {
	mu      sync.Mutex
	notice  string
	changed bool
}

func (s *watchDelivery) update(notice string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.notice != notice {
		s.notice, s.changed = notice, true
	}
}

func (s *watchDelivery) processExited(done chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notice, s.changed = "", true
	close(done)
}

func (s *watchDelivery) current() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notice
}

func (s *watchDelivery) takeChange() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := s.changed
	s.changed = false
	return changed
}

// os/exec serializes writes to a process's Stdout writer, but a write need not
// contain a whole line. Drop overlong lines through the next newline so an
// arbitrary suffix can never masquerade as a new record.
type watchDeliveryStream struct {
	status *watchDelivery
	line   [64]byte
	n      int
}

func (w *watchDeliveryStream) Write(p []byte) (int, error) {
	for _, b := range p {
		switch {
		case b == '\n':
			if w.n <= len(w.line) {
				if notice, ok := watchDeliveryNotice(string(w.line[:w.n])); ok {
					w.status.update(notice)
				}
			}
			w.n = 0
		case w.n < len(w.line):
			w.line[w.n] = b
			w.n++
		default:
			w.n = len(w.line) + 1
		}
	}
	return len(p), nil
}

func watchDeliveryNotice(line string) (string, bool) {
	switch line {
	case "watch.delivery=bridge_unavailable":
		return "消息待发：本机核心内绑定的飞书桥接不可用。请检查该桥接是否运行、主人是否已配对。独立运行的外部桥接不能代发；绑定桥接恢复后，看门狗会重试。", true
	case "watch.delivery=unsupported_core":
		return "消息待发：本机核心不支持绑定桥接转达。请更新核心；外部桥接不能代发。", true
	case "watch.delivery=not_admitted":
		return "消息待发：核心暂未接收本批消息，看门狗会重试。", true
	case "watch.delivery=relay_failed":
		return "消息待发：本次转达未确认成功，看门狗会重试。", true
	case "watch.delivery=state_error":
		return "看门狗无法确认待发状态。请检查本机状态文件是否可读写。", true
	case "watch.delivery=target_changed":
		return "消息待发：原绑定目标与当前目标不一致。请核对原核心和会话；消息不会改发给新目标。", true
	case "watch.delivery=clear":
		return "", true
	default:
		return "", false
	}
}
