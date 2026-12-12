package main

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed expert-templates.json
var bundledExperts []byte

func bundledExpertTemplates() []nativeExpertTemplate {
	var items []nativeExpertTemplate
	if err := json.Unmarshal(bundledExperts, &items); err != nil {
		panic(err)
	}
	return items
}

func (a *preview) expertTemplates() []nativeExpertTemplate { return bundledExpertTemplates() }

func (a *preview) sessionSpeakerName(s *session) string {
	if s != nil {
		if s.AgentID != "" && a.Live != nil {
			if name := a.businessAgentName(s.AgentID); name != "" && name != s.AgentID {
				return name
			}
		}
		if s.TeamName != "" {
			return s.TeamName
		}
	}
	return "EasyAgent"
}
func (a *preview) expertInstalled() map[string]bool {
	installed := map[string]bool{}
	for _, r := range businessDecode[[]nativeExpertInstallRecord](object(a.Live.Data["expert-market"])["installed"]) {
		installed[r.TemplateID] = true
	}
	return installed
}
func (a *preview) loadExpertMarket() {
	if a.Live.Client == nil {
		return
	}
	a.operation("expert-market-installed", "GET", "/experts/bundled/installed", nil, func(v any) { a.Live.Data["expert-market"] = v })
}
func (a *preview) refreshExpertMarket() { a.loadExpertMarket() }
func (a *preview) installExpertTemplate(t nativeExpertTemplate) {
	s := &a.Settings.Business
	a.operation("expert-install-"+t.ID, "POST", "/experts/bundled/install", map[string]any{"id": t.ID, "kind": t.Kind, "templates": bundledExpertTemplates()}, func(v any) {
		msg := "已安装「" + t.Name.Zh + "」；权限与说明将在下次执行时生效。"
		if t.ID == "knowledge-assistant" {
			msg = "已安装「" + t.Name.Zh + "」；请点击「去查看 → 编辑」勾选要授权的知识来源，保存后新开会话即可检索。"
		}
		a.Settings.message(msg)
		s.ExpertHint = ""
		a.refreshBusiness()
		a.refreshTeams()
		a.loadExpertMarket()
		if missing := businessDecode[[]string](object(v)["missing_skills"]); len(missing) > 0 {
			s.ExpertHint = "缺少技能：" + strings.Join(missing, "、") + "。"
		}
	})
}

var expertCategories = []businessChoice{
	{"technology", "技术"},
	{"office", "办公"},
	{"creative", "创意"},
	{"life", "生活"},
}

// expertIcon maps a catalog icon id to this app's icon set; unknown or
// missing glyphs fall back to sparkle.
func expertIcon(name string) string {
	switch name {
	case "file-text":
		return "file"
	case "flask", "shapes", "":
		return "sparkle"
	default:
		if icons[name] != nil {
			return name
		}
		return "sparkle"
	}
}

// expertIconTile renders the card's leading icon inside a rounded tile.
func (a *preview) expertIconTile(iconID string) {
	// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("icon-"+iconID).Style(style.Width(36), style.Height(36)).Style(style.Align(style.Center), style.Justify(style.Center), style.Radius(8), style.Background(style.Palette.Accent.Alpha(.12))).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if svg := icons[expertIcon(iconID)]; svg != nil {
			ui.Icon(svg).Style(style.FontSize(19), style.TextColor(style.Palette.Accent))
		}
	})
}

func (a *preview) expertCategoryLabel(category string) string {
	for _, choice := range expertCategories {
		if choice.ID == category {
			return choice.Label
		}
	}
	return category
}

// expertMatchesQuery filters by the market search box: name, description and
// tags in both languages, case-insensitive.
func expertMatchesQuery(t nativeExpertTemplate, q string) bool {
	if q == "" {
		return true
	}
	haystack := strings.ToLower(t.Name.Zh + " " + t.Name.En + " " + t.Description.Zh + " " + t.Description.En)
	for _, tag := range t.Tags {
		haystack += " " + strings.ToLower(tag.Zh+" "+tag.En)
	}
	if t.Kind == "team" {
		haystack += " " + strings.ToLower(t.Roles.Zh+" "+t.Roles.En)
	}
	return strings.Contains(haystack, q)
}

func (a *preview) expertMarketView() {
	s := &a.Settings.Business
	l := a.Live
	ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
		textInput(&s.ExpertQuery).Placeholder("搜索名称、描述或标签…").OnSubmit(tap(func() {})).Label("搜索专家市场").Style(style.Grow(1), style.Basis(200), style.MinWidth(0))
	})
	ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
		categories := derived(func() []businessChoice { return append([]businessChoice{{"", "全部"}}, expertCategories...) })
		ui.For(indexedItems(func() []businessChoice { return categories.Peek() }), func(entry indexed[businessChoice]) int { return entry.Index }, func(entry indexed[businessChoice]) {
			_, choice := entry.Index, entry.Item

			cat := derived(func() businessChoice { return choice })
			selected := derived(func() bool { return s.ExpertCategory == cat.Peek().ID })
			btn := flatButton("", live(func() string { return a.tr(cat.Get().Label) })).Label(live(func() string { return "按分类筛选：" + cat.Get().Label })).Style(style.Padding(5, 10)).Style(style.When(live(func() bool { return (selected.Get()) }), style.Background(style.Palette.Accent.Alpha(.12)), style.TextColor(style.Palette.Accent)))

			btn.OnClick(tap(func() { s.ExpertCategory = cat.Get().ID }))

		})
	})

	ui.Show(live(func() bool { return s.ExpertHint != "" }), func() {

		a.note(live(func() string { return s.ExpertHint }))

	})

	templates := a.expertTemplates()
	installed := derived(a.expertInstalled)
	byID := map[string]nativeExpertTemplate{}
	for _, t := range templates {
		byID[t.ID] = t
	}
	matches := func(t nativeExpertTemplate) bool {
		return t.Kind != "team" && (s.ExpertCategory == "" || t.Category == s.ExpertCategory) &&
			expertMatchesQuery(t, strings.ToLower(strings.TrimSpace(s.ExpertQuery)))
	}
	for _, t := range templates {
		ui.Show(live(func() bool { return matches(t) }), func() {
			ui.Show(live(func() bool { return s.ExpertDetail == t.ID }), func() {
				ui.Show(live(func() bool { return installed.Get()[t.ID] }), func() {
					a.expertMarketDetail(t, byID, true)
				}, func() {
					a.expertMarketDetail(t, byID, false)
				})
			}, func() {
				// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(.88)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Key(t.ID).Label(live(func() string { return "专家模板：" + t.Name.Zh })).Style(style.Padding(14, 16), style.Gap(8), style.Margin(4, 0), style.Radius(10), style.Background(style.Palette.Surface.Alpha(.88)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
					ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
						a.expertIconTile(t.Icon)
						ui.Text(live(func() string { return t.Name.Zh })).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
						a.businessBadge(a.expertCategoryLabel(t.Category))
						ui.Show(live(func() bool { return installed.Get()[t.ID] }), func() {

							a.accentBadge("已安装")

						})
						a.action("详情").Label(live(func() string { return "查看模板：" + t.Name.Zh })).OnClick(tap(func() { s.ExpertDetail = t.ID }))
						ui.Show(live(func() bool { return installed.Get()[t.ID] }), func() {

							a.action("去查看").Label(live(func() string { return "查看已安装模板：" + t.Name.Zh })).OnClick(tap(func() {
								s.ExpertDetail = ""
								s.ExpertTab = "agents"
								a.refreshBusiness()
							}))

						}, func() {

							a.primary("安装").Label(live(func() string { return "安装模板：" + t.Name.Zh })).Disabled(live(func() bool { return !l.Connected || l.Loading["expert-install-"+t.ID] })).OnClick(tap(func() { a.installExpertTemplate(t) }))

						})
					})
					ui.Text(live(func() string { return t.Description.Zh })).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxLines(2), style.LineHeight(1.6))
					ui.Show(live(func() bool { return len(t.Tags) > 0 }), func() {

						ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
							ui.For(indexedItems(live(func() []nativeExpertText { return t.Tags })), func(slot indexed[nativeExpertText]) int { return slot.Index }, func(slot indexed[nativeExpertText]) {
								_, tag := slot.Index, slot.Item

								a.businessBadge(tag.Zh)

							})
						})

					})
				})
			})
		})
	}
	ui.Show(live(func() bool {
		for _, t := range templates {
			if matches(t) {
				return false
			}
		}
		return true
	}), func() {
		a.note("没有匹配的模板，请调整筛选或搜索词。")
	})
}

// expertMarketDetail expands one template: role prompt preview, team roster,
// and the install action.
func (a *preview) expertMarketDetail(t nativeExpertTemplate, byID map[string]nativeExpertTemplate, installed bool) {
	s := &a.Settings.Business
	l := a.Live
	ui.Column().Key("detail-"+t.ID).Style(style.Padding(14), style.Gap(8), style.Radius(8), style.Background(style.Palette.Surface)).Children(func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			a.expertIconTile(t.Icon)
			ui.Text(live(func() string { return t.Name.Zh })).Style(style.FontSize(15), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
			if t.Kind == "team" {
				a.businessBadge("专家团")
			} else {
				a.businessBadge("专家")
			}
			if installed {
				a.accentBadge("已安装")
			}
			a.action("返回列表").Style(style.AlignSelf(style.Center)).OnClick(tap(func() { s.ExpertDetail = "" }))
			if installed {
				a.action("去我的 Agent").OnClick(tap(func() {
					s.ExpertDetail = ""
					s.ExpertTab = "agents"
					a.refreshBusiness()
				}))
				a.action("再装一份").Label(live(func() string { return "再次安装模板：" + t.Name.Zh })).Disabled(live(func() bool { return !l.Connected || l.Loading["expert-install-"+t.ID] })).OnClick(tap(func() { a.installExpertTemplate(t) }))
			} else {
				a.primary("安装").Label(live(func() string { return "安装模板：" + t.Name.Zh })).Disabled(live(func() bool { return !l.Connected || l.Loading["expert-install-"+t.ID] })).OnClick(tap(func() { a.installExpertTemplate(t) }))
			}
		})
		if installed {
			a.note("此前已从市场安装过该模板；再次安装会创建新的 Agent，不会覆盖已有的。")
		}
		ui.Text(live(func() string { return t.Description.Zh })).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.LineHeight(1.6))
		if t.Kind == "team" {
			roster := derived(func() []string {
				roster := []string{}
				if lead, ok := byID[t.Leader]; ok {
					roster = append(roster, lead.Name.Zh+"（负责人）")
				}
				for _, id := range t.Members {
					if member, ok := byID[id]; ok {
						roster = append(roster, member.Name.Zh)
					}
				}
				return roster
			})
			a.note(live(func() string { return "团队分工：" + t.Roles.Zh }))
			a.note("安装时会一起创建成员：" + strings.Join(roster.Peek(), "、"))
		}
		if len(t.Skills) > 0 {
			a.note("绑定技能：" + strings.Join(t.Skills, "、"))
		}
		a.heading("角色说明预览")
		ui.ScrollView().Style(style.MaxHeight(300)).Children(func() {
			ui.Text(live(func() string { return t.Instructions.Zh })).Style(style.FontSize(12), style.LineHeight(1.7)).Selectable()
		})
	})
}
