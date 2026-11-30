package larkwatch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// ChatState 记录单个会话已处理到的消息位点。
type ChatState struct {
	LastPosition int64 `json:"last_position"`
}

// pendingBatch is the single outbox slot. Retry the saved request verbatim;
// never rediscover its messages from a moving window or substitute a new target.
type pendingBatch struct {
	Images    []pendingImage   `json:"images,omitempty"`
	Request   RelayRequest     `json:"request"`
	CoreID    string           `json:"core_id"`
	SelfID    string           `json:"self_id"`
	Positions map[string]int64 `json:"positions"`
}

// State 保存已处理位点、以及至多一个尚未确认的批次。
type State struct {
	Chats   map[string]ChatState `json:"chats"`
	Pending *pendingBatch        `json:"pending,omitempty"`
}

// NewState 返回空状态。
func NewState() *State {
	return &State{Chats: map[string]ChatState{}}
}

// LoadState 从磁盘读取状态；文件不存在时返回空状态而非错误。
func LoadState(path string) (*State, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path 是看门狗自己的状态文件，来自显式配置而非外部输入
	if err != nil {
		if os.IsNotExist(err) {
			return NewState(), nil
		}
		return nil, fmt.Errorf("read watch state: %w", err)
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("parse watch state %s: %w", path, err)
	}
	if p := st.Pending; p != nil && (p.SelfID == "" || p.CoreID == "" || p.Request.SessionID == "" || p.Request.Prompt == "" || p.Request.RequestID == "" || len(p.Positions) == 0) {
		return nil, errState
	}
	if st.Chats == nil {
		st.Chats = map[string]ChatState{}
	}
	return &st, nil
}

// Save 把状态原子写回磁盘（临时文件 + rename），权限 0600。
func (s *State) Save(path string) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp*")
	if err != nil {
		return fmt.Errorf("create state temp: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("write state temp: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace state file: %w", err)
	}
	return nil
}

// Position 返回会话的已处理位点，未知会话返回 0。
func (s *State) Position(chatID string) int64 {
	return s.Chats[chatID].LastPosition
}

// Advance 推进会话位点。
func (s *State) Advance(chatID string, position int64) {
	if position <= s.Chats[chatID].LastPosition {
		return
	}
	s.Chats[chatID] = ChatState{LastPosition: position}
}

func (w *Watch) coreID() string {
	raw := strings.TrimRight(w.inject.BaseURL, "/")
	identity := "url:" + raw
	// Desktop manages a single loopback core with ephemeral ports. Opt-in only;
	// a remote endpoint or a path-based proxy must not inherit its local identity.
	home := os.Getenv("EA_LARKWATCH_LOCAL_CORE_ID")
	u, err := url.Parse(raw)
	if err == nil && filepath.IsAbs(home) && u.Scheme == "http" && u.User == nil && u.Path == "" && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()) {
		identity = "local:" + filepath.Clean(home)
	}
	sum := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(sum[:])
}

func (w *Watch) deliverPending(ctx, observeCtx context.Context) error {
	p := w.state.Pending
	if w.acceptedStatus == "" {
		// Persist before any admission attempt, including after a failed disk write.
		if !w.pendingSaved {
			if err := w.saveState(w.state); err != nil {
				return w.deliveryFailure(errState)
			}
			w.pendingSaved = true
		}
		if p.CoreID != w.coreID() || p.Request.SessionID != w.cfg.SessionID {
			return w.deliveryFailure(errTargetChanged)
		}
		self, err := w.lark.SelfOpenID(ctx)
		if err != nil {
			return w.deliveryFailure(errRelayFailed)
		}
		if self != p.SelfID {
			return w.deliveryFailure(errTargetChanged)
		}
		w.selfID = self
		if err := w.prepareImages(ctx, p); err != "" {
			return w.deliveryFailure(err)
		}
		status, err := w.inject.Relay(ctx, p.Request)
		if err == errImageInputsUnavailable && len(p.Request.AttachmentIDs) > 0 {
			// Only this explicit refusal guarantees the vision task was never admitted.
			// Persist the replacement before the next attempt with the same request ID.
			if !dropImageInputs(&p.Request) {
				return w.deliveryFailure(errState)
			}
			if reason := w.checkpointImages(); reason != "" {
				return w.deliveryFailure(reason)
			}
			return w.deliveryFailure(errNotAdmitted)
		}
		if err != nil {
			reason, ok := err.(deliveryError)
			if !ok {
				reason = errRelayFailed
			}
			return w.deliveryFailure(reason)
		}
		w.acceptedStatus = status
	}
	// Clear the slot and advance its original cursors in one atomic replacement.
	next := &State{Chats: maps.Clone(w.state.Chats)}
	for id, pos := range p.Positions {
		next.Advance(id, pos)
	}
	if err := w.saveState(next); err != nil {
		return w.deliveryFailure(errState)
	}
	w.state = next
	w.log.Info("relayed to feishu bridge", "status", w.acceptedStatus)
	w.acceptedStatus = ""
	w.pendingSaved = false
	if w.DeliveryStatus != nil {
		w.DeliveryStatus("clear")
	}
	if items := w.pendingObservation; len(items) != 0 {
		w.pendingObservation = nil
		w.scheduleObservation(observeCtx, items)
	}
	return nil
}

func isDeliveryError(err error) bool { _, ok := err.(deliveryError); return ok }

func (w *Watch) deliveryFailure(reason deliveryError) error {
	w.log.Warn("watch relay pending", "reason", string(reason))
	if w.DeliveryStatus != nil {
		w.DeliveryStatus(string(reason))
	}
	return reason
}

func (w *Watch) saveState(state *State) error {
	if w.statePath == "" {
		return nil
	}
	return state.Save(w.statePath)
}
