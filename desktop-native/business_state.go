package main

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type nativeKnowledgeBinding struct {
	SourceID string `json:"source_id"`
	Access   string `json:"access"`
}
type nativeBusinessAgent struct {
	ID            string                   `json:"id"`
	Name          string                   `json:"name"`
	Instructions  string                   `json:"instructions"`
	Model         string                   `json:"model"`
	Workspace     string                   `json:"workspace"`
	Tools         []string                 `json:"tools"`
	Skills        []string                 `json:"skills"`
	Knowledge     []nativeKnowledgeBinding `json:"knowledge"`
	MemoryEnabled bool                     `json:"memory_enabled"`
	Disabled      bool                     `json:"disabled"`
	Version       int64                    `json:"version"`
}
type nativeKnowledgeSource struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Directories []string `json:"directories"`
	Writable    bool     `json:"writable"`
	Disabled    bool     `json:"disabled"`
	Version     int64    `json:"version"`
	Available   bool     `json:"available"`
	Problem     string   `json:"problem"`
}
type nativeAgentMemory struct {
	ID            string `json:"id"`
	AgentID       string `json:"agent_id"`
	Key           string `json:"key"`
	Content       string `json:"content"`
	Scope         string `json:"scope"`
	Workspace     string `json:"workspace"`
	ExpiresAt     string `json:"expires_at"`
	SourceKind    string `json:"source_kind"`
	SourceSession string `json:"source_session"`
	UpdatedAt     string `json:"updated_at"`
	Version       int64  `json:"version"`
	Expired       bool   `json:"expired"`
}
type nativeExpertText struct {
	Zh string `json:"zh"`
	En string `json:"en"`
}
type nativeExpertTemplate struct {
	ID           string             `json:"id"`
	Kind         string             `json:"kind"`
	Category     string             `json:"category"`
	Icon         string             `json:"icon"`
	Name         nativeExpertText   `json:"name"`
	Description  nativeExpertText   `json:"description"`
	Instructions nativeExpertText   `json:"instructions"`
	Roles        nativeExpertText   `json:"roles"`
	Leader       string             `json:"leader"`
	Members      []string           `json:"members"`
	Skills       []string           `json:"skills"`
	Tags         []nativeExpertText `json:"tags"`
}
type nativeExpertInstallRecord struct {
	TemplateID string   `json:"template_id"`
	Kind       string   `json:"kind"`
	AgentIDs   []string `json:"agent_ids"`
	TeamID     string   `json:"team_id"`
}
type nativeEmbeddingSettings struct {
	Enabled  bool   `json:"enabled"`
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key,omitempty"`
	HasKey   bool   `json:"has_key"`
}

type businessSettingsState struct {
	Embedding                                                                       nativeEmbeddingSettings
	EmbeddingLoaded                                                                 bool
	EmbeddingBaseline                                                               string
	AgentEditor, SourceEditor, MemoryEditor, Publishing                             bool
	Agent                                                                           nativeBusinessAgent
	Source                                                                          nativeKnowledgeSource
	Memory                                                                          nativeAgentMemory
	Baseline, ExtraTools, SkillNames, Directories                                   string
	Tab, AgentQuery, AgentEditorTab, MemoryAgentID, MemoryQuery, AppliedMemoryQuery string
	MemoryOffset                                                                    int
	BrowseSourceID, KnowledgeQuery, DocumentPath                                    string
	PublishSourceID, PublishDirectory, PublishTitle, PublishContent                 string
	// Expert market tab state: ExpertTab is "" or "mine" (agents and teams) vs
	// "market" (remote expert catalog); the rest drive market filters.
	ExpertTab, ExpertKind, ExpertCategory, ExpertDetail, ExpertHint string
	ExpertQuery                                                     string
}

var businessBaseTools = []string{"read", "write", "ask_user_question", "local_time", "search_tools", "web_fetch", "web_search", "host_work_search", "host_session_search", "host_agents_list", "host_work_close"}
var businessDefaultTools = []string{"read", "write", "ask_user_question", "local_time", "search_tools"}

func businessDecode[T any](v any) T {
	var out T
	b, _ := json.Marshal(v)
	_ = json.Unmarshal(b, &out)
	return out
}
func businessLines(v string) []string {
	out := []string{}
	for _, name := range strings.FieldsFunc(v, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' || r == '，' }) {
		name = strings.TrimSpace(name)
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}
func (s *businessSettingsState) snapshot() string {
	var v any
	switch {
	case s.MemoryEditor:
		v = s.Memory
	case s.Publishing:
		v = []string{s.PublishSourceID, s.PublishDirectory, s.PublishTitle, s.PublishContent}
	case s.AgentEditor:
		v = struct {
			Agent         nativeBusinessAgent
			Extra, Skills string
		}{s.Agent, s.ExtraTools, s.SkillNames}
	case s.SourceEditor:
		v = struct {
			Source      nativeKnowledgeSource
			Directories string
		}{s.Source, s.Directories}
	}
	b, _ := json.Marshal(v)
	return string(b)
}
func (s *businessSettingsState) embeddingSnapshot() string {
	b, _ := json.Marshal([]any{s.Embedding.Enabled, s.Embedding.Endpoint, s.Embedding.Model})
	return string(b)
}
func (s *businessSettingsState) setEmbedding(v any) {
	s.Embedding = businessDecode[nativeEmbeddingSettings](v)
	s.EmbeddingLoaded = true
	s.EmbeddingBaseline = s.embeddingSnapshot()
}
func (s *businessSettingsState) dirty() bool {
	return strings.TrimSpace(s.Embedding.APIKey) != "" || (s.EmbeddingLoaded && s.embeddingSnapshot() != s.EmbeddingBaseline) || (s.AgentEditor || s.SourceEditor || s.MemoryEditor || s.Publishing) && s.snapshot() != s.Baseline
}
func (s *businessSettingsState) closeEditors() {
	s.Embedding = nativeEmbeddingSettings{}
	s.EmbeddingLoaded = false
	s.EmbeddingBaseline = ""
	s.AgentEditor = false
	s.AgentEditorTab = ""
	s.SourceEditor = false
	s.MemoryEditor = false
	s.Publishing = false
	s.Baseline = ""
}
func (s *businessSettingsState) closeMemorySubEditor() {
	s.MemoryEditor = false
	s.Publishing = false
	if s.AgentEditor {
		s.Baseline = s.snapshot()
	} else {
		s.Baseline = ""
	}
}
func (a *preview) businessNavigate(next func()) {
	if a.Live.Loading["business-save"] {
		return
	}
	if a.Settings.Business.dirty() {
		a.Live.Confirm = &nativeConfirmation{"放弃未保存的修改？", "当前修改尚未保存，继续将丢弃这些修改。", func() { a.Settings.Business.closeEditors(); next() }}
		return
	}
	next()
}
func (a *preview) businessAgents() []nativeBusinessAgent {
	return businessDecode[[]nativeBusinessAgent](object(a.Live.Data["business-agents"])["agents"])
}
func (a *preview) knowledgeSources() []nativeKnowledgeSource {
	return businessDecode[[]nativeKnowledgeSource](object(a.Live.Data["knowledge-sources"])["sources"])
}
func (a *preview) businessAgentName(id string) string {
	for _, v := range a.businessAgents() {
		if v.ID == id {
			return v.Name
		}
	}
	if id == desktopStewardID {
		return "个人管家"
	}
	return id
}
func (a *preview) refreshBusiness() {
	a.resource("business-agents", "/agents")
	a.resource("knowledge-sources", "/knowledge/sources")
	a.resource("companions", "/companions")
}
func (a *preview) editBusinessAgent(v nativeBusinessAgent) {
	delete(a.Live.ResourceErrors, "business-save")
	s := &a.Settings.Business
	s.closeEditors()
	s.AgentEditor = true
	s.AgentEditorTab = "basic"
	if v.ID == "" {
		v.Tools = slices.Clone(businessDefaultTools)
		v.Skills = []string{}
		v.Knowledge = []nativeKnowledgeBinding{}
		v.MemoryEnabled = true
	}
	s.Agent = v
	s.ExtraTools = ""
	for _, tool := range v.Tools {
		if !slices.Contains(businessBaseTools, tool) {
			s.ExtraTools += tool + "\n"
		}
	}
	s.SkillNames = strings.Join(v.Skills, "\n")
	s.Baseline = s.snapshot()
	a.loadLocalSkills()
}
func (a *preview) editBusinessAgentMemory(v nativeBusinessAgent) {
	a.editBusinessAgent(v)
	a.openAgentEditorMemoryTab()
}
func (a *preview) openAgentEditorMemoryTab() {
	s := &a.Settings.Business
	if !s.AgentEditor || s.Agent.ID == "" {
		return
	}
	s.AgentEditorTab = "memory"
	s.MemoryEditor = false
	s.Publishing = false
	s.MemoryAgentID = s.Agent.ID
	s.MemoryQuery = ""
	s.AppliedMemoryQuery = ""
	s.MemoryOffset = 0
	s.Baseline = s.snapshot()
	delete(a.Live.Data, "agent-memories")
	a.loadAgentMemories()
}
func (a *preview) switchAgentEditorTab(tab string) {
	s := &a.Settings.Business
	if !s.AgentEditor || s.Agent.ID == "" {
		return
	}
	current := s.AgentEditorTab
	if current == "" {
		current = "basic"
	}
	if current == tab {
		return
	}
	if tab == "memory" {
		if s.dirty() {
			saved := s.Agent
			for _, ag := range a.businessAgents() {
				if ag.ID == s.Agent.ID {
					saved = ag
					break
				}
			}
			a.Live.Confirm = &nativeConfirmation{"放弃未保存的修改？", "当前修改尚未保存，继续将丢弃这些修改。", func() {
				a.editBusinessAgentMemory(saved)
			}}
			return
		}
		a.openAgentEditorMemoryTab()
		return
	}
	if s.MemoryEditor || s.Publishing {
		if s.dirty() {
			a.Live.Confirm = &nativeConfirmation{"放弃未保存的修改？", "当前修改尚未保存，继续将丢弃这些修改。", func() {
				s.closeMemorySubEditor()
				s.AgentEditorTab = "basic"
			}}
			return
		}
		s.closeMemorySubEditor()
	}
	s.AgentEditorTab = "basic"
	s.Baseline = s.snapshot()
}
func (a *preview) cancelBusinessEditor() {
	s := &a.Settings.Business
	if s.AgentEditor && s.AgentEditorTab == "memory" && (s.MemoryEditor || s.Publishing) {
		if a.Live.Loading["business-save"] {
			return
		}
		if s.dirty() {
			a.Live.Confirm = &nativeConfirmation{"放弃未保存的修改？", "当前修改尚未保存，继续将丢弃这些修改。", func() { s.closeMemorySubEditor() }}
			return
		}
		s.closeMemorySubEditor()
		return
	}
	a.businessNavigate(func() { s.closeEditors() })
}
func (a *preview) saveBusinessAgent() {
	s := &a.Settings.Business
	v := s.Agent
	v.Tools = []string{}
	for _, name := range businessBaseTools {
		if slices.Contains(s.Agent.Tools, name) {
			v.Tools = append(v.Tools, name)
		}
	}
	for _, name := range businessLines(s.ExtraTools) {
		if !slices.Contains(v.Tools, name) {
			v.Tools = append(v.Tools, name)
		}
	}
	v.Skills = businessLines(s.SkillNames)
	if v.Knowledge == nil {
		v.Knowledge = []nativeKnowledgeBinding{}
	}
	method, path := "POST", "/agents"
	if v.ID != "" {
		method, path = "PUT", "/agents/"+url.PathEscape(v.ID)
	}
	a.operation("business-save", method, path, v, func(any) {
		s.closeEditors()
		a.Settings.message("Agent 已保存；权限与说明将在下次执行时生效。")
		a.refreshBusiness()
	})
}
func (a *preview) editKnowledgeSource(v nativeKnowledgeSource) {
	delete(a.Live.ResourceErrors, "business-save")
	s := &a.Settings.Business
	s.closeEditors()
	s.SourceEditor = true
	if len(v.Directories) == 0 {
		v.Directories = []string{"."}
	}
	s.Source = v
	s.Directories = strings.Join(v.Directories, "\n")
	s.Baseline = s.snapshot()
}
func (a *preview) saveKnowledgeSource() {
	s := &a.Settings.Business
	v := s.Source
	body := map[string]any{"id": v.ID, "name": v.Name, "path": v.Path, "directories": businessLines(s.Directories), "writable": v.Writable, "disabled": v.Disabled, "version": v.Version}
	method, path := "POST", "/knowledge/sources"
	if v.ID != "" {
		method, path = "PUT", path+"/"+url.PathEscape(v.ID)
	}
	a.operation("business-save", method, path, body, func(any) {
		s.closeEditors()
		a.Settings.message("知识来源已保存。可检查目录与检索结果后绑定给 Agent。")
		a.refreshBusiness()
	})
}
func (a *preview) deleteKnowledgeSource(id string) {
	if id == "" {
		return
	}
	s := &a.Settings.Business
	a.operation("business-delete-source", "DELETE", "/knowledge/sources/"+url.PathEscape(id), nil, func(any) {
		if s.Source.ID == id {
			s.closeEditors()
		}
		if s.BrowseSourceID == id {
			s.BrowseSourceID = ""
			s.DocumentPath = ""
		}
		a.Settings.message("已移除知识来源（原始目录与文件未改动）。")
		a.refreshBusiness()
	})
}
func (a *preview) loadAgentMemories() {
	s := &a.Settings.Business
	if s.MemoryAgentID == "" {
		return
	}
	a.resource("agent-memories", "/agents/"+url.PathEscape(s.MemoryAgentID)+"/memories"+query(map[string]string{"q": s.AppliedMemoryQuery, "offset": strconv.Itoa(s.MemoryOffset)}))
}
func (a *preview) selectMemoryAgent(id string) {
	s := &a.Settings.Business
	s.closeEditors()
	s.MemoryAgentID = id
	s.MemoryQuery, s.AppliedMemoryQuery = "", ""
	s.MemoryOffset = 0
	const key = "agent-memories"
	l := a.Live
	delete(l.Data, key)
	if id == "" || id == desktopStewardID && !slices.ContainsFunc(a.businessAgents(), func(v nativeBusinessAgent) bool { return v.ID == id }) {
		// Invalidate an outstanding response even when the new owner does not exist yet.
		l.Versions[key]++
		delete(l.Loading, key)
		delete(l.ResourceErrors, key)
		return
	}
	a.loadAgentMemories()
}
func (a *preview) editAgentMemory(v nativeAgentMemory) {
	delete(a.Live.ResourceErrors, "business-save")
	s := &a.Settings.Business
	if s.AgentEditor && s.AgentEditorTab == "memory" {
		s.closeMemorySubEditor()
	} else {
		s.closeEditors()
	}
	s.MemoryEditor = true
	if v.Scope == "" {
		v.Scope = "agent"
	}
	s.Memory = v
	s.Baseline = s.snapshot()
}
func (a *preview) saveAgentMemory() {
	s := &a.Settings.Business
	m := s.Memory
	path := "/agents/" + url.PathEscape(s.MemoryAgentID) + "/memories"
	method := "POST"
	if m.ID != "" {
		method = "PUT"
		path += "/" + url.PathEscape(m.ID)
	}
	body := map[string]any{"key": m.Key, "content": m.Content, "scope": m.Scope, "expires_at": m.ExpiresAt, "version": m.Version}
	a.operation("business-save", method, path, body, func(any) { s.closeMemorySubEditor(); a.Settings.message("记忆已保存。"); a.loadAgentMemories() })
}
func (a *preview) deleteAgentMemory(m nativeAgentMemory) {
	id := a.Settings.Business.MemoryAgentID
	a.Live.Confirm = &nativeConfirmation{"删除这条记忆？", m.Key + "：" + m.Content, func() {
		a.operation("business-save", "DELETE", "/agents/"+url.PathEscape(id)+"/memories/"+url.PathEscape(m.ID), map[string]any{"version": m.Version}, func(any) { a.loadAgentMemories() })
	}}
}
func (a *preview) browseKnowledge(id string) {
	s := &a.Settings.Business
	s.BrowseSourceID = id
	s.KnowledgeQuery = ""
	s.DocumentPath = ""
	delete(a.Live.Data, "knowledge-results")
	a.searchBusinessKnowledge()
}
func (a *preview) searchBusinessKnowledge() {
	s := &a.Settings.Business
	a.resource("knowledge-results", "/knowledge/sources/"+url.PathEscape(s.BrowseSourceID)+"/search"+query(map[string]string{"q": s.KnowledgeQuery}))
}
func (a *preview) writableMemorySources() []nativeKnowledgeSource {
	out := []nativeKnowledgeSource{}
	id := a.Settings.Business.MemoryAgentID
	for _, v := range a.businessAgents() {
		if v.ID != id || v.Disabled {
			continue
		}
		for _, b := range v.Knowledge {
			if b.Access != "write" {
				continue
			}
			for _, src := range a.knowledgeSources() {
				if src.ID == b.SourceID && src.Writable && !src.Disabled {
					out = append(out, src)
				}
			}
		}
	}
	return out
}
func (a *preview) prepareMemoryPublication(m nativeAgentMemory) {
	delete(a.Live.ResourceErrors, "business-save")
	s := &a.Settings.Business
	if s.AgentEditor && s.AgentEditorTab == "memory" {
		s.closeMemorySubEditor()
	} else {
		s.closeEditors()
	}
	s.Publishing = true
	s.Memory = m
	s.PublishTitle = m.Key
	s.PublishContent = m.Content
	s.PublishSourceID = ""
	s.PublishDirectory = ""
	choices := a.writableMemorySources()
	if len(choices) > 0 {
		s.PublishSourceID = choices[0].ID
		s.PublishDirectory = choices[0].Directories[0]
	}
	s.Baseline = s.snapshot()
}
func (a *preview) publishAgentMemory() {
	s := &a.Settings.Business
	body := map[string]any{"source_id": s.PublishSourceID, "directory": s.PublishDirectory, "title": s.PublishTitle, "content": s.PublishContent, "version": s.Memory.Version}
	a.operation("business-save", "POST", "/agents/"+url.PathEscape(s.MemoryAgentID)+"/memories/"+url.PathEscape(s.Memory.ID)+"/publish", body, func(v any) {
		s.closeMemorySubEditor()
		m := object(v)
		a.Settings.message("已保存知识文档：" + str(m["path"]))
		if warning := str(m["warning"]); warning != "" {
			a.Settings.message(warning)
		}
	})
}

func (a *preview) sessionApplicationLabel(s *session) string {
	if s.TeamID != "" {
		if s.TeamName != "" {
			return "团队：" + s.TeamName
		}
		return "团队会话"
	}
	if s.AgentID != "" {
		return a.businessAgentName(s.AgentID)
	}
	return strings.ToUpper(s.Application)
}
