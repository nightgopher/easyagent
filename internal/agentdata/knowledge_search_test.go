package agentdata

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSearchKnowledgeMatchesPathAndMultiTermORFallback(t *testing.T) {
	ctx := context.Background()
	store := New(t.TempDir())
	root := t.TempDir()

	require.NoError(t, os.MkdirAll(filepath.Join(root, "issues"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "docs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "issues", "proxy-timeout.md"), []byte("# 代理超时排查\n\n记录一次连接失败的原因。"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "docs", "roadmap.md"), []byte("# 学习路线\n\n包含 Go 和分布式系统的总结。"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "docs", "guide.md"), []byte("# 索引规范\n\n说明文档结构。"), 0o600))

	src, err := store.SaveSource(ctx, KnowledgeSource{
		Name:        "agent-lessons",
		Path:        root,
		Directories: []string{"issues", "docs"},
	})
	require.NoError(t, err)

	// 1. Directory/path query ("issues") matches even when body/title doesn't contain "issues".
	pathHits, err := store.SearchKnowledge(ctx, src.ID, "issues", 10)
	require.NoError(t, err)
	require.Len(t, pathHits, 1)
	require.Equal(t, "issues/proxy-timeout.md", pathHits[0].Path)

	// 2. Multi-term query where no doc matches all terms falls back to OR ranked by match count.
	orHits, err := store.SearchKnowledge(ctx, src.ID, "学习路线 总结 导航", 10)
	require.NoError(t, err)
	require.NotEmpty(t, orHits)
	require.Equal(t, "docs/roadmap.md", orHits[0].Path)
}

func TestSearchAgentKnowledgeReturnsUpToTenHitsPerSource(t *testing.T) {
	ctx := context.Background()
	store := New(t.TempDir())
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "notes"), 0o755))
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("note-%02d.md", i)
		require.NoError(t, os.WriteFile(filepath.Join(root, "notes", name), []byte(fmt.Sprintf("# 笔记 %d\n\n公共关键词测试", i)), 0o600))
	}
	src, err := store.SaveSource(ctx, KnowledgeSource{
		Name:        "notes",
		Path:        root,
		Directories: []string{"notes"},
	})
	require.NoError(t, err)
	ag, err := store.SaveAgent(ctx, Agent{
		Name:         "知识库助手",
		Instructions: "检索知识库",
		Knowledge:    []KnowledgeBinding{{SourceID: src.ID, Access: "read"}},
	})
	require.NoError(t, err)

	hits, err := store.SearchAgentKnowledge(ctx, ag.ID, "公共关键词")
	require.NoError(t, err)
	require.Len(t, hits, 10)
}
