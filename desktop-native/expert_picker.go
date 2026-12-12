package main

import (
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (s *session) clearRecipient() {
	s.SelectedTeam = false
	s.SelectedExpertID, s.SelectedExpertName = "", ""
}
func (m atMentionItem) key() string { return m.Kind + "/" + m.ID }
func (a *preview) favoriteIDs() []string {
	return a.Settings.Preferences.FavoriteExperts[a.Live.Config.ActiveHost]
}
func (a *preview) toggleFavorite(item atMentionItem) {
	favorites := a.Settings.Preferences.FavoriteExperts
	if favorites == nil {
		favorites = make(map[string][]string)
		a.Settings.Preferences.FavoriteExperts = favorites
	}
	host := a.Live.Config.ActiveHost
	before := favorites[host]
	if i := slices.Index(before, item.key()); i >= 0 {
		favorites[host] = slices.Delete(slices.Clone(before), i, i+1)
	} else {
		favorites[host] = append([]string{item.key()}, before...)
	}
	if !a.Settings.savePreferences() {
		favorites[host] = before
		a.Live.Error = "收藏保存失败"
	}
}

func (a *preview) recipientMatches(s *session, query string) []atMentionItem {
	var catalog []atMentionItem
	for _, v := range a.businessAgents() {
		if !v.Disabled && v.ID != desktopStewardID && strings.Contains(strings.ToLower(v.Name), query) {
			catalog = append(catalog, atMentionItem{Kind: "expert", ID: v.ID, Name: v.Name})
		}
	}
	if s.AgentID != desktopStewardID {
		for _, v := range a.teams() {
			if !v.Disabled && strings.Contains(strings.ToLower(v.Name), query) {
				catalog = append(catalog, atMentionItem{Kind: "team", ID: v.ID, Name: v.Name})
			}
		}
	}
	if s.ShowAllExperts || query != "" {
		return catalog
	}
	available := map[string]atMentionItem{}
	for _, v := range catalog {
		available[v.key()] = v
	}
	var result []atMentionItem
	add := func(key, group string) bool {
		v, ok := available[key]
		if !ok {
			return false
		}
		delete(available, key)
		if len(result) == 0 || result[len(result)-1].Group != group {
			v.Heading = group
		}
		v.Group = group
		result = append(result, v)
		return true
	}
	var recent []*session
	for _, c := range a.Sessions {
		if !c.Archived && (c.AgentID != "" || c.TeamID != "") {
			recent = append(recent, c)
		}
	}
	sort.SliceStable(recent, func(i, j int) bool { return recent[i].UpdatedAt > recent[j].UpdatedAt })
	for _, c := range recent {
		key := "expert/" + c.AgentID
		if c.TeamID != "" {
			key = "team/" + c.TeamID
		}
		add(key, "最近使用")
		if len(result) == 5 {
			break
		}
	}
	count := 0
	for _, key := range a.favoriteIDs() {
		if add(key, "收藏") {
			count++
		}
		if count == 5 {
			break
		}
	}
	if len(result) == 0 {
		return catalog[:min(5, len(catalog))]
	}
	return result
}

func (a *preview) recipientRow(s *session, item atMentionItem, index int, matches func() []atMentionItem) {
	if item.Heading != "" {
		menuCaption(item.Heading)
	}
	iconName, label := "user", "专家 · "+item.Name
	switch item.Kind {
	case "team":
		iconName, label = "activity", "专家团 · "+item.Name
	case "skill":
		iconName, label = "sparkle", "技能 · "+item.Name
	}
	selected := live(func() bool { n := len(matches()); return n > 0 && (s.MentionIndex%n+n)%n == index })
	ui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
		row := menuOption(iconName, label, selected).Style(style.Width(0), style.Grow(1), style.MinWidth(0)).OnClick(tap(func() { a.chooseMention(s, item) }))
		if item.Kind != "skill" {
			fav := live(func() bool { return slices.Contains(a.favoriteIDs(), item.key()) })
			name := live(func() string {
				if fav() {
					return "取消收藏 " + item.Name
				}
				return "收藏 " + item.Name
			})
			iconButton("star", "收藏").Label(name).Tooltip(name).Style(style.Width(30), style.Height(30), style.TextColor(style.Palette.TextMuted), style.When(fav, style.TextColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(.12)))).OnClick(tap(func() { a.toggleFavorite(item); s.MentionIndex = 0 }))
		}
		ui.Watch(live(func() bool { return s.MentionJump && selected() }), func(jump, _ bool) {
			if jump {
				row.ScrollIntoView(ui.ScrollIntoViewOptions{})
				s.MentionJump = false
				touch()
			}
		})
	})
}
