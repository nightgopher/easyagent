# lark 看门狗（easyagent watch）

飞书机器人长连接只能收到「发给机器人」的消息；**别人发给用户本人的私聊、审批待办**没有任何推送通道。看门狗补上这块：用 lark-cli 的用户身份廉价轮询主人的单聊，发现新消息才唤醒 EasyAgent 会话，让管家按技能规则处理（能直接回的直接回，拿不准的先请示），并把结果以机器人身份转达给主人。

设计原则沿用「没事不叫醒 Agent」：轮询本身不调模型（每轮只是几次 lark-cli 读），模型只在真有新消息时醒来一次。

## 与桥接的分工

| 通道 | 机制 | 覆盖 |
| --- | --- | --- |
| easyagent-bridge | 飞书长连接推送 | 用户↔机器人对话、机器人所在群、卡片回调 |
| easyagent watch | lark-cli 用户身份轮询 | 用户本人的单聊，以及按会话 ID 指定的群新消息（不含审批） |

两者互不替代：桥接管「用户找管家」，看门狗管「管家管用户的收件箱」。

## 工作方式

1. 启动时用 `contact +get-user` 识别主人身份，首次巡查只建立基线，不因已有消息触发任务。lark-cli 不参与选择发件机器人。
2. 每个轮询周期：列出主人单聊并加入配置的群（机器人会话与显式排除的会话不巡查），逐会话读最新几条，按会话内单调递增的 `message_position` 与上次位点比较。
3. 有新消息（排除主人自己发的与已删除的）才托付一次任务：`POST /feishu/relay`（带稳定 request_id，同一批消息重试不会重复执行）。核心进程内的飞书桥接以 `larkwatch` 渠道运行任务，由**扫码绑定的机器人**在主人平时对话的私聊里发流式卡片：青色标题栏「🐕 看门狗 · N 条新消息」，正文先列出谁说了什么，再是管家的处理过程与结果。审批卡片、`send_message` 播报和卡片按钮都走桥接现成链路，主人可以直接在同一个对话框里回复、接着聊。核心受理即返回，卡片在后台更新到任务结束；会话忙时由桥接改走插话。
4. 桥接不可用时，看门狗保留一个待发批次，使用相同的请求 ID 重试，不另行调用 `/chat` 或借 lark-cli 的机器人发文本。核心受理只表示开始处理，不是飞书送达回执。
5. 如果普通机器人能聊天、看门狗却提示待投递，请检查**看门狗所连核心**的飞书设置：核心须支持 `/feishu/relay`、运行进程内桥接，且有可投递的绑定路由。独立 `easyagent-bridge` 能回复私聊，不代表该核心可以借用它。若同一应用已经由独立桥接服务，不要再并行启动第二条长连接；应先安排桥接迁移，再验证普通对话与巡检通知。

### 图片消息

看门狗只处理本轮选中的独立图片消息。目标核心确认可通过已绑定的主人私聊投递、且目标会话模型明确支持视觉后，看门狗才用 **lark-cli 用户身份**读取原消息的图片资源，把图片作为该会话的附件交给模型，而不是让模型解读 `[Image: …]` 标识。卡片预览不展示资源密钥或原图。

每批最多取 4 张 PNG、JPEG 或 GIF，单张最多 4 MiB、合计最多 8 MiB。没有下载权限、图片不符合限制或目标模型不支持视觉时，只报告未能查看，不根据图片占位符猜测内容或判断是否需要回复。如果核心版本过旧、无法安全确认主人的投递路由，含图批次保留待发，不会借旧文本接口转投。混合图文批次仍可处理实际收到的文字和可见图片。附件属于目标会话，图片可能随该会话的消息发送给所选视觉模型；Jev 判断观察不接收图片内容。

## 安全边界

- 看门狗以**主人授权给 lark-cli 的用户身份**读取收件箱，只向配置的 EasyAgent 核心托付任务。通知只由核心绑定的机器人发出；看门狗不会通过 lark-cli 以用户或机器人身份发消息。被唤醒的 Agent 仍受其工具权限与审批设置约束。
- 机器人会话（含转达会话）恒不巡查，主人自己的消息不触发唤醒——看门狗不会把自己发的摘要当成新输入造成循环。
- 状态文件默认 `0600`，写在用户配置目录。待发期间，其中包含本批次的消息摘要及投递所需的提示词；不要把文件当成普通日志分享。

## 配置

环境变量（也可用同名 CLI flag，见 `easyagent watch --help`）：

| 变量 | 说明 | 默认 |
| --- | --- | --- |
| `EA_LARKWATCH_CORE_URL` | 核心 HTTP 地址（回退 `PI_AGENT_URL`、`http://127.0.0.1:8080`） | 同左 |
| `EA_SERVER_API_KEY` | 核心 Bearer 令牌（回退 `EA_API_KEY`） | 无 |
| `EA_LARKWATCH_SESSION_ID` | 要唤醒的会话 ID | **必填** |
| `EA_LARKWATCH_INTERVAL` | 轮询间隔（下限 10s） | `30s` |
| `EA_LARKWATCH_RUN_TIMEOUT` | 单轮巡查超时 | `10m` |
| `EA_LARKWATCH_STATE_FILE` | 位点状态文件 | `~/.config/EasyAgent/larkwatch-state.json` |
| `EA_LARKWATCH_GROUP_CHATS` | 要巡查的群 chat_id，逗号分隔；也可用 `--group-chats` | 无 |
| `EA_LARKWATCH_EXCLUDE_CHATS` | 不巡查的 chat_id，逗号分隔 | 无 |
| `EA_LARKWATCH_MAX_PER_WAKE` | 单次唤醒携带消息上限 | `5` |
| `EA_LARKWATCH_LARK_CLI` | lark-cli 可执行文件路径 | `lark-cli` |

前提：本机已安装 lark-cli 并完成用户身份登录（`lark-cli auth login`），会话 ID 可在核心数据目录的 `feishu-routes.json` 里查到（owner open_id → session_id）。

## 部署

### 在 CLI 设置并通过 systemd 常驻

在交互式 CLI 输入 `/watch`，或进入 `/config` →「飞书看门狗」，即可查看状态、设置核心地址、会话 ID 和轮询间隔，并启停独立的 `easyagent-cli-watch.service` 用户服务。会话 ID 留空时尝试从当前 `EA_HOME` 下的飞书路由自动发现；多个候选时需明确填写。服务使用创建时的 EasyAgent 可执行文件和 PATH，升级或移动二进制后应重新启动服务。重新保存设置后需要在面板中再次启动以应用。

此功能需要 Linux 的 systemd 用户服务、已安装并完成用户授权的 `lark-cli`，以及**独立运行的核心服务**。看门狗不会替你启动核心；核心也需要由服务管理器持续运行。CLI 配置保存在 `EA_HOME/cli-watch.json`，不与桌面端托管的看门狗共享开关。面板仅管理自己创建的同名用户服务，不覆盖其他服务。macOS 目前请使用桌面端的飞书设置或自行托管 `easyagent watch serve`。

CLI 用户服务的巡查位点保存在 `EA_HOME/cli-watch-state.json`。如果桌面与 CLI 同时巡查同一个收件箱，它们可能各自处理同一条消息，应只保留一个巡查实例。

如果核心要求认证，在 `EA_HOME/cli-watch.env` 中配置 `EA_SERVER_API_KEY=...`，并将文件权限设为 `0600`；此文件由用户自行创建，不在面板中展示令牌。进程环境、该环境文件中的看门狗变量优先于面板保存的配置。

SSH 断开后，systemd 用户服务能否继续运行取决于用户管理器是否保持运行。CLI 会检查 linger；未启用或无法确认时不会启动服务，避免误以为断线后会继续运行。需要由有权限的管理员执行 `loginctl enable-linger <用户名>` 后再启动。CLI 不会自动修改该系统设置，也不会自动启动核心服务，飞书授权仍需保持有效。可用 `systemctl --user status easyagent-cli-watch.service` 和 `journalctl --user -u easyagent-cli-watch.service` 排查状态。

```bash
# 前台试跑一轮（首跑只建基线，安全）：
easyagent watch once --session sess_xxx --core-url http://127.0.0.1:35157

# 常驻（systemd 用户服务示例，~/.config/systemd/user/easyagent-watch.service）：
#   [Service]
#   ExecStart=%h/.local/bin/easyagent watch serve
#   Environment=EA_LARKWATCH_CORE_URL=http://127.0.0.1:35157
#   Environment=EA_LARKWATCH_SESSION_ID=sess_xxx
#   Environment=EA_SERVER_API_KEY=...
#   Restart=on-failure 之外沿用 easyagent-core 的 linger 配置
systemctl --user enable --now easyagent-watch.service
```

系统级部署（deb 服务器形态）参考 `deploy/systemd/easyagent-watch.service`。

## Jev 判断观察

在桌面「模型服务 → 判断」或网页模型服务设置中可配置 System One 服务，并选择开启观察。**默认关闭**：开启即同意将被巡查消息的文字和显示名发送给所选服务及其上游；请先确认其数据处理政策。EasyGateway 可使用 `jev-1.13-free`，免费额度和可用性由上游决定。

观察仅在核心受理且待发批次的位点确认写入后进行，不代表飞书已经送达。重试投递或写盘不会重复观察；观察不另存消息副本，看门狗重启后恢复的旧批次只投递、不补观察。观察只记录不含消息正文的判断结果，不改变管家的任务或审批，不静默消息。服务失败、超时或额度用尽不会影响正常投递；判断是建议，不是授权或事实。观察异步执行，单次最多等待 25 秒；上一轮观察尚未完成时，新的观察可能被跳过，但不会影响消息投递。`watch once` 退出时会取消尚未完成的观察，不保证产生判断结果。桌面本机可在判断模型设置中查看当前进程内存日志中的最近结果，重启后不会保留；独立 CLI 的结果写在看门狗标准错误日志，systemd 服务可通过 `journalctl --user -u easyagent-cli-watch.service` 查看。手动静默、被过滤消息的持久队列和恢复重投尚未实现。

## 现有限制

- 群仅巡查显式填写的 chat_id；用户身份需要有权读取该群。桌面端在飞书设置的「指定巡查的群会话 ID」填写并保存，多个 ID 用英文逗号分隔。提示词要求管家只向主人汇报群消息，不向群内回复；实际工具权限仍由管家和审批设置控制。启动或更改设置会重新建立基线，停机期间的消息不会补处理；读取失败时查看日志。
- 审批待办、妙记产出等尚未纳入巡查源；后续可作为新的 source 接入同一框架。
- 已保存的待发批次可跨看门狗重启恢复；重试时核对原核心、目标会话和巡检用户，目标变化不会把旧私聊转给新目标。只保留一个待发批次，不是完整收件箱归档；待发期间后来到达、尚未被扫描的消息仍受每个会话最近 6 条的读取窗口限制。
