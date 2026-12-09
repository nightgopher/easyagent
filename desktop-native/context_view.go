package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) resourceFeedback(key string, retries ...func()) bool {
	l := a.Live
	return l.ResourceErrors[key] != "" || (l.Loading[key] && l.Data[key] == nil)
}

func (a *preview) renderResourceFeedback(key string, retries ...func()) {
	retry := a.refreshWorkbench
	if len(retries) > 0 {
		retry = retries[0]
	}
	l := a.Live
	ui.Show(live(func() bool { return l.ResourceErrors[key] != "" }), func() {
		ui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
			ui.Text(live(func() string { return l.ResourceErrors[key] })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
			a.action("重试").Style(style.AlignSelf(style.Start)).OnClick(tap(retry))
		})
	}, func() {
		ui.Show(live(func() bool { return l.Loading[key] && l.Data[key] == nil }), func() {
			ui.Text("正在读取…").Style(style.Padding(16), style.FontSize(12), style.TextColor(style.Palette.TextMuted)).Role(ui.RoleStatus)
		})
	})
}

func inspectContext(v any) any {
	switch v := v.(type) {
	case map[string]any:
		next := map[string]any{}
		for k, item := range v {
			if k == "data" {
				if text, ok := item.(string); ok {
					next[k] = fmt.Sprintf("[图片数据：%d 个 Base64 字符，界面省略]", len(text))
					continue
				}
			}
			next[k] = inspectContext(item)
		}
		return next
	case []any:
		next := make([]any, len(v))
		for i, item := range v {
			next[i] = inspectContext(item)
		}
		return next
	default:
		return v
	}
}

func nativeDisclosure(key string, label any, body func()) {
	open := ui.NewSignal(false)
	text := live(func() string { return textOf(label) })
	ui.Column().Key(key).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Padding(8, 0), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.ButtonBase().Label(text).Style(style.Gap(6), style.Padding(5, 7), style.Radius(6), style.TextColor(style.Palette.TextMuted), style.FontSize(12), style.Justify(style.Start), style.Width(style.Fill), style.MinWidth(0), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text))).Expanded(open.Get).OnClick(func() { open.Update(func(value bool) bool { return !value }) }).Children(func() {
			ui.Icon(func() *ui.SVG {
				if open.Get() {
					return icons["chevron-down"]
				}
				return icons["chevron-right"]
			}).Style(style.FontSize(16))
			ui.Text(text).Style(style.SingleLine(true))
		})
		ui.Show(open, body)
	})
}
func nativePre(text any) {
	ui.Show(live(func() bool { return !largeRichText(textOf(text)) }), func() {
		ui.ScrollView().Style(style.MaxHeight(320), style.MinWidth(0)).Children(func() {
			ui.Text(live(func() string { return textOf(text) })).Style(style.Font("monospace"), style.FontSize(11), style.LineHeight(1.6)).Selectable()
		})
	}, func() {

		nativeSource(text, 320, "详细内容源码")
		return

	})
}

func (a *preview) contextWorkbench() {
	c := ui.Current()
	s := a.current()
	l := a.Live
	w := &l.Workbench
	ui.ScrollView().Key("context/"+s.RemoteID).Style(style.Grow(1), style.MinHeight(0), style.Padding(14)).Children(func() {
		ui.Column().Style(style.MinWidth(0), style.Gap(12)).Children(func() {
			a.note("当前会话的逻辑输入，包含系统提示词、消息和工具定义。未发送的草稿与队列未计入；图片数据在此省略。")
			ui.Show(live(func() bool { return !(s.Running || s.Pending) }), func() {
				a.renderResourceFeedback("context")
				ui.Show(live(func() bool { return !(a.resourceFeedback("context")) }), func() {
					m := derived(func() map[string]any { return object(l.Data["context"]) })
					usage := derived(func() map[string]any { return object(m.Peek()["usage"]) })
					ui.Text(live(func() string { return str(usage.Peek()["model"]) })).Style(style.FontSize(13), style.FontWeight(600))
					a.note(live(func() string {
						return fmt.Sprintf("%d 条消息 · 估算 %s tokens", len(list(m.Peek()["messages"])), formatCount(usage.Peek()["estimated_tokens"]))
					}))
					nativeDisclosure("system", live(func() string { return "系统提示词 · 估算 " + formatCount(usage.Get()["system"]) + " tokens" }), func() {
						prompt := live(func() string { return str(m.Get()["system"]) })
						ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
							status := ui.NewSignal("")
							alive := true
							ui.OnCleanup(func() { alive = false })
							a.action("复制系统提示词").Disabled(live(func() bool { return prompt() == "" })).OnClick(func() {
								c.WriteClipboardThen(prompt(), func(err error) {
									if !alive {
										return
									}
									if err != nil {
										status.Set("复制失败，请检查剪贴板权限")
									} else {
										status.Set("已复制系统提示词")
									}
								})
							})
							ui.Show(func() bool { return status.Get() != "" }, func() {
								ui.Text(live(func() string { return a.tr(status.Get()) })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Role(ui.RoleStatus)
							})
						})
						nativePre(prompt)
					})
					nativeDisclosure("messages", live(func() string {
						return "模型输入消息 · 估算 " + formatCount(usage.Get()["messages"]) + " tokens"
					}), func() {
						ui.For(indexedItems(live(func() []any { return list(m.Get()["messages"]) })), func(item indexed[any]) int { return item.Index }, func(item indexed[any]) {
							entry, i := object(item.Item), item.Index
							nativeDisclosure(fmt.Sprint(i), fmt.Sprintf("%d · %s", i+1, str(entry["role"])), func() { nativePre(pretty(inspectContext(entry["message"]))) })
						})
					})
					nativeDisclosure("tools", live(func() string { return fmt.Sprintf("工具定义 · %d 个", len(list(m.Get()["tools"]))) }), func() {
						ui.For(indexedItems(live(func() []any { return list(m.Get()["tools"]) })), func(item indexed[any]) int { return item.Index }, func(item indexed[any]) {
							tool := object(item.Item)
							nativeDisclosure(str(tool["name"]), str(tool["name"]), func() { nativePre(pretty(tool)) })
						})
					})
					records := derived(func() []any {
						source := list(m.Get()["compactions"])
						out := make([]any, len(source))
						for i := range source {
							out[i] = source[len(source)-1-i]
						}
						return out
					})
					nativeDisclosure("compactions", live(func() string { return fmt.Sprintf("压缩记录 · %d 次", len(records.Get())) }), func() {
						ui.Show(live(func() bool { return len(records.Get()) == 0 }), func() { a.note("此会话还没有全量压缩记录。") })
						ui.For(indexedItems(records.Get), func(item indexed[any]) int { return item.Index }, func(item indexed[any]) {
							record := object(item.Item)
							info := object(record["info"])
							nativeDisclosure(idString(record["id"]), "上下文摘要 · "+str(info["trigger"]), func() {
								a.note(fmt.Sprintf("消息 %s → %s · tokens %s → %s", formatCount(info["messages_before"]), formatCount(info["messages_after"]), formatCount(info["tokens_before"]), formatCount(info["tokens_after"])))
								nativePre(str(record["summary"]))
							})
						})
					})
					a.input("手动压缩要求（可选）", &w.CompactInstructions, "保留接口约定、未完成的测试和下一步计划", false)
					a.note("较早消息会归纳成摘要，近期完整消息会保留。")
					label := "压缩上下文"
					if l.Loading["compact/"+s.RemoteID] {
						label = "正在生成摘要…"
					}
					a.primary(label).Style(style.AlignSelf(style.End)).Disabled(live(func() bool { return l.Loading["compact/"+s.RemoteID] || len(list(m.Peek()["messages"])) < 2 })).OnClick(tap(func() { a.compactNativeSession(s, w.CompactInstructions) }))
					clearLabel := "清空上下文"
					if l.Loading["clear-context/"+s.RemoteID] {
						clearLabel = "正在清空…"
					}
					a.note("清空会丢弃全部上下文（同一会话、不生成摘要）；要保留要点请用压缩。")
					a.primary(clearLabel).Style(style.AlignSelf(style.End)).Disabled(live(func() bool { return l.Loading["clear-context/"+s.RemoteID] || len(list(m.Peek()["messages"])) == 0 })).OnClick(tap(func() { a.clearNativeSessionContext(s) }))
				}, func() {

					return

				})
			}, func() {

				a.note("任务正在运行，结束后可刷新上下文。")
				return

			})
		})
	})
}

func (a *preview) clearNativeSessionContext(s *session) {
	if s.Running || s.Pending || a.Live.configBusy() || s.RemoteID == "" {
		return
	}
	sid := s.RemoteID
	a.run("clear-context/"+sid, func(ctx context.Context, b *backendClient) (any, error) {
		var result any
		err := b.request(ctx, http.MethodPost, sessionPath(sid)+"/clear-context", map[string]any{}, &result)
		return result, err
	}, func(any) {
		a.loadSession(s)
		if a.current() == s {
			a.resource("context", sessionPath(sid)+"/context")
		}
		a.Live.Notice = "上下文已清空，同一会话从零开始。"
	})
}
func (a *preview) compactNativeSession(s *session, instructions string) {
	if s.Running || s.Pending || a.Live.configBusy() {
		return
	}
	sid := s.RemoteID
	a.run("compact/"+sid, func(ctx context.Context, b *backendClient) (any, error) {
		client := *b.HTTP
		client.Timeout = 5 * time.Minute
		copy := backendClient{URL: b.URL, Token: b.Token, HTTP: &client}
		var result any
		err := copy.request(ctx, http.MethodPost, sessionPath(sid)+"/compact", map[string]any{"custom_instructions": strings.TrimSpace(instructions)}, &result)
		return result, err
	}, func(any) {
		a.loadSession(s)
		if a.current() == s {
			a.Live.Workbench.CompactInstructions = ""
			a.resource("context", sessionPath(sid)+"/context")
		}
		a.Live.Notice = "上下文已压缩。"
	})
}

func (a *preview) contextUsagePanel(s *session) {
	u := func() map[string]any { return s.Usage }
	ui.Column().Style(style.Gap(10)).Children(func() {
		flatButton("activity", "查看上下文与压缩记录").Style(style.FontSize(12)).OnClick(tap(func() { a.ContextMenu = false; a.openResource("context") }))
		ui.Text("上下文用量 · 估算").Style(style.FontSize(13), style.FontWeight(600))
		ui.Text(live(func() string {
			return formatCount(u()["estimated_tokens"]) + " / " + formatCount(u()["context_window"]) + " tokens"
		})).Style(style.FontSize(14))
		ui.Show(live(func() bool { return number(u()["context_window"]) > 0 }), func() {
			ui.ProgressBar(live(func() float64 {
				window := number(u()["context_window"])
				if window <= 0 {
					return 0
				}
				return min(1, number(u()["estimated_tokens"])/window)
			})).Style(style.Height(6), style.Width(style.Fill))
		})
		for _, row := range []struct{ label, key string }{{"消息内容", "messages"}, {"系统提示词", "system"}, {"工具定义", "tools"}} {
			ui.Row().Children(func() {
				a.note(row.label)
				ui.Spacer()
				a.note(live(func() string { return formatCount(u()[row.key]) }))
			})
		}
		discovery := live(func() string { return a.toolDiscoveryUsageText(object(u()["tool_discovery"])) })
		ui.Show(func() bool { return discovery() != "" }, func() { a.note(discovery) })
		a.note("图片等多模态内容未计入，实际用量以模型返回为准。")
		child := func() map[string]any { return object(u()["subagent_usage"]) }
		ui.Show(live(func() bool { return number(child()["input_tokens"])+number(child()["output_tokens"]) > 0 }), func() {
			ui.Divider()
			ui.Text("子 Agent 累计用量").Style(style.FontSize(12), style.FontWeight(600))
			a.note(live(func() string {
				return "输入 " + formatCount(child()["input_tokens"]) + " · 输出 " + formatCount(child()["output_tokens"])
			}))
			a.note("独立上下文的实际用量，不占用当前上下文窗口。")
		})
		ui.Show(live(func() bool { return !boolean(u()["window_known"]) }), func() {
			a.note("模型容量尚未登记，分母为运行时默认预算。")
		})
		last := func() map[string]any { return object(u()["last_request"]) }
		ui.Show(live(func() bool { return number(last()["input_tokens"]) > 0 || number(last()["output_tokens"]) > 0 }), func() {
			ui.Divider()
			ui.Text("最近一次模型请求 · 实际").Style(style.FontSize(12), style.FontWeight(600))
			ui.Row().Children(func() {
				a.note(live(func() string {
					return "输入 " + formatCount(last()["input_tokens"]) + " · 输出 " + formatCount(last()["output_tokens"])
				}))
				ui.Show(live(func() bool { return number(last()["cached_input_tokens"]) > 0 }), func() {
					ui.Spacer()
					ui.Text(live(func() string {
						inTok, cachedTok := number(last()["input_tokens"]), number(last()["cached_input_tokens"])
						return fmt.Sprintf("缓存命中 %.0f%%", 100*cachedTok/(cachedTok+inTok))
					})).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
				})
			})
			ui.Show(live(func() bool { return number(last()["cached_input_tokens"]) > 0 }), func() {
				a.note(live(func() string {
					return fmt.Sprintf("Prompt Caching 复用 %s tokens", formatCount(last()["cached_input_tokens"]))
				}))
			})
		})
	})
}
