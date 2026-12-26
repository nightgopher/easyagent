package main

import (
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsPage struct {
	ID, Label, Icon, Description, Effect string
	Group                                string
}

// Shared settings UI copy definitions (preventing drift between live and demo views)
const (
	SettingCopyGlobalModelConfig       = "全局模型配置"
	SettingCopyDefaultModel            = "主机默认模型"
	SettingCopyCurrentModel            = "当前会话模型"
	SettingCopyModelNote               = "新建会话使用主机默认模型；会话中单独选择的模型只影响该会话，并在重启后保留。"
	SettingCopyRemoteModelNote         = "模型配置属于服务主机。远程默认模型可通过下拉选择保存为该主机默认模型；会话模型可在对话输入框切换。远程主机的连接配置（提供方、地址、密钥）可在下方「模型连接（远程）」卡片中直接修改。"
	SettingCopyRefreshModels           = "刷新模型"
	SettingCopySaveDefaultModel        = "保存默认模型"
	SettingCopyLocalSource             = "本地模型来源"
	SettingCopyCmdlineMode             = "沿用命令行配置"
	SettingCopyDesktopMode             = "在桌面客户端配置"
	SettingCopyEasyCodeMode            = "EasyCode 飞书登录"
	SettingCopyMagpieProvider          = "Magpie 网关"
	SettingCopyMagpieBaseURL           = "http://127.0.0.1:3425/v1"
	SettingCopyOpenAIProvider          = "OpenAI API Key"
	SettingCopyOpenAIBaseURL           = "https://api.openai.com"
	SettingCopyOpenAIResponsesProvider = "OpenAI Responses"
	SettingCopyDeepSeekProvider        = "DeepSeek"
	SettingCopyDeepSeekBaseURL         = "https://api.deepseek.com/v1"
	SettingCopyCmdlineNote             = "沿用 easyagent.yaml、个人配置文件和 EA_* 环境变量。"
	SettingCopyZhipuProvider           = "智谱 GLM Coding Plan"
	SettingCopyZhipuBaseURL            = "https://open.bigmodel.cn/api/coding/paas/v4"
	SettingCopyVolcProvider            = "火山引擎 Coding Plan"
	SettingCopyVolcBaseURL             = "https://ark.cn-beijing.volces.com/api/coding/v3"
	SettingCopyZhipuModelNote          = "Coding Plan 端点不提供模型目录，检测连接不可用；直接从常用模型选择或手动填写模型 ID。国际版把地址域名换成 api.z.ai。"
)

// zhipuModelPresets 是智谱 GLM Coding Plan 的常用模型；coding 端点没有
// /models 目录，设置页用它替代「检测到的模型」列表。
var zhipuModelPresets = []string{"glm-5.3", "glm-5.3-flash", "glm-4.7", "glm-4.6"}

// Effect badges the page with when its changes take effect: 立即生效,
// 新会话生效 or 需重启核心; empty pages are informational only.
// Workspace pages remain registered for search and deep links only.
const workspaceSearchGroup = "工作区"

var settingsPages = []settingsPage{
	{"general", "常规", "settings", "设置界面语言，管理桌面版本和命令行。", "", "常规与用量"},
	{"shortcuts", "快捷键", "terminal", "自定义对话、导航与工作台快捷键。", "立即生效", "常规与用量"},
	{"usage", "用量统计", "activity", "查看近 30 天 Token 消耗与各会话用量排行。", "", "常规与用量"},
	{"appearance", "外观", "sparkle", "选择适合你的界面配色与背景壁纸。", "立即生效", "外观"},
	{"models", "模型连接", "cpu", "配置对话、任务判断、语音识别、朗读和知识检索使用的模型。", "", "对话助手"},
	{"external-agents", "外部 Agent", "terminal", "管理 Codex、Claude Code、Antigravity 等外部助手，使用各自的账号和额度。", "立即生效", "对话助手"},
	{"steward", "个人管家", "sparkle", "设置管家如何处理任务、分派专家和汇报结果。", "下次派单生效", "个人管家"},
	{"memory-knowledge", "记忆与资料", "book", "分别查看普通对话、管家和专家的记忆，管理知识库来源。", "", "记忆与资料"},
	{"connectors", "连接器", "link", "管理聊天软件、MCP 服务和网页 AI。", "", "连接与设备"},
	{"connections", "运行主机", "laptop", "选择执行任务的电脑，管理本机和远程主机。", "", "连接与设备"},
	{"remote-access", "手机远程访问", "globe", "同一网络可扫码直连，外出时可通过加密中继访问这台电脑。", "立即生效", "连接与设备"},
	{"permissions", "工具权限", "shield", "管理内置工具和默认审批权限。", "新会话生效", "权限"},
	{"experiments", "电脑控制", "wrench", "启用电脑控制工具，配置审批策略与系统权限。", "新会话生效", "权限"},
	{"hooks", "自动触发器", "wrench", "配置任务和工具事件触发的主机命令。", "下次事件生效", "高级"},
	{"workflows", "动态工作流", "activity", "查看多角色协作的运行状态与执行步骤。", "", "高级"},
	{"agents", "专家与专家团", "user", "管理专家和专家团，或从专家市场安装模板。", "下次执行生效", workspaceSearchGroup},
	{"capabilities", "技能", "code", "管理主机上的全局技能，或从市场安装新技能。", "新会话生效", workspaceSearchGroup},
}

var phoneSpeechSettingsPage = settingsPage{"speech", "语音朗读", "play", "选择朗读服务和声音。", "立即生效", "常规与用量"}

type localPreferences struct {
	FavoriteExperts     map[string][]string  `json:"favorite_experts,omitempty"`
	HideFeishuShortcut  bool                 `json:"hide_feishu_shortcut,omitempty"`
	SpeechProvider      string               `json:"speech_provider,omitempty"`
	SpeechAuto          bool                 `json:"speech_auto,omitempty"`
	SpeechVoice         string               `json:"speech_voice,omitempty"`
	SpeechEndpoint      string               `json:"speech_endpoint,omitempty"`
	SpeechModel         string               `json:"speech_model,omitempty"`
	SpeechCustomVoice   string               `json:"speech_custom_voice,omitempty"`
	SpeechHasKey        bool                 `json:"speech_has_key,omitempty"`
	SiliconSpeechModel  string               `json:"silicon_speech_model,omitempty"`
	SiliconSpeechVoice  string               `json:"silicon_speech_voice,omitempty"`
	SiliconSpeechHasKey bool                 `json:"silicon_speech_has_key,omitempty"`
	Language            string               `json:"language"`
	Theme               string               `json:"theme"`
	Accent              string               `json:"accent,omitempty"`
	Zoom                float64              `json:"zoom,omitempty"`
	SidebarNavExpanded  bool                 `json:"sidebar_nav_expanded,omitempty"`
	LarkWatchSeconds    string               `json:"lark_watch_seconds,omitempty"`
	LarkWatchGroups     string               `json:"lark_watch_groups,omitempty"`
	LarkWatch           bool                 `json:"lark_watch,omitempty"`
	Background          wallpaperPreferences `json:"background"`
	WorkbenchWidth      float32              `json:"workbench_width,omitempty"`
	TerminalHeight      float32              `json:"terminal_height,omitempty"`
	Shortcuts           map[string]string    `json:"shortcuts,omitempty"`
	UpdateProxyMode     string               `json:"update_proxy_mode,omitempty"`
	UpdateProxyURL      string               `json:"update_proxy_url,omitempty"`
}
type demoHost struct {
	ID, Name, URL string
	Local         bool
}
type demoServer struct {
	Name, Scope, Transport, Host, Workspace      string
	Config                                       map[string]any
	Enabled, Trusted, Authorized, Expanded, Tool bool
}
type demoSkill struct {
	Name, Title, Description, Category, Content string
	Installed                                   bool
}
type feishuDemoState struct {
	AppID         string
	Saved, Bridge bool
}

// modelForm, hostForm, mcpForm and feishuForm hold one settings page's input
// state each; resetting a form resets the whole struct instead of a hand-kept
// field list. They embed into settingsState, so existing s.Field access keeps
// resolving to the owning form.
type modelForm struct {
	Mode, Provider, BaseURL, Model, APIKey                       string
	Thinking, ReasoningEffort, ThinkingBudget, StreamIdleTimeout string
	ModelCatalogSearch                                           string
	DefaultModelChoice                                           string
	Checked, HasKey                                              bool
}

type modelServicesForm struct {
	JevModel, JevBaseURL, JevAPIKey string
	ASRModel, ASRBaseURL, ASRAPIKey string
	JevKeySet, ASRKeySet, Observe   bool
}

// remoteModelForm holds the 远程主机「模型连接（远程）」card's input state.
type remoteModelForm struct {
	RemoteProvider string
	RemoteBaseURL  string
	RemoteAPIKey   string
	RemoteModel    string
	RemoteKeySet   bool
	RemoteKeyHint  string
}
type hostForm struct {
	EditHost, HostName, HostURL, HostToken string
	RepairCredential                       bool
}
type mcpForm struct {
	AlwaysLoad                                                                         bool
	Workspace, Scope, MCPName, Transport, Command, Args, Variables, URL, Timeout, JSON string
	Description, Cwd                                                                   string
	Advanced, Trust, ProjectTrust, MCPExtra                                            bool
	MCPBase                                                                            map[string]any
}
type feishuForm struct {
	AppID, AppSecret                               string
	Bridge, FeishuSaved, Pairing, QR, QRAuthorized bool
}

type settingsState struct {
	CapabilityHub                      bool
	LastCapability, LastConnector      string
	ModelShowChatGPT                   bool
	ModelTab                           string
	OnboardingPath                     string
	OnboardingForce                    bool
	OnboardingDismissed                bool
	OnboardingCompleted                bool
	DelegationDirty                    bool
	ModelServices, SavedModelServices  modelServicesForm
	ModelServicesLoaded                bool
	SpeechAPIKey                       string
	HookDraft, HookSaved, HookRevision string
	hookForm
	HookBaseline                   hookForm
	HookFormOpen                   bool
	HookEditIndex                  int
	HookEpoch                      uint64
	RelayURL, RelayRegistrationKey string
	DirectAddress                  string
	Business                       businessSettingsState
	Teams                          teamSettingsState
	modelForm
	hostForm
	mcpForm
	feishuForm
	remoteModelForm
	Open                                                                     bool
	Heading                                                                  ui.Element
	HostTokenField                                                           ui.Element
	NoticeVersion                                                            uint64
	Tab, Search, Notice, Error                                               string
	Preferences                                                              localPreferences
	Path                                                                     string
	Host                                                                     int
	Hosts                                                                    []demoHost
	ComputerEnabled                                                          bool
	Approval                                                                 string
	Audit                                                                    []string
	HostFeishu                                                               map[string]feishuDemoState
	Servers                                                                  []*demoServer
	Skills                                                                   []*demoSkill
	SkillQuery, SkillFilter, SkillCategory, SkillDetail                      string
	ConfirmSkill, ConfirmServer, ConfirmScope, ConfirmHost, ConfirmWorkspace string
	ProjectTrustByWorkspace                                                  map[string]bool
	CapabilityTab, LocalSkillQuery                                           string
	MCPEditorOpen                                                            bool
	MCPEditName, MCPImportName, MCPEditError                                 string
	CapturingShortcutID                                                      string
	ShortcutConflict                                                         string
	Confirm                                                                  *nativeConfirmation
}

// newSettings seeds the preview/demo state. Hosts, MCP servers and skills here
// are fixture data for tests and the unconnected preview, not a mirror of any
// real deployment; live pages read from the connected host instead.
func newSettings() settingsState {
	return settingsState{
		Tab: "general", HostFeishu: map[string]feishuDemoState{}, ProjectTrustByWorkspace: map[string]bool{}, Preferences: localPreferences{Language: "中文", Theme: "dark", Zoom: 1, Background: defaultWallpaperPreferences()},
		Hosts:     []demoHost{{"local", localHostName(), "", true}, {"mini", "迷你主机", "http://192.0.2.10:8080", false}},
		hostForm:  hostForm{EditHost: "迷你主机", HostName: "迷你主机", HostURL: "http://192.0.2.10:8080"},
		modelForm: modelForm{Mode: "沿用命令行配置", Provider: "OpenAI 兼容服务 / 网关", BaseURL: "http://localhost:4001", Model: "coding"},
		Approval:  "逐批询问", mcpForm: mcpForm{Workspace: "/demo/easyagent", Scope: "个人", Transport: "stdio", Timeout: "30000"},
		Audit: []string{}, Servers: []*demoServer{{Name: "filesystem-demo", Host: "local", Scope: "个人", Transport: "stdio", Enabled: true, Trusted: true, Tool: true}},
		SkillFilter: "精选", SkillCategory: "全部", Skills: []*demoSkill{
			{"frontend-design", "界面设计", "根据现有设计系统实现界面，并验证布局与交互。", "开发", "## 界面设计\n\n这是预览内置的示例技能，不会下载或写入正式技能目录。\n\n- 对照现有界面。\n- 实现交互与响应式布局。\n- 检查可读性和键盘操作。", false},
			{"code-review", "代码审查", "检查修改中的功能、边界与回归风险。", "开发", "## 代码审查\n\n这是示例说明。\n\n阅读修改，验证边界和回归风险，报告具体问题。", true},
			{"project-notes", "项目记录", "组织项目进度、决策与验证证据。", "效率", "## 项目记录\n\n示例技能：整理项目进度与验证证据。", false},
		},
	}
}
func (a *preview) openSettings(tab string) {
	if a.Live != nil && (a.Live.Loading["business-save"] || a.Live.Loading["model-services-save"]) {
		return
	}
	if a.Live != nil && a.Settings.Tab == "hooks" && a.Live.Loading["hooks-save"] {
		return
	}
	requestedTab := tab
	legacyTeams := tab == "teams"
	// Preserve older internal links while keeping a single settings entry.
	if legacyTeams {
		tab = "agents"
		a.Settings.Business.ExpertTab = "teams"
	}
	if tab == "skillMarket" {
		tab = "capabilities"
		a.Settings.CapabilityTab = "market"
	}
	if tab == "capabilities" {
		search := strings.ToLower(a.Settings.Search)
		if strings.Contains(search, "市场") || strings.Contains(search, "market") || strings.Contains(search, "安装") {
			a.Settings.CapabilityTab = "market"
		} else if a.Settings.CapabilityTab == "" {
			a.Settings.CapabilityTab = "mine"
		}
	}
	if tab == "agents" {
		// Opening the page from settings search for "专家市场" lands on the market tab.
		if s := strings.ToLower(a.Settings.Search); strings.Contains(s, "专家市场") {
			a.Settings.Business.ExpertTab = "market"
			a.Settings.Business.ExpertQuery, a.Settings.Business.ExpertKind, a.Settings.Business.ExpertCategory, a.Settings.Business.ExpertDetail, a.Settings.Business.ExpertHint = "", "", "", "", ""
		} else if strings.Contains(s, "专家团") || strings.Contains(s, "团队") {
			a.Settings.Business.ExpertTab = "teams"
		}
	}
	if a.Live != nil && a.Settings.Open && a.Settings.Tab != tab && a.settingsFormDirty() {
		a.Live.Confirm = &nativeConfirmation{"放弃未保存的修改？", "当前表单有未保存的修改，切换分区会丢弃这些修改。", func() {
			a.discardSettingsForms()
			a.openSettings(requestedTab)
		}}
		return
	}
	if legacyTeams {
		a.Settings.Business.ExpertTab = "mine"
	}
	if a.Live != nil && a.Settings.Tab != tab {
		a.cancelSettingsTransient()
	}
	a.Settings.Open = true
	a.MobileSettingsMenu = false
	focus(a.Settings.Heading)
	a.Settings.Tab = tab
	if tab == "memory-knowledge" && a.Settings.Business.Tab == "" {
		a.Settings.Business.Tab = "profile"
	}
	if !phoneClient && (tab == "agents" || tab == "capabilities") {
		a.Settings.CapabilityHub = true
		a.Settings.Search = ""
	} else if capabilityPage(tab) == "" {
		a.Settings.CapabilityHub = false
	}
	if a.Settings.CapabilityHub {
		a.Settings.LastCapability = tab
		if capabilityPage(tab) == "connectors" {
			a.Settings.LastConnector = tab
		}
	}
	a.Settings.Notice = ""
	a.Settings.Error = ""
	a.ModelMenu = false
	a.PermissionMenu = false
	a.MoreMenu = false
	a.HostMenu = false
	a.ComposerMenu = false
	a.SlashMenu = false
	if a.Live != nil {
		a.loadSettingsPage()
	}
}
func (a *preview) closeSettings() {
	if phoneClient && a.Live != nil && (a.Live.Loading["host-save"] || a.PhonePair.Pending != nil) {
		return
	}
	if phoneClient {
		a.closePairCamera()
	}
	if a.Live != nil && (a.Live.Loading["business-save"] || a.Live.Loading["model-services-save"]) {
		return
	}
	if a.Live != nil && a.Settings.Tab == "hooks" {
		if a.Live.Loading["hooks-save"] {
			return
		}
		if a.Settings.hooksDirty() {
			a.requestConfirmation("放弃未保存的修改？", "返回工作区将丢弃未保存的触发器修改。", func() {
				a.Settings.HookFormOpen = false
				a.Settings.HookDraft = a.Settings.HookSaved
				a.closeSettings()
			})
			return
		}
	}
	if a.Live != nil && a.Settings.Business.dirty() {
		a.businessNavigate(a.closeSettings)
		return
	}
	if a.Live != nil && a.Settings.ModelServicesLoaded && a.Settings.ModelServices != a.Settings.SavedModelServices {
		a.requestConfirmation("放弃未保存的修改？", "当前模型服务设置尚未保存，关闭将丢弃这些修改。", func() {
			a.Settings.ModelServices = a.Settings.SavedModelServices
			a.closeSettings()
		})
		return
	}
	if a.Live != nil && a.Settings.Teams.dirty() {
		a.teamNavigate(a.closeSettings)
		return
	}
	if a.Live != nil && a.Settings.Open && !phoneClient && (a.Settings.Tab == "models" || a.Settings.Tab == "steward" || a.Settings.Tab == "feishu" || a.Settings.Tab == "mcp" && a.Settings.MCPEditorOpen) && a.settingsFormDirty() {
		if a.settingProgress() != "" {
			return
		}
		a.requestConfirmation("放弃未保存的修改？", "返回工作区会丢弃本页尚未保存的内容。", func() { a.discardSettingsForms(); a.closeSettings() })
		return
	}
	if a.Live != nil {
		a.cancelSettingsTransient()
	}
	if a.Settings.CapabilityHub {
		a.Settings.LastCapability = a.Settings.Tab
	}
	a.Settings.CapabilityHub = false
	a.Settings.Open = false
	a.Settings.AppSecret = ""
	a.Settings.APIKey = ""
	a.Settings.SpeechAPIKey = ""
	a.Settings.Business.Embedding = nativeEmbeddingSettings{}
	a.Settings.Business.EmbeddingLoaded = false
	a.Settings.Business.EmbeddingBaseline = ""
	a.Settings.HostToken = ""
	a.ReturnToComposer = !phoneClient
}
func (s *settingsState) page() settingsPage {
	if s.Tab == "web-ai" {
		return settingsPage{"web-ai", "连接器", "link", "在客户端内使用 ChatGPT，或通过 ego-lite 继续调研。两个入口分别登录。", "", "连接与设备"}
	}
	if s.Tab == "mcp" {
		return settingsPage{"mcp", "连接器", "link", "为当前主机接入 MCP 服务，管理信任与授权。", "立即生效", "连接与设备"}
	}
	if s.Tab == "feishu" {
		return settingsPage{"feishu", "飞书机器人", "feishu", "配置应用凭据、查看桥接状态，并完成私聊配对。", "立即生效", "连接与设备"}
	}
	if s.Tab == phoneSpeechSettingsPage.ID {
		return phoneSpeechSettingsPage
	}
	for _, p := range settingsPages {
		if p.ID == s.Tab {
			return p
		}
	}
	if s.Tab == "skillMarket" {
		for _, p := range settingsPages {
			if p.ID == "capabilities" {
				return p
			}
		}
	}
	return settingsPages[0]
}

const mcpSearchTerms = " mcp 工具 mcp工具 mcp 服务 mcp服务 mcp server 工具服务 stdio sse 扩展 "

const webSearchTerms = "网页 ai 网页调研 chatgpt ego-lite"

func settingsNavTarget(id, search string) string {
	q := strings.TrimSpace(strings.ToLower(search))
	if !phoneClient && id == "connectors" && q != "" && strings.Contains(webSearchTerms, q) {
		return "web-ai"
	}
	if id == "connectors" && q != "" && strings.Contains(mcpSearchTerms, q) {
		return "mcp"
	}
	return id
}

// settingsPageMatches reports whether a settings page matches the sidebar
// search by label, description or id; an empty query matches everything.
func settingsPageMatches(p settingsPage, search string) bool {
	search = strings.TrimSpace(strings.ToLower(search))
	if search == "" {
		return true
	}
	text := strings.ToLower(p.Label + p.Description + p.ID + p.Group + " " + english[p.Label] + " " + english[p.Group])
	// Extra aliases so common synonyms reach the right page from settings search.
	switch p.ID {
	case "capabilities":
		text += " 技能市场 市场 market 安装技能"
	case "agents":
		text += " 业务 agent 专家市场 market 安装专家 专家团 团队 协作 委派"
	case "appearance":
		text += " 背景 壁纸 图片 模糊 wallpaper background blur"
	case "general":
		text += " 语言 版本 更新 language update"
	case "shortcuts":
		text += " 按键 热键 改键 keyboard hotkeys shortcuts"
	case "steward":
		text += " 管家 委派偏好 自动委派 并行 专家分派 初审 验收 自动汇总 通知 重试"
	case "usage":
		text += " token 消耗 统计 排行"
	case "connections":
		text += " 远程主机 添加主机 host remote"
	case "remote-access":
		text += " 手机 配对 中继 直连 二维码 局域网 wifi tailscale pair relay"
	case "models":
		text += " chatgpt asr tts embedding api key 推理强度 思考预算 流空闲超时 供应商 provider 模型服务 网关 codex"
	case "permissions":
		text += " 审批 批准 自动执行 approval"
	case "hooks":
		text += " 钩子 事件钩子 触发器 自动化"
	case "experiments":
		text += " 屏幕 操控 computer use 桌面控制"
	case "connectors":
		text += webSearchTerms + " " + mcpSearchTerms + " 飞书 feishu im 聊天软件 机器人 lark 桥接 扫码 配对 私聊 接待 飞书配对"
	case "teams":
		text += " 团队 协作 委派"
	case "memory-knowledge":
		text += " 知识库 记忆与知识 记忆 检索 来源 agent 普通对话 用户偏好 资料"
	}
	return strings.Contains(text, search)
}
func (s *settingsState) host() demoHost { return s.Hosts[min(s.Host, len(s.Hosts)-1)] }

// applyRemoteProviderSettings copies a GET/PUT /settings/provider response
// into the 远程「模型连接」card's input state. The API key is never echoed:
// the response only carries whether one is saved plus a masked hint.
func (s *settingsState) applyRemoteProviderSettings(v any) {
	m := object(v)
	provider := str(m["provider"])
	if provider != "magpie" && provider != "openai-responses" && provider != "openai" && provider != "anthropic" {
		provider = "openai"
	}
	s.RemoteProvider = provider
	s.RemoteBaseURL = str(m["base_url"])
	s.RemoteModel = str(m["model"])
	s.RemoteKeySet, _ = m["api_key_set"].(bool)
	s.RemoteKeyHint = str(m["api_key_hint"])
	s.RemoteAPIKey = ""
}
func (s *settingsState) message(value string) { s.Notice = value; s.Error = ""; s.NoticeVersion++ }
func validServiceURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}
func (s *settingsState) saveHost() {
	if strings.TrimSpace(s.HostName) == "" || !validServiceURL(s.HostURL) {
		s.Error = "请填写名称和有效的 HTTP(S) 服务地址。"
		return
	}
	for i, h := range s.Hosts {
		if !h.Local && h.Name == s.EditHost {
			s.Hosts[i].Name = strings.TrimSpace(s.HostName)
			s.Hosts[i].URL = strings.TrimSpace(s.HostURL)
			s.selectHost(i)
			s.EditHost = s.Hosts[i].Name
			s.HostToken = ""
			s.message("演示连接配置已保存，未连接真实服务。")
			return
		}
	}
	h := demoHost{ID: "preview-" + strconv.Itoa(len(s.Hosts)), Name: strings.TrimSpace(s.HostName), URL: strings.TrimSpace(s.HostURL)}
	s.Hosts = append(s.Hosts, h)
	s.selectHost(len(s.Hosts) - 1)
	s.EditHost = h.Name
	s.HostToken = ""
	s.message("演示连接配置已保存，未连接真实服务。")
}
func (s *settingsState) checkModel() {
	s.Checked = false
	if s.Mode == "在桌面客户端配置" && (!validServiceURL(s.BaseURL) || strings.TrimSpace(s.Model) == "") {
		s.Error = "请填写有效的服务地址和默认模型。"
		return
	}
	s.Checked = true
	s.message("演示检测已完成：显示示例模型目录，没有发出网络请求。")
}
func (s *settingsState) mcpConfig() (map[string]any, error) {
	if s.Advanced {
		entry, _, err := s.selectedMCPImport()
		if err != nil {
			return nil, err
		}
		return entry.Config, validateMCPImport(entry.Config, s.MCPEditName != "")
	}
	config, err := s.mcpFormConfig()
	if err != nil {
		return nil, err
	}
	return config, validateMCPForm(config, s.MCPEditName != "")
}

func (s *settingsState) mcpFormConfig() (map[string]any, error) {
	config := map[string]any{}
	for k, v := range s.MCPBase {
		config[k] = v
	}
	for _, key := range []string{"command", "args", "url", "httpUrl", "timeout", "cwd", "description"} {
		delete(config, key)
		if value, exists := s.MCPBase[key]; exists && value == nil {
			config[key] = nil
		}
	}
	transport := s.Transport
	if transport == "" {
		transport = "http"
	}
	config["type"], config["trust"] = transport, s.Trust
	config["alwaysLoad"] = s.AlwaysLoad
	if transport == "stdio" {
		if strings.TrimSpace(s.Command) != "" {
			config["command"] = strings.TrimSpace(s.Command)
		}
		if s.Args != "" {
			config["args"] = strings.Split(s.Args, "\n")
		} else if args := list(s.MCPBase["args"]); len(args) == 1 && args[0] == "" {
			config["args"] = []string{""}
		} else if s.MCPBase["args"] != nil {
			config["args"] = []string{}
		}
		if s.Cwd != "" {
			config["cwd"] = s.Cwd
		}
	} else if s.URL != "" {
		if !validServiceURL(s.URL) {
			return nil, errors.New("请输入有效 HTTP(S) 地址")
		}
		config["url"] = s.URL
		if s.MCPEditName != "" || s.MCPBase["httpUrl"] != nil {
			// Updating the URL also replaces the alternate spelling in saved configs.
			config["httpUrl"] = nil
		}
	}
	key := "env"
	if transport != "stdio" {
		key = "headers"
	}
	vars := map[string]string{}
	for _, line := range strings.Split(s.Variables, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, errors.New("每行使用 KEY=VALUE 格式")
		}
		vars[strings.TrimSpace(k)] = v
	}
	if len(vars) > 0 || s.MCPBase[key] != nil {
		config[key] = vars
	}
	if s.Timeout != "" {
		n, err := strconv.Atoi(s.Timeout)
		if err != nil || n < 0 {
			return nil, errors.New("超时须为非负整数毫秒")
		}
		config["timeout"] = n
	}
	if s.Description != "" || s.MCPEditName != "" {
		config["description"] = s.Description
	}
	return config, nil
}
func (s *settingsState) saveMCP() {
	if strings.TrimSpace(s.MCPName) == "" {
		s.Error = "请输入服务名称"
		return
	}
	if s.Scope == "项目" && strings.TrimSpace(s.Workspace) == "" {
		s.Error = "项目配置需要工作区路径"
		return
	}
	config, err := s.mcpConfig()
	if err != nil {
		s.Error = err.Error()
		return
	}
	transport := "stdio"
	if _, ok := config["url"]; ok {
		transport = "http"
	}
	trusted, _ := config["trust"].(bool)
	for _, server := range s.Servers {
		if server.Name == strings.TrimSpace(s.MCPName) && server.Scope == s.Scope && server.Host == s.host().ID && (s.Scope != "项目" || server.Workspace == s.Workspace) {
			server.Config = config
			server.Transport = transport
			server.Trusted = trusted
			server.Enabled = true
			s.message("MCP 演示配置已保存，未启动工具服务。")
			return
		}
	}
	s.Servers = append(s.Servers, &demoServer{Name: strings.TrimSpace(s.MCPName), Host: s.host().ID, Config: config, Workspace: s.Workspace, Scope: s.Scope, Transport: transport, Enabled: true, Trusted: trusted, Tool: true})
	s.JSON = ""
	s.Variables = ""
	s.message("MCP 演示配置已保存，未启动工具服务。")
}
func (s *settingsState) loadPreferences(path string) {
	s.Path = path
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	prefs := localPreferences{Background: defaultWallpaperPreferences()}
	if json.Unmarshal(b, &prefs) == nil && (prefs.Theme == "dark" || prefs.Theme == "light" || prefs.Theme == "system") && (prefs.Language == "中文" || prefs.Language == "English") {
		prefs.Accent = normalizeAccent(prefs.Accent)
		prefs.Zoom = normalizeZoom(prefs.Zoom)
		prefs.Background = normalizeWallpaper(prefs.Background)
		s.Preferences = prefs
		for id, keys := range prefs.Shortcuts {
			for i := range nativeShortcuts {
				if nativeShortcuts[i].ID == id && keys != "" {
					nativeShortcuts[i].Keys = keys
				}
			}
		}
	}
}
func (s *settingsState) savePreferences() bool {
	if s.Path == "" {
		return true
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		s.Error = err.Error()
		return false
	}
	b, _ := json.MarshalIndent(s.Preferences, "", "  ")
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		s.Error = err.Error()
		return false
	}
	if err := os.Rename(tmp, s.Path); err != nil {
		s.Error = err.Error()
		return false
	}
	s.Error = ""
	return true
}
func normalizeZoom(z float64) float64 {
	if z <= 0 || math.IsNaN(z) || math.IsInf(z, 0) {
		return 1
	}
	z = math.Round(z*20) / 20
	if z < 0.8 {
		return 0.8
	}
	if z > 1.5 {
		return 1.5
	}
	return z
}

func normalizeAccent(accent string) string {
	if accent == "mono" {
		return "mono"
	}
	return ""
}

func previewTheme(base *ui.Theme, prefs localPreferences) ui.Theme {
	t := *base
	dark := prefs.Theme == "dark" || (prefs.Theme == "system" && base.Dark)
	mono := normalizeAccent(prefs.Accent) == "mono"
	t.Dark = dark
	t.Radius = 6
	switch {
	case dark && mono:
		t.Background = style.Hex("#0e1014")
		t.Surface = style.Hex("#14171c")
		t.SurfaceHover = style.Hex("#1b1f26")
		t.SurfacePressed = style.Hex("#1b1f26")
		t.Text = style.Hex("#f3f5f8")
		t.TextMuted = style.Hex("#98a0ad")
		t.Border = style.Hex("#ffffff").Alpha(.09)
		t.Accent = style.Hex("#e4eaf2")
		t.AccentText = style.Hex("#0e1116")
		t.AccentHover = style.Hex("#ffffff")
	case dark:
		t.Background = bg
		t.Surface = elevated
		t.SurfaceHover = raised
		t.SurfacePressed = raised
		t.Text = ink
		t.TextMuted = muted
		t.Border = line
		t.Accent = accent
		t.AccentText = style.Hex("#081a17")
		t.AccentHover = style.Hex("#6ee7b7")
	case mono:
		t.Background = style.Hex("#fafafa")
		t.Surface = style.Hex("#f2f3f5")
		t.SurfaceHover = style.Hex("#e9ebee")
		t.SurfacePressed = style.Hex("#e0e3e7")
		t.Text = style.Hex("#171a1f")
		t.TextMuted = style.Hex("#525a66")
		t.Border = style.Hex("#d8dce2")
		t.Accent = style.Hex("#1f242d")
		t.AccentText = style.Hex("#ffffff")
		t.AccentHover = style.Hex("#343b48")
	default:
		t.Background = style.Hex("#f8fbfa")
		t.Surface = style.Hex("#eef5f2")
		t.SurfaceHover = style.Hex("#e8f1ed")
		t.SurfacePressed = style.Hex("#e1eee8")
		t.Text = style.Hex("#16342e")
		t.TextMuted = style.Hex("#385c50")
		t.Border = style.Hex("#cadbd3")
		t.Accent = style.Hex("#087f78")
		t.AccentText = style.Hex("#ffffff")
		t.AccentHover = style.Hex("#09685f")
	}
	if prefs.Background.Source != "" && prefs.Background.Strength > 0 {
		switch {
		case dark && mono:
			t.TextMuted = style.Hex("#cfd5df")
		case dark:
			t.TextMuted = style.Hex("#cdd7d3")
		case mono:
			t.TextMuted = style.Hex("#2d333b")
		default:
			t.TextMuted = style.Hex("#234237")
		}
	}
	t.Selection = t.Accent.Alpha(.20)
	t.Focus = t.Accent.Alpha(.36)
	return t
}

func (s *settingsState) selectHost(index int) {
	if index == s.Host {
		return
	}
	s.HostFeishu[s.host().ID] = feishuDemoState{s.AppID, s.FeishuSaved, s.Bridge}
	s.Host = index
	saved := s.HostFeishu[s.host().ID]
	s.AppID, s.FeishuSaved, s.Bridge = saved.AppID, saved.Saved, saved.Bridge
	s.AppSecret, s.APIKey, s.MCPName, s.JSON, s.Variables = "", "", "", "", ""
	s.Pairing, s.QR, s.QRAuthorized, s.ProjectTrust = false, false, false, false
	s.MCPBase = nil
	s.message("已切换演示主机，没有连接真实服务。")
}

var (
	composerSurfaceColor     = style.LightDark(style.Hex("#e7efeb").Alpha(.82), style.Hex("#1a2b29").Alpha(.78))
	composerMonoSurfaceColor = style.LightDark(style.Hex("#f2f3f5").Alpha(.82), style.Hex("#12151b").Alpha(.74))
	searchSurfaceColor       = style.LightDark(style.Hex("#e7efeb"), style.Hex("#0e1112"))
	searchMonoSurfaceColor   = style.LightDark(style.Hex("#eceef1"), style.Hex("#0b0d11"))
)

func (a *preview) composerSurface() style.Color {
	if normalizeAccent(a.Settings.Preferences.Accent) == "mono" {
		return composerMonoSurfaceColor
	}
	return composerSurfaceColor
}

func (a *preview) searchSurface() style.Color {
	if normalizeAccent(a.Settings.Preferences.Accent) == "mono" {
		return searchMonoSurfaceColor
	}
	return searchSurfaceColor
}

func composerSurface() style.Color { return composerSurfaceColor }

func searchSurface() style.Color { return searchSurfaceColor }

func (a *preview) requestConfirmation(title, detail string, action func()) {
	conf := &nativeConfirmation{Title: title, Description: detail, Action: action}
	if a.Live != nil {
		a.Live.Confirm = conf
	} else {
		a.Settings.Confirm = conf
	}
}

func (a *preview) canResetPageDefaults(pageID string) bool {
	if a.Live != nil && pageID == "mcp" {
		return false
	}
	switch pageID {
	case "general", "appearance", "models", "experiments", "mcp", "feishu":
		return true
	default:
		return false
	}
}

func (a *preview) resetPageDefaults(pageID string) {
	s := &a.Settings
	switch pageID {
	case "general":
		a.requestConfirmation(
			"恢复常规默认设置？",
			"将重置以下项：\n• 界面语言恢复为「中文」\n• 所有自定义快捷键恢复为默认绑定",
			func() {
				s.Preferences.Language = "中文"
				a.resetAllShortcuts()
				s.Preferences.Shortcuts = make(map[string]string)
				s.savePreferences()
				a.syncNativeLocale()
				s.message("常规设置已恢复默认。")
			},
		)
	case "appearance":
		a.requestConfirmation(
			"恢复外观默认设置？",
			"将重置以下项：\n• 配色主题恢复为「青夜 (dark)」\n• 背景恢复为纯色并移除导入的图片",
			func() {
				oldTheme, oldAccent := s.Preferences.Theme, s.Preferences.Accent
				s.Preferences.Theme = "dark"
				s.Preferences.Accent = ""
				if !a.setWallpaperPreferences(defaultWallpaperPreferences()) {
					s.Preferences.Theme, s.Preferences.Accent = oldTheme, oldAccent
					return
				}
				a.Wallpaper.generation++
				a.Wallpaper.Error = ""
				s.message("外观设置已恢复默认。")
			},
		)
	case "models":
		a.requestConfirmation(
			"恢复模型连接默认设置？",
			"将重置以下项：\n• 本地模型来源重置为「沿用命令行配置」\n• 清空桌面填写的模型服务地址、模型与思考配置",
			func() {
				s.Mode = "沿用命令行配置"
				s.Provider = "OpenAI 兼容服务 / 网关"
				s.BaseURL = "http://localhost:4001"
				s.Model = "coding"
				s.APIKey = ""
				s.Thinking = ""
				s.ReasoningEffort = ""
				s.ThinkingBudget = ""
				s.StreamIdleTimeout = ""
				s.DefaultModelChoice = ""
				if a.Live != nil {
					a.clearModelCheck()
				}
				s.message("模型连接设置已恢复默认。")
			},
		)
	case "experiments":
		a.requestConfirmation(
			"恢复电脑控制默认设置？",
			"将重置以下项：\n• 停用电脑控制工具\n• 审批策略恢复为「逐批询问」",
			func() {
				s.ComputerEnabled = false
				s.Approval = "逐批询问"
				if a.Live != nil {
					a.operation("computer-save", "POST", "/computer/settings", map[string]any{"enabled": false, "approval_policy": "ask"}, func(v any) {
						a.Live.Data["computer"] = v
					})
				}
				s.message("电脑控制设置已恢复默认。")
			},
		)
	case "mcp":
		a.requestConfirmation(
			"恢复 MCP 编辑表单默认设置？",
			"将重置以下项：\n• 清空当前正在编辑的 MCP 服务表单\n• 传输方式重置为 stdio、超时时间重置为 30000ms",
			func() {
				s.mcpForm = mcpForm{Workspace: s.Workspace, Scope: "个人", Transport: "stdio", Timeout: "30000"}
				s.message("MCP 编辑表单已恢复默认。")
			},
		)
	case "feishu":
		a.requestConfirmation(
			"清空飞书配置输入？",
			"将重置以下项：\n• 清空当前填写的 App ID 与 App Secret\n• 取消进行中的扫码授权",
			func() {
				s.AppID = ""
				s.AppSecret = ""
				s.QR = false
				s.QRAuthorized = false
				s.Pairing = false
				s.message("飞书配置输入已清空。")
			},
		)
	}
}
