package main

import (
	"encoding/base64"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type nativeDirectory struct {
	Entries       []any
	Open, Loading bool
	Error         string
}

func portableBase(path string) string {
	path = strings.TrimRight(strings.ReplaceAll(path, "\\", "/"), "/")
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}
func relativeWorkspace(root, path string) string {
	root = strings.TrimRight(strings.ReplaceAll(root, "\\", "/"), "/")
	path = strings.ReplaceAll(path, "\\", "/")
	return strings.TrimPrefix(path, root+"/")
}
func (a *preview) bindFileScope() {
	w := &a.Live.Workbench
	s := a.current()
	scope := a.Live.Config.ActiveHost + "\x00" + s.Workspace
	if w.FileScope == scope && w.Directories != nil {
		return
	}
	w.FileScope = scope
	w.Directories = map[string]*nativeDirectory{}
	w.Search = ""
	w.SearchFiles = nil
	w.SearchLoaded = false
	w.SearchLoading = false
	delete(a.Live.ResourceErrors, "file-search")
	w.ShowTree = false
	w.ActiveFile = ""
	for _, key := range w.Tabs {
		if f := w.Files[key]; f != nil && f.Host == a.Live.Config.ActiveHost && f.Workspace == s.Workspace {
			w.ActiveFile = key
		}
	}
}
func (a *preview) readNativeDirectory(path string) {
	l, w := a.Live, &a.Live.Workbench
	if path == "" || l.Client == nil {
		return
	}
	if entry := w.Directories[path]; entry != nil {
		return
	}
	d := &nativeDirectory{Open: true, Loading: true}
	w.Directories[path] = d
	epoch, ctx, b, scope, sid := l.epoch, l.hostCtx, l.Client, w.FileScope, a.current().RemoteID
	go func() {
		var entries []any
		err := b.request(ctx, "GET", a.workspacePath("list-dir", path, sid), nil, &entries)
		a.post(epoch, func() {
			if w.FileScope != scope {
				return
			}
			d.Loading = false
			if err != nil {
				d.Error = err.Error()
			} else {
				d.Entries = entries
			}
		})
	}()
}
func (a *preview) searchNativeFiles() {
	l, w := a.Live, &a.Live.Workbench
	if w.SearchLoaded || w.SearchLoading || l.Client == nil {
		return
	}
	w.SearchLoading = true
	epoch, ctx, b, scope, sid, root := l.epoch, l.hostCtx, l.Client, w.FileScope, a.current().RemoteID, a.current().Workspace
	go func() {
		var paths []string
		err := b.request(ctx, "GET", a.workspacePath("search-files", root, sid), nil, &paths)
		a.post(epoch, func() {
			if w.FileScope != scope {
				return
			}
			w.SearchLoading = false
			if err != nil {
				l.ResourceErrors["file-search"] = err.Error()
				return
			}
			delete(l.ResourceErrors, "file-search")
			w.SearchFiles = paths
			w.SearchLoaded = true
		})
	}()
}
func fuzzyPaths(paths []string, query string) []string {
	query = strings.ToLower(strings.TrimSpace(query))
	type match struct {
		path  string
		score int
	}
	var matches []match
	for _, path := range paths {
		value := strings.ToLower(path)
		at, score := 0, 0
		ok := true
		for _, r := range query {
			i := strings.IndexRune(value[at:], r)
			if i < 0 {
				ok = false
				break
			}
			score += i
			at += i + len(string(r))
		}
		if ok {
			if strings.HasPrefix(strings.ToLower(portableBase(path)), query) {
				score -= 100
			}
			matches = append(matches, match{path, score})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score == matches[j].score {
			return matches[i].path < matches[j].path
		}
		return matches[i].score < matches[j].score
	})
	out := []string{}
	for _, m := range matches[:min(80, len(matches))] {
		out = append(out, m.path)
	}
	return out
}
func (a *preview) nativeTreeNode(path, name string, isDir bool, depth int) {
	w := &a.Live.Workbench
	if !isDir {
		fileButton(name).Label("打开文件："+path).Drag(fileReference{Path: path, Workspace: a.current().Workspace, Host: a.Live.Config.ActiveHost}).Style(style.Justify(style.Start), style.Width(style.Fill), style.MinWidth(0), style.Padding(5, 8+float32(depth)*13), style.FontSize(12)).Tooltip(path).OnClick(tap(func() { a.openNativeFile(path) }))
		return
	}
	d := w.Directories[path]
	expanded := derived(func() bool { return d != nil && d.Open })
	glyph := "chevron-right"
	if expanded.Peek() {
		glyph = "chevron-down"
	}
	ui.ButtonBase().Key(path).Label("目录："+path).Expanded(expanded.Get).Style(style.Justify(style.Start), style.Width(style.Fill), style.MinWidth(0), style.Padding(5, 8+float32(depth)*13), style.Gap(6), style.FontSize(12)).OnClick(tap(func() {
		if d == nil {
			a.readNativeDirectory(path)
		} else {
			d.Open = !d.Open
		}
	})).Children(func() {
		icon(glyph)
		icon("folder")
		ui.Text(name).Style(style.SingleLine(true), style.MinWidth(0))
	})
	if !expanded.Peek() {
		return
	}
	ui.Show(live(func() bool { return !(d.Loading) }), func() {
		ui.Show(live(func() bool { return !(d.Error != "") }), func() {
			ui.For(indexedItems(live(func() []any { return d.Entries })), func(row indexed[any]) int { return row.Index }, func(row indexed[any]) {
				_, raw := row.Index, row.Item

				entry := derived(func() map[string]any { return object(raw) })
				a.nativeTreeNode(str(entry.Peek()["path"]), str(entry.Peek()["name"]), boolean(entry.Peek()["isDir"]), depth+1)

			})
		}, func() {

			ui.Column().Style(style.Padding(8, 16), style.Gap(8)).Children(func() {
				a.note(live(func() string { return d.Error }))
				a.action("重试目录").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { delete(w.Directories, path); a.readNativeDirectory(path) }))
			})
			return

		})
	}, func() {

		a.note("正在读取目录…")
		return

	})
}
func (a *preview) filesWorkbench() {
	c := ui.Current()
	l, w, s := a.Live, &a.Live.Workbench, a.current()
	a.bindFileScope()
	a.restoreFileTabs()
	ui.Show(live(func() bool { return !(s.Workspace == "") }), func() {
		type filePaneKey struct {
			active string
			tree   bool
			file   *nativeFile
		}
		remountOn(live(func() filePaneKey { return filePaneKey{w.ActiveFile, w.ShowTree, w.Files[w.ActiveFile]} }), func() {
			f := w.Files[w.ActiveFile]
			if f != nil && (f.Host != l.Config.ActiveHost || f.Workspace != s.Workspace) {
				f = nil
			}
			browsing := derived(func() bool { return w.ShowTree || f == nil })
			ui.Row().Style(style.Height(36), style.Gap(4), style.Padding(0, 6), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				label := "目录"
				glyph := "folder"
				if browsing.Peek() && f != nil {
					label = "返回文件"
					glyph = "arrow-left"
				}
				flatButton(glyph, label).Style(style.FontSize(11)).Disabled(live(func() bool { return f == nil })).OnClick(tap(func() { w.ShowTree = !w.ShowTree }))
				ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0), style.Height(34)).Children(func() {
					ui.Row().Style(style.Gap(2)).Children(func() {
						ui.For(indexedItems(live(func() []string { return w.Tabs })), func(entry indexed[string]) int { return entry.Index }, func(entry indexed[string]) {
							_, key := entry.Index, entry.Item

							file := w.Files[key]
							if file == nil || file.Host != l.Config.ActiveHost || file.Workspace != s.Workspace {
								return
							}
							tabColor := func() style.Color {
								if key == w.ActiveFile {
									return style.Palette.SurfaceHover
								}
								return style.Palette.Background
							}()
							ui.Row().Key(key).Style(style.Gap(1), style.Background(tabColor)).Children(func() {
								title := derived(func() string {
									title := portableBase(file.Path)
									if file.Code != nil && file.Code.Buffer.Modified() {
										title += " •"
									}
									return title
								})
								flatButton("file", title.Get).Label(live(func() string { return "文件标签：" + file.Path })).Style(style.FontSize(11), style.MaxWidth(160), style.MinWidth(0)).OnClick(tap(func() { w.ActiveFile = key; w.ShowTree = false }))
								iconButton("x", live(func() string { return "关闭标签：" + file.Path })).Style(style.Width(22), style.Height(26)).OnClick(tap(func() { a.requestCloseNativeFile(key) }))
							})

						})
					})
				})
				ui.Show(live(func() bool { return f != nil && !browsing.Get() }), func() {

					iconButton("download", "导出文件").Style(style.Width(26), style.Height(28)).OnClick(tap(func() { a.exportNativeFile(f) }))
					open := iconButton("menu", "文件打开方式").Style(style.Width(26), style.Height(28)).OnClick(tap(func() { w.FileOpenMenu = !w.FileOpenMenu }))
					a.menuPanel(open, &w.FileOpenMenu, func(panel ui.Element) {
						menuOption("copy", "复制文件路径", false).OnClick(tap(func() { c.WriteClipboard(f.Path); w.FileOpenMenu = false }))
						menuOption("folder", "在 Finder 中显示", false).Disabled(live(func() bool { return !a.Settings.host().Local })).OnClick(tap(func() { w.FileOpenMenu = false; go mygo.Shell.ShowItemInFolder(f.Path) }))
						menuOption("terminal", "在终端中打开", false).Disabled(live(func() bool { return !a.Settings.host().Local })).OnClick(tap(func() {
							w.FileOpenMenu = false
							a.sendToTerminal("cd " + shellQuote(filepath.Dir(f.Path)) + "\r")
						}))
						menuOption("plus", "添加到消息", false).OnClick(tap(func() {
							a.addFileReference(s, fileReference{Path: f.Path, Workspace: s.Workspace, Host: l.Config.ActiveHost})
							w.FileOpenMenu = false
							a.ReturnToComposer = true
						}))
					})

				})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if browsing.Peek() {
				ui.Column().Style(style.Padding(8, 12), style.Gap(8)).Children(func() {
					ui.Text(live(func() string { return portableBase(s.Workspace) })).Style(style.FontSize(12), style.FontWeight(500)).Tooltip(live(func() string { return s.Workspace }))
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						icon("search")
						input := textInputBase(&w.Search).Placeholder("搜索文件名…").Label("搜索工作区文件").Style(style.Grow(1), style.MinWidth(0), style.FontSize(12))
						input.OnChange(tap(func() {
							if strings.TrimSpace(w.Search) != "" {
								a.searchNativeFiles()
							}
						}))
						ui.Show(live(func() bool { return w.Search != "" }), func() {

							iconButton("x", "清除文件搜索").Style(style.Width(20), style.Height(22)).OnClick(tap(func() { w.Search = "" }))

						})
					})
				})
				ui.ScrollView().Key("tree/"+w.FileScope).Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 6, 12, 6)).Children(func() {
					ui.Show(live(func() bool { return strings.TrimSpace(w.Search) != "" }), func() {
						ui.Show(live(func() bool { return w.SearchLoading }), func() {
							a.note("正在搜索…")
						}, func() {
							ui.Show(live(func() bool { return l.ResourceErrors["file-search"] != "" }), func() {
								a.note(live(func() string { return l.ResourceErrors["file-search"] }))
								a.action("重试搜索").OnClick(tap(a.searchNativeFiles))
							}, func() {
								results := derived(func() []string { return fuzzyPaths(w.SearchFiles, w.Search) })
								ui.Show(live(func() bool { return len(results.Get()) == 0 }), func() { a.note("没有匹配的文件。") })
								ui.For(indexedItems(results.Get), func(row indexed[string]) int { return row.Index }, func(row indexed[string]) {
									rel := row.Item
									path := strings.TrimRight(s.Workspace, "/\\") + "/" + rel
									ui.Column().Key(path).Children(func() {
										fileButton(portableBase(rel)).Label("打开文件："+path).Drag(fileReference{Path: path, Workspace: s.Workspace, Host: l.Config.ActiveHost}).Style(style.Justify(style.Start), style.Width(style.Fill), style.MinWidth(0), style.FontSize(12)).OnClick(tap(func() { a.openNativeFile(path) }))
										if dir := filepath.Dir(rel); dir != "." {
											ui.Text(dir).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.Padding(0, 26, 4, 26))
										}
									})
								})
							})
						})
					}, func() {
						ui.Watch(live(func() bool { return w.Directories[s.Workspace] == nil }), func(load, _ bool) {
							if load {
								a.readNativeDirectory(s.Workspace)
							}
						})
						a.nativeTreeNode(s.Workspace, portableBase(s.Workspace), true, 0)
					})
				})
				return
			}
			ui.Show(live(func() bool { return !(f.Loading) }), func() {
				ui.Show(live(func() bool { return !(f.Error != "") }), func() {
					ui.Row().Style(style.Wrap(true), style.Gap(6), style.Padding(6, 10), style.Align(style.Center)).Children(func() {
						ui.Text(live(func() string {
							return portableBase(s.Workspace) + " › " + strings.ReplaceAll(relativeWorkspace(s.Workspace, f.Path), "/", " › ")
						})).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(live(func() string { return f.Path }))
						ui.Show(live(func() bool { return f.Code != nil }), func() {

							ui.Show(live(func() bool { return f.Editing }), func() {

								ui.Show(live(func() bool { return f.Code.Buffer.Modified() }), func() {

									ui.Text("未保存").Style(style.FontSize(11), style.TextColor(style.Palette.Warning))

								})
								a.action("取消编辑").Style(style.FontSize(11)).OnClick(tap(func() { f.Code.Buffer.Reset(f.Original); f.Editing = false }))
								a.primary("保存").Style(style.FontSize(11)).Disabled(live(func() bool { return l.Loading["file-save"] })).OnClick(tap(func() { a.saveNativeFile(f) }))

							}, func() {

								ui.Show(live(func() bool { return markdownPath(f.Path) }), func() {

									tabButton("预览", live(func() bool { return f.Preview })).Style(style.FontSize(11)).OnClick(tap(func() { f.Preview = true }))
									tabButton("源码", live(func() bool { return !f.Preview })).Style(style.FontSize(11)).OnClick(tap(func() { f.Preview = false }))

								})
								flatButton("edit", "编辑").Style(style.FontSize(11)).OnClick(tap(func() { f.Editing = true }))

							})

						})
					})
					ui.Show(live(func() bool { return f.Kind == "pdf" }), func() {

						a.pdfFileView(f)

					}, func() {
						ui.Show(live(func() bool { return f.Image != nil || f.SVG != nil }), func() {

							ui.ScrollView().Style(style.Grow(1), style.Padding(12)).TrackScroll(f.Scroll.get()).Children(func() {
								ui.Show(live(func() bool { return f.Image != nil }), func() {

									ui.Image(live(func() ui.ImageSource { return f.Image })).Fit(ui.Contain).Style(style.Width(style.Fill))

								}, func() {

									ui.Image(live(func() ui.ImageSource { return f.SVG })).Fit(ui.Contain).Style(style.Width(style.Fill))

								})
							})

						}, func() {
							ui.Show(live(func() bool { return f.Preview && !f.Editing && markdownPath(f.Path) }), func() {

								ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(14)).TrackScroll(f.Scroll.get()).Children(func() { a.renderSessionMarkdown(&f.Markdown, f.Code.Buffer.String(), a.current(), f.Path, false) })

							}, func() {
								ui.Show(live(func() bool { return f.Code != nil }), func() {

									remountOn(live(func() bool { return f.Editing }), func() {
										f.Code.ReadOnly = !f.Editing
										editor.View(f.Code).Style(style.Grow(1), style.Width(style.Fill)).Label("文件编辑器").OnKey(func(event ui.KeyEvent) bool {
											if f.Editing && event.Mods == ui.Cmd && event.Key == ui.KeyS && !event.Repeat {
												a.saveNativeFile(f)
												touch()
												return true
											}
											return false
										})
									})

								}, func() {

									ui.Column().Style(style.Grow(1), style.Padding(20), style.Gap(10)).Children(func() {
										a.note("此文件不支持文本预览。")
										a.action("导出文件").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.exportNativeFile(f) }))
									})

								})
							})
						})
					})
				}, func() {

					ui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
						ui.Text(live(func() string { return f.Error })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
						a.action("重新打开文件").Style(style.AlignSelf(style.Start)).OnClick(tap(func() { a.closeNativeFile(w.ActiveFile); a.openNativeFile(f.Path) }))
					})
					return

				})
			}, func() {

				ui.Text("正在读取文件…").Style(style.Padding(16))
				return

			})
		})
	}, func() {

		ui.Column().Style(style.Grow(1), style.Padding(20)).Children(func() { a.note("选择项目后浏览文件。") })
		return

	})
}
func shellQuote(text string) string { return "'" + strings.ReplaceAll(text, "'", "'\\''") + "'" }
func markdownPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".md" || ext == ".markdown"
}
func (a *preview) requestCloseNativeFile(key string) {
	f := a.Live.Workbench.Files[key]
	if f == nil {
		return
	}
	if f.Code != nil && f.Code.Buffer.Modified() {
		a.Live.Confirm = &nativeConfirmation{"关闭未保存的文件？", f.Path, func() { a.closeNativeFile(key) }}
	} else {
		a.closeNativeFile(key)
	}
}
func (a *preview) openNativeFile(path string) {
	l, w, s := a.Live, &a.Live.Workbench, a.current()
	host, sid, workspace := l.Config.ActiveHost, s.RemoteID, s.Workspace
	if l.Client == nil || sid == "" {
		l.Error = "请先连接运行主机并创建会话"
		return
	}
	key := workspaceFileKey(host, workspace, path)
	if w.Files[key] != nil {
		w.ActiveFile, w.ShowTree = key, false
		return
	}
	f := &nativeFile{Path: path, SessionID: sid, Workspace: workspace, Host: host, Loading: true, Zoom: 1}
	w.Files[key] = f
	w.Tabs = append(w.Tabs, key)
	w.ActiveFile, w.ShowTree = key, false
	ext := strings.ToLower(filepath.Ext(path))
	resource := "read-file"
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
		f.Kind, resource = "image", "read-file-base64"
	case ".pdf":
		f.Kind, resource = "pdf", "file-data"
	}
	kind := f.Kind
	epoch, ctx, b := l.epoch, l.hostCtx, l.Client
	go func() {
		var value map[string]any
		err := b.request(ctx, "GET", a.workspacePath(resource, path, sid), nil, &value)
		var data []byte
		var bitmap *ui.Bitmap
		var svg *ui.SVG
		if err == nil && resource != "read-file" {
			data, err = base64.StdEncoding.DecodeString(str(value["data"]))
			if err == nil && kind == "image" {
				if ext == ".svg" {
					svg, err = ui.ParseSVG(data)
				} else {
					bitmap, err = ui.DecodeBitmap(data)
				}
			}
		}
		a.post(epoch, func() {
			if w.Files[key] != f {
				return
			}
			f.Loading = false
			if err != nil {
				f.Error = err.Error()
				return
			}
			f.Data, f.Image, f.SVG = data, bitmap, svg
			if resource == "read-file" {
				f.Original = str(value["content"])
				if !strings.ContainsRune(f.Original, 0) {
					buf := editor.NewBuffer(f.Original)
					buf.SetLanguage(editor.LanguageFor(path))
					f.Code = &editor.State{Buffer: buf, ReadOnly: true}
					f.Preview = markdownPath(path)
					if f.RestoredPreview != nil {
						f.Preview = *f.RestoredPreview
						f.RestoredPreview = nil
					}
				}
			}
			if kind == "pdf" {
				a.loadPDFPage(f, 0)
			}
		})
	}()
}

// The PDF implementation is native to the host OS and only returns pixels to MyGo.
func (a *preview) loadPDFPage(f *nativeFile, page int) {
	f.Loading = true
	f.Error = ""
	f.PDFPage = page
	data, epoch := f.Data, a.Live.epoch
	go func() {
		result, err := renderNativePDF(data, page)
		a.post(epoch, func() {
			f.Loading = false
			if err != nil {
				f.Error = err.Error()
				return
			}
			f.PDFCount = result.Count
			f.Image = result.Image
		})
	}()
}
func (a *preview) pdfFileView(f *nativeFile) {
	ui.Row().Style(style.Gap(8), style.Padding(6, 12)).Children(func() {
		iconButton("arrow-left", "PDF 上一页").Disabled(live(func() bool { return f.PDFPage <= 0 || f.Loading })).OnClick(tap(func() { a.loadPDFPage(f, f.PDFPage-1) }))
		ui.Text(live(func() string { return fmt.Sprintf("%d / %d", f.PDFPage+1, f.PDFCount) })).Style(style.FontSize(12))
		iconButton("chevron-right", "PDF 下一页").Disabled(live(func() bool { return f.PDFPage+1 >= f.PDFCount || f.Loading })).OnClick(tap(func() { a.loadPDFPage(f, f.PDFPage+1) }))
		ui.Spacer()
		flatButton("", "−").Label("缩小 PDF").OnClick(tap(func() { f.Zoom = max(.5, f.Zoom-.25) }))
		flatButton("", live(func() string { return fmt.Sprintf("%.0f%%", f.Zoom*100) })).OnClick(tap(func() { f.Zoom = 1 }))
		flatButton("", "+").Label("放大 PDF").OnClick(tap(func() { f.Zoom = min(3, f.Zoom+.25) }))
	})
	ui.Show(live(func() bool { return f.Image != nil }), func() {

		ui.ScrollView().Style(style.Grow(1), style.Padding(12)).TrackScroll(f.Scroll.get()).Children(func() {
			ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Children(func() {
				iw, ih := f.Image.Size()
				width := derived(func() float32 {
					width := max(200, a.Settings.Preferences.WorkbenchWidth-80)
					if width < 300 {
						width = 340
					}
					return width
				})
				// TODO(mygo 1.0): .Height(width * f.Zoom * float32(ih) / float32(iw)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Image(live(func() ui.ImageSource { return f.Image })).Style(style.Width(width.Peek()*f.Zoom), style.Height(width.Peek()*f.Zoom*float32(ih)/float32(iw)))
			})
		})

	})
}
