package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/gorilla/websocket"
)

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
type nativeFile struct {
	RestoredPreview                            *bool
	Kind, Error                                string
	Loading, Editing                           bool
	Data                                       []byte
	SVG                                        *ui.SVG
	Scroll                                     scrollState
	Markdown                                   markdownDocument
	PDFPage, PDFCount                          int
	Zoom                                       float32
	Path, Original, SessionID, Workspace, Host string
	Code                                       *editor.State
	Preview                                    bool
	Image                                      *ui.Bitmap
}

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type nativeWorkbench struct {
	Capture                                                                          captureWorkbench
	KBCloud                                                                          kbTagCloud
	KBPaneWidth                                                                      float32
	KBActiveTag                                                                      string
	KBSearchAt                                                                       time.Time
	SavedFiles                                                                       map[string]fileWorkspace
	RestoredFiles                                                                    map[string]bool
	KBView, KBCategory, KBTag                                                        string
	PendingReviewPath                                                                string
	Scope                                                                            string
	FileScope                                                                        string
	ShowTree, FileOpenMenu, SearchLoaded, SearchLoading                              bool
	Directories                                                                      map[string]*nativeDirectory
	SearchFiles                                                                      []string
	CompactInstructions                                                              string
	Tab, Directory, Search, ActiveFile, SelectedRun, SelectedChange, KBQuery, KBPath string
	KBEntry                                                                          map[string]any
	Files                                                                            map[string]*nativeFile
	Tabs                                                                             []string
	Diff                                                                             *editor.DiffState
	ReviewLayout                                                                     editor.DiffLayout
	ReviewLayoutSet                                                                  bool
	// Terminals are the open shells; TerminalOpen shows the panel.
	Terminals                      []*terminalTab
	ActiveTerminal, NextTerminalID int
	TerminalOpen                   bool
	// BackgroundTask is the task whose output the 「后台」 page shows.
	BackgroundTask    string
	BackgroundFetched time.Time
}

func newNativeWorkbench() nativeWorkbench {
	return nativeWorkbench{Tab: "files", Files: map[string]*nativeFile{}, SavedFiles: map[string]fileWorkspace{}, RestoredFiles: map[string]bool{}}
}

// close ends every shell; used when the host connection is replaced.
func (w *nativeWorkbench) close() {
	for _, t := range w.Terminals {
		t.close()
	}
	w.Terminals = nil
	w.ActiveTerminal = 0
	w.TerminalOpen = false
}
func (a *preview) workspacePath(resource, path, sid string) string {
	return "/workspace/" + resource + query(map[string]string{"path": path, "session_id": sid})
}
func (a *preview) openResource(tab string) {
	if !a.Workbench || a.Live.Workbench.Tab != tab {
		a.Live.Workbench.ReviewLayoutSet = false
	}
	a.closeWork()
	a.Workbench = true
	a.Live.Workbench.Tab = tab
	a.refreshWorkbench()
}
func (a *preview) refreshWorkbench() {
	a.bindWorkbench()
	l := a.Live
	w := &l.Workbench
	s := a.current()
	if l.Client == nil {
		return
	}
	switch w.Tab {
	case "inbox":
		a.resource("inbox", "/inbox")
	case "files":
		a.bindFileScope()
		w.Directories = map[string]*nativeDirectory{}
		w.SearchLoaded = false
		a.readNativeDirectory(s.Workspace)
	case "review":
		if s.RemoteID != "" {
			a.resource("review", sessionPath(s.RemoteID)+"/run-files")
		}
	case "context":
		if s.RemoteID != "" {
			a.resource("context", sessionPath(s.RemoteID)+"/context")
		}
	case "background":
		a.loadBackgroundTasks(s)
	case "workflow":
		a.resource("workflows", "/dynamic-workflows")
		if l.WorkflowSelected != "" {
			a.resource("workflow-detail", "/dynamic-workflows/"+url.PathEscape(l.WorkflowSelected))
		}
	case "skills":
		if s.RemoteID != "" {
			a.resource("capabilities", sessionPath(s.RemoteID)+"/capabilities")
		}
	case "tools":
		a.resource("tools", "/tools")
	case "profile":
		if s.AgentID != "" {
			delete(l.Data, "business-context-memory")
			a.resource("business-context-memory", "/agents/"+s.AgentID+"/memories")
			return
		}
		a.resource("profile", "/profile")
	case "kb":
		if s.AgentID != "" {
			delete(l.Data, "business-context-document")
			delete(l.Data, "business-context-knowledge")
			a.resource("business-context-knowledge", "/agents/"+s.AgentID+"/knowledge"+query(map[string]string{"q": w.KBQuery}))
			return
		}
		if w.KBView == "tags" {
			if w.KBActiveTag != "" {
				a.resource("kb-tag-entries", "/kb/entries"+query(map[string]string{"tag": w.KBActiveTag}))
			}
		} else if w.KBView == "" {
			a.resource("kb", "/kb/entries"+query(map[string]string{"q": w.KBQuery, "category": w.KBCategory, "tag": w.KBTag}))
		}
		if l.Data["kb-stats"] == nil {
			a.resource("kb-stats", "/kb/stats")
		}
		if l.Data["kb-categories"] == nil {
			a.resource("kb-categories", "/kb/categories")
		}
		if w.KBView == "tags" && l.Data["kb-tags"] == nil {
			a.resource("kb-tags", "/kb/tags")
		}
		if w.KBView == "health" && l.Data["kb-health"] == nil {
			a.resource("kb-health", "/kb/health")
		}
	}
}

var workbenchTabs = []struct{ id, label, icon string }{
	{"inbox", "收件箱", "file"}, {"artifact", "成果草稿", "file"}, {"review", "审查", "git-branch"}, {"files", "文件", "folder"}, {"workflow", "工作流", "activity"}, {"plan", "计划", "file"}, {"tasks", "执行步骤", "check"}, {"background", "后台", "terminal"}, {"kb", "知识库", "book"}, {"profile", "记忆", "user"}, {"skills", "技能", "code"}, {"context", "上下文", "activity"}, {"tools", "工具", "wrench"},
}

// Use the same dimensions for the resize handle and the composer. The
// sidebar disappears while a workbench is open on a small desktop.
func (a *preview) desktopWidths(window float32) (chat, pane, maximum float32) {
	chat = window
	if a.Sidebar && (!a.Workbench || window >= 1100) {
		chat -= 260
	}
	if !a.Workbench {
		return chat, 0, 0
	}
	maximum = min(900, chat-320)
	pane = a.Settings.Preferences.WorkbenchWidth
	if pane < 340 {
		pane = 440
	}
	pane = max(340, min(pane, maximum))
	return chat - pane, pane, maximum
}

func (a *preview) liveWorkbench() {
	c := ui.Current()
	a.bindWorkbench()
	l := a.Live
	w := &l.Workbench
	title := derived(func() string {
		title := "工作台"
		for _, tab := range workbenchTabs {
			if tab.id == w.Tab {
				title = tab.label
			}
		}
		return title
	})
	size := c.Size()
	maxWidth := live(func() float32 {
		_, _, limit := a.desktopWidths(size.Get().Width)
		return limit
	})
	paneWidth := derived(func() float32 {
		_, pane, _ := a.desktopWidths(size.Get().Width)
		return pane
	})
	ui.Row().Style(style.Width(paneWidth.Get), style.MinWidth(0), style.Align(style.Stretch), style.Background(style.Palette.Background), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 0, 1)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Height(44), style.Padding(0, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
				a.text(title.Get).Style(style.FontSize(13), style.FontWeight(500))
				ui.Spacer()
				iconButton("refresh", "刷新工作台").OnClick(tap(func() {
					if l != nil && l.Workbench.Tab == "kb" {
						delete(l.Data, "kb-stats")
						delete(l.Data, "kb-categories")
						delete(l.Data, "kb-tags")
						delete(l.Data, "kb-health")
					}
					a.refreshWorkbench()
				}))
				iconButton("x", "关闭工作台").OnClick(tap(func() { a.Workbench = false }))
			})
			type contentKey struct {
				tab             string
				session         int
				host, workspace string
			}
			remountOn(live(func() contentKey {
				current := a.current()
				return contentKey{w.Tab, current.ID, l.Config.ActiveHost, current.Workspace}
			}), func() {
				current := a.current()
				scope := l.Config.ActiveHost + "\x00" + current.RemoteID + "\x00" + current.Workspace
				if w.Scope != scope {
					a.refreshWorkbench()
				}
				switch w.Tab {
				case "inbox":
					a.inboxWorkbench()
				case "artifact":
					a.artifactWorkbench()
				case "files":
					a.filesWorkbench()
				case "review":
					a.reviewWorkbench(paneWidth.Peek() - 45) // content excludes the tab rail and border
				case "tasks", "plan":
					a.tasksWorkbench()
				case "background":
					a.backgroundWorkbench()
				case "workflow":
					a.workflowWorkbench()
				case "context":
					a.contextWorkbench()
				case "tools":
					ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(12)).Children(func() {
						ui.Text(live(func() string { return pretty(l.Data[w.Tab]) })).Style(style.Font("monospace"), style.FontSize(11), style.LineHeight(1.5)).Selectable()
					})
				case "skills":
					a.skillsWorkbench()
				case "profile":
					a.profileWorkbench()
				case "kb":
					ui.Watch(paneWidth.Get, func(width, _ float32) {
						if w.KBPaneWidth != width-45 {
							w.KBPaneWidth = width - 45
							touch()
						}
					})
					a.kbWorkbench()
				}
			})
		})
		ui.Column().Style(style.Width(44), style.Padding(6, 4), style.Gap(2), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 0, 1)).Children(func() {
			ui.For(indexedItems(live(func() []struct {
				id    string
				label string
				icon  string
			} {
				return workbenchTabs[:9]
			})), func(entry indexed[struct {
				id    string
				label string
				icon  string
			}]) int {
				return entry.Index
			}, func(entry indexed[struct {
				id    string
				label string
				icon  string
			}]) {
				_, tab := entry.Index, entry.Item

				iconButton(tab.icon, tab.label).Style(style.Width(36), style.Height(34)).OnClick(tap(func() { a.openResource(tab.id) })).Style(style.When(live(func() bool { return (w.Tab == tab.id) }), style.TextColor(style.Palette.Accent), style.Background(style.Palette.SurfaceHover)))
			})
		})
		a.resizeEdgeBound("调整工作台宽度", false, paneWidth.Get, 340, maxWidth, func(value float32) { a.Settings.Preferences.WorkbenchWidth = value; a.Settings.savePreferences() })
	})
}
func (a *preview) liveTerminal() {
	c := ui.Current()
	w := &a.Live.Workbench
	ui.Show(live(func() bool { return w.TerminalOpen }), func() {
		size := c.Size()
		height := derived(func() float32 {
			value := a.Settings.Preferences.TerminalHeight
			if value < 120 {
				value = 280
			}
			return min(value, max(120, size.Get().Height-400))
		})
		ui.Column().Style(style.Height(height.Get), style.MinHeight(120), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Row().Style(style.Height(32), style.Padding(0, 8, 0, 12), style.Gap(4), style.Align(style.Center)).Children(func() {
				ui.Row().Label("终端标签").Style(style.Gap(2), style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
					ui.For(live(func() []*terminalTab { return w.Terminals }), func(tab *terminalTab) int { return tab.ID }, func(tab *terminalTab) { a.terminalTabButton(tab) })
				})
				iconButton("plus", "新建终端").Style(style.Width(26), style.Height(26)).Disabled(live(func() bool { return len(w.Terminals) >= maxTerminalTabs })).OnClick(tap(func() { a.newTerminal() }))
				iconButton("x", "收起终端").Tooltip("收起终端（shell 保持运行）").Style(style.Width(26), style.Height(26)).OnClick(tap(func() { w.TerminalOpen = false }))
			})
			remountOn(live(func() *terminalTab { return w.activeTerminal() }), func() {
				active := w.activeTerminal()
				if active == nil {
					ui.Row().Style(style.Padding(4, 12)).Children(func() { a.note("没有打开的终端") })
					return
				}
				ui.Show(live(func() bool { return active.view != nil }), func() {
					view := active.view
					disconnected := ui.NewSignal(false)
					stop := make(chan struct{})
					alive := true
					ui.OnCleanup(func() { alive = false; close(stop) })
					go func() {
						select {
						case <-view.done():
							c.Post(func() {
								if alive {
									disconnected.Set(true)
								}
							})
						case <-stop:
						}
					}()
					ui.Show(disconnected, func() {
						ui.Row().Style(style.Gap(8), style.Padding(4, 12)).Children(func() {
							a.note("终端已断开")
							a.action("重新连接终端").OnClick(tap(func() { w.closeTerminal(active); a.newTerminal() }))
						})
					})
					view.render()
				}, func() {
					ui.Show(live(func() bool { return active.Error != "" }), func() {
						ui.Column().Style(style.Gap(6), style.Padding(4, 12)).Children(func() {
							a.note(live(func() string { return active.Error }))
							a.action("重新连接终端").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { w.closeTerminal(active); a.newTerminal() }))
						})
					}, func() { ui.Row().Style(style.Padding(4, 12)).Children(func() { a.note("正在连接终端…") }) })
				})
			})
			a.resizeEdgeBound("调整终端高度", true, height.Get, 120, func() float32 { return min(720, size.Get().Height-400) }, func(value float32) { a.Settings.Preferences.TerminalHeight = value; a.Settings.savePreferences() })
		})
	})
}

func (a *preview) terminalTabButton(tab *terminalTab) {
	w := &a.Live.Workbench
	selected := live(func() bool { return w.ActiveTerminal == tab.ID })
	ui.Row().Style(style.Gap(0), style.Align(style.Center), style.Radius(5), style.When(selected, style.Background(style.Palette.SurfaceHover))).Children(func() {
		ui.ButtonBase().Label(live(func() string { return "切换终端：" + tab.title() })).Style(style.Padding(4, 8)).OnClick(tap(func() { w.ActiveTerminal = tab.ID })).Children(func() {
			ui.Text(live(func() string { return tab.title() })).Style(style.FontSize(11), style.SingleLine(true), style.When(live(func() bool { return !selected() }), style.TextColor(style.Palette.TextMuted)))
		})
		iconButton("x", live(func() string { return "关闭终端：" + tab.title() })).Tooltip("关闭此终端（结束 shell）").Style(style.Width(20), style.Height(20)).OnClick(tap(func() { w.closeTerminal(tab) }))
	})
}

func (a *preview) saveNativeFile(f *nativeFile) {
	if f.Host != a.Live.Config.ActiveHost {
		a.Live.Error = "文件属于其他运行主机，未写入"
		return
	}
	l := a.Live
	text := f.Code.Buffer.String()
	original := f.Original
	path := a.workspacePath("read-file", f.Path, f.SessionID)
	write := a.workspacePath("write-file", f.Path, f.SessionID)
	a.run("file-save", func(ctx context.Context, b *backendClient) (any, error) {
		var current map[string]any
		if err := b.request(ctx, "GET", path, nil, &current); err != nil {
			return nil, err
		}
		if str(current["content"]) != original {
			return nil, errors.New("文件已在主机上改变，未覆盖；请关闭后重新打开并比较")
		}
		return nil, b.request(ctx, "PUT", write, map[string]any{"content": text}, nil)
	}, func(any) {
		f.Original = text
		f.Editing = false
		if f.Code.Buffer.String() == text {
			f.Code.Buffer.MarkSaved()
		}
		l.Notice = "文件已保存。"
	})
}
func (a *preview) closeNativeFile(key string) {
	w := &a.Live.Workbench
	delete(w.Files, key)
	for i, k := range w.Tabs {
		if k == key {
			w.Tabs = append(w.Tabs[:i], w.Tabs[i+1:]...)
			break
		}
	}
	w.ActiveFile = ""
	if len(w.Tabs) > 0 {
		for i := len(w.Tabs) - 1; i >= 0; i-- {
			key := w.Tabs[i]
			f := w.Files[key]
			if f.Host == a.Live.Config.ActiveHost && f.Workspace == a.current().Workspace {
				w.ActiveFile = key
				break
			}
		}
	}
}
func (a *preview) exportNativeFile(f *nativeFile) {
	if f.Host != a.Live.Config.ActiveHost {
		a.Live.Error = "文件属于其他运行主机，未导出"
		return
	}
	path := a.workspacePath("file-data", f.Path, f.SessionID)
	a.background(func(ctx context.Context, b *backendClient) (any, error) {
		var m map[string]any
		if err := b.request(ctx, "GET", path, nil, &m); err != nil {
			return nil, err
		}
		data, err := base64.StdEncoding.DecodeString(str(m["data"]))
		if err != nil {
			return nil, err
		}
		target, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "导出文件", DefaultPath: filepath.Base(f.Path)})
		if err != nil || target == "" {
			return nil, err
		}
		return target, os.WriteFile(target, data, 0600)
	}, func(v any) {
		if str(v) != "" {
			a.Live.Notice = "文件导出已完成。"
		}
	})
}
func (a *preview) tasksWorkbench() {
	s := a.current()
	plan := derived(func() bool { return a.Live.Workbench.Tab == "plan" })
	ui.ScrollView().Key(a.Live.Workbench.Tab+s.RemoteID).Style(style.Grow(1), style.MinHeight(0), style.Padding(14)).Children(func() {
		ui.Column().Style(style.Gap(12)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if plan.Peek() {
				a.note(live(func() string {
					done := 0
					for _, entry := range s.Plan {
						if entry.Status == "completed" {
							done++
						}
					}
					return fmt.Sprintf("%d / %d 已完成", done, len(s.Plan))
				}))
				ui.Show(live(func() bool { return len(s.Plan) == 0 }), func() {

					a.note("暂无执行计划。Agent 更新计划后会显示在这里。")

				})
				ui.For(indexedItems(live(func() []nativePlanEntry { return s.Plan })), func(row indexed[nativePlanEntry]) int { return row.Index }, func(row indexed[nativePlanEntry]) {
					_, entry := row.Index, row.Item

					glyph := "circle"
					color := style.Palette.TextMuted
					if entry.Status == "completed" {
						glyph = "check"
						color = style.Palette.Accent
					} else if entry.Status == "in_progress" {
						glyph = "activity"
						color = style.Palette.Text
					}
					ui.Row().Style(style.Gap(10), style.Align(style.Start)).Children(func() {
						ui.Box().Style(style.TextColor(color)).Children(func() { icon(glyph) })
						ui.Text(live(func() string { return entry.Content })).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0))
					})

				})
				return
			}
			tools := func() []*message {
				var result []*message
				for i := len(s.Messages) - 1; i >= 0; i-- {
					if s.Messages[i].Kind == "tool" {
						result = append(result, s.Messages[i])
					}
				}
				return result
			}
			a.note(live(func() string {
				running := 0
				items := tools()
				for _, m := range items {
					if m.Status == "执行中" || m.Status == "未完成" {
						running++
					}
				}
				return fmt.Sprintf("执行中 %d · 共 %d 项", running, len(items))
			}))
			ui.Show(live(func() bool { return len(tools()) == 0 }), func() { a.note("还没有执行步骤。") })
			ui.For(indexedItems(live(tools)), func(row indexed[*message]) int { return row.Index }, func(row indexed[*message]) {
				m := row.Item
				ui.Row().Key(m.CallID).Style(style.Gap(10)).Children(func() {
					ui.Show(live(func() bool { return m.Status == "完成" }), func() {
						ui.Box().Style(style.TextColor(style.Palette.Accent)).Children(func() { icon("check") })
					}, func() {
						ui.Show(live(func() bool { return m.Status == "失败" }), func() {
							ui.Box().Style(style.TextColor(style.Palette.Danger)).Children(func() { icon("alert") })
						}, func() {
							ui.Box().Style(style.TextColor(style.Palette.TextMuted)).Children(func() { icon("activity") })
						})
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						ui.Text(live(func() string { return m.Tool })).Style(style.FontSize(12), style.Font("monospace"))
						a.note(live(func() string { return m.Status }))
					})
				})
			})
		})
	})
}

// remoteTerminal implements the existing server's framed WS terminal protocol
// for MyGo's native terminal emulator, including output credit acknowledgments.
type remoteTerminal struct {
	conn    *websocket.Conn
	mu      sync.Mutex
	pending []byte
}

func (t *remoteTerminal) writeJSON(v any) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	_ = t.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return t.conn.WriteJSON(v)
}
func (t *remoteTerminal) Read(p []byte) (int, error) {
	for len(t.pending) == 0 {
		kind, data, err := t.conn.ReadMessage()
		if err != nil {
			return 0, err
		}
		if kind == websocket.BinaryMessage {
			t.pending = data
		} else {
			var v map[string]any
			_ = json.Unmarshal(data, &v)
			if str(v["type"]) == "error" {
				return 0, errors.New(str(v["message"]))
			}
		}
	}
	n := copy(p, t.pending)
	t.pending = t.pending[n:]
	if len(t.pending) == 0 {
		if err := t.writeJSON(map[string]any{"type": "ack"}); err != nil {
			return n, err
		}
	}
	return n, nil
}
func (t *remoteTerminal) Write(p []byte) (int, error) {
	err := t.writeJSON(map[string]any{"type": "input", "data": string(p)})
	if err != nil {
		return 0, err
	}
	return len(p), nil
}
func (t *remoteTerminal) Resize(cols, rows int) error {
	return t.writeJSON(map[string]any{"type": "resize", "cols": cols, "rows": rows})
}
func (t *remoteTerminal) Close() error { return t.conn.Close() }

// toggleTerminal shows or hides the terminal panel, opening a first shell
// for the current session when none exists.
func (a *preview) toggleTerminal() {
	w := &a.Live.Workbench
	if w.TerminalOpen {
		w.TerminalOpen = false
		return
	}
	if len(w.Terminals) > 0 {
		w.TerminalOpen = true
		return
	}
	a.newTerminal()
}

var _ io.ReadWriteCloser = (*remoteTerminal)(nil)

// terminalHandshakeError replaces the generic "websocket: bad handshake" with
// the status and error body the server actually returned, so an opt-in flag
// such as EA_ENABLE_TERMINAL is not mistaken for a protocol or network failure.
func terminalHandshakeError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	detail := strings.TrimSpace(string(body))
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil && payload.Error != "" {
		detail = payload.Error
	}
	if detail == "" {
		detail = http.StatusText(resp.StatusCode)
	}
	if strings.Contains(detail, "terminal is not enabled") {
		detail += "；需在远端核心 core.env 设置 EA_ENABLE_TERMINAL=1 并重启服务"
	}
	return fmt.Errorf("HTTP %d：%s", resp.StatusCode, detail)
}

// The same splitter handles pointer drags and keyboard resizing without changing
// the session, file buffers, or terminal connection being resized.
func (a *preview) resizeEdge(label string, vertical bool, value, minimum, maximum float32, save func(float32)) {
	current := value
	a.resizeEdgeBound(label, vertical, func() float32 { return current }, minimum, func() float32 { return maximum }, func(next float32) { current = next; save(next) })
}

func (a *preview) resizeEdgeBound(label string, vertical bool, value func() float32, minimum float32, maximum func() float32, save func(float32)) {
	edge := ui.Box().Key(label).Label(label).Role(ui.RoleSplitter).Focusable().Style(style.Position(style.Absolute))
	if vertical {
		edge.Style(style.Top(-3), style.Left(0), style.Height(6), style.Width(style.Fill), style.Cursor(style.CursorResizeNS))
	} else {
		edge.Style(style.Left(-3), style.Top(0), style.Width(6), style.Height(style.Fill), style.Cursor(style.CursorResizeEW))
	}
	set := func(v float32) {
		next := max(minimum, min(v, max(minimum, maximum())))
		if next != value() {
			save(next)
		}
	}
	var clickTime time.Time
	edge.OnClick(tap(func() {
		now := time.Now()
		if !clickTime.IsZero() && now.Sub(clickTime) < 350*time.Millisecond {
			if !vertical {
				upper := max(minimum, maximum())
				defaultWidth := float32(440)
				if defaultWidth < minimum || defaultWidth > upper {
					defaultWidth = (minimum + upper) / 2
				}
				set(defaultWidth)
			}
			clickTime = time.Time{}
		} else {
			clickTime = now
		}
	}))
	var start ui.Point
	var startValue float32
	dragging := false
	edge.OnPointer(func(event ui.PointerEvent) {
		switch event.Kind {
		case ui.PointerPress:
			if event.Button == 0 {
				start, startValue, dragging = event.Window, value(), true
			}
		case ui.PointerMove:
			if !dragging {
				return
			}
			delta := event.Window.X - start.X
			if vertical {
				delta = event.Window.Y - start.Y
			}
			if !vertical && startValue-delta < minimum-40 {
				a.Workbench = false
				dragging = false
				touch()
				return
			}
			if delta < -4 || delta > 4 {
				set(startValue - delta)
				touch()
			}
		case ui.PointerRelease, ui.PointerCancel:
			dragging = false
		}
	})
	edge.OnKey(func(event ui.KeyEvent) bool {
		if (!vertical && event.Key == ui.KeyLeft) || (vertical && event.Key == ui.KeyUp) {
			set(value() + 10)
			touch()
			return true
		}
		if (!vertical && event.Key == ui.KeyRight) || (vertical && event.Key == ui.KeyDown) {
			set(value() - 10)
			touch()
			return true
		}
		return false
	})
}
