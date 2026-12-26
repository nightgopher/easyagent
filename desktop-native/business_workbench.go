package main

import (
	"net/url"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Business conversations show their own resources; the legacy global profile
// and agent-lessons browser remain available to the original applications.
func (a *preview) openAgentMemories(id, key string) {
	b := &a.Settings.Business
	b.Tab = "memories"
	b.MemoryAgentID, b.MemoryQuery, b.AppliedMemoryQuery, b.MemoryOffset = id, key, key, 0
	delete(a.Live.Data, "agent-memories")
	a.openSettings("memory-knowledge")
}

func (a *preview) businessMemoryWorkbench() {
	id := derived(func() string { return a.current().AgentID })
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(14), s.Gap(10)).Children(func() {
		a.heading(a.businessAgentName(id.Peek()) + " · 独立记忆")
		a.action("管理此 Agent 的记忆").Style(s.AlignSelf(s.Start)).OnClick(tap(func() {
			a.openAgentMemories(id.Get(), "")
		}))
		a.renderResourceFeedback("business-context-memory", a.refreshWorkbench)
		ui.Show(live(func() bool { return !(a.resourceFeedback("business-context-memory", a.refreshWorkbench)) }), func() {
			items := businessDecode[[]nativeAgentMemory](object(a.Live.Data["business-context-memory"])["memories"])
			ui.Show(live(func() bool { return len(items) == 0 }), func() {

				a.note("尚无记忆。可以明确告诉 Agent 需要记住的事实，或打开管理页手动添加。")

			}, func() {

				ui.For(indexedItems(live(func() []nativeAgentMemory { return items })), func(entry indexed[nativeAgentMemory]) int { return entry.Index }, func(entry indexed[nativeAgentMemory]) {
					_, m := entry.Index, entry.Item

					ui.Column().Key(m.ID).Style(s.Padding(10, 0), s.Gap(6), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Text(live(func() string { return m.Key })).Style(s.FontSize(13), s.FontWeight(600))
						ui.Text(live(func() string { return m.Content })).Style(s.FontSize(12), s.MaxLines(4))
						ui.Show(live(func() bool { return m.Expired }), func() {

							a.note("已过期，不用于后续检索")

						})
						ui.Show(live(func() bool { return m.Scope == "workspace" }), func() {

							a.note(live(func() string { return "工作区：" + m.Workspace }))

						})
					})

				})

			})
		}, func() {

			return

		})
	})
}
func (a *preview) businessKnowledgeWorkbench() {
	l, w := a.Live, &a.Live.Workbench
	id := derived(func() string { return a.current().AgentID })
	ui.Column().Style(s.Padding(12), s.Gap(8)).Children(func() {
		a.note("仅检索此 Agent 已绑定的知识来源。")
		ui.Row().Style(s.Gap(6)).Children(func() {
			textInput(&w.KBQuery).Placeholder("搜索知识内容…").OnSubmit(tap(a.refreshWorkbench)).Label("检索 Agent 知识").Style(s.Grow(1), s.MinWidth(0))
			a.action("搜索").OnClick(tap(a.refreshWorkbench))
		})
		a.action("管理知识来源与绑定").Style(s.AlignSelf(s.Start)).OnClick(tap(func() { a.openSettings("agents") }))
	})
	a.renderResourceFeedback("business-context-knowledge", a.refreshWorkbench)
	ui.Show(live(func() bool { return !(a.resourceFeedback("business-context-knowledge", a.refreshWorkbench)) }), func() {
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(14), s.Gap(12)).Children(func() {
			entries := derived(func() []any { return list(object(l.Data["business-context-knowledge"])["entries"]) })
			ui.Show(live(func() bool { return len(entries.Get()) == 0 }), func() {
				a.note("没有匹配知识。请检查角色绑定或更换关键词。")
			})
			ui.For(indexedItems(entries.Get), func(entry indexed[any]) int { return entry.Index }, func(entry indexed[any]) {
				_, raw := entry.Index, entry.Item

				h := derived(func() map[string]any { return object(raw) })
				source, path := str(h.Peek()["source_id"]), str(h.Peek()["path"])
				ui.Column().Key(source+path).Style(s.Padding(10, 0), s.Gap(5), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					ui.Text(live(func() string { return str(h.Peek()["title"]) })).Style(s.FontSize(13), s.FontWeight(600))
					ui.Text(live(func() string { return str(h.Peek()["snippet"]) })).Style(s.FontSize(12), s.MaxLines(4))
					a.note(str(h.Peek()["source_name"]) + " · " + path)
					a.action("阅读原文").Style(s.AlignSelf(s.Start)).OnClick(tap(func() {
						a.operation("business-read", "GET", "/agents/"+url.PathEscape(id.Get())+"/knowledge/"+url.PathEscape(source)+"/document"+query(map[string]string{"path": path}), nil, func(v any) {
							if a.current().AgentID == id.Get() {
								l.Data["business-context-document"] = v
							}
						})
					}))
				})

			})
			ui.Show(live(func() bool { return l.Data["business-context-document"] != nil }), func() {
				ui.Divider()
				a.action("关闭原文").Style(s.AlignSelf(s.Start)).OnClick(tap(func() { delete(l.Data, "business-context-document") }))
				renderMarkdown(live(func() string { return str(object(l.Data["business-context-document"])["content"]) }))
			})
		})
	}, func() {

		return

	})
}
