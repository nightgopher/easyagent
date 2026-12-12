package feishu

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	"github.com/nightgopher/easyagent/internal/worktree"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/config"
)

// ChatRoute binds a Feishu chat to a local project and easyagent session.
type ChatRoute struct {
	SessionID         string `json:"session_id"`
	ProjectRoot       string `json:"project_root,omitempty"`
	SourceProjectRoot string `json:"source_project_root,omitempty"`
	SourceRepoRoot    string `json:"source_repo_root,omitempty"`
	WorktreeRoot      string `json:"worktree_root,omitempty"`
	WorktreeBranch    string `json:"worktree_branch,omitempty"`
	TaskPath          string `json:"task_path,omitempty"`
	ChatName          string `json:"chat_name,omitempty"`
}

// errAgentBusy 表示会话有任务在跑（server 返回 409 code=busy）。
// 上层据此把消息转为插话，而不是当错误抛给用户。
var errAgentBusy = errors.New("agent session is busy")

// steerAckText 插话成功后回给用户的确认文案；后续回应会出现在原任务的流式卡片里。
const steerAckText = "✅ 已插话给进行中的任务，它会在下个步骤收到并回应。"

// Handler processes Feishu messages by calling the easyagent HTTP API.
type Handler struct {
	lastInbound   time.Time
	access        *OwnerAccess
	piAgentURL    string // e.g. "http://127.0.0.1:8080"
	piAgentAPIKey string // EA_API_KEY，非空时对 easyagent 请求带 Bearer
	appID         string // Feishu app ID for permission links
	client        *Client
	gateway       *Gateway

	routes     map[string]*ChatRoute // chatKey → route (session + project)
	routesFile string                // persistent route config file path
	routesMu   sync.Mutex

	httpClient *http.Client
	workspace  string // default workspace root for file path detection
	// inbox is a workspace-relative directory where the files users send are
	// saved, so the model's file tools can read them. Empty disables it.
	inbox string

	// Sender context: per-chat sender OpenID for tool callbacks.
	// Keyed by chatKey to avoid multi-chat race conditions.
	senders       map[string]string
	senderMu      sync.Mutex
	approvalsMu   sync.Mutex
	approvals     map[string]*toolApproval
	watchReplies  map[string]*watchReply
	watchCLI      watchMessenger
	outbox        *notificationOutbox
	outboxMu      sync.Mutex
	outboxWake    chan struct{}
	reviewContext context.Context
}

// NewHandler creates a new message handler.
func NewHandler(piAgentURL, appID string, client *Client, workspace string) *Handler {
	h := &Handler{
		piAgentURL:    piAgentURL,
		piAgentAPIKey: config.ServerAPIKey(),
		appID:         appID,
		client:        client,
		routes:        make(map[string]*ChatRoute),
		routesFile:    defaultRoutesFile(),
		httpClient:    &http.Client{Timeout: 31 * time.Minute}, // Core bounds a chat turn to 30 minutes.
		workspace:     workspace,
		inbox:         inboxSubdir(os.Getenv("FEISHU_INBOX_DIR")),
		senders:       make(map[string]string),
		outboxWake:    make(chan struct{}, 1),
		outbox:        &notificationOutbox{path: filepath.Join(config.HomeDir(), "feishu-notifications.sqlite"), appID: appID},
	}
	h.loadRoutes()
	return h
}

// inboxSubdir reads FEISHU_INBOX_DIR, a directory relative to the workspace.
// An empty or unsafe value leaves the inbox disabled.
func inboxSubdir(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || !filepath.IsLocal(value) || strings.HasPrefix(value, "~") || strings.ContainsAny(value, "\\\x00\r\n") {
		return ""
	}
	for _, part := range strings.Split(value, "/") {
		if part == ".." {
			return ""
		}
	}
	value = filepath.Clean(value)
	if value == "." {
		return ""
	}
	return value
}

// InboxDir returns the directory inside a chat's workspace where the files
// users send are saved, or "" when the chat has no inbox.
func (h *Handler) InboxDir(chatKey string) string {
	subdir := inboxSubdir(h.inbox)
	workspace := h.workspaceFor(chatKey)
	if subdir == "" || !filepath.IsAbs(workspace) {
		return ""
	}
	root, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return ""
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return ""
	}
	dir := filepath.Join(root, subdir)
	// Reject even in-workspace symlink aliases: later creation must not
	// follow an inbox component to a different tree. This is a preflight
	// check, not protection against concurrent filesystem replacement.
	if err := checkMediaDirectory(dir); err != nil {
		return ""
	}
	return dir
}

func defaultRoutesFile() string {
	dir := config.HomeDir()
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "feishu-routes.json")
}

func (h *Handler) loadRoutes() {
	data, err := os.ReadFile(h.routesFile)
	if err != nil {
		return // file may not exist yet
	}
	var routes map[string]*ChatRoute
	if err := json.Unmarshal(data, &routes); err != nil {
		slog.Warn("failed to parse routes file", "error", err)
		return
	}
	h.routes = routes
	slog.Info("loaded feishu routes", "count", len(routes))
}

func (h *Handler) saveRoutes() {
	data, err := json.MarshalIndent(h.routes, "", "  ")
	if err != nil {
		slog.Warn("failed to marshal routes", "error", err)
		return
	}
	if err := os.WriteFile(h.routesFile, data, 0o644); err != nil {
		slog.Warn("failed to save routes file", "error", err)
	}
}

// Handle processes a single Feishu message.
func (h *Handler) Handle(ctx context.Context, msg Message) {
	if !h.access.Allowed(msg.SenderOpenID) || isPairCommand(msg.Text) {
		return
	}
	h.senderMu.Lock()
	h.lastInbound = time.Now()
	h.senderMu.Unlock()
	chatKey := msg.ChatKey()
	messageID := msg.MessageID
	text := strings.TrimSpace(msg.Text)

	slog.Info("handling feishu message", "chatKey", chatKey, "messageID", messageID)

	if text == "" {
		return
	}

	// Store sender context for tool callbacks
	if msg.SenderOpenID != "" {
		h.storeSender(chatKey, msg.SenderOpenID)
	}

	// Add "thinking" reaction
	reactionID, _ := h.client.AddReaction(ctx, messageID, "THINKING")
	defer func() {
		_ = h.client.RemoveReaction(ctx, messageID, reactionID)
	}()

	// Slash command handling
	if strings.HasPrefix(text, "/") {
		reply := h.handleSlashCommand(ctx, chatKey, msg.SenderOpenID, msg.ChatType, messageID, text)
		if reply != "" {
			_, _ = h.client.ReplyMessage(ctx, messageID, chatKey, reply)
		}
		return
	}

	if msg.ChatType == "p2p" {
		if reply, handled := h.privateRecipient(ctx, chatKey, msg.SenderOpenID, messageID, text); handled {
			_, _ = h.client.ReplyMessage(ctx, messageID, chatKey, reply)
			return
		}
	}
	// Regular message: call easyagent
	h.handleAgentMessage(ctx, chatKey, messageID, text)
}

// handleSlashCommand processes slash commands.
// Known commands are handled locally; unknown ones are forwarded to easyagent.
func (h *Handler) handleSlashCommand(ctx context.Context, chatKey, senderOpenID, chatType, messageID, text string) string {
	cmd := strings.Fields(text)[0]
	switch cmd {
	case "/管家", "/steward":
		return h.stewardCommand(ctx, chatKey, senderOpenID, chatType, messageID, strings.TrimSpace(strings.TrimPrefix(text, cmd)))
	case "/new":
		return h.cmdNew(ctx, chatKey)
	case "/compact", "/compress":
		return h.cmdCompact(ctx, chatKey)
	case "/status":
		return h.cmdStatus(chatKey)
	case "/project":
		return h.cmdProject(ctx, chatKey, senderOpenID, chatType, text)
	case "/worktree":
		return h.handleWorktreeSlash(ctx, chatKey, messageID, text)
	case "/help":
		return h.cmdHelp()
	default:
		return h.forwardCommand(ctx, chatKey, text)
	}
}

func (h *Handler) cmdNew(ctx context.Context, chatKey string) string {
	sessionID, err := h.createSession(ctx, h.workspaceFor(chatKey))
	if err != nil {
		return fmt.Sprintf("❌ 创建新会话失败: %v", err)
	}
	route := h.getRoute(chatKey)
	if route == nil {
		route = &ChatRoute{}
	}
	route.SessionID = sessionID
	h.setRoute(chatKey, route)
	return "✅ 已开启新对话"
}

// setAgentAuth 为打向 easyagent 的请求附加 Bearer（EA_API_KEY，可空）。
func setAgentAuth(req *http.Request, apiKey string) {
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
}

func (h *Handler) cmdCompact(ctx context.Context, chatKey string) string {
	route := h.getRoute(chatKey)
	if route == nil || route.SessionID == "" {
		return "⚠️ 当前没有活跃会话，请先发送一条消息"
	}

	url := fmt.Sprintf("%s/sessions/%s/compact", h.piAgentURL, route.SessionID)
	req, _ := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader([]byte("{}")))
	req.Header.Set("Content-Type", "application/json")
	setAgentAuth(req, h.piAgentAPIKey)

	resp, err := h.httpClient.Do(req)
	if err != nil {
		return fmt.Sprintf("❌ 压缩失败: %v", err)
	}
	defer resp.Body.Close()

	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Sprintf("❌ 压缩失败 (HTTP %d): %s", resp.StatusCode, string(data))
	}

	var result struct {
		Summary     string `json:"summary"`
		TrimmedFrom int    `json:"trimmed_from"`
		TrimmedTo   int    `json:"trimmed_to"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "✅ 压缩完成（响应解析失败）"
	}

	return fmt.Sprintf("✅ 对话已压缩\n📦 压缩前消息数: %d\n📦 压缩后消息数: %d", result.TrimmedFrom, result.TrimmedTo)
}

func (h *Handler) cmdStatus(chatKey string) string {
	route := h.getRoute(chatKey)
	if route == nil || route.SessionID == "" {
		return "📋 状态: 无活跃会话"
	}
	info := fmt.Sprintf("📋 状态: 活跃会话\n🆔 Session ID: %s", route.SessionID)
	if route.ProjectRoot != "" {
		info += fmt.Sprintf("\n📁 项目目录: %s", route.ProjectRoot)
	}
	if route.WorktreeRoot != "" {
		info += fmt.Sprintf("\n🌿 Worktree: %s\n🌱 分支: %s", route.WorktreeRoot, route.WorktreeBranch)
	}
	if route.TaskPath != "" {
		info += fmt.Sprintf("\n📝 任务文件: %s", route.TaskPath)
	}
	return info
}

func (h *Handler) cmdHelp() string {
	return `📖 飞书可用命令:

  /new       新建会话（重置对话历史）
  /compact   压缩对话历史（释放上下文窗口）
  /status    显示当前会话状态
  /管家 <任务>  交给个人管家处理，专家初审结果会回到本私聊
  /project   项目管理（创建群 + 绑定项目目录）
  /worktree  Worktree 管理（status / commit / discard）
  /help      显示此帮助

💡 其他任何消息都会发送给 AI Agent 处理（支持工具调用）`
}

func (h *Handler) cmdProject(ctx context.Context, chatKey, senderOpenID, chatType, text string) string {
	args := strings.Fields(text)
	if len(args) < 2 {
		return `📁 项目管理命令:
  /project create <项目路径> <群名称>  — 创建项目群，Git 项目会自动创建隔离 worktree（仅限私聊）
  /project list                       — 列出所有项目绑定`
	}

	switch args[1] {
	case "create":
		return h.cmdProjectCreate(ctx, chatKey, senderOpenID, chatType, args[2:])
	case "list":
		return h.cmdProjectList()
	default:
		return fmt.Sprintf("❌ 未知子命令: %s\n可用: create, list", args[1])
	}
}

func (h *Handler) cmdProjectCreate(ctx context.Context, chatKey, senderOpenID, chatType string, args []string) string {
	if chatType != "p2p" {
		return "❌ 创建项目群仅限私聊中使用"
	}
	if senderOpenID == "" {
		return "❌ 无法获取用户信息"
	}
	if len(args) < 2 {
		return "❌ 用法: /project create <项目路径> <群名称>"
	}

	projectPath := args[0]
	groupName := strings.Join(args[1:], " ")
	route, workspaceNote, err := h.prepareProjectRoute(ctx, projectPath, groupName, "")
	if err != nil {
		return fmt.Sprintf("❌ 准备项目工作区失败: %v", err)
	}

	// Create group chat
	chatID, err := h.client.CreateGroupChat(ctx, groupName, "EasyAgent 项目协作群", []string{senderOpenID})
	if err != nil {
		return fmt.Sprintf("❌ 创建群失败: %v", err)
	}

	// Bind route
	h.setRoute(chatID, route)

	// Send welcome message to the new group
	welcome := fmt.Sprintf("👋 项目群已创建！\n%s\n\n请在本群中直接发送消息与 AI Agent 对话。若群内普通消息没有响应，请先 @ 机器人；开通免 @ 权限后可直接发消息。", formatProjectWorkspace(route, workspaceNote))
	_, _ = h.client.SendMessage(ctx, chatID, welcome, "")
	h.sendProjectGroupPermissionReminder(ctx, senderOpenID, groupName)

	return fmt.Sprintf("✅ 项目群创建成功！\n📌 群名: %s\n%s\n🆔 Chat ID: %s\n\n已在群中发送欢迎消息，请切换到新群开始使用。", groupName, formatProjectWorkspace(route, workspaceNote), chatID)
}

func (h *Handler) cmdProjectList() string {
	h.routesMu.Lock()
	defer h.routesMu.Unlock()

	if len(h.routes) == 0 {
		return "📋 暂无项目绑定"
	}

	var sb strings.Builder
	sb.WriteString("📋 项目绑定列表:\n\n")
	for chatKey, route := range h.routes {
		name := route.ChatName
		if name == "" {
			name = chatKey
		}
		fmt.Fprintf(&sb, "  📌 %s\n     📁 %s\n", name, route.ProjectRoot)
		if route.WorktreeBranch != "" {
			fmt.Fprintf(&sb, "     🌱 %s\n", route.WorktreeBranch)
		}
		fmt.Fprintf(&sb, "     🆔 %s\n\n", chatKey)
	}
	return sb.String()
}

func (h *Handler) handleWorktreeSlash(ctx context.Context, chatKey, messageID, text string) string {
	reply := h.cmdWorktree(ctx, chatKey, text)
	args := strings.Fields(text)
	if len(args) >= 2 && args[1] == "status" && h.client != nil {
		route := h.getRoute(chatKey)
		if _, err := h.client.SendWorktreeCard(ctx, chatKey, messageID, BuildWorktreeCard(chatKey, route, reply)); err != nil {
			slog.Warn("send worktree card failed, falling back to text", "error", err)
			return reply
		}
		return ""
	}
	return reply
}

func (h *Handler) cmdWorktree(ctx context.Context, chatKey, text string) string {
	args := strings.Fields(text)
	if len(args) < 2 {
		return `🌿 Worktree 命令:
  /worktree status             — 查看当前隔离工作区状态
  /worktree commit <提交信息>   — 提交改动并清理 worktree
  /worktree discard            — 丢弃改动并删除 worktree 分支`
	}

	route := h.getRoute(chatKey)
	if route == nil || route.WorktreeRoot == "" {
		if route != nil && route.ProjectRoot != "" {
			return fmt.Sprintf("⚠️ 当前聊天未绑定 worktree\n📁 工作区: %s", route.ProjectRoot)
		}
		return "⚠️ 当前聊天未绑定 worktree"
	}

	manager := worktree.NewManager()
	switch args[1] {
	case "status":
		status, err := manager.Status(ctx, route.WorktreeRoot)
		if err != nil {
			return fmt.Sprintf("❌ 获取 worktree 状态失败: %v", err)
		}
		state := "干净"
		if status.Dirty {
			state = "有改动"
		}
		detail := status.Short
		if detail == "" {
			detail = "(无改动)"
		}
		return fmt.Sprintf("🌿 Worktree 状态: %s\n📁 工作区: %s\n🌱 分支: %s\n\n```text\n%s\n```", state, status.WorktreeRoot, status.Branch, detail)

	case "commit":
		if len(args) < 3 {
			return "❌ 用法: /worktree commit <提交信息>"
		}
		message := strings.Join(args[2:], " ")
		result, err := manager.CommitAndRemove(ctx, worktree.CommitOptions{
			SourceRoot:   route.SourceRepoRoot,
			WorktreeRoot: route.WorktreeRoot,
			Message:      message,
		})
		if err != nil {
			if errors.Is(err, worktree.ErrCleanWorktree) {
				return "⚠️ Worktree 没有可提交改动"
			}
			return fmt.Sprintf("❌ 提交 worktree 失败: %v", err)
		}
		h.clearWorktreeRoute(chatKey, route)
		return fmt.Sprintf("✅ Worktree 已提交并清理\n🌱 分支: %s\n🔖 Commit: %s\n📁 当前工作区已恢复到: %s", result.Branch, result.CommitHash, route.ProjectRoot)

	case "discard":
		result, err := manager.Discard(ctx, worktree.DiscardOptions{
			SourceRoot:   route.SourceRepoRoot,
			WorktreeRoot: route.WorktreeRoot,
			Branch:       route.WorktreeBranch,
		})
		if err != nil {
			return fmt.Sprintf("❌ 丢弃 worktree 失败: %v", err)
		}
		branch := route.WorktreeBranch
		h.clearWorktreeRoute(chatKey, route)
		if result.BranchDeleted {
			return fmt.Sprintf("✅ Worktree 已丢弃并清理\n🌱 已删除分支: %s\n📁 当前工作区已恢复到: %s", branch, route.ProjectRoot)
		}
		return fmt.Sprintf("✅ Worktree 已丢弃并清理\n📁 当前工作区已恢复到: %s", route.ProjectRoot)

	default:
		return fmt.Sprintf("❌ 未知 worktree 子命令: %s\n可用: status, commit, discard", args[1])
	}
}

// HandleCardAction handles interactive Feishu card button callbacks.
func (h *Handler) HandleCardAction(ctx context.Context, event *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
	if event == nil || event.Event == nil || event.Event.Action == nil {
		return cardToast("error", "无效的卡片回调"), nil
	}
	if event.Event.Operator == nil || !h.access.Allowed(event.Event.Operator.OpenID) {
		return cardToast("error", "未授权"), nil
	}
	value := event.Event.Action.Value
	if stringValue(value["watch_reply"]) != "" {
		return h.handleWatchReply(event), nil
	}
	if stringValue(value["approval_id"]) != "" {
		return h.handleToolApproval(ctx, event), nil
	}
	action := stringValue(value[worktreeCardActionKey])
	chatKey := stringValue(value[worktreeCardChatKey])
	if chatKey == "" && event.Event.Context != nil {
		chatKey = event.Event.Context.OpenChatID
	}
	if chatKey == "" {
		return cardToast("error", "无法识别当前会话"), nil
	}

	switch action {
	case worktreeActionStatus:
		reply := h.cmdWorktree(ctx, chatKey, "/worktree status")
		return worktreeCardResponse(reply, h.getRoute(chatKey), chatKey, toastTypeForReply(reply)), nil

	case worktreeActionCommit:
		message := commitMessageFromCardAction(event.Event.Action)
		if message == "" {
			route := h.getRoute(chatKey)
			reply := "⚠️ 请先在卡片里填写提交信息"
			return worktreeCardResponse(reply, route, chatKey, "warning"), nil
		}
		reply := h.cmdWorktree(ctx, chatKey, "/worktree commit "+message)
		return worktreeCardResponse(reply, h.getRoute(chatKey), chatKey, toastTypeForReply(reply)), nil

	case worktreeActionDiscard:
		reply := h.cmdWorktree(ctx, chatKey, "/worktree discard")
		return worktreeCardResponse(reply, h.getRoute(chatKey), chatKey, toastTypeForReply(reply)), nil

	default:
		return cardToast("error", "未知的卡片操作"), nil
	}
}

// handleAgentMessage sends a message to easyagent and streams the response back.
// Prefers CardKit streaming card; falls back to plain text PATCH if card creation fails.
func (h *Handler) handleAgentMessage(ctx context.Context, chatKey, messageID, text string) {
	// Get or create session
	route := h.getRoute(chatKey)
	if route == nil || route.SessionID == "" {
		sessionID, err := h.createSession(ctx, h.workspaceFor(chatKey))
		if err != nil {
			slog.Error("create session failed", "error", err)
			_, _ = h.client.ReplyMessage(ctx, messageID, chatKey, "❌ 服务暂不可用，请重试")
			return
		}
		if route == nil {
			route = &ChatRoute{}
		}
		route.SessionID = sessionID
		h.setRoute(chatKey, route)
		slog.Info("created new session", "chatKey", chatKey, "sessionID", sessionID)
	}

	slog.Info("handleAgentMessage", "chatKey", chatKey, "sessionID", route.SessionID, "projectRoot", route.ProjectRoot)

	// Try CardKit streaming card
	card := h.client.SendStreamingCard(ctx, chatKey, "⏳ 正在思考...", messageID)

	if card.HasCard() {
		h.handleWithCard(ctx, chatKey, messageID, route.SessionID, text, card)
	} else {
		h.handleWithTextFallback(ctx, chatKey, messageID, route.SessionID, text)
	}
}

// handleWithCard streams the agent response into a CardKit streaming card.
func (h *Handler) handleWithCard(ctx context.Context, chatKey, messageID, sessionID, text string, card *StreamingCardHandle) {
	startTime := time.Now()

	fullText, steered, err := h.streamChatWithSteer(ctx, chatKey, messageID, sessionID, text, card, h.messageRequestID(messageID))
	if steered {
		// 插话已转交；回应会出现在原任务的流式卡片里。
		steerCtx, cancelSteer := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancelSteer()
		metrics := &FooterMetrics{Status: "已插话", ElapsedMs: time.Since(startTime).Milliseconds()}
		if finalizeErr := card.Finalize(steerCtx, steerAckText, metrics); finalizeErr != nil {
			slog.Warn("card finalize failed", "error", finalizeErr)
		}
		return
	}
	elapsed := time.Since(startTime)
	finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()

	metrics := &FooterMetrics{Status: "已完成", ElapsedMs: elapsed.Milliseconds()}
	if err != nil {
		slog.Error("stream chat failed", "error", err)
		metrics.Status = "Error"
		fullText = strings.TrimSpace(fullText + "\n\n❌ 处理出错，请重试：`" + errorDetail(err) + "`")
	}
	if finalizeErr := card.Finalize(finalCtx, fullText, metrics); finalizeErr != nil {
		slog.Warn("card finalize failed", "error", finalizeErr)
		fallbackCtx, cancelFallback := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancelFallback()
		_, _ = h.client.SendMarkdown(fallbackCtx, chatKey, fullText, messageID)
	}

	if err == nil && fullText != "" {
		h.sendDetectedFiles(ctx, chatKey, fullText, h.workspaceFor(chatKey))
	}
}

// handleWithTextFallback uses plain text messages with periodic PATCH updates.
func (h *Handler) handleWithTextFallback(ctx context.Context, chatKey, messageID, sessionID, text string) {
	botMsgID, err := h.client.SendMessage(ctx, chatKey, "⏳ 处理中...", "")
	if err != nil {
		slog.Warn("send processing message failed", "error", err)
	}

	fullText, steered, err := h.streamChatWithSteer(ctx, chatKey, messageID, sessionID, text, nil, h.messageRequestID(messageID))
	if steered {
		// 插话已转交；回应会跟在原任务的输出后面。
		if botMsgID != "" {
			_ = h.client.UpdateMessage(ctx, botMsgID, steerAckText)
		} else {
			_, _ = h.client.ReplyMessage(ctx, messageID, chatKey, steerAckText)
		}
		return
	}
	if err != nil {
		slog.Error("stream chat failed", "error", err)
		errMsg := "❌ 处理出错，请重试：`" + errorDetail(err) + "`"
		if botMsgID != "" {
			_ = h.client.UpdateMessage(ctx, botMsgID, errMsg)
		} else {
			_, _ = h.client.ReplyMessage(ctx, messageID, chatKey, errMsg)
		}
		return
	}

	if fullText != "" {
		_, _ = h.client.SendMarkdown(ctx, chatKey, fullText, messageID)
		h.sendDetectedFiles(ctx, chatKey, fullText, h.workspaceFor(chatKey))
	}
}

// steer 把文本作为插话转交给会话中正在运行的任务（POST /sessions/{id}/steer）。
// 返回 false 表示当前没有运行中的任务（或请求失败），调用方应回退为普通消息。
func (h *Handler) steer(ctx context.Context, sessionID, text string) bool {
	body, _ := json.Marshal(map[string]string{"prompt": text})
	steerURL := fmt.Sprintf("%s/sessions/%s/steer", h.piAgentURL, url.PathEscape(sessionID))
	req, err := http.NewRequestWithContext(ctx, "POST", steerURL, bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	setAgentAuth(req, h.piAgentAPIKey)
	resp, err := h.httpClient.Do(req)
	if err != nil {
		slog.Warn("steer request failed", "sessionID", sessionID, "error", err)
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		slog.Warn("steer rejected", "sessionID", sessionID, "status", resp.StatusCode)
		return false
	}
	slog.Info("steered running task", "sessionID", sessionID)
	return true
}

// streamChatWithSteer 遇到 busy（会话有任务在跑）时先尝试把消息作为插话转交；
// 插话失败（任务恰好结束的竞态）则按普通消息重投一次。
// 返回 steered=true 表示消息已作为插话转交，调用方负责回执文案。
func (h *Handler) streamChatWithSteer(ctx context.Context, chatKey, messageID, sessionID, text string, card *StreamingCardHandle, requestID string) (string, bool, error) {
	fullText, err := h.streamChat(ctx, chatKey, messageID, sessionID, text, card, requestID)
	if !errors.Is(err, errAgentBusy) {
		return fullText, false, err
	}
	if h.steer(ctx, sessionID, text) {
		return "", true, nil
	}
	fullText, err = h.streamChat(ctx, chatKey, messageID, sessionID, text, card, requestID)
	return fullText, false, err
}

// steer 把文本作为插话转交给会话中正在运行的任务（POST /sessions/{id}/steer）。
// 返回 false 表示当前没有运行中的任务（或请求失败），调用方应回退为普通消息。
// Card updates are coalesced asynchronously so Feishu latency cannot block SSE reads.
func (h *Handler) messageRequestID(messageID string) string {
	if messageID == "" {
		return "" // 系统生成的后续任务没有入站消息身份，须创建独立请求。
	}
	// 飞书重投会跨越桥接重启，进程内去重不足以阻止重复副作用。
	// 按应用与消息生成稳定身份，复用核心的持久化接受凭据。
	sum := sha256.Sum256([]byte(h.appID + "\x00" + messageID))
	return "feishu_" + hex.EncodeToString(sum[:])
}

// maybeDeliverBroadcast 在 tool_end SSE 事件中识别 send_message / send_file
// 工具：播报正文作为独立聊天消息投递，交付文件上传后以文件消息发送（卡片
// 流式更新不受影响）。
func (h *Handler) maybeDeliverBroadcast(ctx context.Context, chatKey, messageID, data string) {
	var ev struct {
		ToolCallID  string         `json:"tool_call_id"`
		ToolName    string         `json:"tool_name"`
		ToolResult  string         `json:"tool_result"`
		ToolDetails map[string]any `json:"tool_details"`
	}
	if json.Unmarshal([]byte(data), &ev) != nil || chatKey == "" || h.client == nil {
		return
	}
	switch ev.ToolName {
	case "send_message":
		message := strings.TrimSpace(ev.ToolResult)
		if message == "" {
			return
		}
		if h.outbox == nil { // Legacy/test handlers without a persistent outbox.
			if _, err := h.client.SendMarkdown(ctx, chatKey, message, messageID); err != nil {
				slog.Warn("send_message delivery failed", "error", err)
			}
			return
		}
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := h.enqueueBroadcast(saveCtx, chatKey, messageID, ev.ToolCallID, message)
		cancel()
		if err != nil {
			slog.Error("persist notification failed", "error", err)
			return
		}
		select {
		case h.outboxWake <- struct{}{}:
		default:
		}
	case "send_file":
		h.deliverSentFile(ctx, chatKey, ev.ToolDetails)
	}
}

// deliverSentFile 上传 send_file 交付的文件并以文件消息发送。Details 里的
// path 是工作区相对路径；解析到该会话的工作区下，越界或不存在时静默跳过
// （工具已向 LLM 报错，这里不重复打扰用户）。
func (h *Handler) deliverSentFile(ctx context.Context, chatKey string, details map[string]any) {
	rel := strings.TrimSpace(strValue(details["path"]))
	if rel == "" {
		return
	}
	workspace := h.workspaceFor(chatKey)
	resolved := rel
	if workspace != "" && !filepath.IsAbs(resolved) {
		resolved = filepath.Join(workspace, resolved)
	}
	if workspace != "" && !strings.HasPrefix(filepath.Clean(resolved), filepath.Clean(workspace)) {
		slog.Warn("send_file delivery skipped outside workspace", "path", rel)
		return
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() {
		slog.Warn("send_file delivery skipped", "path", resolved, "error", err)
		return
	}
	if info.Size() > 30<<20 {
		slog.Warn("send_file delivery skipped: too large", "path", resolved, "size", info.Size())
		return
	}
	fileKey, err := h.client.UploadFile(ctx, resolved, filepath.Base(resolved))
	if err != nil {
		slog.Warn("send_file upload failed", "path", resolved, "error", err)
		return
	}
	if _, err := h.client.SendFile(ctx, chatKey, fileKey); err != nil {
		slog.Warn("send_file message failed", "error", err)
		return
	}
	if caption := strings.TrimSpace(strValue(details["caption"])); caption != "" {
		_, _ = h.client.SendMarkdown(ctx, chatKey, caption, "")
	}
	slog.Info("delivered send_file to feishu", "path", resolved, "chatID", chatKey)
}

// strValue 是 handler 内的 any→string 便捷转换（str 已在别处使用同名函数）。
func strValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// notAdmittedError 标记核心没有受理任务的失败（请求没发出或被拒绝）：
// 没有任务开始运行，调用方可以安全地稍后重试。
type notAdmittedError struct{ err error }

func (e notAdmittedError) Error() string { return e.err.Error() }
func (e notAdmittedError) Unwrap() error { return e.err }

// chatKey/messageID 用于 send_message 工具的独立播报投递；可为空（不投递）。
func (h *Handler) streamChat(ctx context.Context, chatKey, messageID, sessionID, prompt string, card *StreamingCardHandle, requestIDs ...string) (string, error) {
	var requestID string
	if len(requestIDs) > 0 {
		requestID = requestIDs[0]
	}
	return h.streamChatOn(ctx, "feishu", chatKey, messageID, sessionID, prompt, card, requestID, nil)
}

// streamChatOn 与 streamChat 相同，但以指定渠道提交任务（如看门狗的 larkwatch），
// 使渠道对应的权限模式生效。
func (h *Handler) streamChatOn(ctx context.Context, channel, chatKey, messageID, sessionID, prompt string, card *StreamingCardHandle, requestID string, attachments []string) (string, error) {
	startTime := time.Now()
	values := map[string]any{
		"prompt":     prompt,
		"session_id": sessionID,
		"channel":    channel,
	}
	if requestID != "" {
		values["request_id"] = requestID
	}
	if len(attachments) > 0 {
		values["inputs"] = map[string][]string{"attachments": attachments}
	}
	body, _ := json.Marshal(values)

	url := fmt.Sprintf("%s/chat/stream", h.piAgentURL)
	slog.Debug("SSE request", "url", url, "sessionID", sessionID)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return "", notAdmittedError{fmt.Errorf("create request: %w", err)}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	setAgentAuth(req, h.piAgentAPIKey)

	client := h.httpClient
	if channel == relayChannel {
		private := *client
		private.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &private
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", notAdmittedError{fmt.Errorf("do request: %w", err)}
	}
	defer resp.Body.Close()

	slog.Debug("SSE response", "status", resp.StatusCode, "contentType", resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&failure)
		if resp.StatusCode == http.StatusConflict && failure.Code == "request_conflict" && channel == "feishu" && sessionID != "" && requestID != "" {
			// /new 后旧消息重投仍应回放原任务，不能拿新会话再执行。
			// 只去掉会话约束；原身份与内容仍由核心校验，最多查询一次。
			resp.Body.Close()
			return h.streamChatOn(ctx, channel, chatKey, messageID, "", prompt, card, requestID, nil)
		}
		if resp.StatusCode == http.StatusConflict && failure.Code == "image_inputs_unavailable" && len(attachments) > 0 {
			return "", ErrRelayImageInputsUnavailable
		}
		if resp.StatusCode == http.StatusConflict && failure.Code == "busy" {
			// 会话有任务在跑：交给上层转插话，而不是当错误抛给用户。
			return "", errAgentBusy
		}
		return "", notAdmittedError{fmt.Errorf("agent stream HTTP %d", resp.StatusCode)}
	}
	if strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]) != "text/event-stream" {
		return "", errors.New("agent response is not an event stream")
	}

	var buf strings.Builder
	var updates *cardUpdater
	if card != nil {
		updates = newCardUpdater(ctx, card, 500*time.Millisecond)
		defer updates.stop()
	}
	firstText := true

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var currentEvent string
	var runID string

	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "event:") {
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}

		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))

			switch currentEvent {
			case "accepted":
				var ev struct {
					SessionID string `json:"session_id"`
					RunID     string `json:"run_id"`
				}
				if json.Unmarshal([]byte(data), &ev) == nil {
					sessionID, runID = ev.SessionID, ev.RunID
				}
				notifyAccepted(ctx)
			case "text_delta":
				var ev struct {
					TextDelta string `json:"text_delta"`
				}
				if err := json.Unmarshal([]byte(data), &ev); err == nil && ev.TextDelta != "" {
					buf.WriteString(ev.TextDelta)
					if firstText {
						slog.Info("agent stream first text", "sessionID", sessionID, "elapsedMs", time.Since(startTime).Milliseconds())
						firstText = false
					}
					if updates != nil {
						updates.update(buf.String(), FooterMetrics{Status: "正在生成回复", ElapsedMs: time.Since(startTime).Milliseconds()})
					}
				}

			case "tool_start":
				var ev struct {
					ToolName string `json:"tool_name"`
				}
				if err := json.Unmarshal([]byte(data), &ev); err == nil && ev.ToolName != "" {
					slog.Debug("tool started", "tool", ev.ToolName)
					if updates != nil {
						updates.update(buf.String(), FooterMetrics{
							Status:    fmt.Sprintf("正在准备 %s", ev.ToolName),
							ElapsedMs: time.Since(startTime).Milliseconds(),
						})
					}
				}

			case "model_retry":
				var ev struct {
					Retry *ai.ModelRetry `json:"retry"`
				}
				if json.Unmarshal([]byte(data), &ev) == nil && ev.Retry != nil && updates != nil {
					reason := "模型服务暂时不可用"
					if ev.Retry.Reason == "rate_limit" {
						reason = "模型服务暂时限流"
					}
					if ev.Retry.Reason == "network" {
						reason = "模型连接暂时中断"
					}
					status := fmt.Sprintf("%s，正在自动重试（%d/%d，本次等待 %d 秒）；已完成的操作会保留", reason, ev.Retry.Attempt, ev.Retry.MaxAttempts, (ev.Retry.DelayMS+999)/1000)
					updates.update(buf.String(), FooterMetrics{Status: status, ElapsedMs: time.Since(startTime).Milliseconds()})
				}

			case "tool_update":
				var ev struct {
					ToolName string                   `json:"tool_name"`
					Partial  struct{ Content string } `json:"partial_result"`
				}
				if json.Unmarshal([]byte(data), &ev) == nil && updates != nil {
					status := fmt.Sprintf("正在执行 %s", ev.ToolName)
					if ev.ToolName == "bash" && strings.HasPrefix(ev.Partial.Content, "命令仍在执行") {
						status = ev.Partial.Content
					}
					updates.update(buf.String(), FooterMetrics{Status: status, ElapsedMs: time.Since(startTime).Milliseconds()})
				}
			case "tool_end":
				h.maybeDeliverBroadcast(ctx, chatKey, messageID, data)
				if updates != nil {
					updates.update(buf.String(), FooterMetrics{Status: "正在思考", ElapsedMs: time.Since(startTime).Milliseconds()})
				}
			case "confirmation":
				var ev toolApproval
				if json.Unmarshal([]byte(data), &ev) == nil {
					status := "等待工具审批，请在机器人私聊卡片中处理"
					if err := h.sendToolApproval(ctx, sessionID, runID, ev); err != nil {
						slog.Warn("cannot send approval card", "error", err)
						status = "审批卡片发送失败，操作不会自动批准；请重试或在同一主机的会话中处理"
					}
					if len(ev.ToolName) <= 128 && confirmationToolNamePattern.MatchString(ev.ToolName) {
						status += fmt.Sprintf(" · `%s`", ev.ToolName)
					}
					if updates != nil {
						updates.update(buf.String(), FooterMetrics{Status: status, ElapsedMs: time.Since(startTime).Milliseconds()})
					}
				}
			case "confirmed":
				var ev struct {
					ID       string `json:"confirmation_id"`
					Approved bool   `json:"approved"`
					Reason   string `json:"reason"`
				}
				if json.Unmarshal([]byte(data), &ev) == nil {
					h.finishToolApproval(ctx, ev.ID, ev.Approved, ev.Reason)
					if updates != nil {
						status := "已批准，继续处理"
						if !ev.Approved {
							status = "操作未获批准，继续处理回复"
						}
						updates.update(buf.String(), FooterMetrics{Status: status, ElapsedMs: time.Since(startTime).Milliseconds()})
					}
				}
			case "done":
				var ev struct {
					FinalMessage struct {
						Text string `json:"text"`
					} `json:"final_message"`
				}
				if err := json.Unmarshal([]byte(data), &ev); err != nil {
					return buf.String(), fmt.Errorf("invalid completion event: %w", err)
				}
				if strings.TrimSpace(buf.String()) == "" {
					buf.Reset()
					buf.WriteString(ev.FinalMessage.Text)
				}
				if strings.TrimSpace(buf.String()) == "" {
					return "", errors.New("agent completed without reply text")
				}
				slog.Info("agent stream done", "sessionID", sessionID, "textLen", buf.Len(), "elapsedMs", time.Since(startTime).Milliseconds())
				return buf.String(), nil

			case "error":
				return buf.String(), fmt.Errorf("agent error: %s", data)
			}
			currentEvent = ""
		}
	}

	if err := scanner.Err(); err != nil {
		return buf.String(), fmt.Errorf("read SSE: %w", err)
	}

	return buf.String(), fmt.Errorf("agent stream ended before completion: %w", io.ErrUnexpectedEOF)
}

var confirmationToolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// filePathRegex matches file paths in LLM replies.
var filePathRegex = regexp.MustCompile(`(?:^|[\s"'` + "`" + `])((?:/[\w\-./]+)|(?:\./[\w\-./]+))\.(png|jpg|jpeg|gif|webp|svg|bmp|pdf|txt|csv|json|zip|py|js|ts|md|go|rs)`)

// imageExtensions marks file types that should be sent as images.
var imageExtensions = map[string]bool{
	"png": true, "jpg": true, "jpeg": true, "gif": true,
	"webp": true, "svg": true, "bmp": true,
}

// sendDetectedFiles scans the reply text for file paths and sends them.
func (h *Handler) sendDetectedFiles(ctx context.Context, chatID, text, workspace string) {
	matches := filePathRegex.FindAllStringSubmatch(text, -1)
	seen := make(map[string]bool)

	for _, m := range matches {
		if len(m) < 3 {
			continue
		}
		filePath := m[1] + "." + m[2]
		if seen[filePath] {
			continue
		}
		seen[filePath] = true

		// If workspace is set, only match paths under workspace
		if workspace != "" && !strings.HasPrefix(filePath, workspace) {
			continue
		}

		// Check file exists
		info, err := os.Stat(filePath)
		if err != nil || info.IsDir() {
			continue
		}

		ext := strings.ToLower(m[2])
		fileName := filepath.Base(filePath)

		if imageExtensions[ext] {
			imageKey, err := h.client.UploadImage(ctx, filePath)
			if err != nil {
				slog.Warn("upload image failed", "path", filePath, "error", err)
				continue
			}
			_, _ = h.client.SendImage(ctx, chatID, imageKey)
		} else {
			fileKey, err := h.client.UploadFile(ctx, filePath, fileName)
			if err != nil {
				slog.Warn("upload file failed", "path", filePath, "error", err)
				continue
			}
			_, _ = h.client.SendFile(ctx, chatID, fileKey)
		}

		slog.Info("sent file to feishu", "path", filePath, "chatID", chatID)
	}
}

// SetGateway sets the gateway reference (called after gateway creation in bridge startup).
func (h *Handler) SetGateway(gw *Gateway) {
	h.gateway = gw
}

// storeSender stores the sender OpenID for a specific chat (for tool callbacks).
// Keyed by chatKey to avoid multi-chat race conditions.
func (h *Handler) storeSender(chatKey string, senderOpenID string) {
	h.senderMu.Lock()
	defer h.senderMu.Unlock()
	h.senders[chatKey] = senderOpenID
}

// getSender retrieves the sender OpenID for a specific chat.
func (h *Handler) getSender(_ context.Context, chatKey string) string {
	h.senderMu.Lock()
	defer h.senderMu.Unlock()
	return h.senders[chatKey]
}

// getAnySender returns any known sender (best-effort fallback for tool callbacks
// where we can't determine the chat context).
func (h *Handler) getAnySender() string {
	h.senderMu.Lock()
	defer h.senderMu.Unlock()
	for _, id := range h.senders {
		if id != "" {
			return id
		}
	}
	return ""
}

func (h *Handler) getRoute(chatKey string) *ChatRoute {
	h.routesMu.Lock()
	defer h.routesMu.Unlock()
	if route := h.routes[chatKey]; route != nil {
		copy := *route
		return &copy
	}
	return nil
}

func (h *Handler) setRoute(chatKey string, route *ChatRoute) {
	h.routesMu.Lock()
	defer h.routesMu.Unlock()
	h.routes[chatKey] = route
	h.saveRoutes()
}

// workspaceFor returns the project root for a chat, falling back to the default workspace.
func (h *Handler) workspaceFor(chatKey string) string {
	if r := h.getRoute(chatKey); r != nil && r.ProjectRoot != "" {
		return r.ProjectRoot
	}
	return h.workspace
}

func (h *Handler) clearWorktreeRoute(chatKey string, route *ChatRoute) {
	if route.SourceProjectRoot != "" {
		route.ProjectRoot = route.SourceProjectRoot
	}
	route.SessionID = ""
	route.SourceRepoRoot = ""
	route.WorktreeRoot = ""
	route.WorktreeBranch = ""
	route.TaskPath = ""
	h.setRoute(chatKey, route)
}

func (h *Handler) createSession(ctx context.Context, cwd string) (string, error) {
	url := fmt.Sprintf("%s/sessions", h.piAgentURL)
	body, _ := json.Marshal(map[string]string{"cwd": cwd, "channel": "feishu"})
	req, _ := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	setAgentAuth(req, h.piAgentAPIKey)

	resp, err := h.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode session response: %w", err)
	}
	if result.ID == "" {
		return "", fmt.Errorf("empty session ID")
	}
	return result.ID, nil
}

func (h *Handler) prepareProjectRoute(ctx context.Context, projectPath, groupName, task string) (*ChatRoute, string, error) {
	absProject, err := filepath.Abs(projectPath)
	if err != nil {
		return nil, "", fmt.Errorf("resolve project path: %w", err)
	}
	info, err := os.Stat(absProject)
	if err != nil {
		return nil, "", fmt.Errorf("路径不存在: %w", err)
	}
	if !info.IsDir() {
		return nil, "", fmt.Errorf("路径不是目录: %s", absProject)
	}

	route := &ChatRoute{
		ProjectRoot:       absProject,
		SourceProjectRoot: absProject,
		ChatName:          groupName,
	}
	wt, err := worktree.NewManager().Create(ctx, worktree.CreateOptions{
		ProjectPath: absProject,
		Name:        groupName,
		Task:        task,
	})
	if err != nil {
		if errors.Is(err, worktree.ErrNotGitRepository) {
			return route, "⚠️ 未检测到 Git 仓库，已绑定原目录（未创建 worktree）", nil
		}
		return nil, "", err
	}

	route.ProjectRoot = wt.ProjectPath
	route.SourceProjectRoot = wt.SourceProjectPath
	route.SourceRepoRoot = wt.SourceRoot
	route.WorktreeRoot = wt.WorktreeRoot
	route.WorktreeBranch = wt.Branch
	route.TaskPath = wt.TaskPath

	return route, "✅ 已创建隔离 worktree", nil
}

func formatProjectWorkspace(route *ChatRoute, note string) string {
	if route == nil {
		return ""
	}
	var sb strings.Builder
	if note != "" {
		sb.WriteString(note)
		sb.WriteString("\n")
	}
	if route.SourceProjectRoot != "" && route.SourceProjectRoot != route.ProjectRoot {
		fmt.Fprintf(&sb, "📁 源项目: `%s`\n", route.SourceProjectRoot)
	}
	fmt.Fprintf(&sb, "📁 工作区: `%s`", route.ProjectRoot)
	if route.WorktreeBranch != "" {
		fmt.Fprintf(&sb, "\n🌱 分支: `%s`", route.WorktreeBranch)
	}
	if route.TaskPath != "" {
		fmt.Fprintf(&sb, "\n📝 任务文件: `%s`", route.TaskPath)
	}
	return sb.String()
}

func commitMessageFromCardAction(action *callback.CallBackAction) string {
	if action == nil {
		return ""
	}
	if msg := stringValue(action.FormValue[worktreeCardCommitMessage]); msg != "" {
		return msg
	}
	if msg := strings.TrimSpace(action.InputValue); msg != "" {
		return msg
	}
	return stringValue(action.Value[worktreeCardCommitMessage])
}

func stringValue(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case fmt.Stringer:
		return strings.TrimSpace(v.String())
	default:
		if value == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(value))
	}
}

func toastTypeForReply(reply string) string {
	reply = strings.TrimSpace(reply)
	switch {
	case strings.HasPrefix(reply, "❌"):
		return "error"
	case strings.HasPrefix(reply, "⚠️"):
		return "warning"
	default:
		return "success"
	}
}

func cardToast(toastType, content string) *callback.CardActionTriggerResponse {
	return &callback.CardActionTriggerResponse{
		Toast: &callback.Toast{
			Type:    toastType,
			Content: content,
		},
	}
}

// forwardCommand sends an unrecognized slash command to easyagent for execution.
// This enables all 14 built-in commands (model, goal, tools, etc.) without
// the bridge needing to know about each one.
func (h *Handler) forwardCommand(ctx context.Context, chatKey, text string) string {
	route := h.getRoute(chatKey)
	if route == nil || route.SessionID == "" {
		return "⚠️ 当前没有活跃会话，请先发送一条消息"
	}

	body, _ := json.Marshal(map[string]string{"command": text})
	url := fmt.Sprintf("%s/sessions/%s/command", h.piAgentURL, route.SessionID)

	req, _ := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	setAgentAuth(req, h.piAgentAPIKey)

	resp, err := h.httpClient.Do(req)
	if err != nil {
		return fmt.Sprintf("❌ 命令执行失败: %v", err)
	}
	defer resp.Body.Close()

	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		var errResp struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &errResp) == nil && errResp.Error != "" {
			return fmt.Sprintf("❌ %s", errResp.Error)
		}
		return fmt.Sprintf("❌ 命令执行失败 (HTTP %d)", resp.StatusCode)
	}

	var result struct {
		Output      string `json:"output"`
		ShouldQuery bool   `json:"should_query"`
		QueryPrompt string `json:"query_prompt"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return fmt.Sprintf("❌ 响应解析失败: %v", err)
	}

	// If the command wants to trigger an agent query (e.g. /goal), forward it
	if result.ShouldQuery && result.QueryPrompt != "" {
		go h.handleAgentMessage(context.Background(), chatKey, "", result.QueryPrompt)
		if result.Output != "" {
			return result.Output
		}
		return ""
	}

	return result.Output
}

// SetOwnerAccess must be configured before handling inbound events.
func (h *Handler) SetOwnerAccess(access *OwnerAccess) { h.access = access }

// errorDetail 把核心返回的错误压成单行摘要（截断到 200 字符），让飞书侧
// 的失败卡片能透出真实原因（如 unknown model / 上游超时），而不是只有
// 一句「处理出错」。
func errorDetail(err error) string {
	msg := strings.Join(strings.Fields(err.Error()), " ")
	if runes := []rune(msg); len(runes) > 200 {
		msg = string(runes[:200]) + "…"
	}
	if msg == "" {
		return "未知错误"
	}
	return msg
}
