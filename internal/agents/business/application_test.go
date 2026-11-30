package business

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/submit"
	"github.com/nightgopher/easyagent/sdk/agent"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/operations"
	"github.com/nightgopher/easyagent/sdk/prompt"
	"github.com/nightgopher/easyagent/sdk/runtime"
	"github.com/nightgopher/easyagent/sdk/skill"
	"github.com/nightgopher/easyagent/sdk/tools"
	"github.com/stretchr/testify/require"
)

func TestSelectedCapabilitiesAndProgressiveSkills(t *testing.T) {
	a := Application{Definition: agentdata.Agent{ID: "a", Name: "Support", Instructions: "Own role", Tools: []string{"read"}, Skills: []string{"support"}}}
	selected := a.FilterSkills([]skill.Skill{{Name: "coding", Content: "PRIVATE"}, {Name: "support", Description: "Customer support", Content: "PROCEDURE"}})
	require.Len(t, selected, 1)
	toolList := a.BuildTools(runtime.ToolBuildOptions{Workspace: t.TempDir(), Skills: selected, ExtensionTools: []agent.Tool{tools.NewLocalTimeTool()}})
	names := []string{}
	var reader agent.Tool
	for _, tool := range toolList {
		names = append(names, tool.Name())
		if tool.Name() == "read_skill" {
			reader = tool
		}
	}
	require.Equal(t, []string{"read", "read_skill"}, names)
	text := a.BuildPrompt(runtime.PromptBuildOptions{Skills: selected, ContextFiles: []prompt.ContextFile{{Content: "PRIVATE GLOBAL MEMORY"}}}, "", "")
	require.Contains(t, text, "Customer support")
	require.NotContains(t, text, "PROCEDURE")
	require.NotContains(t, text, "PRIVATE")
	_, err := reader.Execute(context.Background(), json.RawMessage(`{"name":"coding"}`), nil)
	require.Error(t, err)
	result, err := reader.Execute(context.Background(), json.RawMessage(`{"name":"support"}`), nil)
	require.NoError(t, err)
	require.Equal(t, "PROCEDURE", result.Content)
	require.Empty(t, a.BuildTools(runtime.ToolBuildOptions{AllowedTools: []string{"local_time"}, Skills: selected}))
	require.Empty(t, a.BuildTools(runtime.ToolBuildOptions{BlockedTools: []string{"read", "read_skill"}, Skills: selected}))
}

func TestPrivateEditHonorsFilePolicy(t *testing.T) {
	workspace := t.TempDir()
	path := filepath.Join(workspace, "protected.txt")
	require.NoError(t, os.WriteFile(path, []byte("before"), 0600))
	a := Application{Definition: agentdata.Agent{PrivateTemplateID: "private", Tools: []string{"edit"}}, Config: config.Config{FilePolicy: &config.FilePolicy{WriteAllow: []string{"src/content/**"}}}}
	list := a.BuildTools(runtime.ToolBuildOptions{Workspace: workspace})
	require.Len(t, list, 1)
	input, _ := json.Marshal(map[string]string{"path": path, "old_string": "before", "new_string": "after"})
	result, err := list[0].Execute(context.Background(), input, nil)
	require.True(t, err != nil || result.IsError)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "before", string(data))
}

func TestPrivateMandatorySkillIsInlined(t *testing.T) {
	a := Application{Definition: agentdata.Agent{Name: "Private"}, Config: config.Config{Skills: &config.SkillsConfig{AlwaysInline: []string{"brand"}}}}
	text := a.BuildPrompt(runtime.PromptBuildOptions{Skills: []skill.Skill{{Name: "brand", Content: "BRAND REQUIRED"}, {Name: "other", Content: "OTHER"}}}, "", "")
	require.Contains(t, text, "BRAND REQUIRED")
	require.NotContains(t, text, "OTHER")
}

func TestPrivateSubmissionRequiresInteractiveConfirmation(t *testing.T) {
	workspace := t.TempDir()
	task := submit.NewTool(config.SubmitConfig{}, []string{"src/content/**"}, workspace, operations.NewLocalOperations().Bash)
	a := Application{Definition: agentdata.Agent{Tools: []string{"submit_task"}}, Authorize: func(context.Context) error { return nil }}
	list := a.BuildTools(runtime.ToolBuildOptions{Workspace: workspace, ExtensionTools: []agent.Tool{task}})
	require.Len(t, list, 1)
	confirmation, ok := list[0].(agent.ToolWithMandatoryConfirmation)
	require.True(t, ok)
	require.True(t, confirmation.RequiresInteractiveConfirmation())
	request, ok := list[0].(agent.ToolWithConfirmation)
	require.True(t, ok)
	_, needed := request.RequiresConfirmation(nil)
	require.True(t, needed)
}

func TestPrivateToolReauthorizesAtExecution(t *testing.T) {
	allowed := true
	workspace := t.TempDir()
	a := Application{Definition: agentdata.Agent{Tools: []string{"write"}}, Authorize: func(context.Context) error {
		if !allowed {
			return errors.New("revoked")
		}
		return nil
	}}
	list := a.BuildTools(runtime.ToolBuildOptions{Workspace: workspace})
	require.Len(t, list, 1)
	allowed = false
	input, _ := json.Marshal(map[string]string{"path": "test.md", "content": "test"})
	_, err := list[0].Execute(context.Background(), input, nil)
	require.ErrorContains(t, err, "revoked")
}

func TestBusinessWriteHonorsFilePolicy(t *testing.T) {
	workspace := t.TempDir()
	a := Application{Definition: agentdata.Agent{Tools: []string{"write"}}, Config: config.Config{FilePolicy: &config.FilePolicy{WriteAllow: []string{"src/content/**"}}}}
	list := a.BuildTools(runtime.ToolBuildOptions{Workspace: workspace})
	require.Len(t, list, 1)
	allowed, _ := json.Marshal(map[string]string{"path": "src/content/test.md", "content": "test"})
	result, err := list[0].Execute(context.Background(), allowed, nil)
	require.NoError(t, err)
	require.False(t, result.IsError)
	denied, _ := json.Marshal(map[string]string{"path": "src/components/test.tsx", "content": "test"})
	result, err = list[0].Execute(context.Background(), denied, nil)
	require.True(t, err != nil || result.IsError)
}

func TestBusinessFilesStayInWorkspace(t *testing.T) {
	a := Application{Definition: agentdata.Agent{Tools: []string{"read", "write"}}}
	for _, tool := range a.BuildTools(runtime.ToolBuildOptions{Workspace: t.TempDir()}) {
		input, err := json.Marshal(map[string]string{"path": t.TempDir() + "/outside.txt", "content": "should not escape"})
		require.NoError(t, err)
		result, err := tool.Execute(context.Background(), input, nil)
		require.True(t, err != nil || result.IsError)
	}
}
