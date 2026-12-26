package main

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsSearchMatchesVisibleEnglishNames(t *testing.T) {
	for _, p := range settingsPages {
		for _, label := range []string{english[p.Label], english[p.Group]} {
			if label != "" && !settingsPageMatches(p, label) {
				t.Errorf("searching for %q should include %s", label, p.ID)
			}
		}
	}
}

func TestSettingsSidebarSearch(t *testing.T) {
	models := false
	for _, p := range settingsPages {
		if settingsPageMatches(p, " 模型 ") {
			models = true
		}
	}
	if !models {
		t.Fatal("query 模型 should match the models settings page")
	}
	if settingsPageMatches(settingsPage{ID: "general", Label: "常规", Description: "语言"}, "mcp") {
		t.Fatal("unrelated query should not match")
	}
	if !settingsPageMatches(settingsPage{ID: "general", Label: "常规", Description: "语言"}, "") {
		t.Fatal("empty query should match every page")
	}
	// Common synonyms reach the intended page via the per-page alias lists.
	cases := []struct{ query, page string }{
		{"配对", "connectors"}, {"管家", "steward"}, {"快捷键", "shortcuts"}, {"推理强度", "models"}, {"api key", "models"}, {"codex", "models"},
		{"工具服务", "connectors"}, {"MCP 工具", "connectors"}, {"屏幕", "experiments"},
		{"中继", "remote-access"}, {"机器人", "connectors"}, {"飞书", "connectors"},
		{"token", "usage"}, {"审批", "permissions"}, {"钩子", "hooks"}, {"触发器", "hooks"},
		{"知识库", "memory-knowledge"}, {"专家市场", "agents"}, {"专家团", "agents"}, {"团队", "agents"},
	}
	for _, c := range cases {
		matched := false
		for _, p := range settingsPages {
			if settingsPageMatches(p, c.query) && p.ID == c.page {
				matched = true
			}
		}
		if !matched {
			t.Fatalf("query %q should match %q", c.query, c.page)
		}
	}
}

func TestShortcutRegistryDrivesNewSession(t *testing.T) {
	for _, shortcut := range nativeShortcuts {
		if shortcut.Label == "新会话" {
			if shortcut.match == nil || shortcut.run == nil {
				t.Fatal("新会话 must dispatch from the registry, not only render")
			}
			return
		}
	}
	t.Fatal("新会话 missing from the shortcut registry")
}

func TestSettingsRestoreIndividualDefaults(t *testing.T) {
	a := newPreview()
	s := &a.Settings
	s.Path = filepath.Join(t.TempDir(), "preferences.json")
	s.Preferences.Theme = "light"
	s.Preferences.WorkbenchWidth = 500
	a.openSettings("appearance")
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "恢复默认主题")
	if s.Preferences.Theme != "dark" || s.Preferences.WorkbenchWidth != 500 {
		t.Fatal("restoring the theme must preserve other preferences")
	}
	s.Preferences.Language = "English"
	a.openSettings("general")
	touch()
	tt.Frame()
	click(t, tt, a.tr("恢复默认语言"))
	if s.Preferences.Language != "中文" || s.Preferences.WorkbenchWidth != 500 {
		t.Fatal("restoring the language must preserve other preferences")
	}
	recovered := newSettings()
	recovered.loadPreferences(s.Path)
	if !reflect.DeepEqual(recovered.Preferences, s.Preferences) {
		t.Fatal("restored defaults were not persisted")
	}
}

func TestConnectorOpensFeishuAndRemembersShortcut(t *testing.T) {
	a := newPreview()
	a.Settings.Path = filepath.Join(t.TempDir(), "preferences.json")
	a.openSettings("connectors")
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "显示在首页侧边栏")
	click(t, tt, "配置飞书")
	if a.Settings.Tab != "feishu" {
		t.Fatal("connector did not open Feishu settings")
	}
	click(t, tt, "返回连接器")
	if a.Settings.Tab != "connectors" {
		t.Fatal("did not return to the connector list")
	}
	reloaded := newSettings()
	reloaded.loadPreferences(a.Settings.Path)
	if !reloaded.Preferences.HideFeishuShortcut {
		t.Fatal("sidebar preference did not persist")
	}
}

func TestMCPOnlyUnderConnectors(t *testing.T) {
	for _, entry := range settingsNav("", "") {
		if entry.Page.ID == "mcp" {
			t.Fatal("standalone MCP entry")
		}
	}
	a := alignmentPreview(t)
	a.Live.Client = nil
	a.Settings.Open, a.Settings.Tab = true, "general"
	a.Settings.Search = "MCP"
	tt := ui.NewTester(a.View, 1240, 900)
	click(t, tt, "连接器")
	if a.Settings.Tab != "mcp" || a.Settings.page().Label != "连接器" {
		t.Fatal("MCP search missed connector subpage")
	}
	click(t, tt, "聊天软件")
	if a.Settings.Tab != "connectors" {
		t.Fatal("search prevented tab switch")
	}
	click(t, tt, "MCP 服务")
	if a.Settings.Tab != "mcp" {
		t.Fatal("MCP subpage missing")
	}
}

func TestSettingsWorkspaceSearchAndGroups(t *testing.T) {
	var groups []string
	for _, entry := range settingsNav(" ", "") {
		if entry.Section {
			groups = append(groups, entry.Page.Group)
		}
		switch entry.Page.ID {
		case "agents", "capabilities", "mcp":
			t.Fatalf("duplicated sidebar link: %s", entry.Page.ID)
		}
	}
	if !reflect.DeepEqual(groups, []string{"常规与用量", "外观", "对话助手", "个人管家", "记忆与资料", "连接与设备", "权限", "高级"}) {
		t.Fatal(groups)
	}
	for _, test := range []struct{ query, label, tab string }{{"技能市场", "技能", "capabilities"}, {"专家团", "专家与专家团", "agents"}} {
		a := alignmentPreview(t)
		a.Live.Client = nil
		a.Settings.Open, a.Settings.Tab, a.Settings.Search = true, "general", test.query
		a.current().Draft = "保留输入"
		tt := ui.NewTester(a.View, 900, 640)
		click(t, tt, test.label)
		if !a.Settings.CapabilityHub || a.Settings.Tab != test.tab || a.Settings.Search != "" {
			t.Fatal("workspace route missing", test.tab)
		}
		if test.tab == "capabilities" && a.Settings.CapabilityTab != "market" || test.tab == "agents" && a.Settings.Business.ExpertTab != "teams" {
			t.Fatal("wrong subpage")
		}
		click(t, tt, "返回工作区")
		if a.current().Draft != "保留输入" {
			t.Fatal("draft lost")
		}
	}
}
