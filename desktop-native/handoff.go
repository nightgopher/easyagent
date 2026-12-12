package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type nativeHandoffState struct {
	Open              bool
	HostIndex         int
	Workspace         string
	Content           string
	SourceHost        string
	SourceWorkspace   string
	SourceLocal       bool
	Git               handoffGitSummary
	IncludeGitChanges bool
}

type pendingHandoff struct {
	HostID     string
	Workspace  string
	Draft      string
	GitPackage *handoffGitPackage
}

func (a *preview) activeHostIsLocal() bool {
	l := a.Live
	if l == nil {
		return false
	}
	for _, h := range l.Config.Hosts {
		if h.ID == l.Config.ActiveHost {
			return h.Local
		}
	}
	return a.Settings.host().Local || l.Config.ActiveHost == "local"
}

func (a *preview) openHandoffModal(content string) {
	l := a.Live
	if l == nil {
		return
	}
	a.MoreMenu = false
	body := strings.TrimSpace(content)
	if body == "" {
		s := a.current()
		for i := len(s.Messages) - 1; i >= 0; i-- {
			m := s.Messages[i]
			if !m.User && m.Kind == "" && m.Tool == "" && strings.TrimSpace(m.Text) != "" {
				body = strings.TrimSpace(m.Text)
				break
			}
		}
	}
	targetIdx := a.Settings.Host
	for i, h := range l.Config.Hosts {
		if h.ID != l.Config.ActiveHost {
			targetIdx = i
			break
		}
	}
	sourceHost := a.Settings.host().Name
	if sourceHost == "" {
		sourceHost = localHostName()
	}
	sourceWorkspace := a.current().Workspace
	sourceLocal := a.activeHostIsLocal()
	var gitSummary handoffGitSummary
	if sourceLocal && sourceWorkspace != "" {
		gitSummary = inspectLocalGitChanges(context.Background(), sourceWorkspace)
	}
	isCrossHost := targetIdx >= 0 && targetIdx < len(l.Config.Hosts) && l.Config.Hosts[targetIdx].ID != l.Config.ActiveHost
	l.Handoff = nativeHandoffState{
		Open:              true,
		HostIndex:         targetIdx,
		Content:           body,
		SourceHost:        sourceHost,
		SourceWorkspace:   sourceWorkspace,
		SourceLocal:       sourceLocal,
		Git:               gitSummary,
		IncludeGitChanges: sourceLocal && isCrossHost && gitSummary.hasChanges(),
	}
}

func formatHandoffDraft(sourceHost, sourceWorkspace, content string) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return ""
	}
	var header strings.Builder
	header.WriteString("> 跨设备/新会话交接：")
	if sourceHost != "" {
		header.WriteString("来源主机 `" + sourceHost + "`")
	}
	if sourceWorkspace != "" {
		if sourceHost != "" {
			header.WriteString(" · ")
		}
		header.WriteString("原工作区 `" + sourceWorkspace + "`")
	}
	header.WriteString("\n> 请先核实当前主机的工作区路径、git 分支与状态，再继续执行以下交接内容。\n\n")
	return header.String() + trimmed
}

func (a *preview) executeHandoff() {
	l := a.Live
	if l == nil {
		return
	}
	h := &l.Handoff
	draft := formatHandoffDraft(h.SourceHost, h.SourceWorkspace, h.Content)
	if draft == "" {
		return
	}
	targetWorkspace := strings.TrimSpace(h.Workspace)
	if h.HostIndex < 0 || h.HostIndex >= len(l.Config.Hosts) {
		h.HostIndex = a.Settings.Host
	}
	if h.HostIndex < 0 || h.HostIndex >= len(l.Config.Hosts) {
		return
	}
	var gitPkg *handoffGitPackage
	if h.IncludeGitChanges && h.SourceLocal && h.Git.hasChanges() {
		pkg, err := buildLocalGitPackage(context.Background(), h.SourceWorkspace)
		if err != nil {
			gitPkg = &handoffGitPackage{
				Summary:  h.Git,
				Warnings: []string{"打包本地 Git 变更失败：" + err.Error()},
			}
		} else {
			gitPkg = pkg
		}
	}
	targetHost := l.Config.Hosts[h.HostIndex]
	h.Open = false
	if targetHost.ID == l.Config.ActiveHost {
		if targetWorkspace == "" {
			targetWorkspace = l.workspace()
		}
		a.createLiveSessionIn(draft, targetWorkspace, "", func(s *session) {
			a.ReturnToComposer = true
			a.attachHandoffGitPackage(s, gitPkg)
		})
		l.Notice = "已在当前主机新建交接会话，请核对交接内容后发送"
		return
	}
	l.PendingHandoff = &pendingHandoff{
		HostID:     targetHost.ID,
		Workspace:  targetWorkspace,
		Draft:      draft,
		GitPackage: gitPkg,
	}
	a.selectLiveHost(h.HostIndex)
}

func (a *preview) consumePendingHandoff() {
	l := a.Live
	if l == nil || l.PendingHandoff == nil {
		return
	}
	if l.PendingHandoff.HostID != l.Config.ActiveHost {
		return
	}
	h := l.PendingHandoff
	l.PendingHandoff = nil
	ws := h.Workspace
	if ws == "" {
		ws = l.workspace()
	}
	pkg := h.GitPackage
	a.createLiveSessionIn(h.Draft, ws, "", func(s *session) {
		a.ReturnToComposer = true
		a.attachHandoffGitPackage(s, pkg)
	})
	if pkg != nil && len(pkg.Artifacts) > 0 {
		l.Notice = "已接力到目标主机，正在上传本地代码变更包…"
	} else {
		l.Notice = "已接力到目标主机，请核对交接内容后发送"
	}
}

func (a *preview) attachHandoffGitPackage(s *session, pkg *handoffGitPackage) {
	l := a.Live
	if l == nil || s == nil || pkg == nil {
		return
	}
	if len(pkg.Artifacts) == 0 {
		if section := formatHandoffArtifactsSection(pkg, nil); section != "" {
			s.Draft += section
		}
		return
	}
	if s.RemoteID == "" {
		return
	}
	type handoffUploadOutcome struct {
		uploaded []uploadedHandoffArtifact
		failures []string
	}
	sid := s.RemoteID
	a.run("attachments/"+sid, func(ctx context.Context, b *backendClient) (any, error) {
		outcome := handoffUploadOutcome{}
		for _, art := range pkg.Artifacts {
			att, err := b.uploadBytes(ctx, sid, art.Name, art.Data)
			if err != nil {
				outcome.failures = append(outcome.failures, fmt.Sprintf("%s 上传失败：%v", art.Name, err))
				continue
			}
			outcome.uploaded = append(outcome.uploaded, uploadedHandoffArtifact{
				Artifact:   art,
				Attachment: att,
				RemotePath: str(att["path"]),
			})
		}
		return outcome, nil
	}, func(v any) {
		outcome := v.(handoffUploadOutcome)
		target := s
		for _, candidate := range a.Sessions {
			if candidate.RemoteID == sid {
				target = candidate
				break
			}
		}
		for _, item := range outcome.uploaded {
			if item.Attachment != nil {
				target.Attachments = append(target.Attachments, item.Attachment)
			}
		}
		if len(outcome.failures) > 0 {
			pkg.Warnings = append(pkg.Warnings, outcome.failures...)
		}
		if section := formatHandoffArtifactsSection(pkg, outcome.uploaded); section != "" {
			target.Draft += section
		}
		switch {
		case len(outcome.uploaded) > 0 && len(outcome.failures) == 0:
			l.Notice = fmt.Sprintf("已接力到目标主机并上传 %d 个代码变更包，请核对交接内容后发送", len(outcome.uploaded))
		case len(outcome.uploaded) > 0:
			l.Notice = fmt.Sprintf("已上传 %d 个代码变更包，另有 %d 个失败（详情见交接单末尾）", len(outcome.uploaded), len(outcome.failures))
		default:
			l.Error = "交接会话已创建，但本地代码变更包上传失败，请改用 git push 或手动传输"
		}
	})
}

func (a *preview) handoffModal() {
	c := ui.Current()
	l := a.Live
	ui.Show(live(func() bool { return !(l == nil) }), func() {
		h := &l.Handoff
		ui.Dialog(mirror(&h.Open), func(panel ui.Element) {
			ui.Column().Style(style.MinWidth(460), style.MaxWidth(640), style.Gap(12)).Children(func() {
				a.heading("跨主机 / 新会话接力")
				a.note("将交接文档带到目标主机新建会话，原主机的凭据与后台进程不会被迁移。若两台设备网络隔离，可直接复制交接单离线粘贴。")
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(l.Config.Hosts) > 0 {
					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text("目标运行主机").Style(style.FontSize(12), style.FontWeight(500))
						ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
							for idx, host := range l.Config.Hosts {
								i := derived(func() int { return idx })
								label := derived(func() string {
									label := host.Name
									if label == "" {
										label = host.ID
									}
									if host.ID == l.Config.ActiveHost {
										label += "（当前主机）"
									}
									return label
								})
								a.action(label.Get).Style(style.When(live(func() bool { return h.HostIndex == i.Get() }), style.Background(style.Palette.Accent.Alpha(.15)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.4)), style.TextColor(style.Palette.Accent))).OnClick(tap(func() { h.HostIndex = i.Get() }))
							}
						})
					})
				}
				a.input("目标工作区目录（可选）", &h.Workspace, "留空使用目标主机默认工作区", false)
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if h.SourceLocal && h.Git.Available {
					// TODO(mygo 1.0): .Background(style.Palette.Background.Alpha(.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(style.Gap(4), style.Padding(10), style.Background(style.Palette.Background.Alpha(.45)), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).Children(func() {
						if h.Git.hasChanges() {
							checkbox(&h.IncludeGitChanges, "附带本地 Git 代码变更包（传到目标主机）")
							a.note(live(func() string { return h.Git.description() }))
							a.note("上传至目标会话附件目录（单包 ≤ 4 MiB），不自动覆盖目标仓库；由对方 Agent 核对后再合入。")
						} else {
							a.note(live(func() string { return h.Git.description() + "，仅需传递交接文档。" }))
						}
					})
				}
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text("交接内容（建议先用 /handoff 生成）").Style(style.FontSize(12), style.FontWeight(500))
					// TODO(mygo 1.0): .Background(style.Palette.Background.Alpha(.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					textArea(&h.Content).Placeholder("可先在当前会话执行 /handoff 生成交接单，或直接粘贴交接说明…").Lines(6, 12).Label("交接文档内容").Style(style.FontSize(12), style.Padding(10), style.Background(style.Palette.Background.Alpha(.55)), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6))
				})
				isSameHost := derived(func() bool {
					return h.HostIndex >= 0 && h.HostIndex < len(l.Config.Hosts) && l.Config.Hosts[h.HostIndex].ID == l.Config.ActiveHost
				})
				submitLabel := live(func() string {
					if isSameHost.Get() {
						return "在当前主机新建交接会话"
					}
					return "切换到目标主机并新建会话"
				})
				ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
					a.action("取消").OnClick(tap(func() { h.Open = false }))
					a.action("复制交接单").Disabled(live(func() bool { return strings.TrimSpace(h.Content) == "" })).OnClick(tap(func() {
						c.WriteClipboard(formatHandoffDraft(h.SourceHost, h.SourceWorkspace, h.Content))
						c.Toast(a.tr("已复制交接单"))
					}))
					ui.Spacer()
					a.primary(submitLabel).Disabled(live(func() bool { return strings.TrimSpace(h.Content) == "" || len(l.Config.Hosts) == 0 })).OnClick(tap(a.executeHandoff))
				})
			})
		})
	}, func() {

		return

	})
}
