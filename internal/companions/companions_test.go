package companions

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProbeDetectsReadyCompanionsAndQuietFolders(t *testing.T) {
	home := t.TempDir()
	notesDir := filepath.Join(home, "Notes")
	lessonsDir := filepath.Join(home, "agent-lessons")
	require.NoError(t, os.MkdirAll(notesDir, 0o755))
	require.NoError(t, os.MkdirAll(lessonsDir, 0o755))

	skillsDir := filepath.Join(home, ".agents", "skills")
	require.NoError(t, os.MkdirAll(filepath.Join(skillsDir, IDQuietMD), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(skillsDir, IDQuietMD, "SKILL.md"), []byte("# quiet"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(skillsDir, IDEgoBrowser), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(skillsDir, IDEgoBrowser, "SKILL.md"), []byte("# ego"), 0o644))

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

func TestProbeHandlesMissingAndPartialStates(t *testing.T) {
	home := t.TempDir()
	skillsDir := filepath.Join(home, ".agents", "skills")
	require.NoError(t, os.MkdirAll(filepath.Join(skillsDir, IDEgoBrowser), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(skillsDir, IDEgoBrowser, "SKILL.md"), []byte("# ego"), 0o644))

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
