package agentdata

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuiltinPresetsEmbeddedAndValid(t *testing.T) {
	presets := BuiltinPresets()
	require.Len(t, presets, 2)

	ids := map[string]BuiltinPreset{}
	for _, p := range presets {
		ids[p.ID] = p
		require.NotEmpty(t, p.Name)
		require.NotEmpty(t, p.Description)
		require.NotEmpty(t, p.Instructions)
		require.GreaterOrEqual(t, p.PresetVersion, int64(1))
	}
	require.Contains(t, ids, "agent-builtin-knowledge")
	require.Equal(t, []string{"quiet-md"}, ids["agent-builtin-knowledge"].RecommendedCompanions)
	require.Contains(t, ids, "agent-builtin-reviewer")
	require.Contains(t, ids["agent-builtin-reviewer"].Tools, "grep")
	require.Contains(t, ids["agent-builtin-reviewer"].Tools, "find")
	require.Contains(t, ids["agent-builtin-reviewer"].Tools, "ls")
}

func TestInstallBuiltinPresetWithBindingsAndIdempotency(t *testing.T) {
	ctx := context.Background()
	store := New(t.TempDir())
	kbDir := t.TempDir()
	src, err := store.SaveSource(ctx, KnowledgeSource{
		Name:        "Quiet Notes",
		Path:        kbDir,
		Directories: []string{"."},
	})
	require.NoError(t, err)

	statuses, err := store.ListBuiltinPresetStatuses(ctx)
	require.NoError(t, err)
	for _, st := range statuses {
		require.False(t, st.Installed)
	}

	installed, err := store.InstallBuiltinPreset(ctx, "agent-builtin-knowledge", InstallBuiltinPresetOptions{
		KnowledgeSourceIDs: []string{src.ID, src.ID},
	})
	require.NoError(t, err)
	require.Equal(t, "agent-builtin-knowledge", installed.ID)
	require.Equal(t, "知识库助手", installed.Name)
	require.Equal(t, int64(1), installed.PresetVersion)
	require.True(t, installed.MemoryEnabled)
	require.Equal(t, []KnowledgeBinding{{SourceID: src.ID, Access: "read"}}, installed.Knowledge)

	// User customizes instructions and disables the agent; reinstalling must not overwrite.
	installed.Instructions = "自定义知识库指令"
	installed.Disabled = true
	saved, err := store.SaveAgent(ctx, installed)
	require.NoError(t, err)

	again, err := store.InstallBuiltinPreset(ctx, "agent-builtin-knowledge")
	require.NoError(t, err)
	require.Equal(t, "自定义知识库指令", again.Instructions)
	require.True(t, again.Disabled)
	require.Equal(t, saved.Version, again.Version)
	require.Equal(t, int64(1), again.PresetVersion)

	// Reviewer preset with explicit workspace.
	repoDir := t.TempDir()
	reviewer, err := store.InstallBuiltinPreset(ctx, "agent-builtin-reviewer", InstallBuiltinPresetOptions{
		Workspace: repoDir,
	})
	require.NoError(t, err)
	require.Equal(t, repoDir, reviewer.Workspace)

	// Reject relative workspace and unknown presets.
	_, err = store.InstallBuiltinPreset(ctx, "agent-builtin-reviewer", InstallBuiltinPresetOptions{Workspace: "relative/path"})
	require.Error(t, err)

	_, err = store.InstallBuiltinPreset(ctx, "agent-builtin-does-not-exist")
	require.True(t, errors.Is(err, ErrNotFound))
}
