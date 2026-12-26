package main

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fileReference struct {
	Scope     string `json:"scope,omitempty"`
	Path      string `json:"path"`
	Workspace string `json:"workspace"`
	Host      string `json:"-"`
}

var fileMention = regexp.MustCompile(`(?:^|\s)#([^\s#]*)$`)
var expertMention = regexp.MustCompile(`(?:^|[\s\p{Han}，。！？、])@([^\s@]*)$`)

func expertQuery(text string) (string, bool) {
	m := expertMention.FindStringSubmatch(text)
	if len(m) == 0 {
		return "", false
	}
	return m[1], true
}

type atMentionItem struct {
	Kind           string // expert, team or skill
	Group, Heading string
	ID             string
	Name           string
}

func (a *preview) atMentionMatches(s *session) []atMentionItem {
	query, open := expertQuery(s.Draft)
	if s.ExpertPicker {
		query = s.ExpertSearch
	} else if !open || s.MentionDismissed == s.Draft {
		return nil
	}
	if !a.Live.Connected {
		return nil
	}
	lowerQ := strings.ToLower(strings.TrimSpace(query))
	items := a.recipientMatches(s, lowerQ)
	if s.ExpertPicker || s.ShowAllExperts || lowerQ == "" && len(items) > 0 {
		return items
	}
	seenSkill := map[string]bool{}
	collectSkills := func(rawList []any) {
		for _, raw := range rawList {
			m := object(raw)
			if m == nil {
				continue
			}
			if enabled, ok := m["enabled"].(bool); ok && !enabled {
				continue
			}
			name := strings.TrimSpace(str(m["name"]))
			if name == "" || seenSkill[strings.ToLower(name)] {
				continue
			}
			desc := strings.ToLower(str(m["description"]))
			if lowerQ == "" || strings.Contains(strings.ToLower(name), lowerQ) || strings.Contains(desc, lowerQ) {
				seenSkill[strings.ToLower(name)] = true
				items = append(items, atMentionItem{Kind: "skill", ID: name, Name: name})
				if len(items) >= 16 {
					return
				}
			}
		}
	}
	if len(items) < 16 {
		collectSkills(list(object(a.Live.Data["composer-skills/"+s.RemoteID])["skills"]))
	}
	if len(items) < 16 {
		if raw := a.Live.Data["mention-skills"]; raw != nil {
			if skills := list(object(raw)["skills"]); len(skills) > 0 {
				collectSkills(skills)
			} else {
				collectSkills(list(raw))
			}
		}
	}
	return items
}

func (a *preview) completeExpert(s *session) {
	matches := a.atMentionMatches(s)
	if len(matches) == 0 {
		return
	}
	a.chooseMention(s, matches[(s.MentionIndex%len(matches)+len(matches))%len(matches)])
}
func (a *preview) chooseMention(s *session, chosen atMentionItem) {
	prefix := s.Draft
	if at := strings.LastIndex(s.Draft, "@"); at >= 0 && !s.ExpertPicker {
		prefix = s.Draft[:at]
	}
	switch chosen.Kind {
	case "skill":
		s.Draft = prefix + "@" + chosen.Name + " "
	default:
		if s.AgentID == desktopStewardID {
			s.Draft = prefix + "@" + chosen.Name + "（agent_id: " + chosen.ID + "） "
		} else {
			s.Draft = prefix
			s.SelectedTeam = chosen.Kind == "team"
			s.SelectedExpertID, s.SelectedExpertName = chosen.ID, chosen.Name
		}
	}
	s.ExpertPicker = false
	s.ShowAllExperts = false
	s.ExpertSearch = ""
	s.MentionIndex = 0
	a.ReturnToComposer = true
}

// mentionPanel follows the typed query while letting an outside press or
// Escape dismiss suggestions for the current draft.
func (a *preview) mentionPanel(anchor ui.Element, s *session, active func() bool, expert bool, body func()) {
	shown := ui.NewSignal(false)
	ui.Watch(live(func() bool { return active() && (s.MentionDismissed != s.Draft || expert && s.ExpertPicker) }), func(value, _ bool) { shown.Set(value) })
	ui.Watch(shown.Get, func(value, previous bool) {
		if previous && !value && expert {
			s.ExpertPicker = false
			s.ShowAllExperts = false
			s.ExpertSearch = ""
			touch()
		}
		if previous && !value && active() && s.MentionDismissed != s.Draft {
			s.MentionDismissed = s.Draft
			touch()
		}
	})
	ui.PopoverBase(anchor, shown, func(panel ui.Element) {
		width := max(260, anchor.Bounds().W)
		if expert {
			width = min(width, 460)
		}
		panel.Label("引用建议").Style(style.Width(width), style.Padding(6), style.Gap(4), style.Radius(8), style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
		panel.OverlayShortcut(0, ui.KeyEscape, tap(func() { shown.Set(false); a.ReturnToComposer = true }))
		body()
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8})
}

func (a *preview) promptExpertMentions(anchor ui.Element, s *session) {
	l := a.Live
	active := func() bool {
		_, open := expertQuery(s.Draft)
		return s.ExternalAgent == "" && (open || s.ExpertPicker) && l.Connected
	}
	for _, resource := range []struct{ key, path string }{{"business-agents", "/agents"}, {"business-teams", "/teams"}, {"mention-skills", "/skills/local"}} {
		ui.Watch(live(func() bool {
			return active() && (s.MentionDismissed != s.Draft || s.ExpertPicker) && l.Data[resource.key] == nil && !l.Loading[resource.key] && l.ResourceErrors[resource.key] == ""
		}), func(load, _ bool) {
			if load {
				a.resource(resource.key, resource.path)
				touch()
			}
		})
	}
	matches := derived(func() []atMentionItem { return a.atMentionMatches(s) })
	a.mentionPanel(anchor, s, active, true, func() {
		ui.Show(live(func() bool { return s.ExpertPicker }), func() {
			input := textInputBase(&s.ExpertSearch).Placeholder("搜索专家或专家团…")
			input.Label("搜索专家或专家团").Style(style.FontSize(13), style.Padding(9, 10), style.Background(searchSurface()), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).AutoFocus()
			input.OnChange(tap(func() { s.MentionIndex = 0; s.MentionJump = true }))
			input.OnTextKey(tapB1(func(e ui.TextKey) bool {
				if input.Composing() || len(matches.Get()) == 0 {
					return false
				}
				switch e.Key {
				case ui.KeyDown:
					s.MentionIndex++
				case ui.KeyUp:
					s.MentionIndex--
				case ui.KeyEnter, ui.KeyTab:
					a.completeExpert(s)
				default:
					return false
				}
				s.MentionJump = true
				return true
			}))
		}, func() { menuCaption("输入名称搜索专家、专家团或技能 · ↑↓ 切换 · Enter 选择") })
		ui.Show(live(func() bool { return l.Loading["business-agents"] && len(matches.Get()) == 0 }), func() { a.note("正在加载专家与技能…") })
		ui.Show(live(func() bool { return l.ResourceErrors["business-agents"] != "" && len(matches.Get()) == 0 }), func() {
			a.note(live(func() string { return l.ResourceErrors["business-agents"] }))
			a.action("重试加载专家").OnClick(tap(func() { delete(l.ResourceErrors, "business-agents"); delete(l.Data, "business-agents") }))
		})
		ui.Show(live(func() bool {
			return len(matches.Get()) == 0 && !l.Loading["business-agents"] && l.ResourceErrors["business-agents"] == ""
		}), func() { a.note("没有匹配项，请换个名称搜索，或前往管理专家。") })
		ui.ScrollView().Label("专家与技能列表").Style(style.MaxHeight(228)).Children(func() {
			ui.For(indexedItems(matches.Get), func(entry indexed[atMentionItem]) int { return entry.Index }, func(entry indexed[atMentionItem]) {
				a.recipientRow(s, entry.Item, entry.Index, matches.Get)
			})
		})
		ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
			ui.Show(live(func() bool {
				q, _ := expertQuery(s.Draft)
				if s.ExpertPicker {
					q = s.ExpertSearch
				}
				return q == ""
			}), func() {
				flatButton("user", live(func() string {
					if s.ShowAllExperts {
						return "最近与收藏"
					}
					return "查看全部专家"
				})).OnClick(tap(func() { s.ShowAllExperts = !s.ShowAllExperts; s.MentionIndex = 0; s.MentionJump = true }))
			})
			ui.Spacer()
			flatButton("settings", "管理专家").OnClick(tap(func() { s.ExpertPicker = false; s.MentionDismissed = s.Draft; a.openCapabilities("agents") }))
		})
	})
}

func mentionQuery(text string) (string, bool) {
	m := fileMention.FindStringSubmatch(text)
	if len(m) == 0 {
		return "", false
	}
	return m[1], true
}
func (a *preview) addFileReference(s *session, value fileReference) {
	if a.rejectExternalInput(s) {
		return
	}
	if value.Host != a.Live.Config.ActiveHost || value.Workspace != s.Workspace {
		a.Live.Error = "这个文件来自另一个主机或项目，请在对应会话中引用。"
		return
	}
	if s.Sending || a.Live.Loading["queue-add/"+s.RemoteID] {
		a.Live.Error = "正在提交消息，请等待确认后添加引用"
		return
	}
	for _, item := range s.FileReferences {
		if item.Path == value.Path && item.Workspace == value.Workspace && item.Scope == value.Scope {
			return
		}
	}
	if len(s.FileReferences) >= 12 {
		a.Live.Error = "最多引用 12 个文件"
		return
	}
	s.FileReferences = append(s.FileReferences, value)
	a.ReturnToComposer = true
}
func (a *preview) mentionMatches(s *session) []string {
	query, open := mentionQuery(s.Draft)
	if !open || s.MentionDismissed == s.Draft || s.RemoteID == "" || s.Workspace == "" {
		return nil
	}
	key := "mention/" + s.RemoteID
	var matches []string
	for _, raw := range list(a.Live.Data[key]) {
		value := str(raw)
		if strings.Contains(strings.ToLower(value), strings.ToLower(query)) {
			matches = append(matches, value)
			if len(matches) == 12 {
				break
			}
		}
	}
	return matches
}
func (a *preview) completeMention(s *session) {
	matches := a.mentionMatches(s)
	if len(matches) == 0 {
		return
	}
	selected := matches[(s.MentionIndex%len(matches)+len(matches))%len(matches)]
	a.addFileReference(s, fileReference{Path: path.Join(strings.ReplaceAll(s.Workspace, "\\", "/"), selected), Workspace: s.Workspace, Host: a.Live.Config.ActiveHost})
	if at := strings.LastIndex(s.Draft, "#"); at >= 0 {
		s.Draft = s.Draft[:at]
	}
}
func (a *preview) promptFileMentions(anchor ui.Element, s *session) {
	l := a.Live
	active := func() bool {
		_, open := mentionQuery(s.Draft)
		return s.ExternalAgent == "" && !s.ExpertPicker && open && s.RemoteID != "" && s.Workspace != ""
	}
	type request struct {
		session, workspace string
		load               bool
	}
	ui.Watch(live(func() request {
		key := "mention/" + s.RemoteID
		return request{s.RemoteID, s.Workspace, active() && s.MentionDismissed != s.Draft && l.Data[key] == nil && !l.Loading[key] && l.ResourceErrors[key] == ""}
	}), func(r, _ request) {
		if r.load {
			key := "mention/" + r.session
			a.resource(key, a.workspacePath("search-files", r.workspace, r.session))
			touch()
		}
	})
	matches := derived(func() []string { return a.mentionMatches(s) })
	a.mentionPanel(anchor, s, active, false, func() {
		menuCaption("引用工作区文件 · Enter/Tab 选择")
		key := "mention/" + s.RemoteID
		ui.Show(live(func() bool { return l.ResourceErrors[key] != "" }), func() {
			a.note(live(func() string { return l.ResourceErrors[key] }))
			a.action("重试文件引用").OnClick(tap(func() { delete(l.ResourceErrors, key); delete(l.Data, key) }))
		})
		ui.Show(live(func() bool { return l.Loading[key] }), func() { a.note("正在读取文件…") })
		ui.Show(live(func() bool { return len(matches.Get()) == 0 && !l.Loading[key] && l.ResourceErrors[key] == "" }), func() { a.note("没有匹配的文件") })
		ui.ScrollView().Label("文件引用列表").Style(style.MaxHeight(260)).Children(func() {
			ui.For(indexedItems(matches.Get), func(entry indexed[string]) int { return entry.Index }, func(entry indexed[string]) {
				index, value := entry.Index, entry.Item
				selected := live(func() bool { n := len(matches.Get()); return n > 0 && (s.MentionIndex%n+n)%n == index })
				row := menuOption("file", value, selected).OnClick(tap(func() { s.MentionIndex = index; a.completeMention(s) }))
				ui.Watch(live(func() bool { return s.MentionJump && selected() }), func(jump, _ bool) {
					if jump {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{})
						s.MentionJump = false
						touch()
					}
				})
			})
		})
	})
}

func (a *preview) inputReferences(s *session) {
	ui.For(indexedItems(live(func() []fileReference { return s.FileReferences })), func(entry indexed[fileReference]) int { return entry.Index }, func(entry indexed[fileReference]) {
		i, item := entry.Index, entry.Item

		ui.Row().Key(fmt.Sprintf("reference/%d", i)).Style(style.Gap(6), style.MinWidth(0)).Children(func() {
			icon("file")
			ui.Text(live(func() string { return portableBase(item.Path) })).Style(style.FontSize(11), style.MinWidth(0), style.SingleLine(true)).Tooltip(live(func() string { return item.Path }))
			ui.Show(live(func() bool { return item.Scope == "knowledge" }), func() {

				a.note("知识库引用")

			}, func() {

				a.note("工作区引用")

			})
			iconButton("x", live(func() string { return "移除引用：" + item.Path })).Disabled(live(func() bool { return s.Sending || a.Live.Loading["queue-add/"+s.RemoteID] })).Style(style.Width(22), style.Height(22)).OnClick(tap(func() { s.FileReferences = append(s.FileReferences[:i], s.FileReferences[i+1:]...) }))
		})

	})
}
func promptInputMap(s *session, attachments []map[string]any) map[string]any {
	inputs := map[string]any{}
	ids := []string{}
	for _, att := range attachments {
		if id := str(att["id"]); id != "" {
			ids = append(ids, id)
		}
	}
	inputs["attachments"] = ids
	files := []map[string]string{}
	for _, ref := range s.FileReferences {
		files = append(files, map[string]string{"path": ref.Path, "workspace": ref.Workspace, "scope": ref.Scope})
	}
	inputs["files"] = files
	return inputs
}
