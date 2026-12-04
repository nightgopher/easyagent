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
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/operations"
	"github.com/nightgopher/easyagent/sdk/runtime"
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

func TestBuiltinAgentPresetsEndpointsAndRuntimeEndToEnd(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	ctx := context.Background()

	// 1. List presets before installation.
	w := businessRequest(t, s, "GET", "/agents/presets", nil, 200)
	var listResp struct {
		Presets []agentdata.BuiltinPresetStatus `json:"presets"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &listResp))
	require.Len(t, listResp.Presets, 2)
	for _, p := range listResp.Presets {
		require.False(t, p.Installed)
	}

	// 2. Import a Quiet.md-style knowledge folder, install knowledge assistant bound to it,
	//    and verify real runtime tools (kb_search + kb_read) actually find & read the note.
	kbDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(kbDir, "deploy-guide.md"), []byte("# 部署指南\n\n发布前必须执行 go vet 与全量测试。\n"), 0o644))
	src, err := s.app.Agents().SaveSource(ctx, agentdata.KnowledgeSource{
		Name:        "Quiet.md",
		Path:        kbDir,
		Directories: []string{"."},
	})
	require.NoError(t, err)

	w = businessRequest(t, s, "POST", "/agents/presets/agent-builtin-knowledge/install", map[string]any{
		"knowledge_source_ids": []string{src.ID},
	}, 200)
	var knowledgeAgent agentdata.Agent
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &knowledgeAgent))
	require.Equal(t, "agent-builtin-knowledge", knowledgeAgent.ID)
	require.Equal(t, []agentdata.KnowledgeBinding{{SourceID: src.ID, Access: "read"}}, knowledgeAgent.Knowledge)

	cfg, deps, err := s.app.SessionSetup(ctx, "business", knowledgeAgent.ID, s.app.Config())
	require.NoError(t, err)
	kbTools := deps.Application.BuildTools(runtime.ToolBuildOptions{
		Workspace: cfg.Workspace,
		FileOps:   operations.NewLocalOperations().Files,
		SessionID: "e2e-knowledge-session",
	})
	kbByName := indexTools(kbTools)
	require.Contains(t, kbByName, "kb_search")
	require.Contains(t, kbByName, "kb_read")
	require.Contains(t, kbByName, "memory_search")
	require.Contains(t, kbByName, "memory_save")

	searchRes, err := kbByName["kb_search"].Execute(ctx, json.RawMessage(`{"query":"部署指南"}`), nil)
	require.NoError(t, err)
	require.Contains(t, toolResultText(searchRes), "deploy-guide.md")

	readArgs, _ := json.Marshal(map[string]string{"source_id": src.ID, "path": "deploy-guide.md"})
	readRes, err := kbByName["kb_read"].Execute(ctx, readArgs, nil)
	require.NoError(t, err)
	require.Contains(t, toolResultText(readRes), "发布前必须执行 go vet")

	// 3. Install code reviewer with target workspace and verify grep/find/ls/read actually work.
	repoDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, "service.go"), []byte("package demo\n\nfunc HandleOrder() error { return nil }\n"), 0o644))

	w = businessRequest(t, s, "POST", "/agents/presets/agent-builtin-reviewer/install", map[string]any{
		"workspace": repoDir,
	}, 200)
	var reviewer agentdata.Agent
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &reviewer))
	require.Equal(t, repoDir, reviewer.Workspace)

	revCfg, revDeps, err := s.app.SessionSetup(ctx, "business", reviewer.ID, s.app.Config())
	require.NoError(t, err)
	revTools := revDeps.Application.BuildTools(runtime.ToolBuildOptions{
		Workspace: revCfg.Workspace,
		FileOps:   operations.NewLocalOperations().Files,
		SessionID: "e2e-reviewer-session",
	})
	revByName := indexTools(revTools)
	for _, want := range []string{"read", "grep", "find", "ls"} {
		require.Contains(t, revByName, want, "code reviewer must construct %s tool at runtime", want)
	}
	grepRes, err := revByName["grep"].Execute(ctx, json.RawMessage(`{"pattern":"HandleOrder"}`), nil)
	require.NoError(t, err)
	require.Contains(t, toolResultText(grepRes), "service.go")

	// 4. Unknown preset returns 404.
	businessRequest(t, s, "POST", "/agents/presets/unknown-preset/install", nil, 404)
}

func indexTools(list []agent.Tool) map[string]agent.Tool {
	out := make(map[string]agent.Tool, len(list))
	for _, t := range list {
		out[t.Name()] = t
	}
	return out
}

func toolResultText(res agent.ToolResult) string {
	return res.Content
}
