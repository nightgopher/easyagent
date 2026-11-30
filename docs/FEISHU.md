# 飞书接入

飞书桥接通过 WebSocket 长连接收取消息，再调用 EasyAgent 核心的 HTTP / SSE 接口，卡片随生成过程更新。支持本机 serve 进程内桥接，以及独立的 `easyagent-bridge` 托管进程。核心服务运行、桥接运行和飞书已连接需要分别核验。

## 此 Mac / 非托管主机

连接此 Mac 后，在桌面「设置 → 飞书机器人」扫码绑定，并确认保存凭据，再点击启动/重启桥接。轮询扫码状态不会自动保存；服务接口 `POST /settings/feishu/bridge/restart` 使用已保存的本机凭据启动桥接，不需要另开终端。

`GET /settings/feishu` 的 `local_mode:true`、`bridge.running` 和可选 `bridge.error` 用于查看进程内桥接状态。管理接口仍要求显式服务令牌，桌面托管核心自动提供。桥接随 serve 退出，重新启动核心后需再次启动桥接；需要独立常驻时使用下方 systemd 部署。托管主机使用自建应用凭据与配对，不走扫码注册。

## macOS 常驻桥（launchd）

桌面进程内桥随 serve 退出、需要每次手动启动；需要开机自启与崩溃自愈时，用 launchd 常驻独立桥。模板见 [deploy/launchd/com.hwj.easyagent-bridge.plist.example](../deploy/launchd/com.hwj.easyagent-bridge.plist.example)：

1. 把模板复制到 `~/Library/LaunchAgents/com.hwj.easyagent-bridge.plist`，替换二进制路径、`PI_AGENT_URL`（核心地址）与 `EA_SERVER_API_KEY`（服务令牌）三个占位。
2. 应用凭据默认读取 `$EA_HOME/feishu-credentials.json`（即 `~/.easyagent/`），`/feishu setup` 或桌面扫码保存后无需再配置；owner 绑定与路由文件同目录。
3. 加载：`launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.hwj.easyagent-bridge.plist`；卸载用 `bootout`。日志在 `~/.easyagent/bridge.log`。
4. **同一份应用凭据不要同时跑桌面进程内桥与本桥**：两端都会收到 WebSocket 消息并重复回复。

## 网页配置（托管部署）

按 [迷你主机部署](MINI_DEPLOY.md) 配好 core / bridge 两个 systemd 用户服务。核心配置需要：

```dotenv
EA_SERVER_API_KEY=your-agent-server-key
EA_FEISHU_ENV_FILE=/home/q/.config/easyagent/feishu.env
FEISHU_OWNER_STATE_FILE=/home/q/.config/easyagent/feishu-owner.json
```

将示例中的用户名与路径换成实际值。`EA_FEISHU_ENV_FILE` 必须对应桥接服务的 EnvironmentFile；桥接使用相同的 owner 状态路径与核心 API 令牌。

在 Web「设置」填写 App ID / App Secret，点击“保存并重启桥接”。Secret 不回显，留空保留现有密钥；首次配置后 App ID 固定。更换机器人需要重新配置使用者绑定，不同应用的 open_id 不能直接复用。

管理 API 即使在本机也要求显式 Bearer 认证。`managed:false` 表示没有 systemd 托管，不代表本机桥接不可用；已有 owner 绑定不会被自动修改。

## 手动运行

`make build` 构建核心与桥接。先启动核心，再为桥接设置：

```dotenv
FEISHU_APP_ID=cli_your-app-id
FEISHU_APP_SECRET=your-app-secret
PI_AGENT_URL=http://127.0.0.1:8080
EA_SERVER_API_KEY=your-agent-server-key
# 可选：显式配置已授权账号，否则使用首次配对。
# FEISHU_OWNER_OPEN_ID=ou_your-open-id
# FEISHU_OWNER_STATE_FILE=/absolute/path/feishu-owner.json
# 可选：用户发来的图片和文件保存到各会话工作区下的这个目录。
# FEISHU_INBOX_DIR=.scratch/inbox
```

未设置 `FEISHU_INBOX_DIR` 时保留旧行为：图片保存在系统临时目录，文件类消息被忽略；临时目录在工作区之外，默认文件工具读不到。设置后，图片和文件落到 `<会话工作区>/<FEISHU_INBOX_DIR>`，消息里带上保存路径。目录必须位于有效绝对工作区内，拒绝绝对路径、`..`、控制字符和符号链接；配置不安全或没有工作区时不退回临时目录。每个文件使用唯一私有文件名，清理展示文件名中的危险字符，不覆盖已有文件；单资源上限 50 MiB、下载超时两分钟，失败清除部分文件，不将图片占位当成有效素材。仍需部署侧的总空间配额和清理策略，这些预检查不等同于 OS 沙箱。

将这些值放入专用文件后，用 `EA_ENV_FILE=/absolute/path/feishu.env ./bin/easyagent-bridge` 启动。也可通过交互入口 `/feishu setup` 配置凭据。飞书应用侧需启用机器人能力、相应消息权限及长连接事件订阅，并发布可用版本；配置信息以实际应用控制台为准。

预注册内置应用的浏览器授权流程（当前无入口调用）需要额外设置 `FEISHU_BUILTIN_APP_SECRET`；原随源码发布的密钥已移除并轮换，常规使用自建应用凭据或扫码注册即可。

### 终端扫码配置

在 TUI 输入 `/feishu setup` 后，程序暂时让出终端，先选择授权方式：

- `1` 或直接回车：显示黑白二维码，用手机飞书扫码；不会打开浏览器。
- `2`：明确选择在当前主机打开浏览器。打开失败或超时后仍可复制链接到其他设备授权。
- `3`：仅显示链接，适合 SSH、无桌面服务器或终端宽度不足以展示二维码的环境。
- `0` 或 Ctrl+C：取消配置并返回会话，不覆盖已有凭据。

也可直接输入 `/feishu setup --qr`、`/feishu setup --link` 或 `/feishu setup --browser`。授权链接始终可以复制到另一台设备；仅 `--browser` 会调用本机浏览器。初始化、等待扫码和凭据验证期间均可按 Ctrl+C 取消，取消后可重新运行配置或继续聊天。此引导不需要安装终端图片插件；二维码使用固定黑白配色的文本块绘制，须保持每行完整，不折行。

## 看门狗：巡查用户自己的新消息

长连接只覆盖「发给机器人」的消息。别人发给用户本人的私聊没有推送通道，由 `easyagent watch serve` 用 lark-cli 用户身份低频巡查，也可按群会话 ID 指定群、有事才唤醒会话。桥接跑在核心进程内时，看门狗把任务托付给桥接（`POST /feishu/relay`），处理过程与结果由扫码绑定的机器人以带标题栏的流式卡片发到主人私聊，可直接回复、审批；桥接不可用时保留当前批次，恢复后重试。lark-cli 只读收件箱，不会代替绑定的机器人发消息。配置、安全边界与部署见 [lark 看门狗](LARK_WATCH.md)。

## 首次配对

未预置 owner 时，在网页设置按需查看私聊配对指令，**只私聊目标机器人**发送。配对码单次有效且有截止时间，不要把旧截图或文档中的码作为当前凭据。配对前不执行开发指令；完成后只接受绑定账号的操作，配对状态独立持久化。

如果已经配对，刷新设置页确认状态。不要为解决回复问题删除配对文件或关闭身份校验。

## 工具权限与手机审批

飞书新会话默认「完全权限」，普通工具无需批准。桌面「设置 → 工具权限」或「飞书机器人」以及 Web 设置页可把飞书默认权限改为「每次询问」。设置对新会话生效；发送 `/new` 使用新默认值。已有会话保存自己的权限选择，重启后继续保留；升级前未保存过权限的旧会话在首次飞书请求时采用飞书默认值。

询问模式下，机器人向**已配对使用者的私聊**发送审批卡片，可在手机飞书里选择「允许一次」或「拒绝 / 跳过」。群聊进度不包含命令详情或工具参数。应用的长连接回调订阅需启用 `card.action.trigger`（卡片回传交互），并发布生效；按钮格式使用 [飞书卡片 JSON 2.0 回调协议](https://open.feishu.cn/document/feishu-cards/card-json-v2-components/interactive-components/button)。

审批绑定当前使用者、原始卡片消息和核心的会话 / run / confirmation。过期、重复点击与任务取消不会执行工具；两分钟未批准会拒绝并更新卡片。卡片发送失败也不会自动放行。问题工具始终需要用户填写回答，可在私聊卡片提交；「完全权限」不替代用户回答、MCP 信任或工作区路径限制。

桌面需连接**飞书桥接所连接的同一运行主机**，才能看到对应会话和审批；桌面会自动刷新其他入口创建的会话，打开会话也能处理同一个请求。

## 排错

| 现象 | 检查方向 |
|---|---|
| bridge active 但机器人无响应 | 检查飞书 WebSocket 连接日志、应用发布状态、消息事件与权限 |
| 提示未授权 / 无法配对 | 是否私聊目标应用、是否为当前有效配对码、core 与 bridge 是否使用同一 owner 文件 |
| 配对成功但对话请求失败 | `PI_AGENT_URL` 是否可达、服务令牌（`EA_SERVER_API_KEY`，兼容 `EA_API_KEY`）是否与核心一致、模型服务是否正常 |
| 卡片只有状态或文字很慢 | 分别检查核心 SSE 首个文本事件、工具耗时和飞书卡片更新；不能只按总耗时判断模型卡顿 |
| 富文本消息无法解析 | 保留消息结构和错误日志用于回归测试；避免在日志中泄漏凭据或私聊内容 |

文本与富文本由桥接解析；无法支持的消息应返回明确说明，不将解析失败占位文本当成用户任务。流式卡片首次内容尽早发送，后续合并短时间内更新，结束时写入最终状态。卡片显示“已完成”不应替代真实回答。

普通入站消息按 App ID 与飞书消息 ID 生成稳定 `request_id`，重复投递和桥接重启后仍复用核心受理凭据，避免重复执行工具；该保证依赖核心的数据目录与请求记录保留，不是跨多个核心进程的互斥。系统生成的后续任务没有入站消息身份，会创建新请求。模型切换可直接使用 `/models` 中的完整 ID（含斜杠）；不存在的模型会立即报错，失败卡片显示错误摘要。

```bash
systemctl --user status easyagent-core.service easyagent-bridge.service
journalctl --user -u easyagent-bridge.service -n 80 --no-pager
curl -fsS http://127.0.0.1:8080/health
```

自启动需 enable 两个用户服务，并为运行账号启用 linger；具体安装与更新步骤见 [部署运维](MINI_DEPLOY.md)。
