package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestKnowledgeCloudReflowsWithoutRemeasuring(t *testing.T) {
	var cloud kbTagCloud
	var tags []any
	for i := 0; i < 40; i++ {
		tags = append(tags, map[string]any{"name": fmt.Sprintf("tag-%d", i), "count": float64(i + 1)})
	}
	var original *kbCloudTag
	var wide int
	tester := ui.NewTester(func() {
		cloud.layout(tags, 600)
		original, wide = &cloud.tags[0], len(cloud.rows)
		ui.Button("Resize").OnClick(func() { cloud.layout(tags, 200) })
	}, 700, 400)
	if err := tester.Click("Resize"); err != nil {
		t.Fatal(err)
	}
	if original != &cloud.tags[0] {
		t.Fatal("resizing remeasured unchanged tags")
	}
	if len(cloud.rows) <= wide {
		t.Fatalf("narrow width produced %d rows, wide width produced %d", len(cloud.rows), wide)
	}
	index := 0
	for _, row := range cloud.rows {
		used := float32(0)
		for i, item := range row {
			if item != index {
				t.Fatalf("row index = %d, want %d", item, index)
			}
			if i > 0 {
				used += 12
			}
			used += min(cloud.width, cloud.tags[item].width)
			index++
		}
		if used > cloud.width+0.1 {
			t.Fatalf("row width = %v, exceeds %v", used, cloud.width)
		}
	}
	if index != len(tags) {
		t.Fatalf("laid out %d tags, want %d", index, len(tags))
	}
}
