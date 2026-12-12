package main

import (
	"fmt"

	s "github.com/egoist/mygo/style"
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

func (a *preview) accentBadge(text string) {
	// TODO(mygo 1.0): .Background(s.Palette.Accent.Alpha(.15)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(live(func() string { return a.tr(text) })).Style(s.FontSize(10), s.Padding(2, 7), s.Radius(4), s.Background(s.Palette.Accent.Alpha(.15)), s.TextColor(s.Palette.Accent), s.SingleLine(true))
}

func (a *preview) accentAction(label string) ui.Element {
	// TODO(mygo 1.0): .Background(s.Palette.Accent.Alpha(.15)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.Palette.Accent.Alpha(.34)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return a.action(label).Style(s.Background(s.Palette.Accent.Alpha(.15)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(.34)), s.TextColor(s.Palette.Accent))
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

func (a *preview) companionStrip() {
	items := a.companionsList()
	ui.Show(live(func() bool { return !(len(items) == 0) }), func() {
		ui.Column().Key("companions-panel").Style(s.Padding(16), s.Gap(10), s.Margin(12, 0, 0, 0), s.Radius(10), s.Background(s.Palette.Surface.Alpha(.88)), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				a.expertIconTile("sparkle")
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(live(func() string { return a.tr("推荐本地搭档") })).Style(s.FontSize(14), s.FontWeight(600))
					a.note("通过本地目录、CLI 与技能协同专业工具，装好即用、不强绑定。")
				})
			})
			ui.For(indexedItems(live(func() []nativeCompanionStatus { return items })), func(entry indexed[nativeCompanionStatus]) int { return entry.Index }, func(entry indexed[nativeCompanionStatus]) {
				idx, item := entry.Index, entry.Item

				iconName := "globe"
				if item.ID == "quiet-md" {
					iconName = "book"
				}
				row := ui.Column().Key("companion-"+item.ID).Label(live(func() string { return "推荐搭档：" + item.Name })).Style(s.Padding(10, 0, 6, 0), s.Gap(5)).Style(s.When(live(func() bool { return (idx > 0) }), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)))

				row.Children(func() {
					ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
						icon(iconName)
						ui.Text(live(func() string { return item.Name })).Style(s.FontSize(14), s.FontWeight(600))
						a.businessBadge(item.Role)
						ui.Spacer()
						ui.Show(live(func() bool { return item.Status == "ready" }), func() {

							a.accentBadge(companionStatusText(item))

						}, func() {

							a.businessBadge(companionStatusText(item))

						})
					})
					a.note(live(func() string { return item.Description }))
					ui.Show(live(func() bool { return item.InstallHint != "" }), func() {

						ui.Text(live(func() string { return a.tr(item.InstallHint) })).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))

					})
				})

			})
		})
	}, func() {

		return

	})
}

func (a *preview) quietFoldersImportSection() {
	folders := a.quietFoldersList()
	ui.Show(live(func() bool { return !(len(folders) == 0) }), func() {
		importable := 0
		for _, f := range folders {
			if f.Available && !f.AlreadyAdded {
				importable++
			}
		}
		// TODO(mygo 1.0): .Background(s.Palette.Surface.Alpha(.90)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(s.Palette.Accent.Alpha(.30)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key("quiet-import-panel").Style(s.Padding(16), s.Gap(10), s.Margin(12, 0, 0, 0), s.Radius(10), s.Background(s.Palette.Surface.Alpha(.90)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(.30))).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(10), s.Align(s.Center)).Children(func() {
				a.expertIconTile("book")
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(live(func() string { return a.tr("从 Quiet.md 导入知识来源") })).Style(s.FontSize(15), s.FontWeight(600))
						if importable > 0 {
							a.accentBadge(fmt.Sprintf("%d 个可导入", importable))
						} else {
							a.businessBadge("已全部接入")
						}
					})
					a.note("已检测到本机 Quiet.md 侧边栏目录，点击右侧按钮可直接接入为知识来源。")
				})
			})
			ui.For(indexedItems(live(func() []nativeQuietFolder { return folders })), func(entry indexed[nativeQuietFolder]) int { return entry.Index }, func(entry indexed[nativeQuietFolder]) {
				idx, folder := entry.Index, entry.Item

				f := derived(func() nativeQuietFolder { return folder })
				loading := derived(func() bool { return a.Live.Loading["quiet-import-"+f.Peek().Path] })
				row := ui.Column().Key("quiet-folder-"+f.Peek().Path).Label(live(func() string { return "Quiet.md 目录：" + f.Get().Name })).Style(s.Padding(10, 0, 4, 0), s.Gap(4)).Style(s.When(live(func() bool { return (idx > 0) }), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)))

				row.Children(func() {
					ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(live(func() string { return f.Get().Name })).Style(s.FontSize(14), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
						if f.Peek().Default {
							a.businessBadge("默认库")
						}
						if f.Peek().AlreadyAdded {
							a.businessBadge("已添加")
						} else if !f.Peek().Available {
							a.businessBadge("目录不可用")
						} else {
							a.accentAction("一键添加").Label(live(func() string { return "导入 Quiet.md 目录：" + f.Get().Name })).Disabled(live(func() bool { return !a.Live.Connected || loading.Peek() })).OnClick(tap(func() { a.importQuietFolder(f.Get()) }))
						}
					})
					ui.Text(live(func() string { return f.Get().Path })).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Selectable()
				})

			})
		})
	}, func() {

		return

	})
}
