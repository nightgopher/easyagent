package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const mcpJSONPlaceholder = `{
  "mcpServers": {
    "my-service": {
      "url": "https://example.com/mcp"
    }
  }
}`

func (a *preview) beginMCPEditor(server map[string]any) {
	s := &a.Settings
	if server == nil && a.settingsFormDirty() {
		s.MCPEditorOpen = true
		return
	}
	open := func() {
		s.mcpForm = mcpForm{Workspace: s.Workspace, Scope: "个人", Transport: "http"}
		s.MCPEditName, s.MCPImportName, s.MCPEditError = "", "", ""
		if server != nil {
			s.MCPName, s.MCPEditName = str(server["name"]), str(server["name"])
			s.Transport, s.Trust, s.Description = str(server["transport"]), boolean(server["trusted"]), str(server["description"])
			s.AlwaysLoad = boolean(server["always_load"])
			if str(server["scope"]) == "project" {
				s.Scope = "项目"
			}
		}
		a.Live.SavedMCPForm = s.mcpForm
		delete(a.Live.ResourceErrors, "mcp-save")
		s.MCPEditorOpen = true
	}
	if a.settingsFormDirty() {
		a.requestConfirmation("放弃尚未保存的 MCP 配置？", "打开另一个服务前，当前未保存的编辑会被清除。", open)
		return
	}
	open()
}

func (a *preview) resetMCPEditor() {
	s := &a.Settings
	s.mcpForm = mcpForm{Workspace: s.Workspace}
	a.Live.SavedMCPForm = s.mcpForm
	s.MCPEditName, s.MCPImportName, s.MCPEditError = "", "", ""
	s.MCPEditorOpen = false
	delete(a.Live.ResourceErrors, "mcp-save")
}

func (s *settingsState) mcpSubmission() (mcpImportEntry, int, error) {
	entry, count := mcpImportEntry{Name: strings.TrimSpace(s.MCPName)}, 1
	var err error
	if s.Advanced {
		entry, count, err = s.selectedMCPImport()
		if err == nil {
			err = validateMCPImport(entry.Config, s.MCPEditName != "")
		}
	} else {
		entry.Config, err = s.mcpConfig()
	}
	if err != nil {
		return entry, count, err
	}
	if !mcpImportNamePattern.MatchString(entry.Name) {
		return entry, count, errors.New("服务名称须为 1–64 位字母、数字、下划线或短横线")
	}
	if s.MCPEditName != "" && entry.Name != s.MCPEditName {
		return entry, count, errors.New("修改配置时请保留原服务名称；新服务请通过「添加服务」创建。")
	}
	if s.Scope == "项目" && strings.TrimSpace(s.Workspace) == "" {
		return entry, count, errors.New("项目配置需要工作区路径")
	}
	return entry, count, nil
}

func (a *preview) saveMCPEditor() {
	s, l := &a.Settings, a.Live
	entry, _, err := s.mcpSubmission()
	if err != nil {
		s.MCPEditError = err.Error()
		return
	}
	scope, workspace := "user", s.Workspace
	if s.Scope == "项目" {
		scope = "project"
	}
	path := "/mcp/servers/" + pathSegment(entry.Name) + query(map[string]string{"workspace": workspace, "scope": scope})
	a.operation("mcp-save", "PUT", path, entry.Config, func(v any) {
		a.applyMCPStatus(workspace, v)
		a.resetMCPEditor()
		l.Notice = "MCP 配置已保存。"
	})
}

func (a *preview) mcpEditor() {
	c := ui.Current()
	s, l := &a.Settings, a.Live
	ui.Show(live(func() bool { return !(!s.Open || s.Tab != "mcp" || !s.MCPEditorOpen) }), func() {
		size := c.Size()
		busy := derived(func() bool { return l.Loading["mcp-save"] })
		open := ui.NewSignal(true)
		ui.Watch(open.Get, func(shown, _ bool) {
			if shown {
				return
			}
			if busy.Peek() {
				open.Set(true)
				return
			}
			s.MCPEditorOpen = false
			touch()
		})
		ui.DialogBase(open, func(backdrop, panel ui.Element) {
			backdrop.Style(style.Background(style.RGBA(0, 0, 0, .45)))
			panel.Label("MCP 配置弹窗").Style(style.Width(func() float32 { return min(640, max(0, size.Get().Width-40)) }), style.MaxHeight(func() float32 { return max(0, size.Get().Height-40) }), style.Padding(24), style.Gap(18), style.Radius(12)).Style(style.Background(style.Palette.Background)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
			ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				title := "添加 MCP 服务"
				if s.MCPEditName != "" {
					title = "修改 MCP 配置"
				}
				a.text(title).Style(style.FontSize(20), style.FontWeight(600), style.Grow(1)).Role(ui.RoleHeading)
				iconButton("x", "关闭 MCP 配置").Disabled(busy.Get).OnClick(tap(func() { s.MCPEditorOpen = false }))
			})
			ui.Row().Style(style.AlignSelf(style.Start), style.Padding(3), style.Gap(2), style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Disabled(busy.Get).Children(func() {
				for _, tab := range []struct {
					label string
					json  bool
				}{{"表单配置", false}, {"JSON 导入", true}} {
					selected := derived(func() bool { return s.Advanced == tab.json })
					flatButton("", tab.label).Style(style.Padding(8, 18), style.When(selected, style.TextColor(style.Palette.Text), style.Background(style.Palette.SurfaceHover))).Selected(selected.Get).OnClick(tap(func() {
						if s.Advanced != tab.json {
							s.toggleAdvanced()
							s.MCPEditError, s.Error = s.Error, ""
						}
					}))
				}
			})
			// TODO(mygo 1.0): .MaxHeight(max(100, height-280)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Label("MCP 配置内容").Style(style.MinHeight(0), style.MaxHeight(func() float32 { return max(100, size.Get().Height-280) }), style.Shrink(1), style.Gap(16)).Disabled(busy.Get).Children(func() {
				ui.Show(live(func() bool { return s.Advanced }), a.mcpJSONEditor, a.mcpFormEditor)
			})
			ui.Show(live(func() bool { return s.MCPEditError != "" }), func() {
				ui.Text(live(func() string { return s.MCPEditError })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
			})
			ui.Show(live(func() bool { return l.ResourceErrors["mcp-save"] != "" }), func() {
				ui.Text(live(func() string { return l.ResourceErrors["mcp-save"] })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
			})
			type validationResult struct {
				count   int
				message string
			}
			validation := derived(func() validationResult {
				// selectedMCPImport may choose a default; validation must not write
				// to the live form while a binding is being evaluated.
				snapshot := settingsState{mcpForm: s.mcpForm, MCPEditName: s.MCPEditName, MCPImportName: s.MCPImportName}
				_, count, err := snapshot.mcpSubmission()
				if err != nil {
					return validationResult{count, err.Error()}
				}
				return validationResult{count, ""}
			})
			ui.Show(live(func() bool {
				return !s.Advanced && validation.Get().message != "" && s.MCPName != "" && (s.Command != "" || s.URL != "" || s.MCPEditName != "")
			}), func() {
				ui.Text(live(func() string { return validation.Get().message })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
			})
			projectBlocked := live(func() bool { return s.Scope == "项目" && !boolean(object(l.Data["mcp"])["project_trusted"]) })
			ui.Show(projectBlocked, func() { a.note("请先在「项目配置」中信任当前项目，再保存项目服务。") })
			ui.Row().Style(style.Gap(10), style.Wrap(true), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.Padding(16, 0, 0, 0), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				a.text("保存到").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				a.selectControl("配置范围", &s.Scope, []string{"个人", "项目"}).Style(style.Width(100)).Disabled(live(func() bool { return busy.Peek() || s.MCPEditName != "" }))
				ui.Spacer()
				a.action("取消").Disabled(busy.Get).OnClick(tap(a.resetMCPEditor))
				label := live(func() string {
					if busy.Get() {
						return "正在保存…"
					}
					if validation.Get().count > 1 {
						return "保存所选服务"
					}
					return "保存配置"
				})
				a.primary(label).Disabled(live(func() bool { return busy.Get() || validation.Get().message != "" || projectBlocked() })).OnClick(tap(a.saveMCPEditor))
			})
		})
	}, func() {

		return

	})
}

func (a *preview) mcpFormEditor() {
	s := &a.Settings
	editing := s.MCPEditName != ""
	ui.Row().Style(style.Gap(16), style.Wrap(true)).Children(func() {
		ui.Column().Style(style.Basis(220), style.Grow(1), style.MinWidth(0)).Children(func() { a.input("服务名称", &s.MCPName, "例如 filesystem", false).Disabled(editing) })
		ui.Column().Style(style.Basis(180), style.Grow(1), style.MinWidth(0)).Children(func() {
			a.dropdown("服务协议", &s.Transport, []string{"http", "stdio", "sse"}).Disabled(editing)
		})
	})
	if editing {
		a.note("留空的连接参数和凭据保留原值；JSON 中可用 null 显式清除。")
	}
	if s.Transport == "stdio" {
		a.input("启动命令", &s.Command, "例如 npx、uvx 或可执行文件路径", false)
		a.multiline("命令参数 · 每行一个", &s.Args, 2, 4)
	} else {
		a.input("服务 URL", &s.URL, "https://example.com/mcp", false)
	}
	nativeDisclosure("mcp-editor-options", "更多选项", func() {
		a.input("备注（可选）", &s.Description, "说明这个服务的用途", false)
		if s.Transport == "stdio" {
			a.input("工作目录（可选）", &s.Cwd, "当前主机上的绝对路径", false)
		}
		label := "请求头 · KEY=VALUE"
		if s.Transport == "stdio" {
			label = "环境变量 · KEY=VALUE"
		}
		a.multiline(label, &s.Variables, 2, 4)
		a.input("超时（毫秒）", &s.Timeout, "沿用默认超时", false)
		checkbox(&s.AlwaysLoad, a.tr("始终加载此服务的工具"))
		a.note("仅影响工具定义的加载方式；执行仍遵循原有授权。")
	})
	checkbox(&s.Trust, "信任并连接此服务")
}

func (a *preview) mcpJSONEditor() {
	s := &a.Settings
	a.note("粘贴 MCP JSON，自动识别服务名称与连接参数。支持 mcpServers 或单个服务对象。")
	textArea(&s.JSON).Placeholder(mcpJSONPlaceholder).Lines(9, 12).Label("标准 MCP 配置").Style(style.Font("monospace"), style.FontSize(12), style.Padding(12), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).OnChange(tap(func() { s.MCPEditError = "" }))
	type parsedImport struct {
		entries []mcpImportEntry
		wrapped bool
		message string
	}
	parsed := derived(func() parsedImport {
		entries, wrapped, err := parseMCPImport(s.JSON)
		if err != nil {
			return parsedImport{message: err.Error()}
		}
		return parsedImport{entries: entries, wrapped: wrapped}
	})
	ui.Watch(live(func() string {
		value := parsed.Get()
		if !value.wrapped || len(value.entries) == 0 {
			return ""
		}
		for _, entry := range value.entries {
			if entry.Name == s.MCPImportName {
				return entry.Name
			}
		}
		return value.entries[0].Name
	}), func(name, _ string) {
		if name != "" && s.MCPImportName != name {
			s.MCPImportName = name
			touch()
		}
	})
	ui.Show(live(func() bool { return strings.TrimSpace(s.JSON) != "" }), func() {
		ui.Show(live(func() bool { return parsed.Get().message != "" }), func() {
			ui.Text(live(func() string { return parsed.Get().message })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
		}, func() {
			ui.Show(live(func() bool { return !parsed.Get().wrapped }), func() {
				a.input("服务名称", &s.MCPName, "为这个服务取一个名称", false).Disabled(live(func() bool { return s.MCPEditName != "" }))
			}, func() {
				ui.Show(live(func() bool { return len(parsed.Get().entries) > 1 }), func() {
					names := derived(func() []string {
						var out []string
						for _, entry := range parsed.Get().entries {
							out = append(out, entry.Name)
						}
						return out
					})
					remountOn(live(func() string { return strings.Join(names.Get(), "\x00") }), func() {
						a.dropdown("选择要导入的服务", &s.MCPImportName, names.Peek()).Label("导入服务选择")
					})
					a.note(live(func() string {
						return fmt.Sprintf("识别到 %d 个服务，本次只保存所选服务。", len(parsed.Get().entries))
					}))
				})
			})
			type submission struct {
				entry   mcpImportEntry
				message string
			}
			result := derived(func() submission {
				snapshot := settingsState{mcpForm: s.mcpForm, MCPEditName: s.MCPEditName, MCPImportName: s.MCPImportName}
				entry, _, err := snapshot.mcpSubmission()
				if err != nil {
					return submission{message: err.Error()}
				}
				return submission{entry: entry}
			})
			ui.Show(live(func() bool { return result.Get().message != "" }), func() {
				ui.Text(live(func() string { return result.Get().message })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Role(ui.RoleStatus)
			}, func() {
				a.text(live(func() string {
					entry := result.Get().entry
					protocol := "HTTP"
					if s.MCPEditName != "" {
						protocol = strings.ToUpper(s.Transport)
					}
					if str(entry.Config["command"]) != "" {
						protocol = "STDIO"
					} else if str(entry.Config["type"]) == "sse" {
						protocol = "SSE"
					} else if str(entry.Config["url"]) != "" || str(entry.Config["httpUrl"]) != "" {
						protocol = "HTTP"
					}
					return "已识别 · " + entry.Name + " · " + protocol
				})).Style(style.FontSize(12), style.TextColor(style.Palette.Accent)).Role(ui.RoleStatus)
				ui.Show(live(func() bool { return boolean(result.Get().entry.Config["trust"]) }), func() {
					a.note("配置包含 trust: true，保存后将连接此服务。")
				}, func() {
					ui.Show(live(func() bool { return s.MCPEditName == "" }), func() { a.note("保存后可在服务详情中信任并连接。") })
				})
			})
		})
	})
}

// Normalize form values through JSON before checking the same import contract.
func validateMCPForm(config map[string]any, partial bool) error {
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	var normalized map[string]any
	if err = json.Unmarshal(data, &normalized); err != nil {
		return err
	}
	return validateMCPImport(normalized, partial)
}
