package main

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
)

const (
	builtinKnowledgeAgentID = "agent-builtin-knowledge"
	builtinReviewerAgentID  = "agent-builtin-reviewer"
)

type nativeCompanionStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Role           string `json:"role"`
	Description    string `json:"description"`
	Homepage       string `json:"homepage"`
	CLI            string `json:"cli"`
	CLIAvailable   bool   `json:"cli_available"`
	Version        string `json:"version"`
	SkillName      string `json:"skill_name"`
	SkillInstalled bool   `json:"skill_installed"`
	Status         string `json:"status"`
	InstallHint    string `json:"install_hint"`
}

type nativeQuietFolder struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	Default      bool   `json:"default"`
	Available    bool   `json:"available"`
	AlreadyAdded bool   `json:"already_added"`
}

type nativeBuiltinPreset struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	Description           string   `json:"description"`
	PresetVersion         int64    `json:"preset_version"`
	RecommendedCompanions []string `json:"recommended_companions"`
	Installed             bool     `json:"installed"`
	Disabled              bool     `json:"disabled"`
}

func (a *preview) companionsList() []nativeCompanionStatus {
	if a.Live == nil {
		return nil
	}
	return businessDecode[[]nativeCompanionStatus](object(a.Live.Data["companions"])["companions"])
}

func (a *preview) quietFoldersList() []nativeQuietFolder {
	if a.Live == nil {
		return nil
	}
	return businessDecode[[]nativeQuietFolder](object(a.Live.Data["companions"])["quiet_folders"])
}

func (a *preview) builtinPresetsList() []nativeBuiltinPreset {
	if a.Live == nil {
		return nil
	}
	return businessDecode[[]nativeBuiltinPreset](object(a.Live.Data["builtin-presets"])["presets"])
}

func (a *preview) companionByID(id string) (nativeCompanionStatus, bool) {
	for _, item := range a.companionsList() {
		if item.ID == id {
			return item, true
		}
	}
	return nativeCompanionStatus{}, false
}

func (a *preview) businessAgentByID(id string) (nativeBusinessAgent, bool) {
	for _, item := range a.businessAgents() {
		if item.ID == id {
			return item, true
		}
	}
	return nativeBusinessAgent{}, false
}

func (a *preview) knowledgeSourceByPath(dirPath string) (nativeKnowledgeSource, bool) {
	target := filepath.Clean(dirPath)
	for _, src := range a.knowledgeSources() {
		if filepath.Clean(src.Path) == target {
			return src, true
		}
	}
	return nativeKnowledgeSource{}, false
}

func (a *preview) activeKnowledgeSourceIDs() []string {
	ids := []string{}
	for _, src := range a.knowledgeSources() {
		if !src.Disabled && src.Available {
			ids = append(ids, src.ID)
		}
	}
	return ids
}

func agentHasKnowledge(ag nativeBusinessAgent, sourceID string) bool {
	for _, binding := range ag.Knowledge {
		if binding.SourceID == sourceID {
			return true
		}
	}
	return false
}

func companionStatusText(st nativeCompanionStatus) string {
	switch st.Status {
	case "ready":
		if st.Version != "" {
			return "已就绪 · " + st.Version
		}
		return "已就绪"
	case "cli_only":
		return "仅命令行可用"
	case "skill_only":
		return "仅技能已安装"
	default:
		return "未安装"
	}
}

func (a *preview) importQuietFolder(folder nativeQuietFolder) {
	body := map[string]any{
		"name":        folder.Name,
		"path":        folder.Path,
		"directories": []string{"."},
	}
	a.operation("quiet-import-"+folder.Path, "POST", "/knowledge/sources", body, func(any) {
		a.Settings.message("已从 Quiet.md 导入知识来源：" + folder.Name)
		a.refreshBusiness()
	})
}

func (a *preview) bindSourceToKnowledgeAgent(src nativeKnowledgeSource) {
	ag, ok := a.businessAgentByID(builtinKnowledgeAgentID)
	if !ok || agentHasKnowledge(ag, src.ID) {
		return
	}
	updated := ag
	updated.Knowledge = append(slices.Clone(ag.Knowledge), nativeKnowledgeBinding{SourceID: src.ID, Access: "read"})
	a.operation("quiet-bind-"+src.ID, "PUT", "/agents/"+url.PathEscape(updated.ID), updated, func(any) {
		a.Settings.message("已将知识来源「" + src.Name + "」绑定到知识库助手。")
		a.refreshBusiness()
	})
}

func (a *preview) installBuiltinPreset(preset nativeBuiltinPreset, sourceIDs []string) {
	var body any
	if len(sourceIDs) > 0 {
		body = map[string]any{"knowledge_source_ids": sourceIDs}
	}
	a.operation("preset-install-"+preset.ID, "POST", "/agents/presets/"+url.PathEscape(preset.ID)+"/install", body, func(v any) {
		if preset.ID == builtinReviewerAgentID {
			installed := businessDecode[nativeBusinessAgent](v)
			if installed.ID != "" {
				a.editBusinessAgent(installed)
				a.Settings.message("已启用代码审查专家，请指定待审查的项目目录后保存。")
			} else {
				a.Settings.message("已启用内置专家：" + preset.Name)
			}
		} else if len(sourceIDs) > 0 {
			a.Settings.message(fmt.Sprintf("已启用内置专家「%s」并绑定 %d 个知识来源。", preset.Name, len(sourceIDs)))
		} else {
			a.Settings.message("已启用内置专家：" + preset.Name)
		}
		a.refreshBusiness()
	})
}

func (a *preview) companionStrip(c *ui.Context) {
	items := a.companionsList()
	if len(items) == 0 {
		return
	}
	a.heading(c, "推荐本地搭档")
	a.note(c, "EasyAgent 通过本地目录、CLI 与技能协同专业工具，装好即用、不强绑定。")
	for _, item := range items {
		ui.Column(c.Key("companion-"+item.ID)).Label("推荐搭档："+item.Name).Padding(12, 0).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(c.Theme().Border).Children(func() {
			ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, item.Name).FontSize(14).FontWeight(600)
				a.businessBadge(c, item.Role)
				ui.Spacer(c)
				statusLabel := companionStatusText(item)
				badge := ui.Text(c, a.tr(statusLabel)).FontSize(10).Padding(2, 6).Radius(4).SingleLine()
				if item.Status == "ready" {
					badge.Background(c.Theme().Accent.Alpha(.14)).TextColor(c.Theme().Accent)
				} else {
					badge.Background(c.Theme().SurfaceHover).TextColor(c.Theme().TextMuted)
				}
			})
			a.note(c, item.Description)
			if item.InstallHint != "" {
				ui.Text(c, a.tr(item.InstallHint)).FontSize(11).TextColor(c.Theme().TextMuted)
			}
		})
	}
}

func (a *preview) quietFoldersImportSection(c *ui.Context) {
	folders := a.quietFoldersList()
	if len(folders) == 0 {
		return
	}
	knowledgeAgent, hasKnowledgeAgent := a.businessAgentByID(builtinKnowledgeAgentID)
	a.heading(c, "从 Quiet.md 导入知识来源")
	a.note(c, "已检测到本机 Quiet.md 侧边栏目录，可直接一键接入为知识来源。")
	for _, folder := range folders {
		f := folder
		loading := a.Live.Loading["quiet-import-"+f.Path]
		ui.Column(c.Key("quiet-folder-"+f.Path)).Label("Quiet.md 目录："+f.Name).Padding(12, 0).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(c.Theme().Border).Children(func() {
			ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, f.Name).FontSize(14).FontWeight(600).Grow(1).MinWidth(0)
				if f.Default {
					a.businessBadge(c, "默认库")
				}
				if f.AlreadyAdded {
					a.businessBadge(c, "已添加")
					if hasKnowledgeAgent && !knowledgeAgent.Disabled {
						if src, ok := a.knowledgeSourceByPath(f.Path); ok && !src.Disabled && !agentHasKnowledge(knowledgeAgent, src.ID) {
							s := src
							a.action(c, "绑定到知识库助手").Label("绑定 Quiet.md 来源：" + f.Name).Disabled(!a.Live.Connected || a.Live.Loading["quiet-bind-"+s.ID]).OnClick(func() { a.bindSourceToKnowledgeAgent(s) })
						}
					}
				} else if !f.Available {
					a.businessBadge(c, "目录不可用")
				} else {
					a.action(c, "一键添加").Label("导入 Quiet.md 目录：" + f.Name).Disabled(!a.Live.Connected || loading).OnClick(func() { a.importQuietFolder(f) })
				}
			})
			ui.Text(c, f.Path).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
		})
	}
}

func (a *preview) builtinPresetsSection(c *ui.Context) {
	presets := a.builtinPresetsList()
	if len(presets) == 0 {
		return
	}
	activeSources := a.activeKnowledgeSourceIDs()
	a.heading(c, "内置专家")
	a.note(c, "随 EasyAgent 核心打包，离线即可一键启用；启用后支持自由编辑与停用，升级不覆盖你的修改。")
	for _, preset := range presets {
		p := preset
		loading := a.Live.Loading["preset-install-"+p.ID]
		ui.Column(c.Key("preset-"+p.ID)).Label("内置专家："+p.Name).Padding(14, 0).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(c.Theme().Border).Children(func() {
			ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, p.Name).FontSize(15).FontWeight(600).Grow(1).MinWidth(0)
				a.businessBadge(c, "内置")
				for _, cid := range p.RecommendedCompanions {
					if comp, ok := a.companionByID(cid); ok {
						label := fmt.Sprintf("%s %s", comp.Name, companionStatusText(comp))
						badge := ui.Text(c, a.tr(label)).FontSize(10).Padding(2, 6).Radius(4).SingleLine()
						if comp.Status == "ready" {
							badge.Background(c.Theme().Accent.Alpha(.14)).TextColor(c.Theme().Accent)
						} else {
							badge.Background(c.Theme().SurfaceHover).TextColor(c.Theme().TextMuted)
						}
					}
				}
				if p.Installed {
					if p.Disabled {
						a.businessBadge(c, "已停用")
					} else {
						a.businessBadge(c, "已启用")
					}
				} else if p.ID == builtinKnowledgeAgentID && len(activeSources) > 0 {
					a.primary(c, "启用并绑定知识来源").Label("启用内置专家：" + p.Name).Disabled(!a.Live.Connected || loading).OnClick(func() { a.installBuiltinPreset(p, activeSources) })
				} else {
					a.primary(c, "一键启用").Label("启用内置专家：" + p.Name).Disabled(!a.Live.Connected || loading).OnClick(func() { a.installBuiltinPreset(p, nil) })
				}
			})
			a.note(c, p.Description)
		})
	}
}
