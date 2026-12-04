# 知识内化：从知识来源到 Agent 记忆的蒸馏转化

状态：设计提案（2026-12-03，讨论中，未实施）。

## 背景与问题

在「记忆与知识」体系中，EasyAgent 已经支持两类数据及其单向流转：

| 形态 | 存储与位置 | 特征 |
|---|---|---|
| 知识来源（左） | 磁盘 Markdown + `knowledge_documents` / `knowledge_fts` / 可选向量索引 | 权威原文、体量大、可被多个 Agent 共享、按需检索 |
| Agent 记忆（右） | `agents.sqlite` 的 `agent_memories` + `memory_fts` | 归属单个 Agent、高密度（`key ≤ 120` 字、`content ≤ 4000` 字）、按 `scope`（`agent`/`workspace`）生效 |

当前已实现 **右 → 左** 的流转：`PublishMemory`（`internal/agentdata/publish.go`，`POST /agents/{agent}/memories/{memory}/publish`），允许用户将 Agent 积累的零散记忆经人工整理后发布为知识来源中的 Markdown 文档。

但目前缺少 **左 → 右** 的显式转化路径：
- 新建一个领域专家（如 Go 代码审查专家、网关运维专家）时，即使绑定了 `agent-lessons` 等知识来源，核心红线与经验仍停留在长篇文档里，依赖运行时临时检索命中，容易遗漏；
- 同一份知识来源面向不同角色（开发 / 运维 / 审阅）的关注点不同，缺乏按角色消化后的高密度工作记忆；
- 用户只能手动把文档里的要点一条条抄进 `Agent 记忆`，成本高且原文更新后容易过时。

**反模式界定**：左 → 右不是把 Markdown 原文复制粘贴进 `agent_memories`。直接搬运会制造双份事实源、迅速撑爆记忆条数、稀释真正有用的偏好与约束，并在原文修改后产生静默漂移。

## 定位与设计原则

将左 → 右定义为 **知识内化（Knowledge Distillation / Onboarding）**：由一个只读、受限的蒸馏流程，站在目标 Agent 的角色定位（`Agent.Instructions`）与现有记忆视角，研读选定知识来源，提炼出少量高密度、可执行的候选记忆提案。

遵循四条原则：

1. **镜像安全边界（人工确认门）**
   与右 → 左的 `PublishMemory` 对称：蒸馏过程**不直接写入** `agent_memories`，只产出结构化提案列表；用户在界面审阅、勾选或微调后，经 Owner API 批量写入。普通对话中的模型不能静默触发批量内化，避免文档中的提示注入被直接固化为长期记忆。
2. **高密度、反膨胀**
   默认单次产出 3–10 条高复用约束、决策或索引，拒绝复述长篇背景。蒸馏时注入目标 Agent 的现有记忆摘要，优先提议更新/合并而非重复新建，天然复用 `SaveMemory` 按 `(agent_id, scope, workspace, key)` upsert 与 `version` 乐观锁。
3. **可溯源与漂移感知**
   复用 `knowledge_documents(source_id, path, stamp)` 的既有文档指纹，记录每条内化记忆引用的原文路径与当时 `stamp`。当磁盘原文更新或被删除时，在界面标出「原文已更新 / 原文已移除」，支持按需重新内化，不静默覆写用户改过的记忆。
4. **守住 SDK 边界**
   所有状态、蒸馏编排与接口留在 `internal/`（应用层），不进入 `sdk/`，保持 `sdk/` 零领域知识。

## 典型场景

1. **新 Agent 岗前入职学习**：新建专家后，指定一个知识来源（如 `agent-lessons` 的 `issues/`、`docs/`），一键生成 5–10 条与该专家职责强相关的踩坑红线和检查清单，审阅后入库。
2. **一源多视角**：同一份架构与运维知识库，面向“编码专家”蒸馏出代码规范与禁区，面向“运维专家”蒸馏出部署路径、回滚步骤与排查顺序。
3. **原文变更后的增量复训**（二期）：检测到已有记忆引用的文档 `stamp` 发生变化时，仅针对变更文档发起局部重蒸馏，生成更新/废弃提案。

## 数据模型设计

基于现有 `internal/agentdata/`（`agents.sqlite`）做最小增量扩展，不破坏既有表结构与兼容语义。

### 1. `agent_memories.source_kind` 扩展

现有 `source_kind` 取值为 `"user"` 与 `"agent"`；新增 `"knowledge"` 表示经知识内化提案确认写入的记忆。`SaveMemory` 仍由调用方（服务端 Owner API）绑定所有权与来源，不信任模型传入字段。

### 2. 新增溯源关联表 `agent_memory_sources`

一条蒸馏记忆可能综合 1–3 篇原文，采用独立关联表比在 `agent_memories` 中加单列更自然，且随记忆删除自动清理：

```sql
CREATE TABLE IF NOT EXISTS agent_memory_sources (
  memory_id  TEXT NOT NULL REFERENCES agent_memories(id) ON DELETE CASCADE,
  source_id  TEXT NOT NULL,
  doc_path   TEXT NOT NULL,
  doc_stamp  TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (memory_id, source_id, doc_path)
);
CREATE INDEX IF NOT EXISTS memory_sources_doc ON agent_memory_sources(source_id, doc_path);
```

### 3. 漂移状态派生（只读计算）

查询 `GET /agents/{agent}/memories` 时，对 `source_kind = "knowledge"` 的记忆关联 `agent_memory_sources` 与 `knowledge_documents`（先不强制触发全盘扫描，使用现有索引表，刷新索引后自然更新），派生只读字段：

- `sources`: `[{source_id, source_name, path, stamp, status}]`，其中单篇 `status` 为：
  - `fresh`：文档存在且 `knowledge_documents.stamp == doc_stamp`
  - `stale`：文档存在但 `stamp` 已变化
  - `missing`：知识来源已移除/禁用，或该文档路径已不存在
- `source_status`（聚合态）：任一 `missing` → `missing`；否则任一 `stale` → `stale`；否则 `fresh`。

旧客户端忽略新增字段即可，保持向后兼容。

## 蒸馏执行设计

### 输入与前置校验

一次蒸馏请求包含：
- `agent_id`：目标 Agent（必须存在、未禁用，且 `memory_enabled == true`）
- `source_id`：知识来源（必须存在、未禁用）
- `directories` / `paths`（可选）：限定子目录或具体文档路径，须通过现有 `documentAllowed` 校验，防止越界与符号链接逃逸
- `scope`：`agent`（默认）或 `workspace`（选择 `workspace` 时要求目标 Agent 已绑定 `Workspace`）
- `focus`（可选，最多 500 字）：用户补充的学习重点（例如“重点提取发布校验与回滚红线”）
- `max_items`（可选，默认 8，上限 15）：限制单次提案条数

**权限边界**：
- 目标 Agent 须具备该知识来源的读权限绑定（`AgentSource(ctx, agentID, sourceID, false)`）；若未绑定，界面可提示用户先为该 Agent 勾选对应知识来源，避免把未授权知识静默灌入受限私有专家（带 `PrivateTemplateID` 的专家沿用其既有严格隔离策略）。

### 蒸馏执行者与工具约束

复用核心 LLM / Agent 单次运行管线，但对蒸馏会话施加严格约束：
- **工具白名单**：仅提供只读知识读取/检索能力（复用 `SearchKnowledge` 与受控文档读取），**禁用** `bash`、`write`、`memory_save`、`publish`、MCP 与联网工具。
- **输入预算**：设定硬上限（例如单次最多读取 30 篇文档、总正文预算 ≤ 120 KiB，与 `semantic.go` 的有界配额思路一致）；超出范围时先按 `focus`/Agent 角色做关键词或语义初筛，并向用户明确报告“共扫描 N 篇，已研读 M 篇”。
- **上下文组装**：
  1. 目标 Agent 的 `Name` 与 `Instructions`（决定提炼视角）；
  2. 目标 Agent 在目标 `scope` 下的现有记忆列表（仅 `id`、`key`、`version` 与摘要，供去重、合并更新或标记过时）；
  3. 选定知识文档正文（带 `source_id`、`path`、`stamp`）；
  4. 严格结构化输出格式要求。

### 提案输出结构

```json
{
  "run_id": "distill-uuid",
  "scanned_docs": 18,
  "read_docs": 12,
  "proposals": [
    {
      "proposal_id": "p1",
      "action": "create",
      "key": "发布前资产清单与校验规则",
      "content": "...",
      "scope": "agent",
      "reason": "目标 Agent 负责发版审查，原文 issues/release-check.md 明确了 3 项必检项",
      "citations": [
        { "source_id": "agent-lessons", "path": "issues/release-check.md", "stamp": "..." }
      ],
      "target_memory_id": "",
      "expected_version": 0
    }
  ]
}
```

`action` 支持三种动作：
- `create`：新增一条记忆；
- `update`：更新既有记忆（必须携带 `target_memory_id` 与 `expected_version`，界面展示变更前后对比）；
- `deprecate`：建议移除或标记过时的既有记忆（同样需用户勾选确认）。

所有提案字段在返回前经服务端校验：`key` / `content` 长度合法、引用的 `citations` 必须真实属于本次读取过的文档集合（过滤模型幻觉编造的路径）。

## HTTP API 草案

沿用 `internal/server/server.go` 现有 `/agents/{agent}/memories` 路由风格，全部受既有 API 认证保护：

| 方法与路径 | 说明 |
|---|---|
| `POST /agents/{agent}/memories/distill` | 发起一次知识内化蒸馏，支持 `context` 取消；返回 `proposals`、扫描统计与引用的 `stamp` 快照 |
| `POST /agents/{agent}/memories/distill/apply` | 批量应用用户审阅后的提案（支持编辑后的 `key`/`content`）；事务内按 `expected_version` 校验并发冲突，写入 `agent_memories` 与 `agent_memory_sources` |
| `GET /agents/{agent}/memories` | 既有接口增强：返回 `sources` 与 `source_status`（`fresh` / `stale` / `missing`） |

说明：若知识文档较多、蒸馏耗时可能超过单次 HTTP 舒适等待时间（例如 30–60 秒），`POST /agents/{agent}/memories/distill` 也可在实现期评估改为 SSE 进度事件流（复用项目既有 SSE 约定，实时展示“正在读取文档 4/12 → 正在提炼提案”），避免界面长时间无反馈。

## 界面交互设计

### 桌面端（MyGo `desktop-native/`）与 Web（`internal/web/`）

1. **触发入口**
   - 「记忆与知识 → 知识来源」卡片：在「浏览与检索」旁新增 **「内化到记忆」** 按钮；点击后弹出配置窗，选择目标 Agent、目录/文档范围、作用域与可选学习重点。
   - 「记忆与知识 → Agent 记忆」页签：顶部增加 **「从知识来源学习」** 快捷入口；对标记为 `stale` 的记忆条目显示「原文已更新」标签及「重新内化」快捷操作。
2. **提案审阅界面**
   - 展示本次扫描/研读统计（如“已研读 12 篇文档，提炼 6 条建议”）。
   - 提案按 `新增` / `更新` / `建议清理` 分组，默认勾选；每条卡片支持：
     - 直接编辑 `key` 与 `content`；
     - 展开查看 `reason` 与引用的原文路径（可一键预览原文）；
     - `update` 项展示旧内容与新内容对比。
   - 底部操作：「写入已选（N 条）」与「取消」；写入时若发生版本冲突，逐条回报不静默覆盖。

## 安全与边界

- **防提示注入固化**：文档内容在蒸馏提示词中被显式包裹为不可信数据块；且最终写入必须经过人类审阅确认，不提供绕过审阅的自动写入开关。
- **不污染知识源原文**：蒸馏全过程对磁盘目录严格只读（`os.OpenRoot` + `documentAllowed`）。
- **私有专家隔离**：受限私有专家不放宽知识源绑定校验，也不把其他 Agent 的私有记忆混入蒸馏上下文。

## 非目标（首期不做）

- 无人值守的全自动写入（即使未来接入定时任务，也只产出待审阅提案，落入统一收菜/待验收队列）。
- 跨主机的记忆自动同步。
- 面向外部第三方文档平台（如飞书云文档、Notion）的直接抓取——统一先落地为本地知识来源，再由本机制内化。

## 分阶段实施与验证计划

1. **Phase 1：数据层与蒸馏 API（后端闭环）**
   - `internal/agentdata`：新增 `agent_memory_sources` 表、溯源写入/查询、漂移状态计算与单测。
   - `internal/server` 与蒸馏编排模块：实现 `distill` 与 `distill/apply` 接口、引用真实性校验、并发版本冲突处理。
   - 验证：使用 scripted mock 模型覆盖新增/更新/去重/幻觉引用拦截/原文变更变 `stale` 全路径（零 token，`go test ./...` 绿）。
2. **Phase 2：桌面端与 Web 审阅 UI**
   - 在「知识来源」与「Agent 记忆」两个页签接入入口、进度反馈、提案审阅与溯源状态展示。
   - 验证：使用真实 `agent-lessons` 样本跑一次端到端内化、修改原文后验证 `stale` 标记与重新内化。
3. **Phase 3：增量复训联动（可选）**
   - 与持久化定时任务 / 个人指挥台「待验收」队列对接：知识源更新后自动生成提案卡片等待用户批量收菜。

## 待定问题

- **蒸馏执行形态**：首期 `POST /agents/{agent}/memories/distill` 采用同步 HTTP（带取消）还是 SSE 进度流？倾向 SSE 进度流，交互上能直接复用现有流式渲染且避免大目录超时。
- **提案是否持久化**：首期提案是留在前端弹窗内存里一次确认即焚，还是落表支持“稍后继续审阅”？如果计划和 Phase 3 的“待验收/收菜”统一，建议 Phase 1 即预留轻量提案持久化结构，或在 Phase 3 接入 `WorkItem` 时统一承载。
