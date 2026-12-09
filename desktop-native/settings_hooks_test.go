package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func loadedHookPreview(t *testing.T, hooks ...nativeHook) *preview {
	t.Helper()
	a := alignmentPreview(t)
	a.Settings.Open, a.Settings.Tab = true, "hooks"
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(backend.Close)
	a.Live.Client, _ = newBackendClient(backend.URL, "")
	a.Settings.HookEpoch, a.Settings.HookRevision = a.Live.epoch, "v1"
	a.setHookItems(hooks)
	a.Settings.HookSaved = a.Settings.HookDraft
	return a
}

func TestHookUnchangedFormCanSwitchSection(t *testing.T) {
	a := loadedHookPreview(t)
	tt := ui.NewTester(a.View, 900, 820)
	click(t, tt, "新建 Hook")
	click(t, tt, "常规")
	if a.Live.Confirm != nil || a.Settings.Tab != "general" || a.Settings.HookFormOpen {
		t.Fatal("switching away from an untouched new Hook must not prompt")
	}
	click(t, tt, "搜索设置")
	tt.Type("钩子")
	click(t, tt, "Hooks")
	if a.Settings.Tab != "hooks" || tt.HasText("没有匹配的设置分区。") {
		t.Fatal("Chinese search should return to the Hooks page")
	}
}

func TestHookEditBaselineIncludesEveryDisplayedValue(t *testing.T) {
	a := loadedHookPreview(t, nativeHook{Event: "after_tool", Tool: "write", Command: "/test/check", Args: []string{"one", "two"}})
	a.editHook(0)
	s := &a.Settings
	want := hookForm{HookEvent: "工具执行后", HookTool: "write", HookCommand: "/test/check", HookArgs: "one\ntwo", HookTimeout: "10"}
	if s.hookForm != want || a.settingsFormDirty() {
		t.Fatal("editing should start clean with decoded, displayed values")
	}
	for _, field := range []*string{&s.HookEvent, &s.HookTool, &s.HookCommand, &s.HookArgs, &s.HookTimeout} {
		old := *field
		*field += " " // Even invalid or not-yet-normalized input is an edit.
		if !a.settingsFormDirty() {
			t.Fatalf("missed edit to %q", old)
		}
		*field = old
		if a.settingsFormDirty() {
			t.Fatalf("reverting %q should restore the baseline", old)
		}
	}
	tt := ui.NewTester(a.View, 1080, 1100)
	click(t, tt, "启用此 Hook")
	if !a.settingsFormDirty() {
		t.Fatal("enabled change ignored")
	}
	click(t, tt, "启用此 Hook")
	click(t, tt, "返回工作区")
	if s.Open || s.HookFormOpen || a.Live.Confirm != nil {
		t.Fatal("reverted edit should return directly to workspace")
	}
}

func TestHookDirtyFormExitActions(t *testing.T) {
	for _, exit := range []string{"取消编辑", "常规", "返回工作区"} {
		t.Run(exit, func(t *testing.T) {
			a := loadedHookPreview(t)
			tt := ui.NewTester(a.View, 1080, 1100)
			click(t, tt, "新建 Hook")
			click(t, tt, "保存 Hook")
			if a.Settings.Error == "" || !a.Settings.HookFormOpen || a.settingsFormDirty() {
				t.Fatal("validation should retain the unchanged form without dirtying it")
			}
			field, ok := tt.AccessByRole(ui.RoleTextField, "可执行文件（绝对路径）")
			if !ok {
				t.Fatal("command input missing")
			}
			r := field.Bounds
			tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			tt.Type("/test/check")
			if a.Settings.HookCommand != "/test/check" {
				t.Fatal("command input did not update the form")
			}
			click(t, tt, exit)
			if a.Live.Confirm == nil || !a.Settings.Open || !a.Settings.HookFormOpen {
				t.Fatal("dirty form lost without confirmation")
			}
			click(t, tt, "取消")
			if a.Settings.HookCommand != "/test/check" || !a.settingsFormDirty() || !a.Settings.HookFormOpen {
				t.Fatal("canceling discard lost input")
			}
			click(t, tt, exit)
			click(t, tt, "确认")
			if a.Settings.HookFormOpen || a.settingsFormDirty() || a.Settings.Open != (exit != "返回工作区") || (a.Settings.Tab == "general") != (exit == "常规") {
				t.Fatal("confirmed discard did not complete the requested exit")
			}
		})
	}
}

func TestHookListActionLayoutAndStates(t *testing.T) {
	a := loadedHookPreview(t)
	tt := ui.NewTester(a.View, 760, 820)
	for _, width := range []int{760, 1240} {
		tt.Resize(float32(width), float32(820))
		create, ok := tt.AccessByRole(ui.RoleButton, "新建 Hook")
		reload, okReload := tt.AccessByRole(ui.RoleButton, "重新加载 Hooks")
		x, y := create.Bounds, reload.Bounds
		if !ok || !okReload || create.Disabled || reload.Disabled || !tt.HasText("还没有配置 Hook。") || x.W <= 0 || y.W <= 0 || x.W > 160 || y.W > 160 || x.Y+x.H/2 != y.Y+y.H/2 || y.X < x.X+x.W || y.X-x.X-x.W > 16 {
			t.Fatalf("%d: expected compact adjacent empty-list actions: %+v, %+v", width, create, reload)
		}
		img := tt.Image()
		if img.RGBAAt(int(x.X+5), int(x.Y+x.H/2)) == img.RGBAAt(int(y.X+5), int(y.Y+y.H/2)) {
			t.Fatal("create and reload have identical button fills")
		}
	}
	click(t, tt, "新建 Hook")
	if _, ok := tt.AccessByRole(ui.RoleButton, "新建 Hook"); ok || tt.HasText("重新加载 Hooks") || tt.HasText("还没有配置 Hook。") {
		t.Fatal("list actions or empty state compete with editor")
	}
	click(t, tt, "取消编辑")
	if a.Live.Confirm != nil || a.Settings.HookFormOpen {
		t.Fatal("untouched editor should cancel directly")
	}
	a.Live.Loading["hooks-save"] = true
	touch()
	tt.Frame()
	for _, label := range []string{"新建 Hook", "重新加载 Hooks"} {
		if btn, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !btn.Disabled {
			t.Fatalf("%s enabled during save", label)
		}
	}
	for _, label := range []string{"常规", "返回工作区"} {
		click(t, tt, label)
		if !a.Settings.Open || a.Settings.Tab != "hooks" || a.Live.Confirm != nil {
			t.Fatal("navigation must wait for the pending save")
		}
	}
	delete(a.Live.Loading, "hooks-save")
	a.Settings.HookEpoch++
	touch()
	tt.Frame()
	if tt.HasText("新建 Hook") || !tt.HasText("加载 hooks") {
		t.Fatal("stale host revision exposed list controls")
	}
	a.Live.Loading["hooks-load"] = true
	touch()
	tt.Frame()
	if tt.HasText("新建 Hook") || !tt.HasText("正在加载 hooks…") {
		t.Fatal("loading exposed list controls")
	}
	a.Live.Client = nil
	touch()
	tt.Frame()
	if tt.HasText("新建 Hook") || !tt.HasText("请先连接运行主机。") {
		t.Fatal("offline view exposed list controls")
	}
}

func TestHookViewReactsToStateChanges(t *testing.T) {
	a := loadedHookPreview(t)
	tt := ui.NewTester(a.View, 1080, 1100)
	if !tt.HasText("已配置 Hooks · 0") || !tt.HasText("还没有配置 Hook。") {
		t.Fatal("initial empty state missing")
	}
	a.setHookItems([]nativeHook{{Event: "before_tool", Tool: "write", Command: "/first", Enabled: true}})
	a.Live.ResourceErrors["hooks-save"] = "保存失败"
	touch()
	tt.Frame()
	if !tt.HasText("已配置 Hooks · 1") || tt.HasText("还没有配置 Hook。") || !tt.HasText("/first") || !tt.HasText("保存失败") || !tt.HasText("重试保存 Hooks") {
		t.Fatal("list, error, or retry did not react to draft change")
	}
	a.setHookItems([]nativeHook{{Event: "after_tool", Tool: "read", Command: "/second"}})
	touch()
	tt.Frame()
	if tt.HasText("/first") || !tt.HasText("/second") || !tt.HasText("工具执行后 · read") {
		t.Fatal("updated row did not replace the previous hook")
	}
	a.Live.Loading["hooks-save"] = true
	touch()
	tt.Frame()
	if !tt.HasText("正在保存 Hooks…") || tt.HasText("重试保存 Hooks") {
		t.Fatal("saving state did not update")
	}
	for _, label := range []string{"编辑", "删除"} {
		if btn, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !btn.Disabled {
			t.Fatalf("%s enabled during save", label)
		}
	}
	delete(a.Live.Loading, "hooks-save")
	delete(a.Live.ResourceErrors, "hooks-save")
	a.setHookItems(nil)
	touch()
	tt.Frame()
	if !tt.HasText("已配置 Hooks · 0") || !tt.HasText("还没有配置 Hook。") || tt.HasText("/first") || tt.HasText("保存失败") || tt.HasText("正在保存 Hooks…") {
		t.Fatal("cleared list, error, or saving state remained visible")
	}
}

func TestHookSettingsFormSavesAndKeepsDraftOnConflict(t *testing.T) {
	a := alignmentPreview(t)
	a.Settings.Open, a.Settings.Tab = true, "hooks"
	var saved nativeHookDocument
	var conflict atomic.Bool
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(map[string]any{"hooks": []nativeHook{}, "revision": "v1"})
			return
		}
		if conflict.Load() {
			http.Error(w, `{"error":"changed"}`, http.StatusConflict)
			return
		}
		var body struct {
			Hooks    []nativeHook `json:"hooks"`
			Revision string       `json:"revision"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body.Revision != "v1" {
			t.Errorf("unexpected revision %q", body.Revision)
		}
		saved.Hooks = body.Hooks
		_ = json.NewEncoder(w).Encode(map[string]any{"hooks": body.Hooks, "revision": "v2"})
	}))
	defer backend.Close()
	a.Live.Client, _ = newBackendClient(backend.URL, "token")
	a.loadHookSettings(true)
	waitNative(t, a, func() bool { return a.Settings.HookRevision == "v1" })
	tt := ui.NewTester(a.View, 1080, 1050)
	if !tt.HasText("新建 Hook") {
		t.Fatal("missing new hook action")
	}
	click(t, tt, "新建 Hook")
	if !a.Settings.HookFormOpen {
		t.Fatal("new hook form did not open")
	}
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		tt.Frame()
		saveSnapshot(t, tt, filepath.Join(dir, "hooks.png"))
	}
	a.Settings.HookCommand = "/usr/bin/check"
	a.Settings.HookTool = "write"
	a.Settings.HookArgs = "first argument\n--check"
	a.applyHookForm()
	waitNative(t, a, func() bool { return !a.Live.Loading["hooks-save"] })
	if len(saved.Hooks) != 1 || saved.Hooks[0].Command != "/usr/bin/check" || len(saved.Hooks[0].Args) != 2 || saved.Hooks[0].Args[0] != "first argument" {
		t.Fatalf("wrong hook: %+v", saved)
	}
	if a.Settings.HookRevision != "v2" || a.Settings.HookDraft != a.Settings.HookSaved {
		t.Fatal("successful save not acknowledged")
	}
	conflict.Store(true)
	a.editHook(0)
	a.Settings.HookCommand = "/usr/bin/other"
	a.applyHookForm()
	waitNative(t, a, func() bool { return !a.Live.Loading["hooks-save"] })
	if a.Settings.HookDraft == a.Settings.HookSaved || a.hookItems()[0].Command != "/usr/bin/other" {
		t.Fatal("failed save lost draft")
	}
	draft := a.Settings.HookDraft
	tt.Frame()
	click(t, tt, "关闭提示") // Dismiss the HTTP error banner covering the sidebar back button.
	if !tt.HasText("重试保存 Hooks") {
		t.Fatal("failed save must offer retry")
	}
	click(t, tt, "编辑")
	click(t, tt, "取消编辑") // Clean relative to the failed draft, not the server.
	if a.Live.Confirm != nil || a.Settings.HookFormOpen || !a.settingsFormDirty() {
		t.Fatal("canceling an untouched editor must preserve the unapplied draft")
	}
	for _, exit := range []string{"重新加载 Hooks", "常规", "返回工作区"} {
		click(t, tt, exit)
		if a.Live.Confirm == nil {
			t.Fatalf("%s did not guard the failed draft", exit)
		}
		click(t, tt, "取消")
		if !a.Settings.Open || a.Settings.Tab != "hooks" || a.Settings.HookDraft != draft || !tt.HasText("重试保存 Hooks") {
			t.Fatalf("%s lost the failed draft", exit)
		}
	}
	click(t, tt, "返回工作区")
	click(t, tt, "确认")
	if a.Settings.Open || a.Settings.HookDraft != a.Settings.HookSaved {
		t.Fatal("confirmed exit should discard the failed draft")
	}
}
