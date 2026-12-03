package agentdata

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuiltinPresetsEmbeddedAndValid(t *testing.T) {
	presets := BuiltinPresets()
	require.GreaterOrEqual(t, len(presets), 3)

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
	require.Contains(t, ids, "agent-builtin-browser")
	require.Equal(t, []string{"ego-browser"}, ids["agent-builtin-browser"].RecommendedCompanions)
	require.Contains(t, ids, "agent-builtin-reviewer")
}

func TestInstallBuiltinPresetIdempotentAndPreservesUserEdits(t *testing.T) {
	ctx := context.Background()
	store := New(t.TempDir())

	statuses, err := store.ListBuiltinPresetStatuses(ctx)
	require.NoError(t, err)
	for _, st := range statuses {
		require.False(t, st.Installed)
	}

	installed, err := store.InstallBuiltinPreset(ctx, "agent-builtin-knowledge")
	require.NoError(t, err)
	require.Equal(t, "agent-builtin-knowledge", installed.ID)
	require.Equal(t, "知识库助手", installed.Name)
	require.Equal(t, int64(1), installed.PresetVersion)
	require.True(t, installed.MemoryEnabled)
	require.Contains(t, installed.Skills, "quiet-md")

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

	statuses, err = store.ListBuiltinPresetStatuses(ctx)
	require.NoError(t, err)
	found := false
	for _, st := range statuses {
		if st.ID == "agent-builtin-knowledge" {
			found = true
			require.True(t, st.Installed)
			require.True(t, st.Disabled)
			require.Equal(t, int64(1), st.InstalledVersion)
		}
	}
	require.True(t, found)

	_, err = store.InstallBuiltinPreset(ctx, "agent-builtin-does-not-exist")
	require.True(t, errors.Is(err, ErrNotFound))
}
