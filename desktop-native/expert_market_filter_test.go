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
	a.Live.Data["expert-market"] = map[string]any{
		"items": []nativeExpertTemplate{
			{ID: "exp-life", Kind: "expert", Category: "life", Name: nativeExpertText{Zh: "活动策划专家"}, Description: nativeExpertText{Zh: "聚会与活动"}},
			{ID: "team-life", Kind: "team", Category: "life", Name: nativeExpertText{Zh: "活动策划专家团"}, Description: nativeExpertText{Zh: "团队策划"}},
			{ID: "exp-tech", Kind: "expert", Category: "technology", Name: nativeExpertText{Zh: "代码审查专家"}, Description: nativeExpertText{Zh: "技术审查"}},
		},
	}

	tt := ui.NewTester(a.View, 1100, 860)
	for _, want := range []string{"类型", "分类", "按类型筛选：全部", "按分类筛选：全部", "按分类筛选：生活", "活动策划专家", "活动策划专家团", "代码审查专家"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q in expert market view", want)
		}
	}

	// Combine Kind=expert and Category=life -> only "活动策划专家" remains.
	click(t, tt, "按类型筛选：专家")
	tt = ui.NewTester(a.View, 1100, 860)
	click(t, tt, "按分类筛选：生活")
	if a.Settings.Business.ExpertKind != "expert" || a.Settings.Business.ExpertCategory != "life" {
		t.Fatalf("unexpected filter state: kind=%q category=%q", a.Settings.Business.ExpertKind, a.Settings.Business.ExpertCategory)
	}
	tt = ui.NewTester(a.View, 1100, 860)
	if _, ok := tt.Find("活动策划专家"); !ok {
		t.Fatal("expected matching expert template")
	}
	if _, ok := tt.Find("活动策划专家团"); ok {
		t.Fatal("expected team template to be filtered out by Kind=expert")
	}
	if _, ok := tt.Find("代码审查专家"); ok {
		t.Fatal("expected technology template to be filtered out by Category=life")
	}

	// Reset category via Category=全部 -> technology expert reappears while Kind=expert stays active.
	click(t, tt, "按分类筛选：全部")
	if a.Settings.Business.ExpertCategory != "" || a.Settings.Business.ExpertKind != "expert" {
		t.Fatalf("expected category reset only, got kind=%q category=%q", a.Settings.Business.ExpertKind, a.Settings.Business.ExpertCategory)
	}
	tt = ui.NewTester(a.View, 1100, 860)
	if _, ok := tt.Find("代码审查专家"); !ok {
		t.Fatal("expected technology expert after resetting category")
	}
	if _, ok := tt.Find("活动策划专家团"); ok {
		t.Fatal("expected team template still filtered out by Kind=expert")
	}

	// Reset kind via Kind=全部 -> all templates visible again.
	click(t, tt, "按类型筛选：全部")
	if a.Settings.Business.ExpertKind != "" {
		t.Fatalf("expected kind reset, got %q", a.Settings.Business.ExpertKind)
	}
	tt = ui.NewTester(a.View, 1100, 860)
	if _, ok := tt.Find("活动策划专家团"); !ok {
		t.Fatal("expected team template after resetting kind")
	}
}
