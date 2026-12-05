package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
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

func (a *preview) accentBadge(c *ui.Context, text string) {
	ui.Text(c, a.tr(text)).FontSize(10).Padding(2, 7).Radius(4).Background(c.Theme().Accent.Alpha(.15)).TextColor(c.Theme().Accent).SingleLine()
}

func (a *preview) accentAction(c *ui.Context, label string) ui.Element {
	return a.action(c, label).Background(c.Theme().Accent.Alpha(.15)).Border(1, c.Theme().Accent.Alpha(.34)).TextColor(c.Theme().Accent)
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

func (a *preview) companionStrip(c *ui.Context) {
	items := a.companionsList()
	if len(items) == 0 {
		return
	}
	ui.Column(c.Key("companions-panel")).Padding(16).Gap(10).Margin(12, 0, 0, 0).Radius(10).Background(c.Theme().Surface.Alpha(.88)).Border(1, c.Theme().Border).Children(func() {
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			a.expertIconTile(c, "sparkle")
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, a.tr("推荐本地搭档")).FontSize(14).FontWeight(600)
				a.note(c, "通过本地目录、CLI 与技能协同专业工具，装好即用、不强绑定。")
			})
		})
		for idx, item := range items {
			iconName := "globe"
			if item.ID == "quiet-md" {
				iconName = "book"
			}
			row := ui.Column(c.Key("companion-"+item.ID)).Label("推荐搭档："+item.Name).Padding(10, 0, 6, 0).Gap(5)
			if idx > 0 {
				row.BorderWidth(1, 0, 0, 0).BorderColor(c.Theme().Border)
			}
			row.Children(func() {
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					icon(c, iconName)
					ui.Text(c, item.Name).FontSize(14).FontWeight(600)
					a.businessBadge(c, item.Role)
					ui.Spacer(c)
					if item.Status == "ready" {
						a.accentBadge(c, companionStatusText(item))
					} else {
						a.businessBadge(c, companionStatusText(item))
					}
				})
				a.note(c, item.Description)
				if item.InstallHint != "" {
					ui.Text(c, a.tr(item.InstallHint)).FontSize(11).TextColor(c.Theme().TextMuted)
				}
			})
		}
	})
}

func (a *preview) quietFoldersImportSection(c *ui.Context) {
	folders := a.quietFoldersList()
	if len(folders) == 0 {
		return
	}
	importable := 0
	for _, f := range folders {
		if f.Available && !f.AlreadyAdded {
			importable++
		}
	}
	ui.Column(c.Key("quiet-import-panel")).Padding(16).Gap(10).Margin(12, 0, 0, 0).Radius(10).Background(c.Theme().Surface.Alpha(.90)).Border(1, c.Theme().Accent.Alpha(.30)).Children(func() {
		ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
			a.expertIconTile(c, "book")
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.tr("从 Quiet.md 导入知识来源")).FontSize(15).FontWeight(600)
					if importable > 0 {
						a.accentBadge(c, fmt.Sprintf("%d 个可导入", importable))
					} else {
						a.businessBadge(c, "已全部接入")
					}
				})
				a.note(c, "已检测到本机 Quiet.md 侧边栏目录，点击右侧按钮可直接接入为知识来源。")
			})
		})
		for idx, folder := range folders {
			f := folder
			loading := a.Live.Loading["quiet-import-"+f.Path]
			row := ui.Column(c.Key("quiet-folder-"+f.Path)).Label("Quiet.md 目录："+f.Name).Padding(10, 0, 4, 0).Gap(4)
			if idx > 0 {
				row.BorderWidth(1, 0, 0, 0).BorderColor(c.Theme().Border)
			}
			row.Children(func() {
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, f.Name).FontSize(14).FontWeight(600).Grow(1).MinWidth(0)
					if f.Default {
						a.businessBadge(c, "默认库")
					}
					if f.AlreadyAdded {
						a.businessBadge(c, "已添加")
					} else if !f.Available {
						a.businessBadge(c, "目录不可用")
					} else {
						a.accentAction(c, "一键添加").Label("导入 Quiet.md 目录：" + f.Name).Disabled(!a.Live.Connected || loading).OnClick(func() { a.importQuietFolder(f) })
					}
				})
				ui.Text(c, f.Path).FontSize(12).TextColor(c.Theme().TextMuted).Selectable()
			})
		}
	})
}
