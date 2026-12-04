package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestExpertMarketSeparatedKindAndCategoryFilters(t *testing.T) {
	a := businessFixture(t)
	a.Settings.Open = true
	a.Settings.Tab = "agents"
	a.Settings.Business.ExpertTab = "market"

	tt := ui.NewTester(a.View, 1100, 860)
	for _, want := range []string{"类型", "分类", "按类型筛选：全部", "按分类筛选：全部", "按分类筛选：技术", "编程助手", "代码审查助手", "开发与审查团队"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q in expert market view", want)
		}
	}

	// Filter by Kind=expert -> team template disappears while experts stay.
	click(t, tt, "按类型筛选：专家")
	if a.Settings.Business.ExpertKind != "expert" || a.Settings.Business.ExpertCategory != "" {
		t.Fatalf("unexpected filter state: kind=%q category=%q", a.Settings.Business.ExpertKind, a.Settings.Business.ExpertCategory)
	}
	tt = ui.NewTester(a.View, 1100, 860)
	if _, ok := tt.Find("编程助手"); !ok {
		t.Fatal("expected matching expert template")
	}
	if _, ok := tt.Find("开发与审查团队"); ok {
		t.Fatal("expected team template to be filtered out by Kind=expert")
	}

	// Combine with Category=life -> none of the technology items match.
	click(t, tt, "按分类筛选：生活")
	if a.Settings.Business.ExpertKind != "expert" || a.Settings.Business.ExpertCategory != "life" {
		t.Fatalf("unexpected filter state: kind=%q category=%q", a.Settings.Business.ExpertKind, a.Settings.Business.ExpertCategory)
	}
	tt = ui.NewTester(a.View, 1100, 860)
	if _, ok := tt.Find("编程助手"); ok {
		t.Fatal("expected technology expert to be filtered out by Category=life")
	}

	// Reset category via Category=全部 -> technology experts reappear while Kind=expert stays active.
	click(t, tt, "按分类筛选：全部")
	if a.Settings.Business.ExpertCategory != "" || a.Settings.Business.ExpertKind != "expert" {
		t.Fatalf("expected category reset only, got kind=%q category=%q", a.Settings.Business.ExpertKind, a.Settings.Business.ExpertCategory)
	}
	tt = ui.NewTester(a.View, 1100, 860)
	if _, ok := tt.Find("编程助手"); !ok {
		t.Fatal("expected technology expert after resetting category")
	}
	if _, ok := tt.Find("开发与审查团队"); ok {
		t.Fatal("expected team template still filtered out by Kind=expert")
	}

	// Reset kind via Kind=全部 -> team template visible again.
	click(t, tt, "按类型筛选：全部")
	if a.Settings.Business.ExpertKind != "" {
		t.Fatalf("expected kind reset, got %q", a.Settings.Business.ExpertKind)
	}
	tt = ui.NewTester(a.View, 1100, 860)
	if _, ok := tt.Find("开发与审查团队"); !ok {
		t.Fatal("expected team template after resetting kind")
	}
}
