package main

import (
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func toolDiscoveryChoice(data any) (string, bool) {
	switch str(object(data)["mode"]) {
	case "off":
		return "完整加载", true
	case "local":
		return "按需加载", true
	default:
		return "尚未读取", false
	}
}

func (a *preview) toolDiscoverySettings() {
	l := a.Live
	busy := derived(func() bool { return l.Loading["tool-discovery"] || l.Loading["tool-discovery-save"] })
	remountOn(live(func() string { return str(object(l.Data["tool-discovery"])["mode"]) }), func() {
		choice, available := toolDiscoveryChoice(l.Data["tool-discovery"])
		confirmed := choice
		a.preferenceRow("工具加载", "保留基础工具，其他工具在需要时搜索并加载。", func() {
			a.selectControl("工具加载模式", &choice, []string{"完整加载", "按需加载"}).Style(s.Width(160)).Disabled(live(func() bool { return busy.Get() || !available })).OnChange(tap(func() {
				mode := "off"
				if choice == "按需加载" {
					mode = "local"
				}
				a.saveToolDiscovery(mode)
				choice = confirmed
			}))
		})
	})
	ui.Show(live(func() bool {
		_, available := toolDiscoveryChoice(l.Data["tool-discovery"])
		return !available && !busy.Get()
	}), func() {

		a.note("无法读取工具加载设置；旧版运行主机需要更新后使用。")
		a.action("重试读取工具加载设置").Style(s.AlignSelf(s.Start)).OnClick(tap(func() { a.resource("tool-discovery", "/settings/tool-discovery") }))

	}, func() {

		a.note("应用于当前运行主机 · 下一次任务生效")

	})
	a.renderResourceFeedback("tool-discovery-save")
}

func (a *preview) saveToolDiscovery(mode string) {
	a.operation("tool-discovery-save", "POST", "/settings/tool-discovery", map[string]any{"mode": mode}, func(data any) {
		if _, valid := toolDiscoveryChoice(data); !valid {
			a.Live.ResourceErrors["tool-discovery-save"] = "运行主机未返回有效的工具加载设置，请更新后重试。"
			return
		}
		a.Live.Versions["tool-discovery"]++
		a.Live.Data["tool-discovery"] = data
		a.Settings.message("工具加载已保存，下一次任务生效。")
	})
}

func (a *preview) toolDiscoveryUsageText(usage map[string]any) string {
	if str(usage["mode"]) != "local" {
		return ""
	}
	return fmt.Sprintf(a.tr("常驻 %s · 已按需加载 %s · 可搜索 %s"), formatCount(usage["resident"]), formatCount(usage["loaded"]), formatCount(usage["searchable"]))
}
