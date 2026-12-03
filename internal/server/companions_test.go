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
	skillsDir := filepath.Join(home, ".agents", "skills")
	require.NoError(t, os.MkdirAll(filepath.Join(skillsDir, companions.IDQuietMD), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(skillsDir, companions.IDQuietMD, "SKILL.md"), []byte("# quiet"), 0o644))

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

func TestBuiltinAgentPresetsEndpoints(t *testing.T) {
	s, _, _ := newRunTestServer(t)

	w := businessRequest(t, s, "GET", "/agents/presets", nil, 200)
	var listResp struct {
		Presets []agentdata.BuiltinPresetStatus `json:"presets"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &listResp))
	require.GreaterOrEqual(t, len(listResp.Presets), 3)
	for _, p := range listResp.Presets {
		require.False(t, p.Installed)
	}

	w = businessRequest(t, s, "POST", "/agents/presets/agent-builtin-knowledge/install", nil, 200)
	var installed agentdata.Agent
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &installed))
	require.Equal(t, "agent-builtin-knowledge", installed.ID)
	require.Equal(t, "知识库助手", installed.Name)

	w = businessRequest(t, s, "GET", "/agents/presets", nil, 200)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &listResp))
	found := false
	for _, p := range listResp.Presets {
		if p.ID == "agent-builtin-knowledge" {
			found = true
			require.True(t, p.Installed)
		}
	}
	require.True(t, found)

	businessRequest(t, s, "POST", "/agents/presets/unknown-preset/install", nil, 404)
}
