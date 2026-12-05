package commands

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nightgopher/easyagent/sdk/slashcmd"
)

func registerHandoff(registry *slashcmd.Registry) {
	registry.Register(slashcmd.Command{
		Name:        "handoff",
		Description: "生成结构化交接文档，便于切换设备或新会话无缝继续（/handoff [下一步重点]）",
		Handler: func(ctx slashcmd.Context, args string) (slashcmd.CommandResult, error) {
			return slashcmd.CommandResult{
				ShouldQuery: true,
				QueryPrompt: buildHandoffPrompt(ctx, args, time.Now()),
			}, nil
		},
	})
}

func buildHandoffPrompt(ctx slashcmd.Context, args string, now time.Time) string {
	focus := strings.TrimSpace(args)
	host, _ := os.Hostname()
	workspace := ""
	if ws, ok := ctx.Session.(interface{ Workspace() string }); ok {
		workspace = strings.TrimSpace(ws.Workspace())
	}

	var b strings.Builder
	b.WriteString("请把当前会话整理成一份高密度、可直接交给另一台设备或新会话继续执行的「交接文档（Handoff Document）」，直接用 Markdown 输出正文（不要写入工作区文件）。\n\n")
	b.WriteString("严格遵守以下要求：\n")
	fmt.Fprintf(&b, "1. **开头注明生成时间与来源环境**：写明时间 `%s`", now.Format("2006-01-02 15:04 MST"))
	if host != "" {
		fmt.Fprintf(&b, "、来源主机 `%s`", host)
	}
	if workspace != "" {
		fmt.Fprintf(&b, "、原工作区 `%s`", workspace)
	}
	b.WriteString("，并明确提醒下一任 Agent：「以下事实仅在生成时成立，目标设备路径或远端状态可能已变化，动手前必须先核实当前分支、git status、文件与 PR/Issue 状态」。若当前存在未推送（unpushed）的本地提交或未提交改动，必须显式注明这些变更目前仅存在于来源主机，跨设备继续前需先 push 或通过 git bundle / patch 迁移。\n")
	b.WriteString("2. **只引用不重复**：已在代码、Commit、PR、Issue、文档或 diff 中的内容只写路径、Commit Hash 或 URL，不要把大段日志或代码原文再抄一遍。\n")
	b.WriteString("3. **严格脱敏**：隐藏或移除所有 API Key、Token、密码、内部凭据和个人隐私信息，绝不输出明文密钥。\n")
	b.WriteString("4. **建议技能**：增加「建议加载技能」一节，列出下一任会话建议使用的技能名称（如无则注明无）。\n")
	b.WriteString("5. **结构清晰**：建议按以下小节组织：`## 交接背景与目标`、`## 当前进展与已验证结论`、`## 关键引用（分支 / Commit / 路径 / PR）`、`## 未完成事项与下一步`、`## 建议加载技能`。\n")
	if focus != "" {
		b.WriteString("\n**下一会话重点目标（请围绕此目标定向裁剪交接内容）：**\n")
		b.WriteString(focus)
		b.WriteString("\n")
	}
	return b.String()
}
