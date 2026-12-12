package main

import (
	"context"
	"errors"
	"fmt"

	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const sessionSearchPageSize = 30

type sessionSearchHit struct {
	SessionID  string `json:"session_id"`
	Title      string `json:"title"`
	Workspace  string `json:"workspace"`
	Archived   bool   `json:"archived"`
	UpdatedAt  int64  `json:"updated_at"`
	EntryID    string `json:"entry_id"`
	Role       string `json:"role"`
	Timestamp  int64  `json:"timestamp"`
	Snippet    string `json:"snippet"`
	MatchStart int    `json:"match_start"`
	MatchEnd   int    `json:"match_end"`
}
type sessionSearchResponse struct {
	Hits        []sessionSearchHit `json:"hits"`
	Total       int                `json:"total"`
	Unavailable int                `json:"unavailable_sessions"`
}
type sessionHistoryMessage struct {
	EntryID   string `json:"entry_id"`
	Role      string `json:"role"`
	Timestamp int64  `json:"timestamp"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
	Document  markdownDocument
}
type sessionHistoryPreview struct {
	SessionID, EntryID, Query, Error string
	Loading, Jump                    bool
	Messages                         []sessionHistoryMessage `json:"messages"`
}
type nativeSessionSearch struct {
	Query, Workspace, Archive, Period, Error string
	Due                                      time.Time
	Cancel                                   context.CancelFunc
	Version                                  uint64
	Loading, Loaded, Focus, Composing        bool
	Offset                                   int
	Result                                   sessionSearchResponse
	Target                                   *sessionSearchHit
	TargetQuery                              string
	History                                  *sessionHistoryPreview
}

func (a *preview) resetSessionSearch() {
	s := &a.Live.SessionSearch
	if s.Cancel != nil {
		s.Cancel()
	}
	*s = nativeSessionSearch{Version: s.Version + 1}
}

func (a *preview) queueSessionSearch() {
	s := &a.Live.SessionSearch
	if s.Cancel != nil {
		s.Cancel()
		s.Cancel = nil
	}
	s.Version++
	s.Query = strings.TrimSpace(a.Search)
	s.Result = sessionSearchResponse{}
	s.Offset, s.Error, s.Loading, s.Loaded = 0, "", false, false
	s.Due = time.Time{}
	if s.Query != "" {
		s.Due = time.Now().Add(250 * time.Millisecond)
	}
}

func (a *preview) tickSessionSearch() bool {
	s := &a.Live.SessionSearch
	if s.Composing {
		return false
	}
	if s.Query != strings.TrimSpace(a.Search) {
		a.queueSessionSearch()
		return true
	}
	if !s.Due.IsZero() && !time.Now().Before(s.Due) {
		s.Due = time.Time{}
		a.searchSessionPage(0)
		return true
	}
	return false
}

func (a *preview) searchSessionPage(offset int) {
	l, s := a.Live, &a.Live.SessionSearch
	if s.Cancel != nil {
		s.Cancel()
	}
	s.Version++
	version, epoch, b := s.Version, l.epoch, l.Client
	s.Due, s.Error = time.Time{}, ""
	if s.Query == "" {
		return
	}
	if utf8.RuneCountInString(s.Query) > 256 {
		s.Error = "搜索内容最多 256 个字"
		return
	}
	if !l.Connected || b == nil {
		s.Error = "连接当前主机后即可搜索历史会话"
		return
	}
	values := map[string]string{"q": s.Query, "limit": strconv.Itoa(sessionSearchPageSize), "offset": strconv.Itoa(offset)}
	if s.Workspace != "全部项目" {
		values["workspace"] = s.Workspace
	}
	values["archived"] = map[string]string{"最近会话": "false", "已归档": "true"}[s.Archive]
	if days := map[string]int{"最近 7 天": 7, "最近 30 天": 30}[s.Period]; days > 0 {
		values["since"] = strconv.FormatInt(time.Now().AddDate(0, 0, -days).UnixMilli(), 10)
	}
	parent := l.hostCtx
	if parent == nil {
		parent = l.ctx
	}
	ctx, cancel := context.WithCancel(parent)
	s.Cancel = cancel
	s.Loading = true
	path := "/sessions/search" + query(values)
	go func() {
		defer cancel()
		var result sessionSearchResponse
		err := b.request(ctx, "GET", path, nil, &result)
		a.post(epoch, func() {
			if s.Version != version {
				return
			}
			s.Loading, s.Loaded, s.Cancel = false, true, nil
			if err != nil {
				s.Result = sessionSearchResponse{}
				s.Error = "搜索失败：" + err.Error()
				if strings.Contains(err.Error(), "HTTP 404") {
					s.Error = "当前主机尚不支持全文搜索，请升级该主机上的 EasyAgent"
				}
				if errors.Is(err, errUnauthorized) {
					a.reportLiveError(err)
				}
				return
			}
			s.Result, s.Offset = result, offset
		})
	}()
}

func (a *preview) sessionSearchControls() {
	s := &a.Live.SessionSearch
	if s.Workspace == "" {
		s.Workspace = "全部项目"
	}
	if s.Archive == "" {
		s.Archive = "全部会话"
	}
	if s.Period == "" {
		s.Period = "不限时间"
	}
	name := derived(func() string {
		name := localHostName()
		for _, h := range a.Live.Config.Hosts {
			if h.ID == a.Live.Config.ActiveHost {
				name = h.Name
			}
		}
		return name
	})
	ui.Text(live(func() string { return "搜索范围：" + name.Get() })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MaxLines(1)).Tooltip("搜索此主机保存的标题、提问和回答，默认包含已归档会话")
	projects := derived(func() []string {
		result := []string{"全部项目"}
		seen := map[string]bool{}
		for _, session := range a.Sessions {
			if session.Workspace != "" && !seen[session.Workspace] {
				seen[session.Workspace] = true
				result = append(result, session.Workspace)
			}
		}
		sort.Strings(result[1:])
		return result
	})
	remountOn(live(func() string { return strings.Join(projects.Get(), "\x00") }), func() {
		a.selectControl("搜索项目", &s.Workspace, projects.Peek()).Style(style.Width(style.Fill), style.MinWidth(0)).OnChange(tap(a.queueSessionSearch))
	})
	ui.Row().Style(style.Gap(6)).Children(func() {
		a.selectControl("搜索归档范围", &s.Archive, []string{"全部会话", "最近会话", "已归档"}).Style(style.Grow(1), style.MinWidth(0)).OnChange(tap(a.queueSessionSearch))
		a.selectControl("搜索时间范围", &s.Period, []string{"不限时间", "最近 7 天", "最近 30 天"}).Style(style.Grow(1), style.MinWidth(0)).OnChange(tap(a.queueSessionSearch))
	})
}

func searchHighlighted(text string, start, end int) ui.Element {
	runes := []rune(text)
	start, end = max(0, min(start, len(runes))), max(0, min(end, len(runes)))
	if end <= start {
		return ui.Text(text)
	}
	return ui.RichText(func() {
		ui.Text(string(runes[:start]))
		ui.Text(string(runes[start:end])).Style(style.FontWeight(600), style.Background(style.Palette.Accent.Alpha(.18)))
		ui.Text(string(runes[end:]))
	})
}

func (a *preview) sessionSearchResults() {
	s := &a.Live.SessionSearch
	ui.Column().Style(style.Gap(5), style.MinWidth(0)).Children(func() {
		ui.Show(live(func() bool { return s.Error != "" }), func() {
			ui.Text(live(func() string { return s.Error })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Padding(8)).Role(ui.RoleStatus)
			flatButton("refresh", "重新搜索").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.searchSessionPage(0) }))
		}, func() {
			ui.Show(live(func() bool { return s.Loading || !s.Loaded }), func() {
				ui.Text("正在搜索历史会话…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(8)).Role(ui.RoleStatus)
				ui.Text("首次搜索会建立索引，之后自动更新。").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Padding(0, 8))
			}, func() {
				ui.Show(live(func() bool { return s.Result.Unavailable > 0 }), func() {
					ui.Text(live(func() string {
						return fmt.Sprintf("%d 个会话暂时无法读取，结果可能不完整", s.Result.Unavailable)
					})).Style(style.FontSize(11), style.TextColor(style.Palette.Danger), style.Padding(8))
				})
				ui.Show(live(func() bool { return s.Result.Total > 0 }), func() {
					ui.Text(live(func() string { return fmt.Sprintf("%d 条匹配", s.Result.Total) })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Padding(6, 8))
					ui.For(indexedItems(live(func() []sessionSearchHit { return s.Result.Hits })), func(entry indexed[sessionSearchHit]) int { return entry.Index }, func(entry indexed[sessionSearchHit]) {
						hit := entry.Item
						ui.ButtonBase().Key(hit.SessionID+"/"+hit.EntryID).Label("打开搜索结果："+hit.Title+" / "+hit.EntryID).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(10, 8), style.Radius(6), style.Hover(style.Background(style.Palette.SurfaceHover))).Disabled(live(func() bool { return !a.Live.Connected })).OnClick(tap(func() { a.openSessionSearchHit(hit) })).Children(func() {
							ui.Column().Style(style.Gap(5), style.MinWidth(0), style.Grow(1)).Children(func() {
								ui.Text(hit.Title).Style(style.FontSize(13), style.FontWeight(600), style.MaxLines(1), style.MinWidth(0))
								searchHighlighted(strings.ReplaceAll(hit.Snippet, "\n", " "), hit.MatchStart, hit.MatchEnd).Style(style.FontSize(12), style.LineHeight(1.5), style.MaxLines(3), style.MinWidth(0))
								role := map[string]string{"title": "标题", "user": "你", "assistant": "回答"}[hit.Role]
								project := filepath.Base(hit.Workspace)
								if hit.Workspace == "" {
									project = "未分组"
								}
								meta := project + " · " + role
								if hit.Archived {
									meta += " · 已归档"
								}
								ui.Text(meta).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.MaxLines(1)).Tooltip(hit.Workspace)
								ui.Text(time.UnixMilli(hit.UpdatedAt).Local().Format("2006-01-02 15:04")).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
							})
						})
					})
					ui.Show(live(func() bool { return s.Result.Total > sessionSearchPageSize }), func() {
						ui.Row().Style(style.Padding(8, 0), style.Gap(4), style.Align(style.Center)).Children(func() {
							iconButton("arrow-left", "上一页搜索结果").Disabled(live(func() bool { return s.Offset == 0 })).OnClick(tap(func() { a.searchSessionPage(max(0, s.Offset-sessionSearchPageSize)) }))
							ui.Text(live(func() string {
								return fmt.Sprintf("%d–%d / %d", s.Offset+1, s.Offset+len(s.Result.Hits), s.Result.Total)
							})).Style(style.FontSize(11), style.Grow(1), style.TextAlign(style.Center))
							iconButton("chevron-right", "下一页搜索结果").Disabled(live(func() bool { return s.Offset+len(s.Result.Hits) >= s.Result.Total })).OnClick(tap(func() { a.searchSessionPage(s.Offset + sessionSearchPageSize) }))
						})
					})
				}, func() {
					ui.Text("没有匹配的会话内容").Style(style.FontSize(13), style.Padding(8, 8, 0, 8))
					ui.Text("试试对话中的短句、文件名或报错，也可以扩大项目和时间范围。").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 8))
				})
			})
		})
	})
}

func (a *preview) openSessionSearchHit(hit sessionSearchHit) {
	var target *session
	for _, candidate := range a.Sessions {
		if candidate.RemoteID == hit.SessionID {
			target = candidate
			break
		}
	}
	if target == nil {
		target = &session{ID: a.NextID, RemoteID: hit.SessionID, Title: hit.Title, Workspace: hit.Workspace, Project: filepath.Base(hit.Workspace), Archived: hit.Archived}
		a.NextID++
		a.Sessions = append(a.Sessions, target)
	}
	a.selectSession(target.ID)
	a.Archived = hit.Archived
	if hit.EntryID == "" {
		return
	}
	s := &a.Live.SessionSearch
	s.Target, s.TargetQuery = &hit, s.Query
	// Resolve against the fresh snapshot; cached messages may predate a compact.
}

func (a *preview) resolveSessionSearchHit(s *session) {
	search := &a.Live.SessionSearch
	hit := search.Target
	if hit == nil || hit.SessionID != s.RemoteID || a.current() != s {
		return
	}
	search.Target = nil
	matches := conversationMatches(s.Messages, search.TargetQuery)
	for index, match := range matches {
		m := s.Messages[match.Index]
		if m.EntryID == hit.EntryID && m.Tool == "" && m.Kind == "" {
			s.FindOpen, s.FindJump, s.FindFocus = true, true, false
			s.FindQuery, s.FindIndex = search.TargetQuery, index
			return
		}
	}
	a.openSearchHistory(*hit, search.TargetQuery)
}

func (a *preview) openSearchHistory(hit sessionSearchHit, q string) {
	l := a.Live
	preview := &sessionHistoryPreview{SessionID: hit.SessionID, EntryID: hit.EntryID, Query: q, Loading: true, Jump: true}
	l.SessionSearch.History = preview
	epoch, b, ctx := l.epoch, l.Client, l.hostCtx
	if ctx == nil {
		ctx = l.ctx
	}
	go func() {
		var response sessionHistoryPreview
		err := b.request(ctx, "GET", sessionPath(hit.SessionID)+"/history"+query(map[string]string{"entry_id": hit.EntryID}), nil, &response)
		a.post(epoch, func() {
			if l.SessionSearch.History != preview {
				return
			}
			preview.Loading = false
			if err != nil {
				preview.Error = "无法读取历史片段：" + err.Error()
				return
			}
			preview.Messages = response.Messages
		})
	}()
}

func (a *preview) searchHistoryTranscript() {
	h := a.Live.SessionSearch.History
	ui.Row().Style(style.Gap(8), style.Padding(10, 20), style.Background(style.Palette.Surface)).Children(func() {
		ui.Text("历史片段 · 只读").Style(style.FontSize(13), style.Grow(1))
		flatButton("arrow-left", "返回当前对话").OnClick(tap(func() { a.Live.SessionSearch.History = nil }))
	})
	ui.ScrollView().Key("search-history/"+h.SessionID+"/"+h.EntryID).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(816), style.MinWidth(0), style.Margin(0, style.AutoMargin), style.Padding(20), style.Gap(18)).Children(func() {
			ui.Text("原始消息可能已被压缩，或位于另一条历史分支。查看这里不会改变当前对话的上下文。").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			ui.Show(live(func() bool { return !(h.Loading) }), func() {
				ui.Show(live(func() bool { return !(h.Error != "") }), func() {
					ui.For(indexedItems(live(func() []sessionHistoryMessage { return h.Messages })), func(entry indexed[sessionHistoryMessage]) int { return entry.Index }, func(entry indexed[sessionHistoryMessage]) {
						i := entry.Index

						m := &h.Messages[i]
						row := ui.Column().Key(m.EntryID).Style(style.MinWidth(0), style.Gap(8), style.Padding(12), style.Radius(6))
						if m.EntryID == h.EntryID {
							row.Style(style.Background(style.Palette.Accent.Alpha(.07))).Label("历史搜索命中")
							if h.Jump {
								row.ScrollIntoView(ui.ScrollIntoViewOptions{})
								h.Jump = false
							}
						}
						row.Children(func() {
							role := "EasyAgent"
							if m.Role == "user" {
								role = "你"
							}
							ui.Text(live(func() string { return role + " · " + time.UnixMilli(m.Timestamp).Local().Format("2006-01-02 15:04") })).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							ui.Show(live(func() bool { return largeRichText(m.Text) }), func() {

								m.Document.render(m.Text)

							}, func() {

								matches := derived(func() []conversationMatch { return conversationMatches([]*message{{Text: m.Text}}, h.Query) })
								start, end := 0, 0
								if len(matches.Peek()) > 0 {
									start = matches.Peek()[0].Offset
									end = start + utf8.RuneCountInString(h.Query)
								}
								searchHighlighted(m.Text, start, end).Style(style.FontSize(14), style.LineHeight(1.7), style.MinWidth(0)).Selectable()

							})
							ui.Show(live(func() bool { return m.Truncated }), func() {

								ui.Text("相邻消息较长，仅显示开头；可搜索这条消息中的文字查看原文。").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))

							})
						})

					})
				}, func() {

					ui.Text(live(func() string { return h.Error })).Style(style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
					return

				})
			}, func() {

				ui.Text("正在读取原始消息…").Role(ui.RoleStatus)
				return

			})
		})
	})
	// TODO(mygo 1.0): this handler changes a.Live.SessionSearch.History, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	ui.Shortcut(0, ui.KeyEscape, tap(func() {
		a.Live.SessionSearch.History = nil
	}))
}
