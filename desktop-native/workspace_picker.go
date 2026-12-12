package main

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Folder selection follows the selected host: the system picker belongs to
// this Mac, while a remote path is passed unchanged to its own server.
func (a *preview) openWorkspacePicker() {
	l := a.Live
	if !l.Connected || l.configBusy() || l.Loading["folder-picker"] || l.Loading["create-session"] {
		return
	}
	a.NewMenu = false
	if !a.Settings.host().Local {
		l.WorkspacePath, l.WorkspaceHost = "", l.Config.ActiveHost
		l.NewWorkspace = true
		return
	}
	choose := l.PickDirectory
	if choose == nil {
		choose = mygo.Dialog.Open
	}
	options := mygo.OpenDialogOptions{Parent: a.Window, Directory: true, ButtonLabel: "打开", Title: "选择项目文件夹"}
	a.run("folder-picker", func(context.Context, *backendClient) (any, error) { return choose(options) }, func(v any) {
		paths, _ := v.([]string)
			if len(paths) == 0 || paths[0] == "" {
				focus(l.FolderButton)
				return
			}
		a.createLiveSessionIn("", paths[0], "")
	})
}

// Knowledge sources follow the same host rule: this Mac can open the system
// picker, while a remote host keeps its manual path input.
func (a *preview) pickKnowledgeSourceDir() {
	if !a.Settings.host().Local {
		return
	}
	choose := a.Live.PickDirectory
	if choose == nil {
		choose = mygo.Dialog.Open
	}
	options := mygo.OpenDialogOptions{Parent: a.Window, Directory: true, ButtonLabel: "选择", Title: "选择知识来源目录"}
	a.run("source-folder-picker", func(context.Context, *backendClient) (any, error) { return choose(options) }, func(v any) {
		paths, _ := v.([]string)
		if len(paths) == 0 || paths[0] == "" {
			return
		}
		a.Settings.Business.Source.Path = paths[0]
	})
}

func absoluteWorkspace(path string) bool {
	path = strings.TrimSpace(path)
	return strings.HasPrefix(path, "/") || len(path) >= 3 && ((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) && path[1] == ':' && (path[2] == '/' || path[2] == '\\')
}

func (a *preview) selectRemoteWorkspace() {
	l := a.Live
	path := strings.TrimSpace(l.WorkspacePath)
	if !l.NewWorkspace || l.WorkspaceHost != l.Config.ActiveHost || !absoluteWorkspace(path) || l.configBusy() || l.Loading["create-session"] {
		return
	}
	l.NewWorkspace = false
	a.createLiveSessionIn("", path, "")
}

func (a *preview) workspacePathDialog() {
	c := ui.Current()
	l := a.Live
	ui.Watch(live(func() bool { return l.NewWorkspace && l.WorkspaceHost != l.Config.ActiveHost }), func(mismatch, _ bool) {
		if mismatch {
			l.NewWorkspace = false
			touch()
		}
	})
	size := c.Size()
	ui.DialogBase(mirror(&l.NewWorkspace), func(back, panel ui.Element) {
		back.Style(s.Background(s.RGBA(0, 0, 0, .55)))
		panel.Label("选择远程项目").Style(s.Width(func() float32 { return min(480, max(0, size.Get().Width-40)) }), s.MaxHeight(func() float32 { return max(0, size.Get().Height-40) }), s.Padding(28), s.Radius(12)).Style(s.Background(s.Palette.Surface)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Gap(0))
		ui.Text("选择远程项目").Role(ui.RoleHeading).Style(s.FontSize(20), s.FontWeight(500), s.Margin(0, 0, 12, 0))
		ui.Text(live(func() string {
			return "填写 " + a.Settings.host().Name + " 上的工作区绝对路径。文件和工具会在该主机上运行。"
		})).Style(s.FontSize(13), s.LineHeight(1.8), s.TextColor(s.Palette.TextMuted))
		ui.Column().Style(s.Margin(24, 0), s.Gap(10)).Children(func() {
			ui.Text("工作区路径").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			textInput(&l.WorkspacePath).Placeholder("/home/q/projects/my-project").OnSubmit(tap(a.selectRemoteWorkspace)).Label("工作区路径").AutoFocus().Style(s.Padding(12), s.Radius(8), s.FontSize(13), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		})
		valid := live(func() bool { return absoluteWorkspace(l.WorkspacePath) })
		ui.Show(live(func() bool { return strings.TrimSpace(l.WorkspacePath) != "" && !valid() }), func() {
			ui.Text("请填写绝对路径").Role(ui.RoleStatus).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Margin(0, 0, 12, 0))
		})
		ui.Row().Style(s.Justify(s.End), s.Gap(12)).Children(func() {
			a.action("取消").Style(s.Padding(8, 14)).OnClick(tap(func() { l.NewWorkspace = false; focus(l.FolderButton) }))
			a.primary("选择项目").Style(s.Padding(8, 14)).Disabled(live(func() bool { return !valid() || l.configBusy() || l.Loading["create-session"] })).OnClick(tap(a.selectRemoteWorkspace))
		})
	})
	ui.Watch(live(func() bool { return l.NewWorkspace }), func(open, previous bool) {
		if previous && !open && l.FolderButton.Valid() {
			focus(l.FolderButton)
		}
	})
}
