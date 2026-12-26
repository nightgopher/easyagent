package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/gorilla/websocket"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type liveResult struct {
	epoch   uint64
	apply   func()
	discard func()
}

type liveState struct {
	Research                                                               researchState
	WorkflowNext                                                           time.Time
	WorkflowSelected                                                       string
	ShowWorkflowSessions                                                   bool
	Handoff                                                                nativeHandoffState
	PendingHandoff                                                         *pendingHandoff
	EasyCode                                                               nativeEasyCodeState
	Codex                                                                  nativeCodexState
	MCPStatus                                                              nativeMCPStatus
	Work                                                                   nativeWorkState
	SessionSearch                                                          nativeSessionSearch
	Market                                                                 nativeMarketState
	CollapsedProjects                                                      map[string]bool
	HiddenProjects                                                         map[string]bool
	ShowHiddenProjects                                                     bool
	HiddenProjectsInvalid                                                  bool
	CollapsedBuckets                                                       map[string]bool
	SavedModelForm                                                         modelForm
	SavedMCPForm                                                           mcpForm
	ModelIndex                                                             int
	RecentModels                                                           []string
	ModelJump                                                              bool
	CommandIndex                                                           int
	CommandJump                                                            bool
	RenameOwner                                                            *session
	EditQueueOwner                                                         *session
	EditQueueID, QueueDraft                                                string
	Dir                                                                    string
	Config                                                                 clientConfig
	Secrets                                                                secretStore
	Core                                                                   *localBackend
	Client                                                                 *backendClient
	ctx                                                                    context.Context
	hostCtx                                                                context.Context
	Store                                                                  *nativeStore
	cancel                                                                 context.CancelFunc
	streamCancel                                                           context.CancelFunc
	epoch                                                                  uint64
	results                                                                chan liveResult
	Connected, Connecting                                                  bool
	CredentialRepair                                                       bool
	Notice, Error                                                          string
	Models                                                                 []string
	ResourceErrors                                                         map[string]string
	Data                                                                   map[string]any
	Loading                                                                map[string]bool
	Versions                                                               map[string]uint64
	DraftInputs                                                            map[string]draftInputState
	LastDraftInputs                                                        string
	Drafts                                                                 map[string]string
	LastFileState                                                          string
	LastDrafts                                                             string
	LastSave                                                               time.Time
	TaskIndexReady                                                         bool
	NextSessionRefresh                                                     time.Time
	SelectAfterRefresh                                                     string
	Rename, DeleteSession, NewWorkspace                                    bool
	TitleInput                                                             string
	ResourceTab                                                            string
	Workbench                                                              nativeWorkbench
	QRCode, QRURL, QRUserCode                                              string
	QRImage                                                                []byte
	QRBitmap                                                               *ui.Bitmap
	RemoteAccess                                                           nativeRemoteAccess
	DirectPair                                                             *directPair
	DirectPairNote                                                         string
	Direct                                                                 nativeDirectAccess
	Voice                                                                  voiceRecorder
	VoiceOwner                                                             *session
	PendingVoice                                                           *pendingVoice
	VoiceStarted                                                           time.Time
	VoiceGeneration                                                        uint64
	SpeechPlaying                                                          bool
	SpeechPendingText                                                      string
	SpeechPendingSession                                                   *session
	SpeechGeneration                                                       uint64
	SpeechCancel                                                           context.CancelFunc
	SpeechNext                                                             time.Time
	QRGeneration                                                           uint64
	LoginCancel                                                            context.CancelFunc
	LoginGeneration                                                        uint64
	ImagePreview                                                           ui.ImageSource
	ImageTitle                                                             string
	ImageZoom                                                              float32
	Images                                                                 map[string]ui.ImageSource
	WorkspacePath, WorkspaceHost                                           string
	FolderButton                                                           ui.Element
	PickDirectory                                                          func(mygo.OpenDialogOptions) ([]string, error)
	QRExpires, QRNext                                                      time.Time
	QRInterval                                                             time.Duration
	QRAuthorized                                                           bool
	LoginName, LoginScope, LoginWorkspace, LoginState, LoginCode, LoginURL string
	Confirm                                                                *nativeConfirmation
}
type nativeConfirmation struct {
	Title, Description string
	Action             func()
}

// localHostName returns the display name for the local machine, phrased for
// the platform instead of the hardcoded macOS wording ("此 Mac" on Linux
// read as if the app were Mac-only).
func localHostName() string {
	switch runtime.GOOS {
	case "darwin":
		return "此 Mac"
	case "windows":
		return "此电脑"
	default:
		return "此电脑（Linux）"
	}
}

func newConnectedPreview(dir string) *preview {
	a := newPreview()
	if phoneClient {
		a.Sidebar = true
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &liveState{Dir: dir, Secrets: systemSecrets{dir: dir}, Core: &localBackend{}, ctx: ctx, cancel: cancel, epoch: 1, results: make(chan liveResult, 1024), Models: []string{}, ResourceErrors: map[string]string{}, Data: map[string]any{}, Loading: map[string]bool{}, Versions: map[string]uint64{}, Drafts: map[string]string{}, DraftInputs: map[string]draftInputState{}, CollapsedProjects: map[string]bool{}, CollapsedBuckets: map[string]bool{}, Workbench: newNativeWorkbench()}
	// 手机端无法 spawn 本地核心：默认种一个待填的远程主机，连接设置里补地址与令牌。
	if phoneClient {
		l.Config = clientConfig{Hosts: []hostConfig{{ID: "remote", Name: "远程主机"}}, ActiveHost: "remote", Model: modelConfig{Mode: "inherit"}}
	} else {
		l.Config = clientConfig{Hosts: []hostConfig{{ID: "local", Name: localHostName(), Local: true}}, ActiveHost: "local", Model: modelConfig{Mode: "inherit"}}
	}
	l.hostCtx = ctx
	l.Store = &nativeStore{dir: dir}
	if !phoneClient {
		l.Research.load(dir)
	}
	l.HiddenProjects = map[string]bool{}
	if data, err := os.ReadFile(filepath.Join(dir, "hidden-projects.json")); err == nil {
		if json.Unmarshal(data, &l.HiddenProjects) != nil || l.HiddenProjects == nil {
			l.HiddenProjects = map[string]bool{}
			l.HiddenProjectsInvalid = true
			l.Error = "移除项目列表无法读取，已保留原文件"
		}
	}
	l.Images = map[string]ui.ImageSource{}
	if data, err := os.ReadFile(filepath.Join(dir, "connections.json")); err == nil {
		if json.Unmarshal(data, &l.Config) != nil {
			l.Error = "连接配置无法读取，已保留原文件"
		}
	}
	if len(l.Config.Hosts) == 0 {
		if phoneClient {
			l.Config.Hosts = []hostConfig{{ID: "remote", Name: "远程主机"}}
			l.Config.ActiveHost = "remote"
		} else {
			l.Config.Hosts = []hostConfig{{ID: "local", Name: localHostName(), Local: true}}
			l.Config.ActiveHost = "local"
		}
	}
	if l.Config.Model.Mode == "" {
		l.Config.Model.Mode = "inherit"
	}
	if data, err := os.ReadFile(filepath.Join(dir, "drafts.json")); err == nil {
		_ = json.Unmarshal(data, &l.Drafts)
	}
	a.Live = l
	a.loadFileState()
	a.loadDraftInputs()
	a.loadCaptureDraft()
	a.Sessions = []*session{{ID: 1, Title: "新会话", UpdatedAt: time.Now().UTC().Format(time.RFC3339), Model: l.Config.Model.Model, Workspace: l.workspace(), Project: filepath.Base(l.workspace())}}
	a.Active = 1
	a.restoreDraftInputs(a.current())
	a.NextID = 2
	// The demo fixture seeds forms with example hosts and MCP data; a connected
	// client starts from the real config instead.
	a.Settings.hostForm = hostForm{}
	a.Settings.mcpForm = mcpForm{}
	a.Settings.feishuForm = feishuForm{}
	a.Settings.loadPreferences(filepath.Join(dir, "native-preview-preferences.json"))
	l.Core.ApplyLarkWatch(a.Settings.Preferences.LarkWatch, a.Settings.Preferences.LarkWatchGroups, a.Settings.Preferences.LarkWatchSeconds)
	a.loadWallpaper()
	a.syncSettingsConfig()
	return a
}
func (a *preview) syncSettingsConfig() {
	l := a.Live
	s := &a.Settings
	s.Hosts = nil
	for i, h := range l.Config.Hosts {
		s.Hosts = append(s.Hosts, demoHost{h.ID, h.Name, h.URL, h.Local})
		if h.ID == l.Config.ActiveHost {
			s.Host = i
		}
	}
	s.modelForm = a.expectedModelForm()
	s.ModelShowChatGPT = l.Config.Model.Mode == "codex"
	s.HasKey = l.Config.Model.HasKey
	s.Workspace = l.workspace()
	l.SavedModelForm = s.modelForm
	l.SavedMCPForm.Workspace = s.Workspace
}

// expectedModelForm is the model page state as saved in the live config; the
// form and its dirty comparison both derive from it.
func (a *preview) expectedModelForm() modelForm {
	return modelFormFromConfig(a.Live.Config.Model)
}
func modelFormFromConfig(m modelConfig) modelForm {
	f := modelForm{Mode: "沿用命令行配置", Provider: "OpenAI 兼容服务 / 网关", BaseURL: m.BaseURL, Model: m.Model, Thinking: thinkingLabel(m.Thinking), ReasoningEffort: m.ReasoningEffort, ThinkingBudget: m.ThinkingBudget, StreamIdleTimeout: m.StreamIdleTimeout}
	if isModelOverride(m) {
		f.Mode = "在桌面客户端配置"
	}
	if m.Mode == "easycode" {
		f.Mode = SettingCopyEasyCodeMode
	}
	if m.Provider == "anthropic" {
		f.Provider = "Anthropic"
	}
	if m.Provider == "openai-responses" {
		f.Provider = SettingCopyOpenAIResponsesProvider
	}
	if m.Provider == "openai" && strings.TrimRight(m.BaseURL, "/") == SettingCopyOpenAIBaseURL {
		f.Provider = SettingCopyOpenAIProvider
	}
	if m.Provider == "openai" && strings.TrimRight(m.BaseURL, "/") == SettingCopyDeepSeekBaseURL {
		f.Provider = SettingCopyDeepSeekProvider
	}
	// 智谱 coding 端点复用 openai 通道，凭地址特征回填下拉标签，保持往返与 dirty 对比稳定
	if strings.Contains(m.BaseURL, "coding/paas/") {
		f.Provider = SettingCopyZhipuProvider
	}
	if strings.TrimRight(m.BaseURL, "/") == SettingCopyVolcBaseURL {
		f.Provider = SettingCopyVolcProvider
	}
	if m.Magpie && m.Provider == "openai" {
		f.Provider = SettingCopyMagpieProvider
	}
	if f.ReasoningEffort == "" {
		f.ReasoningEffort = "沿用模型默认"
	}
	return f
}
func (a *preview) post(epoch uint64, fn func()) {
	a.postOwned(epoch, fn, nil)
}
func (a *preview) postOwned(epoch uint64, fn, discard func()) {
	if a.Live.ctx.Err() != nil {
		if discard != nil {
			discard()
		}
		return
	}
	select {
	case a.Live.results <- liveResult{epoch, fn, discard}:
	case <-a.Live.ctx.Done():
		if discard != nil {
			discard()
		}
	}
}
func (a *preview) liveTick() bool {
	changed := false
	l := a.Live
	for _, s := range a.Sessions {
		if (s.Running || s.Sending) && s.WaitingSecond != time.Now().Unix() {
			s.WaitingSecond = time.Now().Unix()
			changed = true
		}
	}
	for i := 0; i < 256; i++ {
		select {
		case r := <-l.results:
			changed = true
			if r.epoch == l.epoch {
				r.apply()
			} else if r.discard != nil {
				go r.discard()
			}
		default:
			i = 256
		}
	}
	if !phoneClient && a.Settings.Open && a.Settings.Tab == "feishu" && a.Settings.host().Local && l.Core != nil && l.Core.watchDelivery.takeChange() {
		changed = true
	}
	changed = a.tickSessionSearch() || changed
	if l.Connected && l.Client != nil && !l.NextSessionRefresh.IsZero() && time.Now().After(l.NextSessionRefresh) && !l.Loading["session-index"] {
		a.refreshLiveSessions("")
	}
	a.tickMCPStatus()
	a.tickWork()
	a.tickStewardTasks()
	a.tickConversationWorkflows()
	if ((a.Settings.Open && a.Settings.Tab == "workflows") || (a.Workbench && l.Workbench.Tab == "workflow")) && l.Client != nil && time.Now().After(l.WorkflowNext) && !l.Loading["workflows"] {
		l.WorkflowNext = time.Now().Add(3 * time.Second)
		a.resource("workflows", "/dynamic-workflows")
		if l.WorkflowSelected != "" && !l.Loading["workflow-detail"] {
			a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(l.WorkflowSelected))
		}
	}

	// Shells survive session switches; only those of another host end.
	if l.Workbench.closeOtherHosts(l.Config.ActiveHost) {
		changed = true
	}
	if time.Since(l.LastSave) > 750*time.Millisecond {
		a.saveFileState()
		a.saveDraftInputs()
		a.saveCaptureDraft()
		for _, s := range a.Sessions {
			l.Drafts[l.Config.ActiveHost+"/"+s.RemoteID] = s.Draft
		}
		data, _ := json.Marshal(l.Drafts)
		if string(data) != l.LastDrafts && !l.Loading["draft-save"] {
			snapshot := map[string]string{}
			for k, v := range l.Drafts {
				snapshot[k] = v
			}
			version := l.Store.reserve("drafts.json")
			serialized := string(data)
			a.run("draft-save", func(context.Context, *backendClient) (any, error) {
				return nil, l.Store.save("drafts.json", version, snapshot)
			}, func(any) { l.LastDrafts = serialized })
		}
		l.LastSave = time.Now()
	}
	if a.Settings.Open && a.Settings.Tab == "feishu" && l.QRCode != "" && !l.QRAuthorized && time.Now().Before(l.QRExpires) && time.Now().After(l.QRNext) && !l.Loading["qr-poll"] {
		l.QRNext = time.Now().Add(l.QRInterval)
		a.pollQR()
		changed = true
	}
	if a.updateDirectPair() {
		changed = true
	}
	if a.Settings.Open && a.Settings.Tab == "remote-access" && a.Settings.host().Local && time.Now().After(l.RemoteAccess.NextPoll) && !l.Loading["remote-access"] && !l.Loading["remote-save"] && !l.Loading["remote-pair"] && !l.Loading["remote-revoke"] {
		l.RemoteAccess.NextPoll = time.Now().Add(3 * time.Second)
		a.resource("remote-access", "/remote-access")
		changed = true
	}
	w := &l.Workbench
	if !w.KBSearchAt.IsZero() && !time.Now().Before(w.KBSearchAt) {
		w.KBSearchAt = time.Time{}
		if a.Workbench && !a.Settings.Open && w.Tab == "kb" && w.KBView == "" && w.KBPath == "" {
			a.refreshWorkbench()
			changed = true
		}
	}
	if l.Voice != nil {
		changed = true
	}
	if l.SpeechPlaying && time.Now().After(l.SpeechNext) && !l.Loading["speech-status"] {
		l.SpeechNext = time.Now().Add(1200 * time.Millisecond)
		generation := l.SpeechGeneration
		a.run("speech-status", func(ctx context.Context, _ *backendClient) (any, error) { return platformSpeechPlaying(ctx) }, func(v any) {
			if generation == l.SpeechGeneration && !boolean(v) {
				l.SpeechPlaying = false
			}
		})
	}
	if l.SpeechPendingText != "" && !l.SpeechPlaying && !l.Loading["speech"] {
		text, owner := l.SpeechPendingText, l.SpeechPendingSession
		l.SpeechPendingText, l.SpeechPendingSession = "", nil
		if a.Settings.Preferences.SpeechAuto && a.current() == owner {
			a.playSpeech(text)
			changed = true
		}
	}
	return changed
}
func (a *preview) background(work func(context.Context, *backendClient) (any, error), done func(any)) {
	a.run("", work, done)
}
func (a *preview) run(key string, work func(context.Context, *backendClient) (any, error), done func(any)) {
	l := a.Live
	epoch, ctx, client := l.epoch, l.hostCtx, l.Client
	if key != "" {
		if l.Loading[key] {
			return
		}
		l.Loading[key] = true
	}
	go func() {
		value, err := work(ctx, client)
		var cleanup func()
		if voice, ok := value.(voiceRecorder); ok {
			cleanup = func() { _, _ = voice.Stop() }
		} else if closer, ok := value.(interface{ Close() }); ok {
			cleanup = closer.Close
		}
		a.postOwned(epoch, func() {
			if key != "" {
				l.Loading[key] = false
			}
			if err != nil {
				if key == "voice" {
					l.Notice = ""
				}
				a.reportLiveError(err)
				return
			}
			if done != nil {
				done(value)
			}
		}, cleanup)
	}()
}
func (a *preview) call(method, path string, body any, done func(any)) {
	a.background(func(ctx context.Context, b *backendClient) (any, error) {
		if b == nil {
			return nil, errors.New("尚未连接运行主机")
		}
		var v any
		err := b.request(ctx, method, path, body, &v)
		return v, err
	}, done)
}
func (a *preview) resource(key, path string) {
	l := a.Live
	remoteGeneration := l.RemoteAccess.Generation
	l.Versions[key]++
	version := l.Versions[key]
	l.Loading[key] = true
	delete(l.ResourceErrors, key)
	epoch, ctx, b := l.epoch, l.hostCtx, l.Client
	go func() {
		var value any
		var err error
		if b == nil {
			err = errors.New("尚未连接运行主机")
		} else {
			err = b.request(ctx, "GET", path, nil, &value)
		}
		a.post(epoch, func() {
			if l.Versions[key] != version {
				return
			}
			l.Loading[key] = false
			if err != nil {
				a.reportLiveError(err)
				l.ResourceErrors[key] = l.Error
				return
			}
			if strings.HasPrefix(key, "workflow-card/") {
				old, next := object(l.Data[key]), object(value)
				if next["graph"] == nil && old["graph"] != nil && str(old["id"]) == str(next["id"]) && str(old["parent_session_id"]) == str(next["parent_session_id"]) {
					next["graph"] = old["graph"]
				}
			}
			if strings.HasPrefix(key, "steward-task/review/") && str(object(value)["state"]) == "ready" && !boolean(object(value)["quiet"]) {
				l.Notice = "管家 · 专家回复已汇总"
			}
			l.Data[key] = value
			if key == "remote-access" && remoteGeneration == l.RemoteAccess.Generation && !boolean(object(value)["pairing"]) && !l.Loading["remote-pair"] {
				l.RemoteAccess.Payload, l.RemoteAccess.Bitmap = "", nil
			}
		})
	}()
}
func (a *preview) connectLive() {
	l := a.Live
	a.clearRemotePair()
	l.Direct.Token = ""
	a.Settings.RelayURL, a.Settings.RelayRegistrationKey = "", ""
	delete(l.Data, "remote-access")
	delete(l.ResourceErrors, "remote-access")
	a.cancelQR()
	a.cancelMCPLogin()
	a.cancelVoice()
	a.stopSpeech()
	if l.configBusy() {
		l.Error = "正在保存配置，请稍后重连"
		return
	}
	a.cancelMCPStatus()
	l.MCPStatus = nativeMCPStatus{}
	delete(l.Data, "mcp")
	delete(l.ResourceErrors, "mcp")
	if l.streamCancel != nil {
		l.streamCancel()
	}
	l.Workbench.close()
	if l.Voice != nil {
		voice := l.Voice
		l.Voice = nil
		go voice.Stop()
	}
	l.epoch++
	l.SelectAfterRefresh = ""
	l.TaskIndexReady = false
	l.NextSessionRefresh = time.Time{}
	for _, k := range []string{"steward-policy", "policy-write", "feishu-probe", "feishu"} {
		delete(l.Data, k)
		delete(l.ResourceErrors, k)
	}
	delete(l.Data, "permissions")
	delete(l.ResourceErrors, "permissions")
	delete(l.Data, "builtin-tools")
	delete(l.ResourceErrors, "builtin-tools")
	delete(l.ResourceErrors, "builtin-tools-save")
	for key := range l.Data {
		if strings.HasPrefix(key, "steward-task/") || strings.HasPrefix(key, "business-") || strings.HasPrefix(key, "knowledge-") || key == "agent-memories" {
			delete(l.Data, key)
			delete(l.ResourceErrors, key)
		}
	}
	a.resetSessionSearch()
	a.closeWork()
	l.Work = nativeWorkState{}
	delete(l.Data, "work")
	delete(l.ResourceErrors, "work")
	delete(l.ResourceErrors, "work-save")
	l.Market = nativeMarketState{}
	l.NewWorkspace = false
	a.Settings.SkillDetail = ""
	for _, key := range []string{"market", "installed", "sections", "skill-detail", localSkillsKey, "capabilities"} {
		delete(l.Data, key)
		delete(l.ResourceErrors, key)
	}
	l.Loading = map[string]bool{}
	epoch := l.epoch
	l.Connecting = true
	l.Connected = false
	l.Error = ""
	l.CredentialRepair = false
	l.Client = nil
	ctx, cancel := context.WithCancel(l.ctx)
	l.streamCancel = cancel
	l.hostCtx = ctx
	h := l.Config.Hosts[a.Settings.Host]
	cfg, dir, secrets := l.Config.Model, l.Dir, l.Secrets
	go func() {
		var b *backendClient
		var err error
		if h.Local {
			b, err = l.Core.start(ctx, dir, cfg, secrets)
		} else {
			token, credentialErr := hostCredential(secrets, h)
			err = credentialErr
			if err == nil {
				if h.Relay != nil {
					b, err = newRelayBackend(*h.Relay, token, websocket.DefaultDialer)
					if err == nil && b.URL != h.URL {
						err = errors.New("配对主机身份不匹配，请重新配对")
					}
				} else {
					b, err = newBackendClient(h.URL, token)
				}
			}
			if err == nil {
				err = b.request(ctx, "GET", "/health", nil, nil)
			}
		}
		if err != nil {
			a.post(epoch, func() { l.Connecting = false; a.reportLiveError(err) })
			return
		}
		a.post(epoch, func() {
			l.Client = b
			l.Connecting = false
			a.refreshLiveSessions("")
			a.resource("business-agents", "/agents")
			a.resource("business-teams", "/teams")
			a.resource("workflows", "/dynamic-workflows")
			a.resource("permissions", "/settings/permissions")
			a.refreshModels()
			a.consumePendingHandoff()
			if a.Settings.Open {
				a.loadSettingsPage()
			}
		})
		b.observe(ctx, func(e envelope) { a.post(epoch, func() { a.receive(e) }) }, func(connected bool, err error) {
			a.post(epoch, func() {
				if err != nil {
					a.reportLiveError(err)
					return
				}
				if l.CredentialRepair {
					return
				}
				l.Connected = connected
				if connected {
					l.Error = ""
					for _, s := range a.Sessions {
						if s.RemoteID != "" {
							a.subscribe(s)
						}
					}
				} else {
					l.Error = "连接中断，草稿已保留；正在重连"
					for _, s := range a.Sessions {
						s.Sending = false
					}
				}
			})
		})
	}()
}
func (a *preview) receive(e envelope) {
	l := a.Live
	for _, s := range a.Sessions {
		if s.RemoteID != e.SessionID {
			continue
		}
		now := time.Now()
		if s.Scroll.Y() < s.LastUserScrollY-2 {
			s.ScrollCooldown = now.Add(200 * time.Millisecond)
		}
		s.LastUserScrollY = s.Scroll.Y()
		inBottomTolerance := s.Scroll.MaxY() <= 0 || s.Scroll.Y() >= s.Scroll.MaxY()-40
		cooldownActive := now.Before(s.ScrollCooldown)
		following := inBottomTolerance && !cooldownActive
		accepted := e.Type == "accepted" && e.RequestID == s.PendingRequest
		recovered := (e.Type == "snapshot" || e.Type == "replay") && e.Run != nil && e.Run.RequestID == s.PendingRequest
		if s.PendingRequest != "" && (accepted || recovered) {
			if s.Draft == s.SentDraft {
				s.Draft = ""
				s.Attachments = nil
				s.FileReferences = nil
			}
			s.Sending = false
			s.PendingRequest = ""
			if s.sentWebContext != nil && s.sentWebContext == s.WebContext {
				s.WebContext = nil
			}
			s.sentWebContext = nil
		}
		if e.Type == "error" && e.RequestID == s.PendingRequest {
			s.Sending = false
			if e.Code == "unknown_type" && s.sentExternalAgent != "" {
				e.Message = "运行主机版本过旧，请升级后再使用外部 Agent。草稿已保留"
			}
			l.Error = e.Message
		}
		wasRunning, previousRun := s.Running, s.runID()
		s.deliverySource = deliverySource{epoch: l.epoch, sessionID: e.SessionID}
		s.reduce(e)
		if phoneClient && a.Settings.Preferences.SpeechAuto && a.current() == s {
			if text := completedSpeechText(s, wasRunning, previousRun); text != "" {
				l.SpeechPendingText, l.SpeechPendingSession = text, s
			}
		}
		if e.Type == "snapshot" {
			a.resolveSessionSearchHit(s)
		}
		if following {
			follow(s)
		}
		if e.Type == "status" && !s.Running {
			a.refreshRunResults(s)
			if a.current() != s && s.LastNotifiedRun != s.runID() {
				s.Unread++
				s.LastNotifiedRun = s.runID()
			}
			a.refreshLiveSessions("")
			if a.current() == s && a.Workbench && a.Live.Workbench.Tab == "review" {
				a.refreshWorkbench()
			}
		}
		return
	}
	if e.Type == "error" {
		l.Error = e.Message
	}
}
func (a *preview) subscribe(s *session) {
	if a.Live.Client == nil || s.RemoteID == "" {
		return
	}
	b := a.Live.Client
	value := map[string]any{"type": "subscribe", "session_id": s.RemoteID, "after_seq": s.Seq, "run_id": s.runID()}
	a.background(func(context.Context, *backendClient) (any, error) { return nil, b.send(value) }, nil)
}

const unconfiguredModelNotice = "登录 ChatGPT，或使用这台电脑上已有的助手。"

func (a *preview) refreshModels() {
	a.operation("model-list", "GET", "/models", nil, func(v any) {
		m := object(v)
		a.Live.Data["models"] = v
		if !phoneClient && a.Settings.host().Local && str(m["source"]) == "unconfigured" {
			if a.Live.Notice == "" {
				a.Live.Notice = a.tr(unconfiguredModelNotice)
			}
		} else if a.Live.Notice == a.tr(unconfiguredModelNotice) {
			a.Live.Notice = ""
		}
		var models []string
		for _, item := range list(m["models"]) {
			id := str(object(item)["id"])
			if id != "" {
				models = append(models, id)
			}
		}
		a.Live.Models = models
		if model := str(object(m["current"])["id"]); a.current().Model == "" || a.current().RemoteID == "" && !a.current().ModelChosen {
			a.current().Model = model
		}
	})
}
func (a *preview) refreshLiveSessions(prefer string) {
	l := a.Live
	l.NextSessionRefresh = time.Now().Add(5 * time.Second)
	if prefer != "" {
		l.SelectAfterRefresh = prefer
	}
	if l.Loading["session-index"] {
		return
	}
	l.Versions["sessions"]++
	version := l.Versions["sessions"]
	a.operation("session-index", "GET", "/sessions", nil, func(v any) {
		if version != l.Versions["sessions"] {
			return
		}
		prefer = l.SelectAfterRefresh
		old := map[string]*session{}
		for _, s := range a.Sessions {
			old[s.RemoteID] = s
		}
		current := a.current().RemoteID
		var next []*session
		var active []*session
		for _, item := range list(v) {
			m := object(item)
			id := str(m["id"])
			if id == "" {
				continue
			}
			s := old[id]
			if s == nil {
				s = &session{ID: a.NextID, RemoteID: id, Draft: l.Drafts[l.Config.ActiveHost+"/"+id]}
				a.NextID++
				a.restoreDraftInputs(s)
			}
			s.Title = str(m["title"])
			s.UpdatedAt = sessionActivityTime(m)
			if s.Title == "" {
				s.Title = "会话 " + id[max(0, len(id)-6):]
			}
			if path := str(m["workspace"]); path != "" {
				s.Workspace = path
			}
			s.Project = filepath.Base(s.Workspace)
			s.Application = str(m["application"])
			s.AgentID = str(m["agent_id"])
			s.ParentSessionID = str(m["parent_session_id"])
			s.TeamID = str(m["team_id"])
			s.TeamName = str(m["team_name"])
			s.Archived = boolean(m["archived"])
			a.observeTaskRun(s, str(m["task_run_id"]), str(m["task_state"]))
			s.Pinned = boolean(m["pinned"])
			next = append(next, s)
			if state := str(m["run_state"]); (state == "running" || state == "waiting_confirmation") && (s.Seq == 0 || !s.Running) {
				active = append(active, s)
			}
		}
		sort.SliceStable(next, func(i, j int) bool { return next[i].Pinned && !next[j].Pinned })
		if local := old[""]; local != nil && current == "" && prefer == "" {
			next = append([]*session{local}, next...)
		}
		if len(next) == 0 {
			next = []*session{old[""]}
			if next[0] == nil {
				next[0] = &session{ID: a.NextID, Title: "新会话", UpdatedAt: time.Now().UTC().Format(time.RFC3339), Workspace: l.workspace(), Draft: l.Drafts[l.Config.ActiveHost+"/"]}
				a.NextID++
			}
		}
		l.TaskIndexReady = true
		a.Sessions = next
		for _, s := range active {
			a.subscribe(s)
		}
		if strings.TrimSpace(a.Search) != "" {
			a.queueSessionSearch()
		}
		chosen := next[0]
		for _, s := range next {
			if s.RemoteID == current {
				chosen = s
			}
		}
		for _, s := range next {
			if prefer != "" && s.RemoteID == prefer {
				chosen = s
				l.SelectAfterRefresh = ""
				a.Archived = s.Archived
			}
		}
		changed := a.Active != chosen.ID
		a.Active = chosen.ID
		if changed || chosen.Seq == 0 {
			a.loadSession(chosen)
		}
	})
}
func (a *preview) loadSession(s *session) {
	for _, key := range []string{"business-context-memory", "business-context-knowledge", "business-context-document"} {
		delete(a.Live.Data, key)
		a.Live.Versions[key]++
	}
	if s.RemoteID == "" || a.Live.Client == nil {
		return
	}
	id := s.RemoteID
	a.refreshRunResults(s)
	a.loadBackgroundTasks(s)
	if s.TeamID != "" {
		// Team roster for the session panel; delegation states come from events.
		a.resource("business-teams", "/teams")
	}
	a.call("GET", sessionPath(id)+"/run", nil, func(v any) {
		data, _ := json.Marshal(v)
		var e envelope
		_ = json.Unmarshal(data, &e)
		a.receive(e)
		a.subscribe(s)
	})
	s.InfoVersion++
	infoVersion := s.InfoVersion
	a.call("GET", sessionPath(id)+"/info", nil, func(v any) {
		if s.InfoVersion != infoVersion {
			return
		}
		m := object(v)
		s.Workspace = str(m["workspace"])
		s.Home = str(m["home"])
		s.Project = filepath.Base(s.Workspace)
		s.Model = str(m["model"])
		s.ThinkingLevel = thinkingLevelFrom(str(m["thinking_mode"]), str(m["thinking_effort"]))
		s.Usage = object(m["context_usage"])
		s.AccessMode = str(m["access_mode"])
		s.AgentID = str(m["agent_id"])
		if a.current() == s {
			a.Settings.Workspace = s.Workspace
			if a.Workbench {
				a.refreshWorkbench()
			}
		}
	})
}
func (a *preview) createLiveSession(draft string) {
	if id := a.current().AgentID; id != "" {
		a.createBoundSession(draft, "", "business", id)
		return
	}
	workspace := a.current().Workspace
	if workspace == "" {
		workspace = a.Live.workspace()
	}
	a.createLiveSessionIn(draft, workspace, "")
}
func (a *preview) createLiveSessionIn(draft, workspace, application string, ready ...func(*session)) {
	agentID := ""
	if application == "business" {
		agentID = a.current().AgentID
		if workspace != a.current().Workspace {
			application = ""
			agentID = ""
		}
	}
	a.createBoundSession(draft, workspace, application, agentID, ready...)
}
func (a *preview) startBusinessSession(agentID string) {
	a.createBoundSession("", "", "business", agentID, func(*session) { a.closeSettings() })
}
func (a *preview) createBoundSession(draft, workspace, application, agentID string, ready ...func(*session)) {
	if agentID == desktopStewardID {
		a.Live.Error = ""
		a.Live.Notice = a.tr("管家使用同一个会话，请直接在管家对话中发送新任务；如需新建其他会话，请先切换项目或模式。")
		return
	}
	if a.Live.configBusy() {
		a.Live.Error = "正在应用连接配置，请稍后创建会话"
		return
	}
	if a.Live.Loading["create-session"] {
		return
	}

	origin := a.current()
	initial := origin.RemoteID == ""
	model := ""
	if agentID == "" && initial && origin.ModelChosen {
		model = origin.Model
	}
	a.Live.Versions["sessions"]++
	body := map[string]any{"cwd": workspace, "model": model, "application": application}
	if initial && origin.ThinkingLevel != "" {
		for key, value := range thinkingBody(origin.ThinkingLevel) {
			body[key] = value
		}
	}
	if agentID != "" {
		body = map[string]any{"agent_id": agentID}
		if origin.SelectedExpertID == agentID && origin.RemoteID != "" {
			body["parent_session_id"] = origin.RemoteID
		}
	}
	a.operation("create-session", "POST", "/sessions", body, func(v any) {
		id := str(object(v)["id"])
		if id == "" {
			return
		}
		a.closeWork()
		a.Live.Versions["sessions"]++
		s := &session{ID: a.NextID, RemoteID: id, Title: "新会话", UpdatedAt: sessionActivityTime(object(v)), Workspace: workspace, Project: filepath.Base(workspace), Model: model, Draft: draft, Application: application, AgentID: agentID, ParentSessionID: str(body["parent_session_id"])}
		a.NextID++
		if initial {
			s.ID = origin.ID
			s.Draft = origin.Draft
			s.WebContext = origin.WebContext
			s.Attachments = origin.Attachments
			s.FileReferences = origin.FileReferences
			s.ExternalAgent, s.externalChoice = origin.ExternalAgent, origin.externalChoice
			s.SelectedTeam = origin.SelectedTeam
			s.SelectedExpertID, s.SelectedExpertName = origin.SelectedExpertID, origin.SelectedExpertName
			for i, item := range a.Sessions {
				if item == origin {
					a.Sessions[i] = s
				}
			}
		} else {
			a.Sessions = append([]*session{s}, a.Sessions...)
		}
		a.Active = s.ID
		if phoneClient {
			a.Sidebar = false
		}
		a.Archived = false
		a.Search = ""
		finish := func() {
			a.loadSession(s)
			a.ReturnToComposer = true
			if len(ready) > 0 {
				ready[0](s)
			}
			if a.current() == s && draft != "" && s.Draft == draft {
				a.submitLive()
			}
		}
		pendingAccessMode := ""
		if initial {
			pendingAccessMode = origin.AccessMode
		}
		if pendingAccessMode != "" {
			s.PermissionNeedsApply = true
			a.operation("permission/"+id, "POST", sessionPath(id)+"/permissions", map[string]any{"mode": pendingAccessMode}, func(any) {
				s.AccessMode = pendingAccessMode
				s.PermissionNeedsApply = false
				finish()
			})
		} else {
			finish()
		}
	})
}
func (a *preview) submitLive() {
	s := a.current()
	s.StewardOverview = false
	l := a.Live
	if l.Loading["permission/"+s.RemoteID] || l.Loading["model/"+s.RemoteID] {
		return
	}
	if s.PermissionNeedsApply {
		l.Error = a.tr("权限设置未生效，请重新选择权限后发送；草稿已保留")
		return
	}
	text := strings.TrimSpace(s.Draft)
	if text == "" || s.Sending || s.Archived || l.Loading["queue-add/"+s.RemoteID] || l.Loading["attachments/"+s.RemoteID] || l.Loading["voice"] || l.Voice != nil {
		return
	}
	if l.configBusy() {
		l.Error = "正在应用连接配置，草稿已保留"
		return
	}
	if !l.Connected {
		l.Error = "尚未连接，草稿已保留"
		return
	}
	// 导出针对当前会话，不应因草稿或选中专家而创建另一条会话。
	if !phoneClient {
		if fields := strings.Fields(text); fields[0] == "/export" {
			a.SlashMenu = false
			switch {
			case len(fields) != 1:
				l.Error = "桌面导出使用 /export，不带参数；保存格式为 Markdown"
			case s.RemoteID == "":
				l.Error = "当前草稿还没有可导出的会话记录"
			case s.Running || s.Pending:
				l.Error = "请等待当前任务结束后再导出会话"
			case l.Loading["export/"+s.RemoteID]:
				l.Error = "会话导出正在进行，请等待完成"
			default:
				a.exportNativeSession(s)
				s.Draft = ""
			}
			return
		}
	}
	if text == "/new" {
		a.executeLiveCommand(text)
		return
	}
	if s.ExternalAgent != "" {
		a.sendExternalAgentPrompt(s, text)
		return
	}
	if a.needsConversationSetup(s) && !strings.HasPrefix(text, "/") {
		a.openConversationSetup()
		return
	}
	if s.SelectedExpertID != "" {
		if len(s.Attachments) > 0 || len(s.FileReferences) > 0 {
			l.Error = "专家使用独立会话，请先移除附件和文件引用，打开专家对话后重新添加。"
			return
		}
		if s.RemoteID == "" {
			a.createBoundSession("", s.Workspace, s.Application, s.AgentID, func(target *session) {
				if a.current() == target {
					a.submitLive()
				}
			})
			return
		}
		id, original := s.SelectedExpertID, s.Draft
		if s.SelectedTeam {
			for _, team := range a.teams() {
				if team.ID == id && !team.Disabled {
					a.createTeamConversation(team, s, original)
					return
				}
			}
			if l.Data["business-teams"] == nil && !l.Loading["business-teams"] {
				a.resource("business-teams", "/teams")
			}
			l.Error = "专家团暂不可用，请重新选择。草稿已保留。"
			return
		}
		a.createBoundSession(original, "", "business", id, func(target *session) {
			if s.Draft == original && s.SelectedExpertID == id && !s.SelectedTeam {
				target.WebContext, s.WebContext = s.WebContext, nil
				s.Draft = ""
				s.clearRecipient()
			}
		})
		return
	}
	if s.RemoteID == "" {
		a.createLiveSession(s.Draft)
		return
	}
	if strings.HasPrefix(text, "/") && a.executeLiveCommand(text) {
		return
	}
	a.sendPromptWithContext(s, text, s.Draft, s.Attachments, s.WebContext)
}
func (a *preview) sendLivePrompt(s *session, text, original string, attachments []map[string]any, providedInputs ...map[string]any) {
	a.sendPromptWithContext(s, text, original, attachments, nil, providedInputs...)
}
func (a *preview) sendPromptWithContext(s *session, text, original string, attachments []map[string]any, web *webContext, providedInputs ...map[string]any) {
	l := a.Live
	if !l.Connected || l.configBusy() || s.Sending || s.Archived {
		l.Error = "当前无法提交，草稿已保留"
		return
	}
	if web != s.sentWebContext {
		s.PendingRequest = ""
	}
	s.sentWebContext = web
	text = web.prompt(text)
	inputs := promptInputMap(s, attachments)
	if len(providedInputs) > 0 && providedInputs[0] != nil {
		inputs = providedInputs[0]
	}
	if s.Running || s.Pending {
		if s.PendingRequest == "" || s.SentDraft != original {
			s.PendingRequest = requestID()
		}
		s.SentDraft = original
		body := map[string]any{"action": "add", "id": s.PendingRequest, "prompt": text, "inputs": inputs}
		a.operation("queue-add/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/queue", body, func(v any) {
			raw, _ := json.Marshal(v)
			_ = json.Unmarshal(raw, &s.Queue)
			if s.Draft == original {
				s.Draft = ""
				s.Attachments = nil
				s.FileReferences = nil
			}
			s.PendingRequest = ""
			if s.sentWebContext != nil && s.sentWebContext == s.WebContext {
				s.WebContext = nil
			}
			s.sentWebContext = nil
		})
		return
	}
	a.dispatchPrompt(s, text, original, inputs, "")
}

// A retry belongs to the same executor as well as the same text.
func (a *preview) dispatchPrompt(s *session, text, original string, inputs map[string]any, external string) {
	l := a.Live
	if s.PendingRequest == "" || s.SentDraft != original || s.sentExternalAgent != external {
		s.PendingRequest = requestID()
	}
	s.sentExternalAgent = external
	s.SentDraft = original
	s.Sending = true
	request := s.PendingRequest
	value := map[string]any{"type": "prompt", "session_id": s.RemoteID, "request_id": request, "prompt": text, "inputs": inputs}
	if external != "" {
		value["type"] = "external_prompt"
		value["external_agent"] = external
	}
	a.SlashMenu = false
	a.background(func(ctx context.Context, b *backendClient) (any, error) {
		if err := b.send(value); err != nil {
			return nil, err
		}
		return nil, nil
	}, nil)
	epoch := l.epoch
	go func() {
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(12 * time.Second):
		}
		a.post(epoch, func() {
			if s.Sending && s.PendingRequest == request {
				s.Sending = false
				l.Error = "服务尚未确认接收，草稿已保留；可重试，重复请求不会重复执行"
			}
		})
	}()
}
func (a *preview) cancelLive() {
	s := a.current()
	a.call("POST", sessionPath(s.RemoteID)+"/run/cancel", map[string]any{"run_id": s.runID()}, func(any) { a.loadSession(s) })
}
func (a *preview) confirmLive(approved bool) {
	s := a.current()
	if len(s.Confirmations) == 0 {
		return
	}
	id := s.Confirmations[0].ID
	if !approved && strings.TrimSpace(s.RejectReason) != "" {
		a.rejectWithReason(s, id, strings.TrimSpace(s.RejectReason))
		s.RejectReason = ""
		return
	}
	s.RejectReason = ""
	a.confirmSession(s, id, approved, nil)
}

// approvalScope returns the key and label of a session-wide approval the user
// may grant for this request, or "" when only one-off approval is allowed.
// bash asks only for commands matching a danger rule and delete_file removes
// data, so neither can be allowed for the session.
func approvalScope(value confirmation) (key, label string) {
	switch {
	case value.ToolName == "write" || value.ToolName == "edit" || value.ToolName == "patch":
		return "files", "本会话允许所有文件修改"
	case strings.HasPrefix(value.ToolName, "mcp__"):
		return "tool:" + value.ToolName, "本会话允许此工具"
	}
	return "", ""
}

// allowForSession approves the pending request and every later request of the
// same scope in this session.
func (a *preview) allowForSession(key string) {
	s := a.current()
	if s.AutoApprove == nil {
		s.AutoApprove = map[string]bool{}
	}
	s.AutoApprove[key] = true
	a.confirmLive(true)
}

// autoApprove answers a pending request already covered by a session scope.
func (a *preview) autoApprove(s *session) bool {
	if len(s.Confirmations) == 0 || a.Live.Loading["confirm/"+s.RemoteID] {
		return false
	}
	if s.confirmationAttempted && s.confirmationAttemptRun == s.runID() && s.confirmationAttemptID == s.Confirmations[0].ID {
		return false
	}
	key, _ := approvalScope(s.Confirmations[0])
	if key == "" || !s.AutoApprove[key] {
		return false
	}
	a.Live.Notice = "已按本会话设置自动批准：" + s.Confirmations[0].ToolName
	a.confirmSession(s, s.Confirmations[0].ID, true, nil)
	return true
}
func (a *preview) forkLive(index int) {
	s := a.current()
	if index < 0 || index >= len(s.Messages) || !s.canForkMessage(s.Messages[index]) {
		a.Live.Error = "这条回复尚无可用的分支点"
		return
	}
	a.call("POST", sessionPath(s.RemoteID)+"/fork", map[string]any{"entry_id": s.Messages[index].EntryID}, func(v any) { a.refreshLiveSessions(str(object(v)["id"])) })
}
func (a *preview) forkUserMessage(index int) {
	s := a.current()
	if index < 0 || index >= len(s.Messages) || !s.Messages[index].User || !s.canForkMessage(s.Messages[index]) {
		return
	}
	before := 0
	for _, m := range s.Messages[:index] {
		if m.User {
			before++
		}
	}
	text := s.Messages[index].Text
	host := a.Live.Config.ActiveHost
	a.operation("fork-user", "POST", sessionPath(s.RemoteID)+"/fork", map[string]any{"before_message_index": before}, func(v any) { id := str(object(v)["id"]); a.Live.Drafts[host+"/"+id] = text; a.refreshLiveSessions(id) })
}
func (a *preview) patchLiveSession(patch map[string]any) {
	a.patchSessionPreference(a.current(), patch, func() { a.Live.Rename = false; a.MoreMenu = false })
}
func (a *preview) switchLiveModel(name string) {
	s := a.current()
	if a.Live.Loading["model/"+s.RemoteID] || s.Running || s.Pending || s.Sending {
		return
	}
	if id, external := strings.CutPrefix(name, "ext:"); external {
		a.ModelMenu = false
		if !a.canUseExternalAgent(s) {
			return
		}
		s.ExternalAgent, s.externalChoice = id, true
		s.ExpertPicker, a.SlashMenu = false, false
		a.ReturnToComposer = true
		return
	}
	if s.RemoteID == "" {
		s.ExternalAgent, s.externalChoice = "", true
		s.ModelChosen = true
		s.Model = name
		a.ModelMenu = false
		a.Live.rememberModel(name)
		return
	}
	s.InfoVersion++
	a.operation("model/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/model", map[string]any{"model": name}, func(v any) {
		s.InfoVersion++
		s.ExternalAgent, s.externalChoice = "", true
		s.Model = str(object(v)["model"])
		a.Live.rememberModel(s.Model)
		a.ModelMenu = false
		if a.current() == s {
			a.ReturnToComposer = true
		}
	})
}

// setSessionThinking applies the picker's 思考强度 level to the current
// session: unsaved sessions keep it locally for the create request, existing
// sessions POST it and re-read the resolved override.
func (a *preview) setSessionThinking(level string) {
	s := a.current()
	if a.Live.Loading["thinking/"+s.RemoteID] {
		return
	}
	if s.RemoteID == "" {
		s.ThinkingLevel = level
		return
	}
	a.operation("thinking/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/thinking", thinkingBody(level), func(v any) {
		s.ThinkingLevel = thinkingLevelFrom(str(object(v)["mode"]), str(object(v)["effort"]))
	})
}
func (a *preview) switchLivePermission(mode string) {
	s := a.current()
	key := "ask"
	if mode == "完全权限" {
		key = "full"
	}
	if s.RemoteID == "" {
		s.AccessMode = key
		a.PermissionMenu = false
		a.ReturnToComposer = true
		return
	}
	if a.Live.Loading["permission/"+s.RemoteID] {
		return
	}
	s.InfoVersion++
	a.operation("permission/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/permissions", map[string]any{"mode": key}, func(any) {
		s.InfoVersion++
		s.AccessMode = key
		s.PermissionNeedsApply = false
		if a.current() == s {
			a.PermissionMenu = false
			a.ReturnToComposer = true
		}
	})
}
func (a *preview) closeLive() {
	if a.Live == nil {
		return
	}
	l := a.Live
	a.cancelDirectPair()
	a.stopSpeech()
	if phoneClient {
		a.closePairCamera()
	}
	a.cancelMCPStatus()
	a.closeWork()
	if l.Voice != nil {
		_, _ = l.Voice.Stop()
	}
	l.cancel()
	if l.streamCancel != nil {
		l.streamCancel()
	}
	l.Workbench.close()
	l.Core.close()
	for {
		select {
		case r := <-l.results:
			if r.discard != nil {
				r.discard()
			}
		default:
			goto drained
		}
	}
drained:
	for _, s := range a.Sessions {
		l.Drafts[l.Config.ActiveHost+"/"+s.RemoteID] = s.Draft
	}
	version := l.Store.reserve("drafts.json")
	_ = l.Store.save("drafts.json", version, l.Drafts)
	version = l.Store.reserve("workspace-files.json")
	_ = l.Store.save("workspace-files.json", version, a.fileStateSnapshot())
	version = l.Store.reserve("draft-inputs.json")
	_ = l.Store.save("draft-inputs.json", version, a.captureDraftInputs())
	version = l.Store.reserve("capture-draft.json")
	if !l.Workbench.Capture.ReadError {
		_ = l.Store.save("capture-draft.json", version, a.captureDraftSnapshot())
	}
}

func (a *preview) livePermission() string {
	s := a.current()
	if s.ExternalAgent != "" {
		return "外部权限"
	}
	mode := s.AccessMode
	if mode == "" && s.RemoteID == "" && a.Live != nil {
		mode = str(object(a.Live.Data["permissions"])["default_mode"])
	}
	if mode == "full" {
		return "完全权限"
	}
	return "每次询问"
}

// A local project path must never be reused automatically on another host.
func (l *liveState) workspace() string {
	for _, h := range l.Config.Hosts {
		if h.ID == l.Config.ActiveHost {
			if h.Workspace != "" {
				return h.Workspace
			}
			if h.Local {
				return l.Config.Workspace
			}
			return ""
		}
	}
	return ""
}
