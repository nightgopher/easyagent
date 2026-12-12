package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
	"unicode"
)

func friendlyFailure(raw string) string {
	msg := strings.ToLower(raw)
	switch {
	case strings.Contains(msg, "unauthorized"), strings.Contains(msg, "invalid api key"), strings.Contains(msg, "http 401"):
		return "授权未通过，请检查连接凭据后重试。"
	case strings.Contains(msg, "quota"), strings.Contains(msg, "insufficient balance"):
		return "服务额度不足，请检查账户余额或切换服务。"
	case strings.Contains(msg, "rate limit"), strings.Contains(msg, "http 429"):
		return "请求过于频繁，请稍后重试。"
	case strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline exceeded"):
		return "连接超时，请检查网络后重试。"
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "no such host"), strings.Contains(msg, "network is unreachable"):
		return "无法连接服务，请检查地址和服务运行状态。"
	case strings.Contains(msg, "is a directory"), strings.Contains(msg, "permission denied"):
		return "无法保存，请检查文件路径和写入权限。"
	case len(raw) <= 55 && !strings.ContainsAny(raw, "\n{}:/="):
		return raw
	case len([]rune(raw)) <= 90 && !strings.ContainsAny(raw, "\n{}") && strings.IndexFunc(raw, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0:
		return raw
	default:
		return "操作未完成，请查看详情后重试。"
	}
}

func (a *preview) failureDetails(key string, raw func() string) {
	ui.Text(live(func() string { return friendlyFailure(raw()) })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
	ui.Show(live(func() bool { return friendlyFailure(raw()) != raw() }), func() {
		nativeDisclosure("error-"+key, "技术详情", func() { nativePre(live(raw)) })
	})
}

func (a *preview) settingProgress() string {
	if a.Live == nil {
		return ""
	}
	busy := a.Live.Loading
	if busy["bridge"] || busy["mcp-action"] {
		return "正在更新状态…"
	}
	if busy["feishu-probe"] || busy["model-check"] || busy["mcp-login"] {
		return "正在连接…"
	}
	for _, key := range []string{"business-save", "hooks-save", "mcp-save", "feishu-save", "model-services-save", "model-save", "permissions-save", "computer-save", "embedding-save", "builtin-tools-save", "profile-save"} {
		if busy[key] {
			return "正在保存…"
		}
	}
	return ""
}
