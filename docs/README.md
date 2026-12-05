# EasyAgent 文档

使用说明以当前源码为准。项目定位见 [项目首页](../README.md)，Web 产品与视觉约定见 [PRODUCT.md](../PRODUCT.md) 和 [DESIGN.md](../DESIGN.md)。

## 按场景快速直达

| 你想做什么 | 推荐阅读 |
|---|---|
| 首次安装桌面端、连接模型或 EasyGateway | [桌面客户端](DESKTOP.md) → [配置](CONFIG.md) |
| 了解管家、专家市场、知识库语义检索、动态工作流与跨主机代码接力 | [桌面客户端](DESKTOP.md#核心功能一览) |
| 手机扫码远程控制电脑上的 EasyAgent | [扫码远程访问](RELAY_ACCESS_DESIGN.md) |
| 接入飞书机器人或 MCP 工具 | [飞书](FEISHU.md) · [MCP](MCP.md) |
| 在迷你主机 / Linux 服务器常驻部署与安全加固 | [迷你主机部署](MINI_DEPLOY.md) · [安全模型与部署加固](SECURITY_MODEL.md) |

## 使用与运行

| 文档 | 内容 |
|---|---|
| [配置](CONFIG.md) | 模型、环境变量、文件访问策略、可选凭证脱敏与认证 |
| [桌面客户端](DESKTOP.md) | 安装上手、管家与专家、知识库、动态工作流、跨主机代码接力（`/handoff`）、语音朗读、本地/远程连接与构建 |
| [扫码远程访问](RELAY_ACCESS_DESIGN.md) | 手机配对、端到端 TLS、中继部署与限制 |
| [Android 手机端](../mobile-native/README.md) | APK 安装、远程连接、原生 Android 构建与限制 |
| [MCP](MCP.md) | 传输、用户/项目配置、工具信任与 OAuth |
| [技能市场](SKILL_MARKET.md) | 浏览、安装与卸载官方技能市场技能 |
| [飞书](FEISHU.md) | 网页配置、长连接、首次配对、故障定位 |
| [安全模型与部署加固](SECURITY_MODEL.md) | 威胁模型、安全边界、可选凭证脱敏、systemd/容器隔离、HTTPS 反向代理 |
| [Substrate 沙箱部署探索](SUBSTRATE.md) | 作为 Substrate Actor 运行：企业级形态参照、实操路径与踩坑实录 |
| [迷你主机部署](MINI_DEPLOY.md) | 自动更新、systemd 自启动、健康检查与回滚 |
| [版本与发布](RELEASING.md) | tag、版本说明、发布校验与安装完整性 |
| [API](API.md) | 对话、流式事件、会话和管理接口 |

## 开发与设计

- [架构](ARCHITECTURE.md)：源码分层、数据流和公共 SDK。
- [工具发现与按需加载](decisions/tool-discovery.md)：工具分层、本地搜索、会话恢复和 Skills 边界。
- [核心机制](INTERNALS.md)：工具生命周期、确认门、循环检测、双层压缩与事件流。
- [贡献指南](CONTRIBUTING.md)：本地验证、PR、合并及分支清理。
- [Worktree 开发指南](WORKTREES.md)：并行任务隔离、会话提交纪律与收尾清理。
- [SDK 边界](decisions/sdk-extraction.md)、[Skills 与 Application](decisions/skills-vs-application.md)、[移除 LSP 工具](decisions/remove-lsp-tools.md)、[下线音乐应用](decisions/remove-music-application.md)：仍适用的设计取舍。初代静态工作流引擎的取舍记录见 `decisions/workflow-engine.md`（已于 2026-10 退役，现已由新版动态工作流 `/workflow` 取代，见 [桌面客户端](DESKTOP.md#动态工作流)）。
- [个人指挥台](decisions/personal-command-center.md)：目标、结果与设备调度的产品方向（讨论中，未实施），交互原型见 [prototypes/personal-command-center](prototypes/personal-command-center/README.md)。

## 历史调研

[research/](research/) 和 [references/](references/) 保存外部项目分析与技术资料，仅反映各文档记录时的版本；其中的路径、功能比较和计划不代表 EasyAgent 当前实现，也不作为操作指令。当前接入方式请查阅上面的使用文档。

过时的执行计划、重复能力快照和已失效路线图已移出当前目录树。需要追溯时使用 Git 历史，例如 `git log --all -- docs/archive`，不再为被删除文件创建空的归档跳转页。

## 维护规则

- 改动用户可见行为、配置、API 或部署流程时，同时更新对应文档与示例。
- 一项事实保留一个主要说明入口，其他文档链接引用，避免重复维护能力清单和路线图。
- 删除失效文档时修复入口与相对链接；有价值的历史研究明确标注时效。
- 示例不得包含真实密钥、已使用的配对码或个人运行凭据。
- 文档验证以源码、可运行示例和检查结果为依据，不把旧方案中的“计划完成”当成事实。
