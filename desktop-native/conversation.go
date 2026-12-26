package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type conversationMatch struct {
	Index, Offset int
	Snippet       string
}

func conversationText(m *message) string {
	if m.Tool != "" {
		return strings.Join([]string{m.Tool, pretty(m.Args), m.Text, m.Result, pretty(m.Details)}, "\n")
	}
	return m.Text
}
func conversationMatches(messages []*message, query string) []conversationMatch {
	if strings.TrimSpace(query) == "" {
		return nil
	}
	needle := []rune(strings.Map(unicode.ToLower, query))
	var matches []conversationMatch
	for index, m := range messages {
		text := []rune(conversationText(m))
		folded := []rune(strings.Map(unicode.ToLower, string(text)))
		for at := 0; at+len(needle) <= len(folded); {
			found := true
			for j, r := range needle {
				if folded[at+j] != r {
					found = false
					break
				}
			}
			if !found {
				at++
				continue
			}
			matches = append(matches, conversationMatch{index, at, string(text[max(0, at-40):min(len(text), at+len(needle)+100)])})
			if len(matches) >= 5000 {
				return matches
			}
			at += len(needle)
		}
	}
	return matches
}
func copyNativeConversation(s *session) string {
	var parts []string
	for _, m := range s.Messages {
		name := "EasyAgent"
		body := m.Text
		switch {
		case m.User:
			name = "你"
		case m.Tool != "":
			name = "工具 · " + m.Tool
			if m.Args != nil {
				body = pretty(m.Args)
			}
			if m.Result != "" {
				body += "\n" + m.Result
			}
		case m.Kind == "broadcast":
			name = "Agent 播报"
		case m.Kind == "file":
			name = "交付文件"
		case m.Kind != "":
			name = m.Kind
		}
		parts = append(parts, name+"\n"+body)
	}
	return strings.Join(parts, "\n\n")
}
func (a *preview) conversationFind(s *session) {
	editorFocused := derived(func() bool {
		editorFocused := false
		if f := a.Live.Workbench.Files[a.Live.Workbench.ActiveFile]; f != nil {
			editorFocused = (f.Code != nil && f.Code.Focused()) || (f.Markdown.source != nil && f.Markdown.source.Focused())
		}
		for _, m := range s.Messages {
			if m.Markdown.source != nil && m.Markdown.source.Focused() {
				editorFocused = true
			}
		}
		return editorFocused
	})
	ui.Show(live(func() bool { return !editorFocused.Get() }), func() {
		ui.Shortcut(ui.Cmd, ui.KeyF, tap(func() {
			s.FindOpen = true
			s.FindFocus = true
		}))
	})

	ui.Show(live(func() bool { return !(!s.FindOpen) }), func() {
		matches := derived(func() []conversationMatch { return conversationMatches(s.Messages, s.FindQuery) })
		if len(matches.Peek()) > 0 {
			s.FindIndex = (s.FindIndex + len(matches.Peek())) % len(matches.Peek())
		} else {
			s.FindIndex = 0
		}
		ui.Row().Key("conversation-find/"+s.RemoteID).Style(style.Gap(8), style.Padding(8, 20), style.Background(style.Palette.Surface), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			icon("search")
			input := textInput(&s.FindQuery).Placeholder("搜索消息、工具参数和输出…")
			input.Label("搜索当前会话内容").Style(style.Grow(1), style.MinWidth(0))
			ui.Show(live(func() bool { return s.FindFocus }), func() {

				input.AutoFocus()
				s.FindFocus = false

			})
			input.OnChange(tap(func() { s.FindIndex = 0; s.FindJump = true }))
			input.OnTextKey(tapB1(func(event ui.TextKey) bool {
				if event.Key == ui.KeyEnter && event.Mods == ui.Shift {
					s.FindIndex--
					s.FindJump = true
					return true
				}
				return false
			}))
			input.OnSubmit(tap(func() { s.FindIndex++; s.FindJump = true }))
			label := derived(func() string {
				label := "0 / 0"
				if len(matches.Peek()) > 0 {
					label = fmt.Sprintf("%d / %d", (s.FindIndex%len(matches.Get())+len(matches.Get()))%len(matches.Get())+1, len(matches.Get()))
				}
				return label
			})
			ui.Text(label.Get).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			iconButton("chevron-up", "上一个匹配").Disabled(live(func() bool { return len(matches.Get()) == 0 })).OnClick(tap(func() { s.FindIndex--; s.FindJump = true }))
			iconButton("chevron-down", "下一个匹配").Disabled(live(func() bool { return len(matches.Get()) == 0 })).OnClick(tap(func() { s.FindIndex++; s.FindJump = true }))
			iconButton("x", "关闭会话搜索").OnClick(tap(func() { s.FindOpen = false; s.FindQuery = ""; a.ReturnToComposer = true }))
		})
		// TODO(mygo 1.0): this handler changes s.FindOpen, s.FindQuery, a.ReturnToComposer, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Shortcut(0, ui.KeyEscape, tap(func() {
			s.FindOpen = false
			s.FindQuery = ""
			a.ReturnToComposer = true
		}))
	}, func() {

		return

	})
}

type conversationUnit struct {
	kind     string
	start    int
	end      int
	selected int
	first    *message
	process  processRange
}

func (a *preview) conversationUnits(s *session, selected int) []conversationUnit {
	var units []conversationUnit
	for i := 0; i < len(s.Messages); {
		m := s.Messages[i]
		if a.Live != nil && !m.User {
			p := conversationProcess(s, i)
			limit := p.End
			if p.Answer >= 0 {
				limit = p.Answer
			}
			needsProcess := false
			for j := i; j < limit; j++ {
				if s.Messages[j].Kind == "thought" || (s.Messages[j].Kind == "" && s.Messages[j].Tool == "") {
					needsProcess = true
					break
				}
			}
			if needsProcess {
				match := -1
				if selected >= i && selected < p.End {
					match = selected
				}
				units = append(units, conversationUnit{kind: "process", start: i, end: p.End, selected: match, first: m, process: p})
				i = p.End
				continue
			}
		}
		if a.Live != nil && m.Kind == "tool" {
			end := i + 1
			for end < len(s.Messages) && s.Messages[end].Kind == "tool" {
				end++
			}
			match := -1
			if selected >= i && selected < end {
				match = selected
			}
			units = append(units, conversationUnit{kind: "tools", start: i, end: end, selected: match, first: m})
			i = end
			continue
		}
		match := -1
		if selected == i {
			match = selected
		}
		units = append(units, conversationUnit{kind: "message", start: i, end: i + 1, selected: match, first: m})
		i++
	}
	return units
}

func (a *preview) conversationMessages(s *session) {
	selected := derived(func() int {
		if s.FindOpen {
			matches := conversationMatches(s.Messages, s.FindQuery)
			if len(matches) > 0 {
				return matches[(s.FindIndex%len(matches)+len(matches))%len(matches)].Index
			}
		}
		return -1
	})
	ui.Show(live(func() bool { return s.Sending && !s.Running }), func() {
		ui.Text("正在提交消息…").Style(style.TextColor(style.Palette.TextMuted)).Role(ui.RoleStatus)
	})
	units := derived(func() []conversationUnit { return a.conversationUnits(s, selected.Get()) })
	ui.For(units, func(unit conversationUnit) string { return fmt.Sprintf("%s/%d", unit.kind, unit.start) }, func(unit conversationUnit) {
		switch unit.kind {
		case "process":
			a.processMessages(s, unit.process, unit.selected)
		case "tools":
			a.toolGroup(s, unit.start, unit.end, unit.selected)
		default:
			a.conversationRow(s, unit.start, unit.selected)
		}
		if unit.kind == "tools" || unit.kind == "process" {
			a.stewardTaskCards(s, unit.start, unit.end)
			if s.AgentID != "" {
				for i := unit.start; i < unit.end && i < len(s.Messages); i++ {
					if s.Messages[i].Tool == "memory_save" {
						a.memoryReceipt(s, s.Messages[i])
					}
				}
			}
		}
	})
}

func (a *preview) memoryReceipt(s *session, m *message) {
	ui.Show(live(func() bool { return m.Status == "完成" }), func() {
		var memory nativeAgentMemory
		if json.Unmarshal([]byte(m.Result), &memory) != nil || memory.ID == "" || memory.Key == "" || memory.AgentID != s.AgentID {
			return
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			owner := a.businessAgentName(s.AgentID)
			if s.AgentID == desktopStewardID {
				owner = a.tr("管家")
			}
			a.note(fmt.Sprintf(a.tr("%s已记住 · %s"), owner, memory.Key))
			a.action("修改或忘记").OnClick(tap(func() { a.openAgentMemories(s.AgentID, memory.Key) }))
		})
	})
}

func (a *preview) conversationRow(s *session, index, selected int) {
	row := ui.Column().Style(style.MinWidth(0), style.Gap(8))
	if index == selected {
		row.Style(style.Background(style.Palette.Accent.Alpha(.07))).Style(style.Radius(6)).Label("当前搜索匹配")
		ui.Watch(live(func() bool { return s.FindJump }), func(jump, _ bool) {
			if jump {
				row.ScrollIntoView(ui.ScrollIntoViewOptions{})
				s.FindJump = false
				touch()
			}
		})
	}
	// Message actions stay hidden until the row is hovered or holds focus, so
	// history reads cleanly; keyboard users reveal them by tabbing in.
	hovered := ui.NewSignal(false)
	row.OnHover(func(in bool) { hovered.Set(in) })
	reveal := func() bool { return hovered.Get() || row.FocusWithin() }
	row.Children(func() { a.conversationMessage(s, index, s.Messages[index], reveal) })
}

type toolGroupState struct {
	Open, Touched, Running, Failed bool
	Shown                          int
	Density                        string
}

func (a *preview) toolGroup(s *session, start, end, selected int) {
	type metrics struct {
		running, failed                    bool
		success, declined, commands, files int
		duration                           float64
		density                            string
	}
	stats := derived(func() metrics {
		var out metrics
		out.density = s.Density
		files := map[string]bool{}
		for i := start; i < min(end, len(s.Messages)); i++ {
			m := s.Messages[i]
			out.running = out.running || m.Status == "执行中"
			out.failed = out.failed || m.Status == "失败" || m.Status == "未完成"
			if m.Status == "完成" {
				out.success++
			}
			if m.Status == "已拒绝" {
				out.declined++
			}
			if str(object(m.Args)["command"]) != "" {
				out.commands++
			}
			if path := toolFilePath(m); path != "" {
				files[path] = true
			}
			out.duration += m.DurationMS
		}
		out.files = len(files)
		return out
	})
	first := s.Messages[start]
	if first.toolGroup == nil {
		current := stats.Peek()
		first.toolGroup = &toolGroupState{Open: current.running || current.failed, Running: current.running, Failed: current.failed, Shown: 25, Density: current.density}
	}
	state := first.toolGroup
	if selected >= start && selected < end {
		state.Open = true
		state.Shown = max(state.Shown, selected-start+1)
	}
	ui.Watch(live(func() metrics { return stats.Get() }), func(current, _ metrics) {
		changed := false
		if state.Density != current.density {
			state.Density, state.Touched = current.density, false
			state.Open = current.running || current.failed || current.density == "verbose"
			state.Failed = current.failed
			changed = true
		}
		if current.failed && !state.Failed {
			state.Open, state.Touched = true, true
			changed = true
		}
		if state.Running && !current.running && !state.Touched {
			state.Open = false
			changed = true
		}
		state.Running, state.Failed = current.running, current.failed
		if changed {
			touch()
		}
	})
	title := live(func() string {
		m := stats.Get()
		text := fmt.Sprintf("%d 个工具调用", end-start)
		if m.commands > 0 {
			text += fmt.Sprintf(" · %d 条命令", m.commands)
		}
		if m.files > 0 {
			text += fmt.Sprintf(" · %d 个文件", m.files)
		}
		return text
	})
	status := live(func() string {
		m := stats.Get()
		text := fmt.Sprintf("%d 成功", m.success)
		if m.failed {
			text += " · 有失败"
		}
		if m.declined > 0 {
			text += fmt.Sprintf(" · %d 已拒绝", m.declined)
		}
		if m.running {
			text = "执行中 · " + text
		}
		if m.duration > 0 {
			text += fmt.Sprintf(" · %.1fs", m.duration/1000)
		}
		return text
	})
	ui.Column().Style(style.MinWidth(0), style.Gap(5)).Children(func() {
		ui.ButtonBase().Label(live(func() string { return "工具组：" + title() })).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(9, 10), style.Gap(8), style.Radius(7), style.Background(style.Palette.Surface)).Expanded(live(func() bool { return state.Open })).OnClick(tap(func() { state.Open = !state.Open; state.Touched = true })).Children(func() {
			ui.Icon(live(func() *ui.SVG {
				if state.Open {
					return icons["chevron-down"]
				}
				return icons["chevron-right"]
			})).Style(style.FontSize(16))
			icon("wrench")
			ui.Text(title).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Text(status).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
		})
		ui.Show(live(func() bool { return state.Open }), func() {
			visible := derived(func() []int {
				var indexes []int
				for i := start; i < min(end, min(len(s.Messages), start+state.Shown)); i++ {
					indexes = append(indexes, i)
				}
				return indexes
			})
			ui.For(visible, func(i int) int { return i }, func(i int) {
				m := s.Messages[i]
				if selected == i && !m.ExpansionTouched {
					m.Expanded = true
					m.ExpansionTouched = true
				}
				a.conversationRow(s, i, selected)
			})
			ui.Show(live(func() bool { return state.Shown < end-start }), func() {
				a.action(live(func() string {
					return fmt.Sprintf("显示更多调用（还剩 %d 个）", max(0, end-start-state.Shown))
				})).Style(style.AlignSelf(style.Start)).OnClick(tap(func() { state.Shown += 25 }))
			})
		})
	})
	for i := start; i < end && i < len(s.Messages); i++ {
		if s.Messages[i].Tool == "create_workflow" {
			a.conversationWorkflow(s, s.Messages[i])
		}
	}
}
func toolFilePath(m *message) string {
	for _, key := range []string{"file_path", "absolute_path", "path", "filename"} {
		if path := str(object(m.Args)[key]); path != "" {
			return path
		}
	}
	return ""
}
func toolDescription(m *message) string {
	args := object(m.Args)
	for _, key := range []string{"command", "path", "file_path", "pattern", "query", "url", "description"} {
		if text := str(args[key]); text != "" {
			return text
		}
	}
	return ""
}

var toolReadLines = regexp.MustCompile(`(?i)\((\d+)\s+lines?\)|read\s+lines:\s*(\d+-\d+)`)
var toolExitCode = regexp.MustCompile(`(?i)exit\s*code:?\s*(-?\d+)`)
var ansiSequence = regexp.MustCompile("\\x1b\\[[0-?]*[ -/]*[@-~]")

func toolSummary(m *message) string {
	if m.Tool == "search_tools" && m.Status == "完成" {
		if details := object(m.Details); str(details["kind"]) == "tool_discovery" {
			return fmt.Sprintf("已加载 %d 个工具", len(list(details["selected"])))
		}
	}
	if m.Tool == "task" || m.Tool == "team_delegate" {
		if n := len(m.Steps); n > 0 {
			return fmt.Sprintf("%d 步", n)
		}
		return ""
	}
	if m.Status != "完成" {
		return ""
	}
	if match := toolExitCode.FindStringSubmatch(m.Result); len(match) > 1 {
		return "退出码 " + match[1]
	}
	if match := toolReadLines.FindStringSubmatch(m.Result); len(match) > 1 {
		if match[1] != "" {
			return "读取 " + match[1] + " 行"
		}
		return "读取行 " + match[2]
	}
	if path := toolFilePath(m); path != "" {
		return portableBase(path)
	}
	return ""
}
func (a *preview) nativeTool(m *message) {
	c := ui.Current()
	ui.Column().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
		label := live(func() string {
			if m.Expanded {
				return "收起工具结果"
			}
			return "展开工具结果"
		})
		head := ui.ButtonBase().Label(label).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(7, 9), style.Gap(8), style.Radius(6), style.Background(style.Palette.Surface)).Expanded(live(func() bool { return m.Expanded })).OnClick(tap(func() { m.Expanded = !m.Expanded; m.ExpansionTouched = true }))
		head.Children(func() {
			ui.Icon(live(func() *ui.SVG {
				if m.Expanded {
					return icons["chevron-down"]
				}
				return icons["chevron-right"]
			})).Style(style.FontSize(16))
			color := live(func() style.Color {
				if m.Status == "失败" || m.Status == "未完成" {
					return style.Palette.Danger
				}
				if m.Status == "已拒绝" {
					return style.Palette.Warning
				}
				return style.Palette.TextMuted
			})
			ui.Row().Style(style.TextColor(color)).Children(func() {
				ui.Icon(live(func() *ui.SVG {
					switch {
					case m.Status == "已拒绝":
						return icons["shield"]
					case m.Status == "失败" || m.Status == "未完成":
						return icons["alert-circle"]
					case m.Status == "执行中" || m.Kind == "thought":
						return icons["activity"]
					default:
						return icons["check"]
					}
				})).Style(style.FontSize(16))
			})
			name := derived(func() string {
				name := m.Tool
				if m.Tool == "task" {
					name = "子任务"
				}
				if m.Tool == "team_delegate" {
					name = "成员：" + str(object(m.Args)["member"])
				}
				if m.Tool == "search_tools" {
					name = a.tr("查找工具")
				}
				return name
			})
			ui.Text(name.Get).Style(style.FontSize(12), style.FontWeight(500))
			ui.Text(live(func() string { return toolDescription(m) })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Show(live(func() bool { return toolSummary(m) != "" }), func() {
				ui.Text(live(func() string { return toolSummary(m) })).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.MaxWidth(110), style.SingleLine(true))
			})
			ui.Text(live(func() string { return m.Status })).Style(style.FontSize(10), style.TextColor(color))
		})
		ui.Show(live(func() bool { return m.Expanded }), func() {
			ui.Column().Style(style.Padding(8, 10), style.Gap(8), style.MinWidth(0)).Children(func() {
				ui.Show(live(func() bool { return m.Args != nil }), func() {

					nativeDisclosure("arguments", "调用参数", func() { nativePre(live(func() string { return pretty(m.Args) })) })

				})
				ui.Show(live(func() bool { return len(m.Details) > 0 }), func() {

					nativeDisclosure("details", "执行详情", func() { nativePre(live(func() string { return pretty(m.Details) })) })

				})
				if path := toolFilePath(m); path != "" {
					flatButton("file", path).Style(style.AlignSelf(style.Start), style.FontSize(11), style.MinWidth(0)).Label("工具文件：" + path).OnClick(tap(func() { a.openResource("files"); a.openNativeFile(path) }))
				}
				a.action("加入整理材料").Style(style.AlignSelf(style.Start)).OnClick(tap(func() {
					text := m.Result
					if text == "" {
						text = m.Text
					}
					a.collectMaterial(text, "session:"+a.current().RemoteID+"/tool:"+m.CallID)
				}))
				ui.Show(live(func() bool { return !(m.Kind == "thought" || m.Kind == "compaction") }), func() {
					ui.Show(live(func() bool { return !(m.Tool == "task" || m.Tool == "team_delegate") }), func() {
						type diffText struct{ old, next string }
						texts := derived(func() diffText {
							args := object(m.Args)
							var result diffText
							for _, key := range []string{"old_string", "old_text", "oldText"} {
								if result.old = str(args[key]); result.old != "" {
									break
								}
							}
							for _, key := range []string{"new_string", "new_text", "newText"} {
								if result.next = str(args[key]); result.next != "" {
									break
								}
							}
							return result
						})
						ui.Show(live(func() bool { value := texts.Get(); return value.old != "" && value.next != "" }), func() {
							nativeDisclosure("inline-diff", "修改预览", func() {
								diff := &editor.DiffState{Old: editor.NewBuffer(""), New: editor.NewBuffer(""), Wrap: true}
								ui.Watch(live(func() diffText { return texts.Get() }), func(value, _ diffText) {
									diff.Old.Reset(value.old)
									diff.New.Reset(value.next)
								})
								ui.Column().Style(style.Height(230), style.MinWidth(0)).Children(func() { editor.DiffView(diff).Style(style.Width(style.Fill), style.Height(style.Fill)) })
							})
						})
						result := derived(func() string {
							result := m.Result
							if result == "" && m.Args == nil {
								result = m.Text
							}
							if result == "" && m.Status == "未完成" {
								result = "此工具调用未完成或已中断"
							}
							return result
						})
						nativePre(live(func() string { return ansiSequence.ReplaceAllString(result.Get(), "") }))
						a.action("复制输出").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { c.WriteClipboard(result.Get()); c.Toast("已复制输出") }))
					}, func() {

						a.subagentDetail(m)
						return

					})
				}, func() {

					a.renderSessionMarkdown(&m.Markdown, m.Text, a.current(), "", false)
					return

				})
			})
		}, func() {

			return

		})
	})
}

// subagentDetail shows a task call as a sub-task: the steps it took and, once
// done, its answer as rendered Markdown (#244).
func (a *preview) subagentDetail(m *message) {
	ui.Show(live(func() bool { return len(m.Steps) > 0 }), func() {

		nativeDisclosure("steps", fmt.Sprintf("执行步骤（%d）", len(m.Steps)), func() {
			ui.Column().Style(style.Gap(3)).Children(func() {
				for i, step := range m.Steps {
					ui.Text(step).Key(i).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0))
				}
			})
		})

	})
	ui.Show(live(func() bool { return !(m.Status == "执行中") }), func() {
		ui.Show(live(func() bool { return !(strings.TrimSpace(m.Result) == "") }), func() {
			a.renderSessionMarkdown(&m.Markdown, m.Result, a.current(), "", false)
		}, func() {

			a.note("子任务没有返回结论")
			return

		})
	}, func() {

		a.note("子任务执行中…")
		return

	})
}

func (a *preview) nativeThought(s *session, i int, m *message) {
	c := ui.Current()
	isGenerating := derived(func() bool { return s.Running && m.DurationMS == 0 && i == len(s.Messages)-1 })
	expanded := derived(func() bool {
		if m.ExpansionTouched {
			return m.Expanded
		}
		return isGenerating.Get()
	})
	ui.Column().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
		head := ui.ButtonBase().Label(live(func() string {
			if expanded.Get() {
				return "收起深度思考"
			}
			return "展开深度思考"
		})).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(6, 10), style.Gap(8), style.Radius(6), style.Background(style.Palette.SurfaceHover.Alpha(.3))).Expanded(expanded.Get).OnClick(tap(func() {
			m.Expanded = !expanded.Peek()
			m.ExpansionTouched = true
		}))
		head.Children(func() {
			ui.Show(expanded.Get, func() { icon("chevron-down") }, func() { icon("chevron-right") })
			ui.Show(isGenerating.Get, func() {
				ui.Row().Style(style.TextColor(style.Palette.Accent)).Children(func() { icon("activity") })
			}, func() {
				ui.Row().Style(style.TextColor(style.Palette.TextMuted)).Children(func() { icon("sparkle") })
			})
			ui.Text("思考过程").Style(style.FontSize(12), style.FontWeight(500))
			ui.Spacer()
			ui.Text(live(func() string {
				words := utf8.RuneCountInString(strings.TrimSpace(m.Text))
				if isGenerating.Get() {
					if words == 0 {
						return "正在思考…"
					}
					return fmt.Sprintf("正在思考 · %d 字", words)
				}
				if words == 0 {
					return "深度思考"
				}
				return fmt.Sprintf("已深度思考 · %d 字", words)
			})).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		})
		ui.Show(expanded.Get, func() {
			ui.Column().Style(style.Padding(10, 14), style.Background(style.Palette.Surface.Alpha(.35)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(.5)), style.Radius(8), style.MinWidth(0)).Children(func() {
				ui.Show(live(func() bool { return strings.TrimSpace(m.Text) == "" && isGenerating.Get() }), func() {

					a.text("思考中…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))

				}, func() {

					text := live(func() string { return m.Text })
					ui.Show(isGenerating.Get, func() { a.renderSessionMarkdown(&m.Markdown, text, s, "", true) }, func() { a.renderSessionMarkdown(&m.Markdown, text, s, "", false) })

				})
				ui.Show(live(func() bool { return !isGenerating.Get() && strings.TrimSpace(m.Text) != "" }), func() {

					ui.Row().Children(func() {
						iconButton("copy", "复制思考内容").Style(style.Width(24), style.Height(24)).OnClick(tap(func() {
							c.WriteClipboard(m.Text)
							c.Toast("已复制思考内容")
						}))
					})

				})
			})
		}, func() {

			return

		})
	})
}
