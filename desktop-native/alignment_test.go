package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func alignmentPreview(t *testing.T) *preview {
	t.Helper()
	a := newConnectedPreview(t.TempDir())
	t.Cleanup(a.closeLive)
	s := a.current()
	s.RemoteID = "layout"
	s.Title = "当前会话"
	s.Workspace = "/demo/easyagent"
	s.Project = "easyagent"
	s.Model = "coding"
	s.Messages = []*message{{User: true, Text: "对齐阅读列与输入框。"}, {Text: "这是原生回复正文。"}}
	a.Live.Models = []string{"coding", "glm-5.3-flash"}
	return a
}
func TestNativeAlignedReadingColumnAndSettingsAccess(t *testing.T) {
	for _, size := range []struct {
		w, h      int
		workbench bool
	}{{1240, 820, false}, {1240, 820, true}, {900, 680, false}, {900, 680, true}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			a := alignmentPreview(t)
			a.Workbench = size.workbench
			tt := ui.NewTester(a.View, float32(size.w), float32(size.h))
			author, ok := tt.Find("回复作者")
			if !ok {
				t.Fatal("missing reply author")
			}
			input, ok := tt.Find("输入面板")
			if !ok || author.X != input.X {
				t.Fatalf("reading column and composer drift: author=%+v input=%+v", author, input)
			}
			if _, ok := tt.Find("设置"); !ok {
				t.Fatal("settings unreachable with sidebar hidden")
			}
			a.Sidebar = false
			tt.Frame()
			click(t, tt, "设置")
			if !a.Settings.Open {
				t.Fatal("collapsed sidebar lost settings action")
			}
		})
	}
}
func TestNativeProjectCollapseAndSuggestionsPreserveDraft(t *testing.T) {
	a := alignmentPreview(t)
	a.Sessions = append(a.Sessions, &session{ID: 8, Title: "同项目另一会话", UpdatedAt: a.current().UpdatedAt, Workspace: "/demo/easyagent", Project: "easyagent"})
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "折叠项目：easyagent")
	if _, ok := tt.Find("同项目另一会话"); ok {
		t.Fatal("collapsed project still lists sessions")
	}
	click(t, tt, "折叠项目：easyagent")
	if _, ok := tt.Find("同项目另一会话"); !ok {
		t.Fatal("project cannot reopen")
	}
	a.current().Messages = nil
	a.current().Draft = "保留我的草稿"
	a.Live.Connected = true // suggestions are offered once a host is connected
	touch()
	tt.Frame()
	for _, label := range []string{"整理会议记录", "润色一段文字", "一起看看代码"} {
		count := 0
		for _, item := range tt.AccessAll() {
			if item.Role == ui.RoleButton && item.Name == label {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("suggestion %q has %d accessible buttons, want 1", label, count)
		}
	}
	click(t, tt, "一起看看代码")
	if a.current().Draft != "保留我的草稿" {
		t.Fatal("suggestion overwrote an existing draft")
	}
	a.current().Draft = ""
	touch()
	tt.Frame()
	click(t, tt, "整理会议记录")
	if !strings.Contains(a.current().Draft, "负责人") || !strings.Contains(a.current().Draft, "截止日期") || a.current().Sending {
		t.Fatal("the example should prepare an editable task, not submit it")
	}
}
func TestNativeLiveCommandPanelTracksComposer(t *testing.T) {
	for _, width := range []int{1240, 900} {
		a := alignmentPreview(t)
		a.Workbench = true
		tt := ui.NewTester(a.View, float32(width), 820)
		click(t, tt, "消息输入")
		tt.Type("/")
		tt.Frame()
		input, _ := tt.Find("输入面板")
		panel, ok := tt.Find("命令菜单")
		if !ok || panel.X != input.X || panel.W != input.W || panel.Y+panel.H > input.Y-7 {
			t.Fatalf("command popup drift: input=%+v panel=%+v", input, panel)
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyTab)
		if a.SlashMenu || a.current().Draft != "/new " {
			t.Fatal("native slash keyboard completion failed")
		}
		if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
			saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("live-command-%d.png", width)))
		}
	}
}
func TestNativeWorkbenchRailKeepsTerminalIndependent(t *testing.T) {
	a := alignmentPreview(t)
	a.Workbench = true
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "审查")
	if a.Live.Workbench.Tab != "review" {
		t.Fatal("review rail action missing")
	}
	w := &a.Live.Workbench
	w.Terminals = []*terminalTab{{ID: 1, Host: "local", Session: "layout", Workspace: "/demo/easyagent", Starting: true}}
	w.ActiveTerminal, w.TerminalOpen = 1, true
	a.Workbench = false
	touch()
	tt.Frame()
	if !tt.HasText("easyagent · 1") {
		t.Fatal("terminal still depends on right workbench")
	}
	click(t, tt, "收起终端")
	if a.Live.Workbench.TerminalOpen {
		t.Fatal("terminal close failed")
	}
}

func TestNativeResizePersistsAndDoesNotReplaceDraft(t *testing.T) {
	a := alignmentPreview(t)
	a.Workbench = true
	a.current().Draft = "resize draft"
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "调整工作台宽度")
	tt.Key(0, ui.KeyLeft)
	if a.Settings.Preferences.WorkbenchWidth != 450 || a.current().Draft != "resize draft" {
		t.Fatal("workbench resize or draft preservation failed")
	}
	recovered := newSettings()
	recovered.loadPreferences(a.Settings.Path)
	if recovered.Preferences.WorkbenchWidth != 450 {
		t.Fatal("workbench width not saved")
	}
}

func TestNativeLiveScreenStates(t *testing.T) {
	dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS")
	if dir == "" {
		t.Skip("set EASYAGENT_PREVIEW_SNAPSHOTS to inspect live UI")
	}
	for _, theme := range []string{"dark", "light"} {
		for _, mode := range []string{"chat", "empty", "workbench", "commands", "permissions", "models", "market"} {
			a := alignmentPreview(t)
			a.Settings.Preferences.Theme = theme
			if mode == "empty" {
				a.current().Messages = nil
			}
			if mode == "workbench" {
				a.Workbench = true
			}
			if mode == "market" {
				a.Live.Data["market"] = map[string]any{"skills": []any{
					map[string]any{"id": "one", "name": "native-ui", "display_name": "原生界面设计", "description": "这是一段用来检查长描述换行和截断的技能介绍。详情页仍保留完整说明，列表内保持两行摘要。", "version": "1.0.0"},
					map[string]any{"id": "two", "name": "review", "display_name": "代码审查", "description": "检查功能、边界与回归风险，保留已有代码和配置。", "version": "2.0.0"},
				}}
				a.openSettings("skillMarket")
			}
			tt := ui.NewTester(a.View, 1240, 820)
			if mode == "commands" {
				click(t, tt, "消息输入")
				tt.Type("/")
				tt.Frame()
			}
			if mode == "permissions" {
				click(t, tt, "每次询问")
			}
			if mode == "models" {
				click(t, tt, "coding")
			}
			saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("native-%s-%s.png", mode, theme)))
		}
	}
}

func TestComposerWithWorkbenchKeepsSendOnRight(t *testing.T) {
	for _, width := range []int{994, 900, 1240} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := alignmentPreview(t)
			a.Live.Connected, a.Workbench = true, true
			a.Live.Workbench.Tab = "tasks"
			s := a.current()
			s.Messages = nil
			s.Model = "compatible/long-model-id-in-toolbar"
			s.AccessMode = "full"
			s.Usage = map[string]any{"context_window": 16000, "estimated_tokens": 13000}
			s.Draft = "请把周会记录整理成行动清单。"
			tt := ui.NewTester(a.View, float32(width), 680)
			if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
				saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("send-%d.png", width)))
			}
			box, _ := tt.Find("输入面板")
			send, ok := tt.Find("发送消息")
			if !ok || send.X < box.X+box.W-64 || send.X+send.W > box.X+box.W || send.W < 30 || send.Y+send.H > 680 {
				t.Fatalf("send off the right edge or wrapped: send=%+v input=%+v", send, box)
			}
			plus, ok := tt.Find("添加与工具")
			if !ok || plus.Y > send.Y+6 || plus.Y+6 < send.Y || !tt.HasText("完全权限") || !tt.HasText("执行步骤") {
				t.Fatalf("missing visible controls: plus=%+v send=%+v %v", plus, send, tt.Texts())
			}
		})
	}
}

func TestComposerAtWorkbenchLimit(t *testing.T) {
	for _, width := range []int{900, 1100, 1240} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := alignmentPreview(t)
			a.Live.Connected, a.Workbench = true, true
			a.Live.Workbench.Tab = "tasks"
			a.Settings.Preferences.WorkbenchWidth = 800
			s := a.current()
			s.Model, s.AccessMode = "compatible/long-model-id-in-toolbar", "full"
			s.Usage = map[string]any{"context_window": 16000, "estimated_tokens": 13000}
			s.Draft = "整理成清单"
			tt := ui.NewTester(a.View, float32(width), 680)
			check := func(labels ...string) {
				t.Helper()
				touch()
				tt.Frame()
				box, _ := tt.Find("输入面板")
				for _, label := range labels {
					b, ok := tt.Find(label)
					if !ok || b.X < box.X || b.X+b.W > box.X+box.W || b.Y+b.H > box.Y+box.H || b.W < 24 {
						t.Fatalf("%s outside composer: %+v, box=%+v", label, b, box)
					}
				}
			}
			check("添加与工具", "完全权限", s.Model, "上下文占用", "语音输入", "发送消息")
			s.Running = true
			check("完全权限", s.Model, "停止任务", "加入发送队列")
			s.Running = false
			a.switchLiveModel("ext:codex")
			check("外部权限", "Codex", "语音输入", "发送消息")
			if !tt.HasText("首次交接最多包含最近 6 条消息的文字") {
				t.Fatal("missing context disclosure before manual handoff")
			}
			s.Running = true
			check("外部权限", "Codex", "停止任务", "当前助手执行结束后可发送")
		})
	}
}

func TestExternalSelectionExplainsTextOnlyAndPreservesDraft(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	s := a.current()
	s.Draft = "帮我核对这份清单"
	s.Attachments = []map[string]any{{"name": "清单.md"}}
	a.switchLiveModel("ext:codex")
	if s.ExternalAgent != "" || s.Draft != "帮我核对这份清单" || len(s.Attachments) != 1 || !strings.Contains(a.Live.Error, "文字") {
		t.Fatalf("incompatible draft was redirected: agent=%q err=%s", s.ExternalAgent, a.Live.Error)
	}
	s.Attachments = nil
	a.Live.Error = ""
	tt := ui.NewTester(a.View, 994, 786)
	a.switchLiveModel("ext:codex")
	touch()
	tt.Frame()
	if !tt.HasText("Codex") || !tt.HasText("仅发送文字") || s.Draft != "帮我核对这份清单" || s.Sending {
		t.Fatalf("text-only selection: %v", tt.Texts())
	}
	if _, ok := tt.Find("选择专家或专家团"); ok {
		t.Fatal("expert picker conflicts with direct external chat")
	}
	click(t, tt, "添加与工具")
	if tt.HasText("网页调研") || tt.HasText("添加附件") {
		t.Fatal("unsupported input offered")
	}
	a.addFileReference(s, fileReference{Host: a.Live.Config.ActiveHost, Workspace: s.Workspace, Path: "清单.md"})
	a.attachClipboardImage(s, []byte{1})
	a.attachNativeFiles(s, []string{"清单.md"})
	if len(s.FileReferences)+len(s.Attachments) != 0 || !strings.Contains(a.Live.Error, "文字") || a.Live.Loading["attachments/"+s.RemoteID] {
		t.Fatalf("unsupported items should be rejected before upload: %s", a.Live.Error)
	}
}
