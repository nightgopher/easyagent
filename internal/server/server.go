package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/nightgopher/easyagent/internal/app"
	"github.com/nightgopher/easyagent/internal/companions"
	"github.com/nightgopher/easyagent/internal/relay"
	"github.com/nightgopher/easyagent/internal/scheduler"
	"github.com/nightgopher/easyagent/internal/web"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/runtime"
	"github.com/nightgopher/easyagent/sdk/slashcmd"
)

// Version is the server build version. Set by main.go via SetVersion().
var Version = "dev"

// SetVersion updates the server's build version (called from main).
func (s *Server) SetVersion(v string) {
	Version = v
}

// Server provides HTTP REST + SSE endpoints for the agent.
// It routes requests to AgentSessions via the App's SessionRegistry.
type Server struct {
	policyMu          sync.Mutex
	remoteMu          sync.Mutex
	remoteHost        *relay.Host
	activity          activityGate
	runs              *runRegistry
	workspaceSnapshot func(string) (map[string]fileState, []string) // nil uses the default scanner
	marketJobs        *marketJobRegistry
	queueMu           sync.Mutex
	scheduleMu        sync.Mutex // serializes schedule firings
	queues            map[string]*messageQueue
	ctx               context.Context
	cancel            context.CancelFunc
	app               *app.App
	slashCmds         *slashcmd.Registry
	externalTools     []agent.ExternalToolDef
	toolMu            sync.Mutex
	apiKey            string // if non-empty, requires Bearer token auth on all endpoints
	terminalEnabled   bool
	terminalSlots     chan struct{}
	baseURL           string                                          // 本机自呼地址（ListenAndServe 时归一化），进程内飞书桥接回调核心 API 用
	localBridge       feishuBridge                                    // 非 systemd 托管主机上随 serve 运行的进程内飞书桥接
	localBridgeRunner func(ctx context.Context, baseURL string) error // 测试注入；nil 用真实实现
	companionProber   *companions.Prober                              // 测试注入；nil 用默认本机探测

	authFails      authLimiter // 错误令牌按来源 IP 限流
	allowNoAuth    bool        // EA_ALLOW_NO_AUTH=1：未配 key 时完全开放（调试用）
	allowedOrigins []string    // EA_ALLOWED_ORIGINS：显式 CORS 白名单；空 = 不返回 CORS 头
}

// SetAPIKey enables Bearer token authentication on all REST endpoints.
// If set, all requests must include "Authorization: Bearer <apiKey>" header.
// The /health endpoint is always accessible without auth (for health checks).
func (s *Server) SetAPIKey(key string) {
	s.apiKey = key
}

// authMiddleware validates access on all REST endpoints.
// 详见 auth.go 顶部的访问控制模型说明。/health 始终开放。
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip auth for health check endpoint (always open for monitoring)
		if r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}

		if !s.authorized(r) {
			if s.apiKey != "" {
				status := s.denyStatus(w, r)
				msg := "unauthorized: set Authorization: Bearer <EA_API_KEY>"
				if status == http.StatusTooManyRequests {
					msg = "too many failed authentication attempts; retry later"
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(ErrorResponse{Error: msg})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(ErrorResponse{
				Error: "unauthorized: non-loopback access requires EA_API_KEY " +
					"(or EA_ALLOW_NO_AUTH=1 for open access)",
			})
			return
		}

		next.ServeHTTP(w, r)
	})
}

// ChatRequest is the request body for chat endpoints.
type ChatRequest struct {
	Channel   string       `json:"channel,omitempty"`
	Inputs    promptInputs `json:"inputs,omitempty"`
	Prompt    string       `json:"prompt"`
	SessionID string       `json:"session_id,omitempty"`
	RequestID string       `json:"request_id,omitempty"`
}

// ChatResponse is the response for non-streaming chat.
type ChatResponse struct {
	Text      string        `json:"text"`
	ToolCalls []ai.ToolCall `json:"tool_calls,omitempty"`
	SessionID string        `json:"session_id,omitempty"`
}

// SessionResponse is the response for session metadata.
type SessionResponse struct {
	ID           string `json:"id"`
	CreatedAt    int64  `json:"created_at"`
	MessageCount int    `json:"message_count"`
}

// ErrorResponse is the standard error response.
type ErrorResponse struct {
	Error string `json:"error"`
}

// New creates a new Server backed by the given App and slash command registry.
// It also wires the LoopManager's trigger resolver so /loop can inject prompts.
func New(application *app.App, slashCmds *slashcmd.Registry) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	srv := &Server{app: application, slashCmds: slashCmds, ctx: ctx, cancel: cancel, runs: newRunRegistry(),
		terminalEnabled: os.Getenv("EA_ENABLE_TERMINAL") == "1", terminalSlots: make(chan struct{}, 8),
		allowedOrigins: envAllowedOrigins(), allowNoAuth: envAllowNoAuth()}
	// Install jobs must live for the whole server lifetime; Handler() is
	// rebuilt per request in tests, so create the registry exactly once here.
	if application.SkillMarket() != nil {
		srv.marketJobs = newMarketJobRegistry(srv.ctx, application)
	}
	srv.restoreRunReceipts()
	application.SetWorkReader(func(ctx context.Context, query, view string, offset int) (any, error) {
		return srv.readWorkItems(ctx, query, view, "", 20, offset)
	})
	// The steward's host_session_create and host_session_send tools operate
	// through the server so prompts ride the session queue.
	application.SetStewardDispatch(srv.dispatchStewardSession)
	application.SetStewardSend(srv.sendStewardSession)

	// Wire loop trigger: when a /loop fires, inject the prompt into the target session
	if application.LoopManager() != nil {
		application.LoopManager().SetTriggerResolver(func(sessionID string) scheduler.TriggerFunc {
			return func(ctx context.Context, prompt string) error {
				return srv.injectLoopPrompt(ctx, sessionID, prompt)
			}
		})
	}

	return srv
}

// injectLoopPrompt injects a prompt into a session as a background agent turn.
// Used by the /loop scheduler to fire recurring prompts.
func (s *Server) injectLoopPrompt(ctx context.Context, sessionID, prompt string) error {
	run, _, err := s.startRun(sessionID, prompt, "")
	if err != nil {
		return err
	}
	_, err = s.waitRun(ctx, run)
	return err
}

// Handler returns the HTTP handler with all routes and middleware.
func (s *Server) Handler() http.Handler {
	// REST API routes with middleware
	restMux := http.NewServeMux()
	restMux.HandleFunc("GET /health", s.health)
	restMux.HandleFunc("GET /remote-access", s.manageRemoteAccess)
	restMux.HandleFunc("POST /remote-access", s.manageRemoteAccess)
	restMux.HandleFunc("POST /remote-access/pair", s.manageRemoteAccess)
	restMux.HandleFunc("DELETE /remote-access/pair", s.manageRemoteAccess)
	restMux.HandleFunc("DELETE /remote-access/devices/{id}", s.manageRemoteAccess)
	restMux.HandleFunc("/admin/deploy", s.deploymentControl)
	restMux.HandleFunc("POST /chat", s.chat)
	restMux.HandleFunc("POST /chat/stream", s.chatStream)
	restMux.HandleFunc("GET /sessions", s.listSessions)
	restMux.HandleFunc("GET /sessions/search", s.searchSessions)
	restMux.HandleFunc("GET /sessions/export", s.exportSessionsZip)
	restMux.HandleFunc("GET /sessions/{id}/export", s.exportSession)
	restMux.HandleFunc("GET /sessions/{id}/history", s.searchSessionHistory)
	restMux.HandleFunc("POST /sessions", s.createSession)
	restMux.HandleFunc("POST /sessions/{id}/fork", s.forkSession)
	restMux.HandleFunc("GET /sessions/{id}/attachments/{attID}/raw", s.getAttachmentRaw)
	restMux.HandleFunc("GET /usage/summary", s.usageSummary)
	restMux.HandleFunc("GET /computer/settings", s.getComputerSettings)
	restMux.HandleFunc("GET /settings/tool-discovery", s.getToolDiscovery)
	restMux.HandleFunc("POST /settings/tool-discovery", s.setToolDiscovery)
	restMux.HandleFunc("GET /settings/builtin-tools", s.getBuiltinTools)
	restMux.HandleFunc("POST /settings/builtin-tools", s.setBuiltinTools)
	restMux.HandleFunc("GET /settings/hooks", s.getHookSettings)
	restMux.HandleFunc("PUT /settings/hooks", s.setHookSettings)
	restMux.HandleFunc("POST /computer/settings", s.updateComputerSettings)
	restMux.HandleFunc("POST /computer/permissions", s.requestComputerPermissions)
	restMux.HandleFunc("GET /sessions/{id}/messages", s.getSessionMessages)
	restMux.HandleFunc("GET /sessions/{id}/info", s.getSessionInfo)
	restMux.HandleFunc("GET /sessions/{id}/background-tasks", s.listBackgroundTasks)
	restMux.HandleFunc("GET /sessions/{id}/background-tasks/{task}", s.getBackgroundTask)
	restMux.HandleFunc("POST /sessions/{id}/background-tasks/{task}/stop", s.stopBackgroundTask)
	restMux.HandleFunc("POST /sessions/{id}/permissions", s.setSessionPermissions)
	restMux.HandleFunc("GET /settings/permissions", s.getPermissionSettings)
	restMux.HandleFunc("POST /settings/permissions", s.setPermissionSettings)
	restMux.HandleFunc("GET /settings/steward", s.stewardSettings)
	restMux.HandleFunc("PUT /settings/steward", s.stewardSettings)
	restMux.HandleFunc("GET /settings/provider", s.getProviderSettings)
	restMux.HandleFunc("PUT /settings/provider", s.updateProviderSettings)
	restMux.HandleFunc("POST /settings/provider/models", s.previewGatewayModels)
	restMux.HandleFunc("GET /settings/model-services", s.modelServicesSettings)
	restMux.HandleFunc("PUT /settings/model-services", s.modelServicesSettings)
	restMux.HandleFunc("GET /sessions/{id}/review", s.delegationReview)
	restMux.HandleFunc("GET /sessions/{id}/task-status", s.taskStatus)
	restMux.HandleFunc("GET /sessions/{id}/run", s.getRun)
	restMux.HandleFunc("POST /sessions/{id}/run/cancel", s.cancelRunHTTP)
	restMux.HandleFunc("POST /sessions/{id}/run/continue", s.continueRunHTTP)
	restMux.HandleFunc("POST /sessions/{id}/run/confirm", s.confirmRunHTTP)
	restMux.HandleFunc("POST /sessions/{id}/steer", s.steerHTTP)
	restMux.HandleFunc("DELETE /sessions/{id}", s.deleteSession)
	restMux.HandleFunc("PATCH /sessions/{id}", s.patchSession)
	restMux.HandleFunc("GET /sessions/{id}/queue", s.messageQueueHTTP)
	restMux.HandleFunc("POST /sessions/{id}/queue", s.messageQueueHTTP)
	restMux.HandleFunc("POST /sessions/{id}/attachments", s.uploadAttachment)
	restMux.HandleFunc("POST /sessions/{id}/model", s.switchModel)
	restMux.HandleFunc("POST /sessions/{id}/thinking", s.setThinking)
	restMux.HandleFunc("GET /inbox", s.listCaptures)
	restMux.HandleFunc("POST /inbox", s.saveCapture)
	restMux.HandleFunc("POST /sessions/{id}/artifacts", s.saveArtifact)
	restMux.HandleFunc("GET /models", s.listModels)
	restMux.HandleFunc("PUT /models/default", s.setDefaultModel)
	restMux.HandleFunc("GET /tools", s.listTools)
	restMux.HandleFunc("GET /commands", s.listCommands)
	restMux.HandleFunc("GET /applications", s.listApplications)
	restMux.HandleFunc("GET /work", s.workItems)
	restMux.HandleFunc("POST /work", s.workItems)
	restMux.HandleFunc("GET /work/{work}", s.workItems)
	restMux.HandleFunc("PUT /work/{work}", s.workItems)
	restMux.HandleFunc("GET /schedules", s.schedules)
	restMux.HandleFunc("POST /schedules", s.schedules)
	restMux.HandleFunc("GET /schedules/{schedule}", s.schedules)
	restMux.HandleFunc("PUT /schedules/{schedule}", s.schedules)
	restMux.HandleFunc("DELETE /schedules/{schedule}", s.schedules)
	restMux.HandleFunc("POST /schedules/{schedule}/run", s.runScheduleNow)
	restMux.HandleFunc("GET /knowledge/embeddings", s.knowledgeEmbeddingSettings)
	restMux.HandleFunc("PUT /knowledge/embeddings", s.knowledgeEmbeddingSettings)
	restMux.HandleFunc("POST /knowledge/embeddings/test", s.knowledgeEmbeddingTest)
	restMux.HandleFunc("GET /knowledge/sources", s.knowledgeSources)
	restMux.HandleFunc("POST /knowledge/sources", s.knowledgeSources)
	restMux.HandleFunc("GET /knowledge/sources/{source}", s.knowledgeSources)
	restMux.HandleFunc("PUT /knowledge/sources/{source}", s.knowledgeSources)
	restMux.HandleFunc("DELETE /knowledge/sources/{source}", s.knowledgeSources)
	restMux.HandleFunc("GET /knowledge/sources/{source}/search", s.knowledgeSearch)
	restMux.HandleFunc("GET /knowledge/sources/{source}/document", s.knowledgeRead)
	restMux.HandleFunc("POST /knowledge/sources/{source}/reindex", s.knowledgeReindex)
	restMux.HandleFunc("GET /agents/{agent}/knowledge", s.knowledgeSearch)
	restMux.HandleFunc("GET /agents/{agent}/knowledge/{source}/document", s.knowledgeRead)
	restMux.HandleFunc("GET /agents/{agent}/memories", s.agentMemory)
	restMux.HandleFunc("POST /agents/{agent}/memories", s.agentMemory)
	restMux.HandleFunc("GET /agents/{agent}/memories/{memory}", s.agentMemory)
	restMux.HandleFunc("PUT /agents/{agent}/memories/{memory}", s.agentMemory)
	restMux.HandleFunc("DELETE /agents/{agent}/memories/{memory}", s.agentMemory)
	restMux.HandleFunc("POST /agents/{agent}/memories/{memory}/publish", s.publishAgentMemory)
	restMux.HandleFunc("GET /companions", s.companionsStatus)
	restMux.HandleFunc("GET /external-agents", s.listExternalAgents)
	restMux.HandleFunc("PUT /external-agents/{id}", s.updateExternalAgent)
	restMux.HandleFunc("POST /external-agents/{id}/check", s.checkExternalAgent)
	restMux.HandleFunc("POST /external-agents/{id}/run", s.runExternalAgent)
	restMux.HandleFunc("GET /agents", s.businessAgents)
	restMux.HandleFunc("POST /agents", s.businessAgents)
	restMux.HandleFunc("POST /agents/steward", s.ensureSteward)
	restMux.HandleFunc("POST /agents/steward/session", s.stewardSession)
	restMux.HandleFunc("GET /agents/{agent}", s.businessAgents)
	restMux.HandleFunc("PUT /agents/{agent}", s.businessAgents)
	restMux.HandleFunc("GET /teams", s.businessTeams)
	restMux.HandleFunc("POST /teams", s.businessTeams)
	restMux.HandleFunc("GET /teams/{team}", s.businessTeams)
	restMux.HandleFunc("PUT /teams/{team}", s.businessTeams)
	restMux.HandleFunc("POST /sessions/{id}/compact", s.compactSession)
	restMux.HandleFunc("POST /sessions/{id}/clear-context", s.clearSessionContext)
	restMux.HandleFunc("GET /sessions/{id}/context", s.getContextSnapshot)
	restMux.HandleFunc("POST /sessions/{id}/command", s.executeCommand)
	restMux.HandleFunc("GET /sessions/{id}/loop", s.getSessionLoop)
	restMux.HandleFunc("DELETE /sessions/{id}/loop", s.deleteSessionLoop)
	restMux.HandleFunc("POST /tools/register", s.registerTool)
	restMux.HandleFunc("GET /sessions/{id}/diff", s.getSessionDiff)
	restMux.HandleFunc("GET /sessions/{id}/runs/{run}/files", s.getRunFiles)
	restMux.HandleFunc("POST /sessions/{id}/runs/{run}/undo", s.undoRunFile)
	restMux.HandleFunc("GET /workspace/download", s.downloadWorkspaceFile)
	restMux.HandleFunc("GET /workspace/file-data", s.workspaceFileData)
	restMux.HandleFunc("GET /sessions/{id}/run-files", s.listRunFiles)
	restMux.HandleFunc("GET /sessions/{id}/capabilities", s.getCapabilities)
	restMux.HandleFunc("POST /sessions/{id}/skills/refresh", s.refreshSessionSkills)
	restMux.HandleFunc("GET /skills/local", s.listLocalSkills)
	restMux.HandleFunc("PUT /skills/local", s.setLocalSkillEnabled)
	restMux.HandleFunc("GET /sessions/{id}/file", s.getSessionFile)
	restMux.HandleFunc("PUT /sessions/{id}/file", s.writeFile)
	restMux.HandleFunc("GET /workspace/list-dir", s.listDir)
	restMux.HandleFunc("GET /workspace/search-files", s.searchFiles)
	restMux.HandleFunc("GET /workspace/read-file", s.workspaceReadFile)
	restMux.HandleFunc("GET /workspace/read-file-base64", s.workspaceReadFileBase64)
	restMux.HandleFunc("PUT /workspace/write-file", s.workspaceWriteFile)

	// Knowledge base browser endpoints
	s.registerKBRoutes(restMux)

	s.registerFeishuSettings(restMux)
	restMux.HandleFunc("POST /feishu/relay", s.feishuRelay)
	restMux.HandleFunc("POST /feishu/relay/images", s.feishuRelay)
	restMux.HandleFunc("GET /feishu/relay/capabilities", s.feishuRelayCapabilities)
	restMux.HandleFunc("POST /triage", s.handleTriage)
	s.registerMCPRoutes(restMux)

	// Skill marketplace endpoints (no-op when disabled)
	s.registerSkillMarketRoutes(restMux)

	// Expert market endpoints (no-op when disabled)
	s.registerExpertMarketRoutes(restMux)

	// User profile endpoints
	s.registerProfileRoutes(restMux)

	// Personal command center endpoints (spaces/goals/results/inbox)
	s.registerCommandRoutes(restMux)
	s.registerDynamicWorkflowRoutes(restMux)

	// ASR (speech-to-text) endpoint
	NewASRHandler(func() config.ModelServices { return s.app.Config().ModelServices }).Register(restMux)

	// OpenAI 兼容接口（如 xiaozhi-server 语音后端）
	s.registerOpenAIRoutes(restMux)

	var restHandler = s.privateSessionsMiddleware(s.admissionMiddleware(restMux))
	restHandler = s.authMiddleware(restHandler)
	restHandler = corsMiddleware(s)(restHandler)
	restHandler = recoveryMiddleware(restHandler)
	restHandler = loggingMiddleware(restHandler)

	// WebSocket route — bypasses all middleware to avoid Hijack issues;
	// 鉴权在 handleWebSocket 升级前自行校验
	wsHandler := corsMiddleware(s)(http.HandlerFunc(s.handleWebSocket))

	// Top-level mux: combines REST API + Web UI + WebSocket
	topMux := http.NewServeMux()
	topMux.Handle("GET /ws", wsHandler)
	topMux.Handle("GET /terminal", http.HandlerFunc(s.handleTerminal))

	// Register REST API routes (these take precedence over "/" catch-all)
	topMux.Handle("/health", restHandler)
	topMux.Handle("/remote-access", restHandler)
	topMux.Handle("/remote-access/", restHandler)
	topMux.Handle("/admin/deploy", restHandler)
	topMux.Handle("/dynamic-workflows", restHandler)
	topMux.Handle("/dynamic-workflows/", restHandler)
	topMux.Handle("/chat", restHandler)
	topMux.Handle("/chat/", restHandler)
	topMux.Handle("/sessions", restHandler)
	topMux.Handle("/sessions/", restHandler)
	topMux.Handle("/computer/", restHandler)
	topMux.Handle("/usage/", restHandler)
	topMux.Handle("/models", restHandler)
	topMux.Handle("/models/", restHandler)
	topMux.Handle("/tools", restHandler)
	topMux.Handle("/tools/", restHandler)
	topMux.Handle("/commands", restHandler)
	topMux.Handle("/command", restHandler)
	topMux.Handle("/command/", restHandler)
	topMux.Handle("/mcp", restHandler)
	topMux.Handle("/mcp/", restHandler)
	topMux.Handle("/applications", restHandler)
	topMux.Handle("/work", restHandler)
	topMux.Handle("/work/", restHandler)
	topMux.Handle("/schedules", restHandler)
	topMux.Handle("/schedules/", restHandler)
	topMux.Handle("/agents", restHandler)
	topMux.Handle("/agents/", restHandler)
	topMux.Handle("/companions", restHandler)
	topMux.Handle("/external-agents", restHandler)
	topMux.Handle("/external-agents/", restHandler)
	topMux.Handle("/teams", restHandler)
	topMux.Handle("/teams/", restHandler)
	topMux.Handle("/knowledge/", restHandler)
	topMux.Handle("/workspace/", restHandler)
	topMux.Handle("/kb/", restHandler)
	topMux.Handle("/skills/local", restHandler)
	topMux.Handle("/skills/market", restHandler)
	topMux.Handle("/skills/market/", restHandler)
	topMux.Handle("/experts", restHandler)
	topMux.Handle("/experts/", restHandler)
	topMux.Handle("/inbox", restHandler)
	topMux.Handle("/profile", restHandler)
	topMux.Handle("/settings/", restHandler)
	topMux.Handle("/feishu/relay", restHandler)
	topMux.Handle("/feishu/relay/images", restHandler)
	topMux.Handle("/feishu/relay/capabilities", restHandler)
	topMux.Handle("/triage", restHandler)
	topMux.Handle("/asr/", restHandler)
	topMux.Handle("/v1/", restHandler)

	// Register web UI routes (serves embedded static files at /)
	web.RegisterRoutes(topMux)

	return topMux
}

// ListenAndServe starts the HTTP server on the given address. also holds
// additional best-effort listeners: retried while unavailable, never blocking
// addr, and served with each client's real source address.
func (s *Server) ListenAndServe(addr string, also ...string) error {
	s.baseURL = normalizeLocalBaseURL(addr)
	slog.Info("starting easyagent server", "listen", addr)
	exposed := !loopbackListen(addr)
	for _, extra := range also {
		slog.Info("additional listener requested", "listen", extra)
		exposed = exposed || !loopbackListen(extra)
	}
	if exposed {
		slog.Warn("listening on a non-loopback address over plain HTTP; tokens and conversations are sent unencrypted. Put an HTTPS reverse proxy in front, see docs/SECURITY_MODEL.md", "listen", addr, "also", also)
	}
	return s.serveUntilSignal(addr, also)
}

// loopbackListen 判断监听地址是否只接受本机连接；通配地址与主机名一律视为对外。
func loopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// normalizeLocalBaseURL 把监听地址转成进程内桥接可自呼的 loopback URL。
// 通配地址（0.0.0.0/::/空 host）按 127.0.0.1 处理。
func normalizeLocalBaseURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// ─── GET /health ──────────────────────────────────────────────────────────────

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":  "ok",
		"version": Version,
	})
}

// ─── session resolution ──────────────────────────────────────────────────────

// resolveSession gets an existing session or creates a new one.
func (s *Server) resolveSession(ctx context.Context, sessionID string) (*runtime.AgentSession, error) {
	return s.app.LoadOrCreateSession(ctx, sessionID)
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(ErrorResponse{Error: msg})
}

func writeSSE(w http.ResponseWriter, eventType, data string) {
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, data)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func joinTexts(texts []string) string {
	result := ""
	for i, t := range texts {
		if i > 0 {
			result += "\n"
		}
		result += t
	}
	return result
}

// ─── middleware ───────────────────────────────────────────────────────────────

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(wrapped, r)
		slog.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", wrapped.statusCode,
			"duration", time.Since(start).Round(time.Millisecond),
		)
	})
}

func recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				slog.Error("handler panic", "error", err, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, fmt.Sprintf("internal error: %v", err))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func corsMiddleware(s *Server) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			// 默认不返回 CORS 头（同源 UI 与原生客户端不受影响）；
			// 仅白名单内的 Origin 显式放行，不再使用 *。
			if origin != "" && s != nil {
				for _, allowed := range s.allowedOrigins {
					if allowed == origin {
						w.Header().Set("Access-Control-Allow-Origin", origin)
						w.Header().Set("Vary", "Origin")
						w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
						w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
						break
					}
				}
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

// Flush preserves SSE delivery through logging middleware. Without this method,
// short progress events stay in net/http's buffer until the whole turn finishes.
func (rw *responseWriter) Flush() {
	_ = http.NewResponseController(rw.ResponseWriter).Flush()
}

// Unwrap lets ResponseController reach the underlying writer's capabilities.
func (rw *responseWriter) Unwrap() http.ResponseWriter { return rw.ResponseWriter }

// Hijack implements the http.Hijacker interface so WebSocket upgrades work
// through the logging middleware wrapper.
func (rw *responseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return rw.ResponseWriter.(http.Hijacker).Hijack()
}
