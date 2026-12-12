package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func confirmDirtySwitch(t *testing.T, a *preview, tab string) {
	t.Helper()
	a.openSettings(tab)
	if a.Live.Confirm == nil {
		t.Fatalf("switching away from a dirty %s form should ask for confirmation", a.Settings.Tab)
	}
	a.Live.Confirm.Action()
	a.Live.Confirm = nil
}

func TestSettingsMCPFormDiscardedOnConfirmedSwitch(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Settings.Open = true
	a.Settings.Tab = "mcp"
	a.Settings.MCPName = "half-typed"
	a.Settings.Command = "npx"
	if !a.settingsFormDirty() {
		t.Fatal("half-filled MCP form should read as dirty")
	}
	confirmDirtySwitch(t, a, "general")
	if a.Settings.Tab != "general" || a.Settings.MCPName != "" || a.Settings.Command != "" {
		t.Fatal("confirmed switch should discard the form and proceed")
	}
}

func TestSettingsHostFormDiscardedOnConfirmedSwitch(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Settings.Open = true
	a.Settings.Tab = "connections"
	a.Settings.HostName = "half-host"
	a.Settings.HostURL = "http://192.0.2.10:9999"
	confirmDirtySwitch(t, a, "general")
	if a.Settings.Tab != "general" || a.Settings.HostName != "" || a.Settings.HostURL != "" {
		t.Fatal("confirmed switch should discard the host form and proceed")
	}
}

func TestSettingsCleanFormSwitchesWithoutConfirmation(t *testing.T) {
	a := newConnectedPreview(t.TempDir())
	defer a.closeLive()
	a.Settings.Open = true
	a.Settings.Tab = "mcp"
	a.openSettings("general")
	if a.Live.Confirm != nil {
		t.Fatal("clean forms should switch without confirmation")
	}
	if a.Settings.Tab != "general" {
		t.Fatal("clean switch should proceed")
	}
}

func TestSettingsFeishuDirtyMatchesSaveSemantics(t *testing.T) {
	for _, tc := range []struct {
		name, savedID, inputID string
		managed, want          bool
	}{
		{"blank retains local ID", "saved-app", "", false, false},
		{"unchanged local ID", "saved-app", "saved-app", false, false},
		{"changed local ID", "saved-app", "new-app", false, true},
		{"new managed app", "", "new-app", true, true},
		{"existing managed ID is read-only", "saved-app", "new-app", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newConnectedPreview(t.TempDir())
			defer a.closeLive()
			a.Settings.Tab = "feishu"
			a.Live.Data["feishu"] = map[string]any{"app_id": tc.savedID, "managed": tc.managed}
			a.Settings.AppID = tc.inputID
			if got := a.settingsFormDirty(); got != tc.want {
				t.Fatalf("dirty = %v, want %v", got, tc.want)
			}
			a.Settings.AppSecret = "unsaved-secret"
			if !a.settingsFormDirty() {
				t.Fatal("a new secret must always mark the form dirty")
			}
		})
	}
}

func TestSettingsFailedSaveDoesNotClaimSuccess(t *testing.T) {
	a := newPreview()
	// A directory cannot be replaced by the preferences file.
	a.Settings.Path = t.TempDir()
	a.openSettings("appearance")
	tt := ui.NewTester(a.View, 1240, 820)
	click(t, tt, "浅色")
	if a.Settings.Error == "" || !tt.HasText(friendlyFailure(a.Settings.Error)) {
		t.Fatal("failed save must show an error")
	}
	click(t, tt, "技术详情")
	if !tt.HasText(a.Settings.Error) {
		t.Fatal("save error details missing")
	}
	if tt.HasText("已保存") {
		t.Fatal("failed save must not show the success toast")
	}
}

func TestSettingsCloseProtectsConnectionEdits(t *testing.T) {
	for _, tab := range []string{"models", "feishu", "mcp"} {
		t.Run(tab, func(t *testing.T) {
			a := alignmentPreview(t)
			a.Settings.Open, a.Settings.Tab = true, tab
			switch tab {
			case "models":
				a.Settings.APIKey = "unsaved"
			case "feishu":
				a.Settings.AppSecret = "unsaved"
			case "mcp":
				a.Settings.MCPEditorOpen = true
				a.Settings.MCPName = "unsaved"
			}
			a.closeSettings()
			if !a.Settings.Open || a.Live.Confirm == nil || !a.settingsFormDirty() {
				t.Fatal("unsaved changes lost")
			}
			confirm := a.Live.Confirm.Action
			a.Live.Confirm = nil
			confirm()
			if a.Settings.Open || a.Live.Confirm != nil || a.settingsFormDirty() {
				t.Fatal("did not discard after confirmation")
			}
		})
	}
}
