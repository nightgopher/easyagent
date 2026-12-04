package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/companions"
	"github.com/stretchr/testify/require"
)

func writeServerSkillFixture(t *testing.T, root, name string) {
	t.Helper()
	dir := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	content := "---\nname: " + name + "\ndescription: test skill " + name + "\n---\n# " + name + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644))
}

func TestCompanionsEndpointMarksAddedQuietFolders(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	addedDir := t.TempDir()
	newDir := t.TempDir()

	_, err := s.app.Agents().SaveSource(context.Background(), agentdata.KnowledgeSource{
		Name:        "已添加目录",
		Path:        addedDir,
		Directories: []string{"."},
	})
	require.NoError(t, err)

	home := t.TempDir()
	writeServerSkillFixture(t, filepath.Join(home, ".agents", "skills"), companions.IDQuietMD)

	s.companionProber = &companions.Prober{
		HomeDir: home,
		LookPath: func(file string) (string, error) {
			if file == "quiet" {
				return "/usr/local/bin/quiet", nil
			}
			return "", errors.New("not found")
		},
		Run: func(_ context.Context, _ string, args ...string) (string, error) {
			if len(args) == 1 && args[0] == "version" {
				return "quiet 0.2.1", nil
			}
			if len(args) == 1 && args[0] == "folders" {
				return "Added\t" + addedDir + "\tkey k1\tdefault\n" +
					"Fresh\t" + newDir + "\tkey k2\n", nil
			}
			return "", errors.New("unexpected")
		},
	}

	w := businessRequest(t, s, "GET", "/companions", nil, 200)
	var snap companions.Snapshot
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &snap))
	require.Len(t, snap.Companions, 2)
	require.Equal(t, companions.StatusReady, snap.Companions[0].Status)
	require.Equal(t, companions.StatusNotInstalled, snap.Companions[1].Status)
	require.Len(t, snap.QuietFolders, 2)
	require.True(t, snap.QuietFolders[0].AlreadyAdded)
	require.False(t, snap.QuietFolders[1].AlreadyAdded)
}
