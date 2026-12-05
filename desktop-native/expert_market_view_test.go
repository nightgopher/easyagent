package main

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestBundledExpertMarketLayouts(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Settings.Business.ExpertTab = "market"
	a.openSettings("agents")
	tt := ui.NewTester(a.View, 1240, 820)
	for _, want := range []string{"编程助手", "知识库助手", "搜索专家市场"} {
		if !tt.HasText(want) {
			t.Fatalf("expert market missing %q", want)
		}
	}
	a.Settings.Business.ExpertQuery = "reviewer"
	tt.Frame()
	if !tt.HasText("代码审查助手") || expertMatchesQuery(bundledExpertTemplates()[0], "reviewer") {
		t.Fatal("search did not filter bundled catalog")
	}
}

func TestInstalledExpertMarketCardReplacesInstallWithViewAction(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Settings.Business.ExpertTab = "market"
	a.Live.Data["expert-market"] = map[string]any{
		"installed": []any{
			map[string]any{"template_id": "knowledge-assistant"},
		},
	}
	a.openSettings("agents")
	tt := ui.NewTester(a.View, 1240, 820)
	if _, ok := tt.Find("安装模板：知识库助手"); ok {
		t.Fatal("installed expert template card should not show primary 安装 button")
	}
	if _, ok := tt.Find("查看已安装模板：知识库助手"); !ok {
		t.Fatal("installed expert template card should show 去查看 button")
	}
	// Detail view should offer secondary 再装一份 instead of primary 安装.
	a.Settings.Business.ExpertDetail = "knowledge-assistant"
	tt.Frame()
	if _, ok := tt.Find("安装模板：知识库助手"); ok {
		t.Fatal("installed expert detail view should not show primary 安装 button")
	}
	if _, ok := tt.Find("再次安装模板：知识库助手"); !ok {
		t.Fatal("installed expert detail view should show 再装一份 button")
	}
}
