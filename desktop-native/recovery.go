package main

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type nativeRecovery struct{ Kind, Message, Settings, Action string }

var authenticationError = regexp.MustCompile(`(?i)认证|unauthori[sz]ed|invalid.*(?:key|token)|\b40[13]\b|authentication`)
var limitError = regexp.MustCompile(`(?i)\b429\b|rate.?limit|限流|quota|配额`)
var quotaError = regexp.MustCompile(`(?i)insufficient_quota|billing_hard_limit_reached|billing_not_active|credit_balance_too_low`)
var connectionError = regexp.MustCompile(`(?i)network|fetch failed|ECONN|timeout|timed? ?out|stream idle|断线|连接|超时|socket`)

func classifyRecovery(text string) nativeRecovery {
	if quotaError.MatchString(text) {
		return nativeRecovery{"quota", "模型额度或余额不足。补充额度或切换模型后，可继续已保存的进度。", "models", "检查模型服务"}
	}
	if authenticationError.MatchString(text) {
		tab := "models"
		if regexp.MustCompile(`(?i)服务认证|连接令牌|bearer`).MatchString(text) {
			tab = "connections"
		}
		return nativeRecovery{"authentication", "凭据未被服务接受。检查连接令牌或模型密钥后重新发送。", tab, "检查凭据"}
	}
	if limitError.MatchString(text) {
		return nativeRecovery{"rate_limit", "模型服务仍在限流，本轮请求已停止。稍后可从已保存的进度继续。", "models", "检查模型服务"}
	}
	if connectionError.MatchString(text) {
		return nativeRecovery{"network", "连接中断或请求超时。重新连接后先核对执行记录，再决定是否重发。", "connections", "检查连接"}
	}
	return nativeRecovery{"other", "任务未正常完成。请展开工具结果和错误详情，核对已执行的操作。", "", "查看详情"}
}
func (a *preview) recoveryView(s *session) {
	ui.Show(live(func() bool { return !(s.Run.active() && s.ModelRetry != nil) }), func() {
		ui.Show(live(func() bool {
			return !(s.Run == nil || s.Run.active() || s.Run.State != "failed" && s.Run.State != "interrupted")
		}), func() {
			recovery := derived(func() nativeRecovery { return classifyRecovery(s.Run.Error) })
			ui.Column().Key("recovery/"+s.runID()).Style(style.Gap(10), style.Padding(12), style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Role(ui.RoleStatus).Children(func() {
				ui.Text(live(func() string { return recovery.Get().Message })).Style(style.FontSize(12), style.LineHeight(1.6))
				ui.Show(live(func() bool { return s.Run.Error != "" }), func() {

					nativeDisclosure("error", "错误详情", func() { nativePre(s.Run.Error) })

				})
				ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
					if recovery.Peek().Settings != "" {
						a.action(live(func() string { return recovery.Get().Action })).OnClick(tap(func() { a.openSettings(recovery.Get().Settings) }))
					}
					if recovery.Peek().Kind == "network" {
						a.action("重新连接").Disabled(live(func() bool { return a.Live.Connecting })).OnClick(tap(a.connectLive))
					}
					ui.Show(live(func() bool { return s.Run.CanContinue }), func() {

						a.action("从已保存的工具结果继续").Disabled(live(func() bool {
							return s.Sending || a.Live.configBusy() || !a.Live.Connected || a.Live.Loading["continue/"+s.RemoteID]
						})).OnClick(tap(func() {
							a.operation("continue/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/run/continue", map[string]any{"run_id": s.runID(), "request_id": requestID()}, func(any) { a.loadSession(s) })
						}))

					}, func() {
						ui.Show(live(func() bool { return strings.TrimSpace(s.Run.Prompt) != "" }), func() {

							a.action("检查后重新发送").Disabled(live(func() bool { return s.Sending || a.Live.configBusy() || !a.Live.Connected })).OnClick(tap(func() {
								run := *s.Run
								a.Live.Confirm = &nativeConfirmation{"重新发送这条任务？", "可能重复已经完成的操作。请先检查工具记录，确认可以再次执行。", func() {
									a.sendLivePrompt(s, run.Prompt, run.Prompt, run.Attachments, run.Inputs)
								}}
							}))

						})
					})
				})
			})
		}, func() {

			return

		})
	}, func() {

		a.modelRetryView(s)
		return

	})
}
