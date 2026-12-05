package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestExpertMarketSingleRowCategoryFilter(t *testing.T) {
	a := businessFixture(t)
	a.Settings.Open = true
	a.Settings.Tab = "agents"
	a.Settings.Business.ExpertTab = "market"

	tt := ui.NewTester(a.View, 1100, 860)
	for _, want := range []string{"我的 Agent", "专家团", "专家市场", "按分类筛选：全部", "按分类筛选：技术", "按分类筛选：办公", "编程助手", "代码审查助手", "知识库助手"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q in expert market view", want)
		}
	}
	if _, ok := tt.Find("按类型筛选：全部"); ok {
		t.Fatal("expected redundant kind filter row to be removed from expert market")
	}

	// Filter by Category=office -> only 知识库助手 remains.
	click(t, tt, "按分类筛选：办公")
	if a.Settings.Business.ExpertCategory != "office" {
		t.Fatalf("expected category=office, got %q", a.Settings.Business.ExpertCategory)
	}
	tt = ui.NewTester(a.View, 1100, 860)
	if _, ok := tt.Find("知识库助手"); !ok {
		t.Fatal("expected office expert 知识库助手")
	}
	if _, ok := tt.Find("编程助手"); ok {
		t.Fatal("expected technology expert 编程助手 to be filtered out")
	}

	// Reset via Category=全部 -> all experts reappear.
	click(t, tt, "按分类筛选：全部")
	if a.Settings.Business.ExpertCategory != "" {
		t.Fatalf("expected category reset, got %q", a.Settings.Business.ExpertCategory)
	}
	tt = ui.NewTester(a.View, 1100, 860)
	if _, ok := tt.Find("编程助手"); !ok {
		t.Fatal("expected 编程助手 after resetting category")
	}
}
