package larkwatch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Runner 抽象 lark-cli 调用，测试用假实现替换。
type Runner interface {
	// Output 执行一条 lark-cli 命令并返回 stdout。
	Output(ctx context.Context, args ...string) ([]byte, error)
	OutputInDir(ctx context.Context, dir string, args ...string) ([]byte, error)
}

// ExecRunner 用真实 lark-cli 二进制执行命令。
type ExecRunner struct {
	// Bin 是 lark-cli 可执行文件路径，默认 "lark-cli"。
	Bin string
}

// lark-cli 的更新/技能提示会污染 stdout 的 JSON，全部关掉。
var larkEnv = append(os.Environ(),
	"LARKSUITE_CLI_NO_UPDATE_NOTIFIER=1",
	"LARKSUITE_CLI_NO_SKILLS_NOTIFIER=1",
)

// Output 实现 Runner。
func (e ExecRunner) Output(ctx context.Context, args ...string) ([]byte, error) {
	return e.OutputInDir(ctx, "", args...)
}

func (e ExecRunner) OutputInDir(ctx context.Context, dir string, args ...string) ([]byte, error) {
	bin := e.Bin
	if bin == "" {
		bin = "lark-cli"
	}
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // Bin 来自本机显式配置（EA_LARKWATCH_LARK_CLI），参数为固定 CLI 序列
	cmd.Dir = dir
	cmd.Env = larkEnv
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return nil, fmt.Errorf("lark-cli %s: %w", strings.Join(args, " "), err)
		}
		return nil, fmt.Errorf("lark-cli %s: %s", strings.Join(args, " "), msg)
	}
	return out, nil
}

// envelope 是 lark-cli JSON 输出的统一外壳。
type envelope struct {
	OK       bool            `json:"ok"`
	Identity string          `json:"identity"`
	Data     json.RawMessage `json:"data"`
	Error    *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func decodeEnvelope(out []byte) (json.RawMessage, error) {
	var env envelope
	if err := json.Unmarshal(out, &env); err != nil {
		return nil, fmt.Errorf("lark-cli output is not JSON: %w", err)
	}
	if !env.OK {
		msg := "unknown error"
		if env.Error != nil && env.Error.Message != "" {
			msg = env.Error.Message
		}
		return nil, fmt.Errorf("lark-cli failed: %s", msg)
	}
	return env.Data, nil
}

// P2PChat 是一条主人参与的单聊会话。
type P2PChat struct {
	ChatID    string
	Name      string
	IsBotChat bool // 对端是机器人（含管家自己依赖的机器人会话，恒不巡查）
}

// Message 是一条聊天消息的只读视图。
type Message struct {
	ID       string
	Position int64 // 会话内单调递增
	Time     string
	SenderID string
	Sender   string
	MsgType  string // text/post/image/file/...
	IsText   bool
	Content  string
	ImageKey string // only extracted from a typed image message; never rendered as text
	Deleted  bool
}

// Lark 封装看门狗需要的 lark-cli 只读能力。
type Lark struct {
	runner Runner
}

// NewLark 构造 Lark。
func NewLark(r Runner) *Lark { return &Lark{runner: r} }

func (l *Lark) run(ctx context.Context, args ...string) (json.RawMessage, error) {
	out, err := l.runner.Output(ctx, args...)
	if err != nil {
		return nil, err
	}
	return decodeEnvelope(out)
}

// SelfOpenID 返回当前登录用户的 open_id（contact +get-user）。
func (l *Lark) SelfOpenID(ctx context.Context) (string, error) {
	data, err := l.run(ctx, "contact", "+get-user", "--as", "user")
	if err != nil {
		return "", err
	}
	var payload struct {
		User struct {
			OpenID string `json:"open_id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", fmt.Errorf("parse get-user: %w", err)
	}
	if payload.User.OpenID == "" {
		return "", fmt.Errorf("get-user returned no open_id")
	}
	return payload.User.OpenID, nil
}

// P2PChats 列出主人参与的全部单聊（自动翻页）。
func (l *Lark) P2PChats(ctx context.Context) ([]P2PChat, error) {
	data, err := l.run(ctx, "im", "+chat-list", "--types=p2p", "--as", "user", "--page-all")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Chats []struct {
			ChatID     string `json:"chat_id"`
			Name       string `json:"name"`
			TargetType string `json:"p2p_target_type"`
		} `json:"chats"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("parse chat-list: %w", err)
	}
	chats := make([]P2PChat, 0, len(payload.Chats))
	for _, c := range payload.Chats {
		if c.ChatID == "" {
			continue
		}
		chats = append(chats, P2PChat{
			ChatID:    c.ChatID,
			Name:      c.Name,
			IsBotChat: c.TargetType == "bot",
		})
	}
	return chats, nil
}

// LatestMessages 按新→旧返回会话里最新的 limit 条消息。
func (l *Lark) LatestMessages(ctx context.Context, chatID string, limit int) ([]Message, error) {
	data, err := l.run(ctx, "im", "+chat-messages-list",
		"--chat-id", chatID, "--limit", fmt.Sprint(limit), "--order", "desc", "--as", "user")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Messages []struct {
			MessageID  string          `json:"message_id"`
			Position   string          `json:"message_position"`
			CreateTime string          `json:"create_time"`
			MsgType    string          `json:"msg_type"`
			Content    json.RawMessage `json:"content"`
			Deleted    bool            `json:"deleted"`
			Sender     struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"sender"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("parse chat-messages-list: %w", err)
	}
	msgs := make([]Message, 0, len(payload.Messages))
	for _, m := range payload.Messages {
		var content, key string
		_ = json.Unmarshal(m.Content, &content)
		if m.MsgType == "image" {
			key = parseImageKey(m.Content, content)
			content = ""
		}
		pos, _ := strconv.ParseInt(m.Position, 10, 64)
		msgs = append(msgs, Message{
			ID:       m.MessageID,
			Position: pos,
			Time:     m.CreateTime,
			SenderID: m.Sender.ID,
			Sender:   m.Sender.Name,
			MsgType:  m.MsgType,
			IsText:   m.MsgType == "text",
			Content:  strings.TrimSpace(content),
			ImageKey: key,
			Deleted:  m.Deleted,
		})
	}
	return msgs, nil
}

// SendPrivateText is used only after owner confirmation. Resolve the account
// and recipient again because the CLI login may have changed since the scan.
func (l *Lark) SendPrivateText(ctx context.Context, self, chatID, name, text, key string) error {
	user, err := l.SelfOpenID(ctx)
	if err != nil || user != self || key == "" || text == "" || name == "" {
		return fmt.Errorf("无法确认飞书身份或草稿")
	}
	chats, err := l.P2PChats(ctx)
	if err != nil {
		return fmt.Errorf("无法确认私聊对象")
	}
	for _, chat := range chats {
		if chat.ChatID != chatID || chat.IsBotChat || chat.Name != name {
			continue
		}
		content, _ := json.Marshal(map[string]string{"text": text})
		data, err := l.run(ctx, "im", "+messages-send", "--as", "user", "--chat-id", chatID, "--msg-type", "text", "--content", string(content), "--idempotency-key", key)
		var result struct {
			MessageID string `json:"message_id"`
		}
		if err != nil || json.Unmarshal(data, &result) != nil || result.MessageID == "" {
			return fmt.Errorf("未确认发送结果")
		}
		return nil
	}
	return fmt.Errorf("私聊对象已变化")
}
