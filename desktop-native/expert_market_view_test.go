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
	for _, want := range []string{"编程助手", "负责人 + 1 名成员", "搜索专家市场"} {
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
