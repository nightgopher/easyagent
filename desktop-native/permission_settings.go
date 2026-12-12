package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *preview) livePermissionSettings() {
	l := a.Live
	m := derived(func() map[string]any { return object(l.Data["permissions"]) })
	a.settingsCard("permissions-default-card", func() {
		a.settingsTitle("默认工具权限")
		a.note("保存到当前运行主机，新会话生效。已有会话保留各自的权限选择。")
		for _, row := range []struct{ key, label, description string }{
			{"default_mode", "桌面 / 网页 / 移动端", "新会话使用此权限，也可在会话中单独切换。"},
			{"feishu_mode", "飞书", "默认完全权限；选择每次询问后，在机器人私聊卡片中批准或拒绝。"},
		} {
			if a.Settings.Tab == "feishu" && row.key != "feishu_mode" {
				continue
			}
			remountOn(live(func() string { return str(m.Get()[row.key]) }), func() {
				mode := str(m.Peek()[row.key])
				available := mode == "ask" || mode == "full"
				choice := "尚未读取"
				if mode == "ask" {
					choice = "每次询问"
				} else if mode == "full" {
					choice = "完全权限"
				}
				a.preferenceRow(row.label, row.description, func() {
					a.selectControl("默认权限："+row.label, &choice, []string{"每次询问", "完全权限"}).Style(s.Width(180)).Disabled(live(func() bool { return !available || l.Loading["permissions-save"] })).OnChange(tap(func() {
						next := "ask"
						if choice == "完全权限" {
							next = "full"
						}
						a.savePermissionDefault(row.key, next)
						// Keep showing the last confirmed value until the host replies.
						if mode == "full" {
							choice = "完全权限"
						} else {
							choice = "每次询问"
						}
					}))
				})
			})
		}
		a.note("完全权限自动批准普通工具操作；MCP 信任、工作区路径限制与必须回答的问题仍单独生效。")
		ui.Show(live(func() bool { return str(m.Get()["default_mode"]) == "" }), func() {
			a.note("无法读取默认权限，请连接支持此设置的运行主机。")
		})
		a.note(live(func() string { return l.ResourceErrors["permissions-save"] }))
		a.action("刷新默认权限").Style(s.AlignSelf(s.Start)).Disabled(live(func() bool { return l.Loading["permissions-save"] })).OnClick(tap(func() { a.resource("permissions", "/settings/permissions") }))
	})
}

func (a *preview) savePermissionDefault(key, mode string) {
	a.operation("permissions-save", "POST", "/settings/permissions", map[string]string{key: mode}, func(data any) {
		m := object(data)
		for _, key := range []string{"default_mode", "feishu_mode"} {
			if value := str(m[key]); value != "ask" && value != "full" {
				a.Live.ResourceErrors["permissions-save"] = "主机返回了无效的权限配置，请刷新后重试。"
				return
			}
		}
		a.Live.Data["permissions"] = data
		a.Live.Versions["permissions"]++
		a.Settings.message("已保存默认权限，新会话生效")
	})
}
