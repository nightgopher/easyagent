package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsCenterLayout(t *testing.T) {
	for _, size := range [][2]int{{900, 640}, {1240, 820}} {
		for _, tab := range []string{"models", "steward", "connectors", "shortcuts", "mcp", "remote-access"} {
			a := alignmentPreview(t)
			a.Live.Connected = true
			a.Settings.Tab = tab
			a.Settings.Open = true
			a.Settings.Mode = SettingCopyDesktopMode
			a.Settings.Model = "coding"
			a.Live.Data["models"] = map[string]any{"current": map[string]any{"id": "coding"}}
			a.Live.Data["steward-policy"] = map[string]any{"recipient": desktopStewardID}
			a.Live.Data["feishu"] = map[string]any{"name": "演示机器人", "app_id": "cli_demo", "secret_configured": true, "paired": true, "bridge": map[string]any{"running": true}}
			tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
			tt.Frame()
			if tab == "models" {
				for _, label := range []string{"检测连接", "应用并重新连接", "撤销未保存修改"} {
					b, ok := tt.Find(label)
					if !ok || b.W <= 0 || b.Y+b.H > float32(size[1]) || b.X+b.W > float32(size[0]) {
						t.Errorf("offscreen %s at %v", label, b)
					}
				}
			}
			if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
				saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("center-%s-%d.png", tab, size[0])))
			}
		}
	}
}
func TestNativeCoreStewardPolicyControls(t *testing.T) {
	a, _, _, _ := nativeCoreFixture(t)
	a.openSettings("steward")
	waitNative(t, a, func() bool { return a.Live.Data["steward-policy"] != nil })
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "管家高级选项")
	click(t, tt, "允许多专家并行")
	waitNative(t, a, func() bool { return boolean(a.policy()["single"]) })
	tt.Frame()
	click(t, tt, "处理方式")
	click(t, tt, "管家直接处理")
	waitNative(t, a, func() bool { return str(a.policy()["mode"]) == "direct" })
	tt.Frame()
	if tt.HasText("允许多专家并行") {
		t.Fatal("direct mode still offers delegation")
	}
	a.openSettings("connectors")
	waitNative(t, a, func() bool { return !a.Live.Loading["steward-policy"] && !a.Live.Loading["feishu"] })
	touch()
	tt.Frame()
	click(t, tt, "默认处理人")
	click(t, tt, "个人管家")
	waitNative(t, a, func() bool { return str(a.policy()["recipient"]) == desktopStewardID })
	if !boolean(a.policy()["single"]) || str(a.policy()["mode"]) != "direct" {
		t.Fatal("recipient update overwrote steward policy")
	}
}

func TestSettingsSidebarSpacingAndScroll(t *testing.T) {
	for _, size := range []struct{ width, height, row float32 }{{1240, 820, 36}, {900, 640, 32}} {
		a := newPreview()
		a.openSettings("connectors")
		tt := ui.NewTester(a.View, size.width, size.height)
		first, ok := tt.Find("常规与用量")
		if !ok || first.H != size.row {
			t.Fatalf("sidebar at %.0f: %+v", size.height, first)
		}
		tt.Scroll(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2}, 0, 1000)
		tt.Frame()
		click(t, tt, "高级")
		last, ok := tt.Find("动态工作流")
		if !ok || last.Y+last.H > size.height || last.H != size.row {
			t.Fatalf("last row at %.0f: %+v", size.height, last)
		}
		click(t, tt, "动态工作流")
		if a.Settings.Tab != "workflows" {
			t.Fatal("last row not clickable")
		}
		click(t, tt, "返回工作区")
		if a.Settings.Open {
			t.Fatal("back button scrolled away")
		}
	}
}

func TestConnectorSummaryLayoutAndStates(t *testing.T) {
	for _, fixture := range []struct {
		theme string
		w, h  float32
	}{{"dark", 1240, 820}, {"light", 900, 640}} {
		a := alignmentPreview(t)
		a.Settings.Preferences.Theme = fixture.theme
		a.Settings.Tab, a.Settings.Open = "connectors", true
		l := a.Live
		l.Connected = true
		l.Data["steward-policy"] = map[string]any{"recipient": ""}
		l.Data["feishu"] = map[string]any{"secret_configured": false}
		tt := ui.NewTester(a.View, fixture.w, fixture.h)
		tt.Frame()
		check := func(button, state string) {
			t.Helper()
			title, ok := tt.Find("飞书连接器")
			if !ok || !tt.HasText(state) {
				t.Fatalf("missing title or state %s", state)
			}
			for _, name := range []string{"飞书连接状态", button} {
				b, ok := tt.Find(name)
				delta := (b.Y + b.H/2) - (title.Y + title.H/2)
				if !ok || delta < -1 || delta > 1 || b.X+b.W > fixture.w {
					t.Fatalf("%s misaligned %+v vs %+v", name, b, title)
				}
			}
		}
		check("配置飞书", "未配置")
		if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
			saveSnapshot(t, tt, filepath.Join(dir, "feishu-"+fixture.theme+".png"))
		}
		l.Data["feishu"] = map[string]any{"secret_configured": true, "app_id": "example", "paired": true, "bridge": map[string]any{"running": true}}
		touch()
		tt.Frame()
		check("管理飞书", "运行中 · 已配对")
		l.ResourceErrors["feishu"] = "unavailable"
		touch()
		tt.Frame()
		check("管理飞书", "读取失败")
		if tt.HasText("测试连接") || tt.HasText("停止机器人") {
			t.Fatal("stale controls after read failure")
		}
	}
}

func TestFeishuSetupFirstScreen(t *testing.T) {
	for _, managed := range []bool{false, true} {
		a := alignmentPreview(t)
		a.Settings.Tab, a.Settings.Open = "feishu", true
		l := a.Live
		l.Connected = true
		l.Data["permissions"] = map[string]any{"feishu_mode": "full", "default_mode": "ask"}
		l.Data["feishu"] = map[string]any{"managed": managed, "secret_configured": false}
		tt := ui.NewTester(a.View, 900, 640)
		tt.Frame()
		button, ok := tt.Find("生成飞书授权二维码")
		if managed {
			if ok || !tt.HasText("App Secret") {
				t.Fatal("managed connection should retain manual setup")
			}
			continue
		}
		if !ok || button.Y+button.H > 640 || tt.HasText("App Secret") || tt.HasText("启动 / 重启机器人") {
			t.Fatal("unexpected first-run layout", button)
		}
		if !tt.HasText("默认工具权限") {
			t.Fatal("missing permission controls")
		}
		if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
			saveSnapshot(t, tt, filepath.Join(dir, "feishu-setup.png"))
		}
		click(t, tt, "手动填写应用凭据")
		if !tt.HasText("App Secret") {
			t.Fatal("manual connection missing")
		}
	}
}

func TestStewardSimpleDefaultsAndVisiblePreference(t *testing.T) {
	a := alignmentPreview(t)
	l := a.Live
	l.Connected = true
	a.Settings.Open, a.Settings.Tab = true, "steward"
	l.Data["steward-policy"] = map[string]any{}
	l.Data["business-delegation"] = map[string]any{"enabled": true, "memory": map[string]any{"id": "delegation", "content": "开发请用 Codex", "version": 3}}
	tt := ui.NewTester(a.View, 900, 680)
	if !tt.HasText("完成通知") || !tt.HasText("忘记偏好") || tt.HasText("允许多专家并行") || tt.HasText("管家专属模型") || tt.HasText("初审失败后重试") {
		t.Fatal("basic view must focus on preference, delegation and notifications")
	}
	click(t, tt, "忘记偏好")
	if l.Confirm == nil || l.Loading["business-delegation"] {
		t.Fatal("forget must ask before deleting")
	}
	l.Confirm = nil
	touch()
	tt.Frame()
	click(t, tt, "管家高级选项")
	if !tt.HasText("管家专属模型") || !tt.HasText("允许多专家并行") {
		t.Fatal("advanced controls lost")
	}
	click(t, tt, "委派偏好内容")
	tt.Type("，写文档请用 Antigravity")
	tt.Frame()
	a.closeSettings()
	if l.Confirm == nil || !a.Settings.Open {
		t.Fatal("preference edit lost without confirmation")
	}
}

func TestSettingsPrimaryNavigationAndSearch(t *testing.T) {
	a := alignmentPreview(t)
	a.Settings.Open, a.Settings.Tab = true, "general"
	a.current().Draft = "未发送"
	tt := ui.NewTester(a.View, 900, 640)
	for _, label := range []string{"常规与用量", "外观", "对话助手", "个人管家", "记忆与资料", "连接与设备", "权限", "高级"} {
		if r, ok := tt.Find(label); !ok || r.H < 28 || r.Y+r.H > 640 {
			t.Fatalf("missing or clipped section %s: %+v", label, r)
		}
	}
	if tt.HasText("自动触发器") || tt.HasText("手机远程访问") {
		t.Fatal("all details should not be expanded")
	}
	click(t, tt, "对话助手")
	click(t, tt, "外部 Agent")
	if a.Settings.Tab != "external-agents" {
		t.Fatal(a.Settings.Tab)
	}
	click(t, tt, "搜索设置")
	tt.Type("电脑控制")
	click(t, tt, "电脑控制")
	if a.Settings.Tab != "experiments" || a.current().Draft != "未发送" {
		t.Fatal("direct search must preserve the active draft")
	}
}

func TestMemoryHubWithoutExperts(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Connected = true
	a.Settings.Open, a.Settings.Tab = true, "memory-knowledge"
	tt := ui.NewTester(a.View, 994, 786)
	for _, label := range []string{"普通对话", "个人管家记忆", "专家记忆", "可查阅的资料"} {
		if !tt.HasText(label) {
			t.Fatalf("missing memory owner or source %s", label)
		}
	}
	click(t, tt, "个人管家记忆")
	if !tt.HasText("管理委派偏好") || tt.HasText("先创建一个专家，再为它保存记忆。") {
		t.Fatal("a steward should never require creating an expert")
	}
	click(t, tt, "管理委派偏好")
	if a.Settings.Tab != "steward" {
		t.Fatal("steward preferences not accessible")
	}
}
