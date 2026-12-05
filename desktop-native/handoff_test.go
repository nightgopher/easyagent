package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFormatHandoffDraftIncludesProvenanceAndDisclaimer(t *testing.T) {
	got := formatHandoffDraft("家用 Mac", "/Users/weijian/Projects/demo", "## 交接\n已完成 5 个提交。")
	for _, want := range []string{"家用 Mac", "/Users/weijian/Projects/demo", "核实当前主机", "已完成 5 个提交"} {
		if !strings.Contains(got, want) {
			t.Fatalf("handoff draft missing %q:\n%s", want, got)
		}
	}
	if formatHandoffDraft("Mac", "/tmp", "   ") != "" {
		t.Fatal("empty content should produce empty handoff draft")
	}
}

func TestHandoffCommandAppearsInCompletion(t *testing.T) {
	a := alignmentPreview(t)
	matches := a.commandMatches("/hand")
	found := false
	for _, m := range matches {
		if m.Name == "/handoff" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected /handoff in native command completions, got %+v", matches)
	}
}

func TestHandoffModalDefaultsToOtherHostAndRenders(t *testing.T) {
	a := alignmentPreview(t)
	a.Live.Config.ActiveHost = "local"
	a.Live.Config.Hosts = []hostConfig{
		{ID: "local", Name: "家用 Mac", Local: true},
		{ID: "corp", Name: "公司电脑", URL: "http://100.64.0.2:60042"},
	}
	a.Settings.Host = 0
	s := a.current()
	s.Workspace = "/Users/weijian/Projects/demo"
	s.Messages = []*message{
		{User: true, Text: "/handoff"},
		{Text: "## 交接摘要\n5 个提交待 push"},
	}

	a.openHandoffModal("")
	if !a.Live.Handoff.Open {
		t.Fatal("expected handoff modal to open")
	}
	if a.Live.Handoff.HostIndex != 1 {
		t.Fatalf("expected default target host to be other host (index 1), got %d", a.Live.Handoff.HostIndex)
	}
	if !strings.Contains(a.Live.Handoff.Content, "5 个提交待 push") {
		t.Fatalf("expected latest assistant reply prefilled, got %q", a.Live.Handoff.Content)
	}

	tt := ui.NewTester(a.View, 1240, 820)
	for _, want := range []string{"跨主机 / 新会话接力", "公司电脑", "复制交接单", "切换到目标主机并新建会话"} {
		if !tt.HasText(want) {
			t.Fatalf("handoff modal missing %q", want)
		}
	}
}

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Tester",
		"GIT_AUTHOR_EMAIL=tester@example.com",
		"GIT_COMMITTER_NAME=Tester",
		"GIT_COMMITTER_EMAIL=tester@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func setupHandoffGitFixture(t *testing.T) (sourceRepo, targetRepo string) {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, "origin.git")
	sourceRepo = filepath.Join(root, "source")
	targetRepo = filepath.Join(root, "target")

	runTestGit(t, root, "init", "--bare", bare)
	runTestGit(t, root, "clone", bare, sourceRepo)
	runTestGit(t, sourceRepo, "checkout", "-b", "main")
	if err := os.WriteFile(filepath.Join(sourceRepo, "app.txt"), []byte("v1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, sourceRepo, "add", "app.txt")
	runTestGit(t, sourceRepo, "commit", "-m", "init")
	runTestGit(t, sourceRepo, "push", "-u", "origin", "main")

	// Clone clean target before local unpushed commits happen.
	runTestGit(t, root, "clone", "-b", "main", bare, targetRepo)

	// Create 2 unpushed commits on source.
	if err := os.WriteFile(filepath.Join(sourceRepo, "app.txt"), []byte("v1\nv2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, sourceRepo, "add", "app.txt")
	runTestGit(t, sourceRepo, "commit", "-m", "feat: step 1")
	if err := os.WriteFile(filepath.Join(sourceRepo, "feature.txt"), []byte("hello handoff\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, sourceRepo, "add", "feature.txt")
	runTestGit(t, sourceRepo, "commit", "-m", "feat: step 2")

	// Add 1 dirty tracked modification + 1 untracked secret file.
	if err := os.WriteFile(filepath.Join(sourceRepo, "app.txt"), []byte("v1\nv2\nwip\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceRepo, ".env.secret"), []byte("TOP_SECRET=123\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return sourceRepo, targetRepo
}

func TestInspectAndBuildLocalGitPackageRoundTrip(t *testing.T) {
	sourceRepo, targetRepo := setupHandoffGitFixture(t)
	ctx := context.Background()

	summary := inspectLocalGitChanges(ctx, sourceRepo)
	if !summary.Available || !summary.hasChanges() {
		t.Fatalf("expected available git repo with changes, got %+v", summary)
	}
	if summary.Branch != "main" || summary.UnpushedCount != 2 || summary.DirtyCount != 1 || summary.UntrackedCount != 1 {
		t.Fatalf("unexpected git summary: %+v", summary)
	}

	pkg, err := buildLocalGitPackage(ctx, sourceRepo)
	if err != nil {
		t.Fatalf("buildLocalGitPackage failed: %v", err)
	}
	if len(pkg.Artifacts) != 2 {
		t.Fatalf("expected 2 artifacts (bundle + patch), got %d: %+v", len(pkg.Artifacts), pkg.Artifacts)
	}
	if len(pkg.Warnings) == 0 || !strings.Contains(pkg.Warnings[0], "未跟踪文件") {
		t.Fatalf("expected untracked files warning, got %+v", pkg.Warnings)
	}

	// Verify bundle & patch actually apply cleanly on targetRepo and never include untracked .env.secret.
	var bundlePath, patchPath string
	stageDir := t.TempDir()
	for _, art := range pkg.Artifacts {
		p := filepath.Join(stageDir, art.Name)
		if err := os.WriteFile(p, art.Data, 0600); err != nil {
			t.Fatal(err)
		}
		if art.Kind == "bundle" {
			bundlePath = p
		}
		if art.Kind == "patch" {
			if strings.Contains(string(art.Data), "TOP_SECRET") {
				t.Fatal("untracked secret leaked into worktree patch")
			}
			patchPath = p
		}
	}
	runTestGit(t, targetRepo, "bundle", "verify", bundlePath)
	runTestGit(t, targetRepo, "fetch", bundlePath, "main")
	runTestGit(t, targetRepo, "merge", "--ff-only", "FETCH_HEAD")
	runTestGit(t, targetRepo, "apply", "--check", patchPath)
	runTestGit(t, targetRepo, "apply", patchPath)

	gotApp, err := os.ReadFile(filepath.Join(targetRepo, "app.txt"))
	if err != nil || string(gotApp) != "v1\nv2\nwip\n" {
		t.Fatalf("unexpected target app.txt after bundle+patch: %q (%v)", string(gotApp), err)
	}
	gotFeature, err := os.ReadFile(filepath.Join(targetRepo, "feature.txt"))
	if err != nil || string(gotFeature) != "hello handoff\n" {
		t.Fatalf("unexpected target feature.txt after bundle: %q (%v)", string(gotFeature), err)
	}
}

func TestHandoffModalGitPackageCheckboxAndUpload(t *testing.T) {
	sourceRepo, _ := setupHandoffGitFixture(t)

	var uploadedNames []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/sessions/remote-s1/attachments" {
			var req struct {
				Name string `json:"name"`
				Data string `json:"data"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			raw, err := base64.StdEncoding.DecodeString(req.Data)
			if err != nil || len(raw) == 0 {
				http.Error(w, "invalid data", 400)
				return
			}
			uploadedNames = append(uploadedNames, req.Name)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":   "att_" + req.Name,
				"name": req.Name,
				"path": "/remote/ws/.easyagent/attachments/remote-s1/att_1/" + req.Name,
				"size": len(raw),
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	a := alignmentPreview(t)
	client, err := newBackendClient(srv.URL, "")
	if err != nil {
		t.Fatalf("newBackendClient: %v", err)
	}
	a.Live.Client = client
	a.Live.Config.ActiveHost = "local"
	a.Live.Config.Hosts = []hostConfig{
		{ID: "local", Name: "家用 Mac", Local: true},
		{ID: "corp", Name: "公司电脑", URL: srv.URL},
	}
	a.Settings.Host = 0
	s := a.current()
	s.Workspace = sourceRepo
	s.Messages = []*message{{Text: "## 交接\n5 个提交待 push"}}

	a.openHandoffModal("")
	if !a.Live.Handoff.IncludeGitChanges {
		t.Fatal("expected IncludeGitChanges to default true for local dirty repo handing off to remote host")
	}

	tt := ui.NewTester(a.View, 1240, 820)
	for _, want := range []string{"附带本地 Git 代码变更包", "2 个未推送提交", "1 个已跟踪文件有未提交修改"} {
		if !tt.HasText(want) {
			t.Fatalf("handoff modal missing %q", want)
		}
	}

	pkg, err := buildLocalGitPackage(context.Background(), sourceRepo)
	if err != nil {
		t.Fatalf("buildLocalGitPackage: %v", err)
	}
	targetSession := &session{ID: 99, RemoteID: "remote-s1", Draft: "初始交接内容"}
	a.Sessions = append(a.Sessions, targetSession)
	a.attachHandoffGitPackage(targetSession, pkg)
	waitNative(t, a, func() bool { return !a.Live.Loading["attachments/remote-s1"] })

	if len(uploadedNames) != 2 {
		t.Fatalf("expected 2 uploaded artifacts, got %v", uploadedNames)
	}
	if len(targetSession.Attachments) != 2 {
		t.Fatalf("expected 2 attachments on target session, got %d", len(targetSession.Attachments))
	}
	for _, want := range []string{
		"附带的本地代码变更包",
		"handoff-commits.bundle",
		"handoff-worktree.patch",
		"git bundle verify",
		"git apply --check",
		"未跟踪文件",
	} {
		if !strings.Contains(targetSession.Draft, want) {
			t.Fatalf("target draft missing %q:\n%s", want, targetSession.Draft)
		}
	}
}
