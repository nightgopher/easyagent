package companions

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func writeSkillFixture(t *testing.T, root, name string) {
	t.Helper()
	dir := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	content := "---\nname: " + name + "\ndescription: test skill " + name + "\n---\n# " + name + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644))
}

func TestProbeDetectsReadyCompanionsAndQuietFolders(t *testing.T) {
	home := t.TempDir()
	notesDir := filepath.Join(home, "Notes")
	lessonsDir := filepath.Join(home, "agent-lessons")
	require.NoError(t, os.MkdirAll(notesDir, 0o755))
	require.NoError(t, os.MkdirAll(lessonsDir, 0o755))

	writeSkillFixture(t, filepath.Join(home, ".agents", "skills"), IDQuietMD)
	writeSkillFixture(t, filepath.Join(home, ".claude", "skills"), IDEgoBrowser)

	prober := Prober{
		HomeDir: home,
		LookPath: func(file string) (string, error) {
			switch file {
			case "quiet":
				return "/usr/local/bin/quiet", nil
			case "ego-browser":
				return "/usr/local/bin/ego-browser", nil
			default:
				return "", errors.New("not found")
			}
		},
		Run: func(_ context.Context, bin string, args ...string) (string, error) {
			if bin == "/usr/local/bin/quiet" && len(args) == 1 && args[0] == "version" {
				return "quiet 0.2.1", nil
			}
			if bin == "/usr/local/bin/quiet" && len(args) == 1 && args[0] == "folders" {
				return "Quiet.md\t" + notesDir + "\tkey abc\tdefault\n" +
					"agent-lessons\t" + lessonsDir + "\tkey def\n" +
					"missing\t/nonexistent/path/for/test\tkey ghi\n", nil
			}
			if bin == "/usr/local/bin/ego-browser" && len(args) == 1 && args[0] == "--version" {
				return "ego-browser 0.6.3.17\n  chromium 156.0\n", nil
			}
			return "", errors.New("unexpected command")
		},
	}

	snap := prober.Probe(context.Background())
	require.Len(t, snap.Companions, 2)

	quiet := snap.Companions[0]
	require.Equal(t, IDQuietMD, quiet.ID)
	require.Equal(t, StatusReady, quiet.Status)
	require.True(t, quiet.CLIAvailable)
	require.True(t, quiet.SkillInstalled)
	require.Equal(t, "quiet 0.2.1", quiet.Version)

	ego := snap.Companions[1]
	require.Equal(t, IDEgoBrowser, ego.ID)
	require.Equal(t, StatusReady, ego.Status)
	require.True(t, ego.SkillInstalled)
	require.Equal(t, "ego-browser 0.6.3.17", ego.Version)

	require.Len(t, snap.QuietFolders, 3)
	require.Equal(t, "Quiet.md", snap.QuietFolders[0].Name)
	require.Equal(t, notesDir, snap.QuietFolders[0].Path)
	require.True(t, snap.QuietFolders[0].Default)
	require.True(t, snap.QuietFolders[0].Available)
	require.Equal(t, "agent-lessons", snap.QuietFolders[1].Name)
	require.False(t, snap.QuietFolders[1].Default)
	require.True(t, snap.QuietFolders[1].Available)
	require.Equal(t, "missing", snap.QuietFolders[2].Name)
	require.False(t, snap.QuietFolders[2].Available)
}

func TestProbeUsesSessionSkillDirsAndIgnoresUnloadedPaths(t *testing.T) {
	home := t.TempDir()
	// Skills placed in ~/.gemini/config/skills are not loaded by default EasyAgent sessions.
	writeSkillFixture(t, filepath.Join(home, ".gemini", "config", "skills"), IDEgoBrowser)

	customDir := filepath.Join(home, "custom-skills")
	writeSkillFixture(t, customDir, IDQuietMD)

	prober := Prober{
		HomeDir:   home,
		SkillDirs: []string{customDir},
		LookPath: func(string) (string, error) {
			return "", errors.New("not in PATH")
		},
		Stat: func(string) (os.FileInfo, error) {
			return nil, os.ErrNotExist
		},
	}
	snap := prober.Probe(context.Background())
	require.Equal(t, StatusSkillOnly, snap.Companions[0].Status)
	require.True(t, snap.Companions[0].SkillInstalled)
	require.Equal(t, StatusNotInstalled, snap.Companions[1].Status)
	require.False(t, snap.Companions[1].SkillInstalled)
}

func TestProbeHandlesMissingAndPartialStates(t *testing.T) {
	home := t.TempDir()
	writeSkillFixture(t, filepath.Join(home, ".agents", "skills"), IDEgoBrowser)

	quietBin := filepath.Join(home, ".local", "bin", "quiet")
	require.NoError(t, os.MkdirAll(filepath.Dir(quietBin), 0o755))
	require.NoError(t, os.WriteFile(quietBin, []byte("#!/bin/sh\n"), 0o755))

	prober := Prober{
		HomeDir: home,
		LookPath: func(string) (string, error) {
			return "", errors.New("not in PATH")
		},
		Run: func(_ context.Context, _ string, args ...string) (string, error) {
			if len(args) == 1 && args[0] == "version" {
				return "quiet 0.2.1", nil
			}
			return "", errors.New("folders unavailable")
		},
	}

	snap := prober.Probe(context.Background())
	require.Len(t, snap.Companions, 2)
	require.Equal(t, StatusCLIOnly, snap.Companions[0].Status)
	require.Equal(t, quietBin, snap.Companions[0].CLIPath)
	require.Equal(t, StatusSkillOnly, snap.Companions[1].Status)
	require.Empty(t, snap.QuietFolders)
}
