package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"math"
)

type kbCloudTag struct {
	name, count string
	size, width float32
}
type kbTagCloud struct {
	source []any
	font   string
	tags   []kbCloudTag
	rows   [][]int
	width  float32
}

// Measure once per payload/font; resizing only repacks cached widths.
// Only visible rows create UI elements, even for thousands of tags.
func (cloud *kbTagCloud) layout(source []any, width float32) {
	font := ui.Current().Theme().Font
	changed := len(source) != len(cloud.source) || len(source) > 0 && &source[0] != &cloud.source[0] || cloud.font != font
	if changed {
		cloud.source, cloud.font = source, font
		maxCount := float64(1)
		for _, raw := range source {
			maxCount = max(maxCount, number(object(raw)["count"]))
		}
		cloud.tags = make([]kbCloudTag, len(source))
		for i, raw := range source {
			tag := object(raw)
			name, count := str(tag["name"]), formatCount(tag["count"])
			size := float32(12 + math.Round(number(tag["count"])/maxCount*10))
			tw := ui.ShapeText("#"+name, s.Of(s.Font(font), s.FontSize(size), s.FontWeight(500)), 0).Width
			cw := ui.ShapeText(count, s.Of(s.Font(font), s.FontSize(10), s.FontWeight(600)), 0).Width
			cloud.tags[i] = kbCloudTag{name, count, size, float32(math.Ceil(float64(tw+cw+3))) + 2}
		}
	}
	width = max(1, width)
	if !changed && width == cloud.width {
		return
	}
	cloud.width = width
	cloud.rows = nil
	var row []int
	used := float32(0)
	for i, tag := range cloud.tags {
		w := min(width, tag.width)
		if len(row) > 0 && used+12+w > width {
			cloud.rows = append(cloud.rows, row)
			row, used = nil, 0
		}
		if len(row) > 0 {
			used += 12
		}
		row = append(row, i)
		used += w
	}
	if len(row) > 0 {
		cloud.rows = append(cloud.rows, row)
	}
}

type kbCloudRow struct {
	index int
	tags  []kbCloudTag
	width float32
}

type kbCloudInput struct {
	source []any
	width  float32
	font   string
}

func sameKBCloudInput(a, b kbCloudInput) bool {
	if a.width != b.width || a.font != b.font || len(a.source) != len(b.source) {
		return false
	}
	return len(a.source) == 0 || &a.source[0] == &b.source[0]
}

func (a *preview) kbTagsView() {
	l, w := a.Live, &a.Live.Workbench
	ui.Show(live(func() bool { return w.KBActiveTag != "" }), func() {
		entries := derived(func() []any { return list(object(l.Data["kb-tag-entries"])["entries"]) })
		ui.Row().Style(s.Padding(6, 10), s.Gap(6), s.Align(s.Center)).Children(func() {
			flatButton("arrow-left", "返回标签云").OnClick(tap(func() { w.KBActiveTag = "" }))
			ui.Text(live(func() string { return "#" + w.KBActiveTag })).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.FontSize(13))
			ui.Text(live(func() string { return formatCount(len(entries.Get())) })).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		a.renderResourceFeedback("kb-tag-entries")
		ui.Show(live(func() bool { return !a.resourceFeedback("kb-tag-entries") }), func() {
			ui.Show(live(func() bool { return len(entries.Get()) == 0 }), func() { a.note("这个标签暂无知识条目。") })
			ui.List(indexedItems(entries.Get), func(item indexed[any]) int { return item.Index }, func(item indexed[any], row ui.ListRow) {
				entry := object(item.Item)
				ui.ButtonBase().Label("知识条目："+str(entry["title"])).Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(10)).OnClick(tap(func() { a.openKBEntry(entry) })).Children(func() {
					ui.Column().Style(s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text(str(entry["title"])).Style(s.SingleLine(true), s.FontSize(13))
						ui.Text(str(entry["category"])).Style(s.SingleLine(true), s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					})
				})
			}).Style(s.Grow(1), s.MinHeight(0), s.Padding(10))
		})
	}, func() {
		a.renderResourceFeedback("kb-tags")
		ui.Show(live(func() bool { return !a.resourceFeedback("kb-tags") }), func() {
			c := ui.Current()
			rows := ui.NewSignalFunc[[]kbCloudRow](nil, nil)
			ui.WatchFunc(live(func() kbCloudInput {
				width := w.KBPaneWidth
				if width <= 0 {
					width = 400
				}
				return kbCloudInput{list(object(l.Data["kb-tags"])["tags"]), width - 32, c.Theme().Font}
			}), func(input, _ kbCloudInput) {
				cloud := &w.KBCloud
				cloud.layout(input.source, input.width)
				out := make([]kbCloudRow, len(cloud.rows))
				for i, indexes := range cloud.rows {
					out[i] = kbCloudRow{index: i, width: cloud.width}
					for _, index := range indexes {
						out[i].tags = append(out[i].tags, cloud.tags[index])
					}
				}
				rows.Set(out)
			}, sameKBCloudInput)
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() { a.note("暂无标签。") })
			ui.List(rows, func(row kbCloudRow) int { return row.index }, func(row kbCloudRow, _ ui.ListRow) {
				ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
					for _, tag := range row.tags {
						ui.ButtonBase().Key(tag.name).Label("标签："+tag.name).Tooltip(tag.name+" ("+tag.count+")").Style(s.Width(min(row.width, tag.width)), s.MinWidth(0), s.Padding(0), s.Gap(3), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Accent))).OnClick(tap(func() {
							w.KBActiveTag = tag.name
							a.refreshWorkbench()
						})).Children(func() {
							ui.Text("#"+tag.name).Style(s.SingleLine(true), s.MinWidth(0), s.FontSize(tag.size), s.FontWeight(500))
							ui.Text(tag.count).Style(s.SingleLine(true), s.FontSize(10), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
						})
					}
				})
			}).Label("知识标签列表").Style(s.Grow(1), s.MinHeight(0), s.Padding(16), s.Gap(8))
		})
	})
}
