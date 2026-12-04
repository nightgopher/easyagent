// Package companions probes optional local companion apps (such as Quiet.md
// and ego-lite) that integrate with EasyAgent via CLI and skills.
package companions

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nightgopher/easyagent/sdk/runtime"
	"github.com/nightgopher/easyagent/sdk/skill"
)

const (
	IDQuietMD    = "quiet-md"
	IDEgoBrowser = "ego-browser"

	StatusReady        = "ready"
	StatusCLIOnly      = "cli_only"
	StatusSkillOnly    = "skill_only"
	StatusNotInstalled = "not_installed"
)

// Status describes a detected local companion application.
type Status struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Role          string `json:"role"`
	Description   string `json:"description"`
	Homepage      string `json:"homepage"`
	CLI           string `json:"cli"`
	CLIPath       string `json:"cli_path,omitempty"`
	CLIAvailable  bool   `json:"cli_available"`
	Version       string `json:"version,omitempty"`
	SkillName     string `json:"skill_name"`
	SkillInstalled bool  `json:"skill_installed"`
	Status        string `json:"status"`
	InstallHint   string `json:"install_hint,omitempty"`
}

// QuietFolder represents a top-level folder registered in Quiet.md's sidebar.
type QuietFolder struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	Default      bool   `json:"default,omitempty"`
	Available    bool   `json:"available"`
	AlreadyAdded bool   `json:"already_added,omitempty"`
}

// Snapshot is the combined companion probe result for the current host.
type Snapshot struct {
	Companions   []Status      `json:"companions"`
	QuietFolders []QuietFolder `json:"quiet_folders"`
}

// Prober detects local companion CLIs, skills, and Quiet.md folders.
// All fields are optional; zero-value uses real OS lookups.
type Prober struct {
	HomeDir   string
	SkillDirs []string
	LookPath  func(file string) (string, error)
	Stat      func(name string) (os.FileInfo, error)
	Run       func(ctx context.Context, bin string, args ...string) (string, error)
}

// Probe returns the current host's companion statuses and Quiet.md folders.
func (p Prober) Probe(ctx context.Context) Snapshot {
	quiet := p.probeQuiet(ctx)
	ego := p.probeEgo(ctx)
	folders := []QuietFolder{}
	if quiet.CLIAvailable && quiet.CLIPath != "" {
		folders = p.probeQuietFolders(ctx, quiet.CLIPath)
	}
	return Snapshot{
		Companions:   []Status{quiet, ego},
		QuietFolders: folders,
	}
}

func (p Prober) home() string {
	if p.HomeDir != "" {
		return p.HomeDir
	}
	home, _ := os.UserHomeDir()
	return home
}

func (p Prober) stat(name string) (os.FileInfo, error) {
	if p.Stat != nil {
		return p.Stat(name)
	}
	return os.Stat(name)
}

func (p Prober) lookPath(file string) (string, error) {
	if p.LookPath != nil {
		return p.LookPath(file)
	}
	return exec.LookPath(file)
}

func (p Prober) run(ctx context.Context, timeout time.Duration, bin string, args ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if p.Run != nil {
		return p.Run(runCtx, bin, args...)
	}
	cmd := exec.CommandContext(runCtx, bin, args...) // #nosec G204 -- bin is resolved from local companion paths; callers supply fixed probe arguments.
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func (p Prober) findBinary(name string, extraCandidates ...string) string {
	if found, err := p.lookPath(name); err == nil && found != "" {
		return found
	}
	for _, candidate := range extraCandidates {
		if candidate == "" {
			continue
		}
		if info, err := p.stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func (p Prober) resolvedSkillDirs() []string {
	if len(p.SkillDirs) > 0 {
		return p.SkillDirs
	}
	if p.HomeDir != "" {
		return []string{
			filepath.Join(p.HomeDir, ".agents", "skills"),
			filepath.Join(p.HomeDir, ".claude", "skills"),
		}
	}
	return runtime.GlobalSkillDirs(nil, "")
}

func (p Prober) hasSkill(skillName string) bool {
	dirs := p.resolvedSkillDirs()
	if len(dirs) == 0 {
		return false
	}
	loaded := skill.LoadFromDirs(dirs...)
	for _, s := range loaded.Skills {
		if s.Name == skillName {
			return true
		}
	}
	return false
}

func computeStatus(cliOK, skillOK bool) string {
	switch {
	case cliOK && skillOK:
		return StatusReady
	case cliOK:
		return StatusCLIOnly
	case skillOK:
		return StatusSkillOnly
	default:
		return StatusNotInstalled
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}

func (p Prober) probeQuiet(ctx context.Context) Status {
	home := p.home()
	candidates := []string{
		"/Applications/quiet.md.app/Contents/MacOS/quiet",
	}
	if home != "" {
		candidates = append([]string{
			filepath.Join(home, ".local", "bin", "quiet"),
			filepath.Join(home, "Applications", "quiet.md.app", "Contents", "MacOS", "quiet"),
		}, candidates...)
	}
	bin := p.findBinary("quiet", candidates...)
	cliOK := bin != ""
	var version string
	if cliOK {
		if out, err := p.run(ctx, 2*time.Second, bin, "version"); err == nil {
			version = firstLine(out)
		}
	}
	skillOK := p.hasSkill(IDQuietMD)
	status := computeStatus(cliOK, skillOK)
	var hint string
	switch status {
	case StatusNotInstalled, StatusSkillOnly:
		hint = "安装 Quiet.md 后在「设置 → 连接 Agent」安装 quiet 命令行工具"
	case StatusCLIOnly:
		hint = "quiet 命令行已可用；在技能目录安装 quiet-md 技能即可让 Agent 直接操作知识库"
	}
	return Status{
		ID:             IDQuietMD,
		Name:           "Quiet.md",
		Role:           "本地知识库与多维表",
		Description:    "本地文件型知识库，支持 Markdown、文档、画板与多维表格，通过 quiet CLI 与 Agent 协作。",
		Homepage:       "https://quiet.md",
		CLI:            "quiet",
		CLIPath:        bin,
		CLIAvailable:   cliOK,
		Version:        version,
		SkillName:      IDQuietMD,
		SkillInstalled: skillOK,
		Status:         status,
		InstallHint:    hint,
	}
}

func (p Prober) probeEgo(ctx context.Context) Status {
	home := p.home()
	var candidates []string
	if home != "" {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "ego-browser"))
	}
	bin := p.findBinary("ego-browser", candidates...)
	cliOK := bin != ""
	var version string
	if cliOK {
		if out, err := p.run(ctx, 2*time.Second, bin, "--version"); err == nil {
			version = firstLine(out)
		}
	}
	skillOK := p.hasSkill(IDEgoBrowser)
	status := computeStatus(cliOK, skillOK)
	var hint string
	switch status {
	case StatusNotInstalled, StatusSkillOnly:
		hint = "安装 ego-lite 浏览器并启用 ego-browser 命令行工具，即可复用登录态协同浏览"
	case StatusCLIOnly:
		hint = "ego-browser 命令行已可用；安装 ego-browser 技能即可让 Agent 优先调用"
	}
	return Status{
		ID:             IDEgoBrowser,
		Name:           "ego-lite",
		Role:           "人机协同浏览器",
		Description:    "为人类与 AI Agent 共同设计的浏览器，复用已登录网站上下文并支持随时人工接管。",
		Homepage:       "https://ego-browser.ai",
		CLI:            "ego-browser",
		CLIPath:        bin,
		CLIAvailable:   cliOK,
		Version:        version,
		SkillName:      IDEgoBrowser,
		SkillInstalled: skillOK,
		Status:         status,
		InstallHint:    hint,
	}
}

func (p Prober) probeQuietFolders(ctx context.Context, quietBin string) []QuietFolder {
	out, err := p.run(ctx, 3*time.Second, quietBin, "folders")
	if err != nil || strings.TrimSpace(out) == "" {
		return []QuietFolder{}
	}
	return ParseQuietFolders(out, p.stat)
}

// ParseQuietFolders parses tab-separated output from `quiet folders`:
// "<name>\t<path>\tkey <uuid>[\tdefault]".
func ParseQuietFolders(raw string, statFn func(string) (os.FileInfo, error)) []QuietFolder {
	if statFn == nil {
		statFn = os.Stat
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	seen := map[string]bool{}
	folders := make([]QuietFolder, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			continue
		}
		name := strings.TrimSpace(cols[0])
		dirPath := filepath.Clean(strings.TrimSpace(cols[1]))
		if name == "" || dirPath == "" || !filepath.IsAbs(dirPath) || seen[dirPath] {
			continue
		}
		seen[dirPath] = true
		isDefault := false
		for _, col := range cols[2:] {
			if strings.TrimSpace(col) == "default" {
				isDefault = true
			}
		}
		available := false
		if info, err := statFn(dirPath); err == nil && info.IsDir() {
			available = true
		}
		folders = append(folders, QuietFolder{
			Name:      name,
			Path:      dirPath,
			Default:   isDefault,
			Available: available,
		})
	}
	return folders
}
