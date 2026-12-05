package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// maxHandoffArtifactBytes matches the server's maxAttachmentBytes (4 MiB).
	maxHandoffArtifactBytes = 4 << 20
	handoffGitInspectLimit  = 2 * time.Second
	handoffGitPackageLimit  = 15 * time.Second
)

type handoffGitSummary struct {
	Available      bool
	RepoRoot       string
	Branch         string
	HeadSHA        string
	BaseRef        string
	UnpushedCount  int
	UnpushedTitles []string
	DirtyCount     int
	UntrackedCount int
	InspectErr     string
}

func (s handoffGitSummary) hasChanges() bool {
	return s.Available && (s.UnpushedCount > 0 || s.DirtyCount > 0)
}

func (s handoffGitSummary) description() string {
	if !s.Available {
		return ""
	}
	var parts []string
	if s.Branch != "" {
		parts = append(parts, "分支 "+s.Branch)
	}
	if s.UnpushedCount > 0 {
		if s.BaseRef != "" {
			parts = append(parts, fmt.Sprintf("%d 个未推送提交（相对 %s，打包 git bundle）", s.UnpushedCount, s.BaseRef))
		} else {
			parts = append(parts, fmt.Sprintf("%d 个未推送提交（打包 git bundle）", s.UnpushedCount))
		}
	}
	if s.DirtyCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 个已跟踪文件有未提交修改（打包 git patch）", s.DirtyCount))
	}
	if s.UntrackedCount > 0 {
		parts = append(parts, fmt.Sprintf("另有 %d 个未跟踪文件不会自动打包", s.UntrackedCount))
	}
	if len(parts) == 0 {
		return "本地 Git 工作区无未推送提交或未提交修改"
	}
	return strings.Join(parts, " · ")
}

type handoffGitArtifact struct {
	Kind        string // "bundle" or "patch"
	Name        string
	Data        []byte
	Description string
}

type handoffGitPackage struct {
	Summary   handoffGitSummary
	Artifacts []handoffGitArtifact
	Warnings  []string
}

type uploadedHandoffArtifact struct {
	Artifact   handoffGitArtifact
	Attachment map[string]any
	RemotePath string
}

func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// Never hang waiting for interactive credentials or pagers.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), fmt.Errorf("%s", msg)
	}
	return stdout.Bytes(), nil
}

func splitNonEmptyLines(raw []byte) []string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func inspectLocalGitChanges(ctx context.Context, workspace string) handoffGitSummary {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return handoffGitSummary{}
	}
	info, err := os.Stat(ws)
	if err != nil || !info.IsDir() {
		return handoffGitSummary{}
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, handoffGitInspectLimit)
		defer cancel()
	}

	rootOut, err := runGit(ctx, ws, "rev-parse", "--show-toplevel")
	if err != nil {
		return handoffGitSummary{}
	}
	repoRoot := strings.TrimSpace(string(rootOut))
	if repoRoot == "" {
		return handoffGitSummary{}
	}

	summary := handoffGitSummary{
		Available: true,
		RepoRoot:  repoRoot,
	}
	if out, err := runGit(ctx, repoRoot, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		summary.Branch = strings.TrimSpace(string(out))
	}
	if out, err := runGit(ctx, repoRoot, "rev-parse", "--short", "HEAD"); err == nil {
		summary.HeadSHA = strings.TrimSpace(string(out))
	}

	// Find upstream ref for unpushed commits: prefer @{u}, then origin/main, origin/master.
	if out, err := runGit(ctx, repoRoot, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err == nil {
		summary.BaseRef = strings.TrimSpace(string(out))
	} else {
		for _, candidate := range []string{"origin/main", "origin/master"} {
			if _, verifyErr := runGit(ctx, repoRoot, "rev-parse", "--verify", "--quiet", candidate); verifyErr == nil {
				summary.BaseRef = candidate
				break
			}
		}
	}

	if summary.BaseRef != "" && summary.HeadSHA != "" {
		if out, err := runGit(ctx, repoRoot, "log", "--oneline", summary.BaseRef+"..HEAD"); err == nil {
			lines := splitNonEmptyLines(out)
			summary.UnpushedCount = len(lines)
			if len(lines) > 5 {
				summary.UnpushedTitles = lines[:5]
			} else {
				summary.UnpushedTitles = lines
			}
		}
	}

	if summary.HeadSHA != "" {
		if out, err := runGit(ctx, repoRoot, "diff", "HEAD", "--name-only"); err == nil {
			summary.DirtyCount = len(splitNonEmptyLines(out))
		}
	}

	if out, err := runGit(ctx, repoRoot, "ls-files", "--others", "--exclude-standard"); err == nil {
		summary.UntrackedCount = len(splitNonEmptyLines(out))
	}

	return summary
}

func buildLocalGitPackage(ctx context.Context, workspace string) (*handoffGitPackage, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, handoffGitPackageLimit)
		defer cancel()
	}
	summary := inspectLocalGitChanges(ctx, workspace)
	if !summary.Available {
		return nil, fmt.Errorf("当前工作区不是有效的本地 Git 仓库")
	}
	pkg := &handoffGitPackage{Summary: summary}

	if summary.UnpushedCount > 0 && summary.BaseRef != "" {
		tmpFile, err := os.CreateTemp("", "easyagent-handoff-*.bundle")
		if err != nil {
			return nil, fmt.Errorf("创建临时 git bundle 失败：%w", err)
		}
		tmpPath := tmpFile.Name()
		_ = tmpFile.Close()
		defer os.Remove(tmpPath)

		targetRef := "HEAD"
		if summary.Branch != "" && summary.Branch != "HEAD" {
			targetRef = "refs/heads/" + summary.Branch
		}
		if _, err := runGit(ctx, summary.RepoRoot, "bundle", "create", tmpPath, summary.BaseRef+".."+targetRef); err != nil {
			pkg.Warnings = append(pkg.Warnings, "生成未推送提交 bundle 失败："+err.Error())
		} else if data, err := os.ReadFile(tmpPath); err != nil {
			pkg.Warnings = append(pkg.Warnings, "读取未推送提交 bundle 失败："+err.Error())
		} else if len(data) > maxHandoffArtifactBytes {
			pkg.Warnings = append(pkg.Warnings, fmt.Sprintf("未推送提交包（%.2f MiB）超过 4 MiB 附件上限，已跳过；请改用 git push 或手动传输 git bundle", float64(len(data))/(1024*1024)))
		} else if len(data) > 0 {
			pkg.Artifacts = append(pkg.Artifacts, handoffGitArtifact{
				Kind:        "bundle",
				Name:        "handoff-commits.bundle",
				Data:        data,
				Description: fmt.Sprintf("%d 个未推送提交（基于 %s）", summary.UnpushedCount, summary.BaseRef),
			})
		}
	}

	if summary.DirtyCount > 0 {
		diffData, err := runGit(ctx, summary.RepoRoot, "diff", "--binary", "HEAD")
		if err != nil {
			pkg.Warnings = append(pkg.Warnings, "生成工作区 diff patch 失败："+err.Error())
		} else if len(diffData) > maxHandoffArtifactBytes {
			pkg.Warnings = append(pkg.Warnings, fmt.Sprintf("未提交改动补丁（%.2f MiB）超过 4 MiB 附件上限，已跳过；请先拆分提交或手动传输", float64(len(diffData))/(1024*1024)))
		} else if len(diffData) > 0 {
			pkg.Artifacts = append(pkg.Artifacts, handoffGitArtifact{
				Kind:        "patch",
				Name:        "handoff-worktree.patch",
				Data:        diffData,
				Description: fmt.Sprintf("%d 个已跟踪文件的未提交改动", summary.DirtyCount),
			})
		}
	}

	if summary.UntrackedCount > 0 {
		pkg.Warnings = append(pkg.Warnings, fmt.Sprintf("源主机另有 %d 个未跟踪文件未自动打包（避免误带密钥或大文件），如需迁移请先 git add 或手动传输。", summary.UntrackedCount))
	}

	return pkg, nil
}

func formatHandoffArtifactsSection(pkg *handoffGitPackage, uploaded []uploadedHandoffArtifact) string {
	if pkg == nil || (len(uploaded) == 0 && len(pkg.Warnings) == 0) {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n---\n\n### 附带的本地代码变更包（已上传至目标主机）\n")
	repoName := filepath.Base(pkg.Summary.RepoRoot)
	if repoName != "" && repoName != "." && repoName != "/" {
		fmt.Fprintf(&b, "- 来源仓库：`%s`", repoName)
		if pkg.Summary.Branch != "" {
			fmt.Fprintf(&b, " · 分支 `%s`", pkg.Summary.Branch)
		}
		if pkg.Summary.HeadSHA != "" {
			fmt.Fprintf(&b, "（`HEAD` `%s`）", pkg.Summary.HeadSHA)
		}
		b.WriteString("\n")
	}
	for _, item := range uploaded {
		path := item.RemotePath
		if path == "" {
			path = item.Artifact.Name
		}
		switch item.Artifact.Kind {
		case "bundle":
			fetchRef := "HEAD"
			if pkg.Summary.Branch != "" && pkg.Summary.Branch != "HEAD" {
				fetchRef = pkg.Summary.Branch
			}
			fmt.Fprintf(&b, "- **未推送提交包**（%s）：`%s`\n", item.Artifact.Description, path)
			b.WriteString("  - 请先确认目标仓库目录正确且 `git status` 干净，再核验并合入：\n")
			b.WriteString("    ```bash\n")
			fmt.Fprintf(&b, "    git bundle verify %q\n", path)
			fmt.Fprintf(&b, "    git fetch %q %s\n", path, fetchRef)
			b.WriteString("    git log --oneline HEAD..FETCH_HEAD\n")
			b.WriteString("    git merge --ff-only FETCH_HEAD\n")
			b.WriteString("    ```\n")
		case "patch":
			fmt.Fprintf(&b, "- **未提交改动补丁**（%s）：`%s`\n", item.Artifact.Description, path)
			b.WriteString("  - 请先预览并试校验，再应用：\n")
			b.WriteString("    ```bash\n")
			fmt.Fprintf(&b, "    git apply --stat %q\n", path)
			fmt.Fprintf(&b, "    git apply --check %q\n", path)
			fmt.Fprintf(&b, "    git apply %q\n", path)
			b.WriteString("    ```\n")
		}
	}
	for _, warn := range pkg.Warnings {
		fmt.Fprintf(&b, "- ⚠️ %s\n", warn)
	}
	return b.String()
}
