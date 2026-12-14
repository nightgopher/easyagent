# 配置

环境变量示例见 [`.env.example`](../.env.example)，配置实现见 [`sdk/config/config.go`](../sdk/config/config.go)。当前只读取 `EA_*` 名称，不再回退到 `PI_GO_*`；飞书桥接地址 `PI_AGENT_URL` 是仍在使用的独立变量。

## Magpie 网关

Magpie 是可选的 OpenAI Chat Completions 网关预设。首次配置可在网页「模型连接」、桌面端「模型服务」或 `easyagent login` 的 API Key 列表中选择。已有直连配置不会自动迁移。EasyAgent 不会安装或启动网关。

1. 从运行 Core 的主机确认网关地址。本机预填 `http://127.0.0.1:3425/v1`，使用远程主机时请填写它能访问的 HTTPS 地址。浏览器所在设备的回环地址与 Core 可能不同。
2. 输入该网关签发的模型密钥。网页的「测试连接并获取模型」向网关请求模型目录，不保存设置，不产生对话。目录可用不代表具备推理权限。
3. 选择网关提供的对话模型 ID 并保存。CLI 需要手动输入 ID。更换地址时请重新填写对应的密钥。

自动化环境可设置 `EA_PROVIDER=magpie`、`MAGPIE_API_KEY`、`EA_MODEL` 和可选的 `MAGPIE_BASE_URL`。此方式不会使用 `OPENAI_API_KEY` 或 `EA_API_KEY` 作为网关密钥。服务端访问令牌单独使用 `EA_SERVER_API_KEY`。已经用 OpenAI 兼容配置接入 Magpie 的部署，可保留原连接并加上 `EA_MODEL_GATEWAY=magpie` 以显示网关预设。

模型请求复用 OpenAI 兼容通道。语音识别、Jev、向量服务在未单独设置连接时按既有规则继承主连接，模型 ID 仍需与网关目录匹配。配置预设不会开启消息观察或修改独立服务的密钥。

## 加载顺序

核心入口先查找当前目录 `easyagent.yaml`，否则查找 `~/.easyagent/config.yaml`，再应用环境变量，最后应用已解析的命令行运行选项。

独立 CLI 的 TUI 可使用 `/config` 设置默认模型或单独切换当前会话模型。默认模型保存在 `EA_HOME/cli-default-model.json`（未设置 `EA_HOME` 时为 `~/.easyagent/cli-default-model.json`），跨工作目录生效，用于新 CLI 会话及单次运行；不会更改桌面主机或 `serve` 的设置。面板只选择当前已配置服务商的模型，网关未提供模型目录时可手动输入 ID；手动输入不验证模型是否可用。启动 shell 显式设置的 `EA_PROVIDER` 以及相应模型变量（`EA_MODEL` / `OPENAI_MODEL`、`EA_CODEX_MODEL`、`ANTHROPIC_MODEL`）优先于此默认值。EasyCode CLI 选择使用独立文件并优先于普通 CLI 默认值；在 `/config` 保存普通服务商模型会关闭该 CLI 选择，但不会退出 EasyCode 登录。

环境加载会补充 `.env` → `.env.local` → `~/.easyagent/.env` → `~/.easyagent/.env.local`，已有的非空环境值不会被覆盖。因此 `.env.local` **不是覆盖层**。设置 `EA_ENV_FILE` 时仅加载指定文件及其 `.local` 文件。`EA_HOME` 可改变默认用户配置目录。

桥接的 dotenv 加载与核心不同：指定 `EA_ENV_FILE` 时只加载该文件，否则加载当前目录和用户配置目录中的 `.env`；另可读取 `/feishu setup` 保存的凭据。systemd 部署建议使用显式 EnvironmentFile，见 [部署文档](MINI_DEPLOY.md)。

## 模型与认证

OpenAI 兼容服务：

```dotenv
EA_PROVIDER=openai
EA_BASE_URL=http://localhost:4001
EA_MODEL=your-model-id
EA_API_KEY=your-api-key
```

应显式填写自己的模型与地址。`EA_MODEL`、`EA_BASE_URL`、`EA_API_KEY` 分别优先于 `OPENAI_MODEL`、`OPENAI_BASE_URL`、`OPENAI_API_KEY`。

智谱 GLM Coding Plan（订阅额度）走同一 OpenAI 兼容通道，地址带版本段时不再叠加 `/v1`：

```dotenv
EA_PROVIDER=openai
EA_BASE_URL=https://open.bigmodel.cn/api/coding/paas/v4
EA_MODEL=glm-5.3
EA_API_KEY=your-coding-plan-key
```

国际版把地址域名换成 `https://api.z.ai/api/coding/paas/v4`。思考开关用 `EA_THINKING=enabled/disabled`（GLM 会随工具调用轮次自动回放 reasoning_content）；Coding Plan 端点不提供 `/models` 模型目录，模型 ID 需显式填写。桌面端「设置 → 模型连接」内置同名选项。

Anthropic 使用 `EA_PROVIDER=anthropic` 和 `ANTHROPIC_API_KEY`、`ANTHROPIC_MODEL`、`ANTHROPIC_BASE_URL`。CLI 支持 `openai` / `anthropic` / `deepv` / `codex`；开发测试注入 mock 或使用本地模拟接口，`EA_PROVIDER=mock` 不是有效的 CLI 配置。Provider 默认为空，正常使用需配置。

CLI 使用 ChatGPT 订阅时，先运行 `easyagent codex login` 登录，再用 `easyagent codex models` 查看模型。以所选模型替换下面的模型 ID 后启动：

```sh
EA_PROVIDER=codex EA_CODEX_MODEL=gpt-5.2-codex easyagent
```

进入对话后可在 `/config` 保存 CLI 默认模型。桌面和普通 CLI 使用各自的用户目录，登录凭据与模型设置不自动共享；桌面安装命令行只添加终端入口。

EasyCode 账号可在 macOS / Linux 桌面「设置 → 模型连接 → EasyCode 飞书登录」中使用。CLI 运行 `easyagent easycode login` 完成飞书授权后，会选择账号可用模型并作为后续 CLI 对话的默认模型；可用 `easyagent easycode models` 查看模型，`easyagent easycode use <模型 ID>` 切换，或首次登录时使用 `easyagent easycode login --model <模型 ID>` 指定。`easyagent easycode status` 查询状态，`easyagent easycode off` 停用 CLI 的 EasyCode 模式并恢复原配置（保留登录），`easyagent easycode logout` 退出账号。模型目录暂不可用时登录仍会保存，可稍后列出并选择模型。

远程 SSH 登录可执行 `easyagent easycode login --no-browser`，并在本机另一个终端按提示运行 SSH 本地端口转发，然后在本机浏览器打开登录地址。回调仅监听远程主机的回环地址。CLI 的模型选择不会更改桌面或 `serve` 的模型配置；命令所在 shell 显式设置的 `EA_PROVIDER` 优先于保存的 CLI 选择，`EA_MODEL` / `OPENAI_MODEL` 可覆盖 EasyCode 模型。`.env` 中的旧默认配置则在 `easycode off` 后恢复。

EasyAgent 的 EasyCode 和 ChatGPT 登录凭据保存在当前用户的私有目录，并独立于其他客户端。桌面和本机普通 CLI 会复用同一份凭据文件，续期使用同一个文件锁；模型默认值仍各自保存。如果此前桌面和 CLI 各自登录了不同账号，两个文件均保留，需要分别为桌面和 CLI 选择使用哪一份：桌面在对应模型服务页面选择；CLI 使用 `easyagent accounts status codex` 或 `easyagent accounts status easycode` 查看，再运行 `easyagent accounts use codex shared` 或 `easyagent accounts use codex desktop`（EasyCode 将 `codex` 换成 `easycode`）。`shared` 指原 CLI 账号，`desktop` 指原桌面账号。退出共享账号会影响正在使用这份凭据的另一端。

CLI 未配置模型供应商时，如果本机只有一种已登录账号，会使用该账号启动；已有 CLI 模型配置和显式环境变量优先。ChatGPT 使用内置列表中的默认模型，EasyCode 从账号模型目录选择首项；可以在 CLI 的 `/config` 中更改默认模型。两种账号都已登录时，CLI 会提示选择服务商。服务器上显式设置的 `EA_HOME` 保持独立，不自动读取同机桌面凭据。

EasyCode 默认服务是 `https://api-code.deepvlab.ai`；测试或自建服务可通过 `EA_EASYCODE_BASE_URL` 指定 HTTPS 地址（本机回环地址允许 HTTP）。

`EA_SERVER_API_KEY` 单独设置 HTTP API Bearer 令牌，不改变上游模型密钥。未设置时兼容使用 `EA_API_KEY` 作为服务令牌。使用 Anthropic 时，上游密钥来自 `ANTHROPIC_API_KEY`。

桌面客户端启动自己的本地服务时生成独立的随机 `EA_SERVER_API_KEY`，保留用户模型配置；远程连接使用目标服务的令牌。

扫码中继使用独立的设备凭据，不向手机或中继发放 Owner Key。中继服务单独使用 `EA_RELAY_REGISTRATION_KEY` 控制电脑注册，默认监听回环 `127.0.0.1:8787`，须置于 HTTPS/WSS 代理后；[部署与配对说明](RELAY_ACCESS_DESIGN.md)。

| 服务配置 | 默认 / 行为 |
|---|---|
| `EA_HOST` / `EA_PORT` | `127.0.0.1` / `8080`；`serve --listen` 可指定监听地址，`--also-listen` 可重复追加尽力监听的地址（暂不可用时重试，不影响 `--listen`） |
| `EA_SERVER_API_KEY` | HTTP API 独立令牌，优先于 `EA_API_KEY`；`/health` 公开 |
| `EA_API_KEY` | OpenAI 兼容上游密钥，兼容作为未单独配置时的服务令牌 |
| 未设置 API Key | 默认仅接受 loopback 来源的 API 请求 |
| `EA_ALLOW_NO_AUTH=1` | 显式放开普通 API；不能用于绕过飞书设置管理接口的认证 |
| `EA_ALLOWED_ORIGINS` | 逗号分隔的允许来源，按部署需求配置 |
| 错误令牌限流 | 同一非 loopback 来源 1 分钟内错误令牌达 10 次，封禁 5 分钟（返回 `429` 与 `Retry-After`，封禁期内正确令牌也被拒绝）；不带令牌的请求不计数，loopback 不受限。来源取直连地址，不信任 `X-Forwarded-For`，经反向代理时所有请求会共用代理地址 |

Web 页面可加载不代表 API 已获授权。远程使用需要登录；WebSocket 的认证细节见 [API](API.md)。

### 模型图片能力

`EA_MODELS_FILE` 可指向本地模型目录 JSON（默认 `~/.easyagent/models.json`，不存在时读取数据目录的 `models.json`）：

```json
[
  {"id":"my-text-model","provider":"openai","supports_images":false},
  {"id":"my-vision-model","provider":"openai","input_modalities":["text","image"]}
]
```

网关 `/v1/models` 的条目可提供 `supports_images`、`supports_vision` 或 `input_modalities`（按此顺序取明确值）；本地明确配置优先。缺失元数据时保持原有图片行为，不按模型名前缀推断。目录在应用初始化时加载，修改文件后需重启核心。

明确不支持图片的模型会收到文字提示，要求切换视觉模型；上传图片、历史工具图片和新读取的图片/截图均不会作为图片块发往上游。工具结果也显示提示。原始用户附件仍保存在会话历史中，切换视觉模型后可继续使用。`GET /models` 的条目和当前模型通过可选 `supports_images` 字段暴露此能力。

## 工具和文件路径

| 变量 | 默认值 | 作用 |
|---|---|---|
| `EA_WORKSPACE` | 当前工作目录 | 会话工作目录 |
| `EA_DATA_DIR` | `./data` | 会话运行数据 |
| `EA_HOME` | `~/.easyagent` | 用户配置与凭据目录 |
| `EA_ENABLE_BASH` | `true` | 启用命令执行工具，设为 `false` 可关闭 |
| `EA_AUTO_APPROVE` | `false` | 跳过交互工具确认，对应 `-y`（CLI 的 `-y` 还会解除文件工具路径限制，见下） |
| `EA_DEFAULT_ACCESS_MODE` | 沿用 `EA_AUTO_APPROVE`，未开启时为 `ask` | 新会话默认 `ask` / `full`；已保存的主机设置优先 |
| `EA_ALLOW_OUTSIDE_WORKSPACE` | `false` | 允许文件工具访问工作区外路径 |
| `EA_ENABLE_WEB` | `true` | 启用网页抓取工具，设为 `false` 可关闭 |
| `EA_ENABLE_WEB_SEARCH` | `true` | 启用搜索工具，设为 `false` 可关闭 |
| `EA_WEB_TIMEOUT_SECONDS` | `30` | 网页请求超时 |
| `EA_MAX_OUTPUT_LEN` | `51200` | 工具输出长度上限（50KB，对齐 pi） |
| `EA_MAX_OUTPUT_TOKENS` / `max_output_tokens` | 空 | 模型单次输出的 token 上限，留空时用内置模型表的值。模型名不在模型表里时（例如网关的链名 `coding`）默认只有 4096，思考型模型可能把它全花在推理上，导致没有产生任何回答；这种情况运行会直接报错并提示调大本项 |
| `EA_SYNOPSIS_THRESHOLD` | `51200` | 输出概览化阈值：超过该长度的大输出对模型替换为结构概览（可用 `full_output` 工具按 ref 取回全文）。read/grep 等内容型工具豁免 |
| `EA_ALLOWED_TOOLS` / `EA_BLOCKED_TOOLS` | 空 | 逗号分隔的工具过滤名单 |
| `EA_PROMPT_TEMPLATE` | 空 | 自定义系统提示模板 |

搜索和公开网页抓取默认启用；未保存主机开关时，已有配置文件或环境变量中显式设置的 `false` 仍然有效。CLI 也可用 `--web=false` / `--web-search=false` 关闭，或用 `--web=true` / `--web-search=true` 覆盖已有配置。`EA_ALLOWED_TOOLS` 和 `EA_BLOCKED_TOOLS` 仍可限制这两个工具。默认搜索先请求 DuckDuckGo，失败时在同一次超时预算内尝试 Bing RSS；查询会发送给所用的搜索服务。设置 `SEARXNG_URL` 后仅使用指定的 SearXNG，不会向其他搜索服务回退。`WEB_SEARCH_TIMEOUT` 设置总超时秒数，默认 15 秒。网络限制、服务反爬或模型不支持工具调用仍可能使搜索不可用。

桌面「设置 → 工具权限 → 内置工具」和网页设置可分别启停文件读取、文件修改、终端命令、联网搜索和读取网页，显示开关的配置来源及工具过滤后的实际状态。文件读取包含 `read`、`grep`、`find`、`ls`；文件修改包含 `write`、`edit`、`patch`、`delete_file`；终端开关控制 `bash` 和后台任务工具。这些开关只控制对应内置工具，不限制终端命令或其他已授权工具的能力，也不替代审批策略。

开关保存在当前运行主机的 `<EA_DATA_DIR>/settings.json`，影响保存后新建或重新加载的会话；已经加载的会话和正在执行的任务保留原工具配置。桌面、网页、手机和飞书通过同一个主机服务时共享设置；独立 CLI 只有指向相同 `EA_DATA_DIR` 时才读取同一份设置。启动时的默认值、YAML 和环境变量提供初始状态，用户保存的主机设置覆盖它们，显式 `--web` / `--web-search` 参数优先并在界面显示为不可编辑。`EA_ALLOWED_TOOLS` / `EA_BLOCKED_TOOLS` 仍独立约束工具；即使开关打开，工具也可能因此不可用或部分可用。

`easyagent serve --allow-outside-workspace` 与环境开关等效。默认检查绝对路径、相对路径及符号链接，防止文件工具逃出工作区；放开后仍受运行用户的系统权限限制。CLI 的 `-y` 会同时跳过审批并解除此路径限制，`--allow-outside-workspace=false` 可在 `-y` 下单独收回；API 认证始终独立。HTTP 工作区文件接口仍有自己的路径检查，不能把文件工具开关理解为所有 API 的任意路径访问许可。

Bash 默认启用，并非文件路径沙箱；启用它就授予相应系统命令能力。可通过主机工具设置、`enable_bash: false` 或 `EA_ENABLE_BASH=false` 关闭；已保存的主机设置优先。启用后同时提供 `bash_output` / `bash_kill`：`bash` 带 `run_in_background` 时立即返回任务 ID，适合开发服务器、监听和长构建；前台命令到达 `timeout` 仍未结束时不再被终止，而是自动移交后台任务（返回任务 ID，续用 `bash_output` / `bash_kill`），`sleep` 开头的命令除外；后台任务不受 `timeout` 限制，会话关闭或程序退出时终止。serve 模式的 Web 与桌面客户端提供工具审批，等待批准会在两分钟后自动拒绝。SDK 调用者须提供自己的确认回调；不能依赖 TUI 的提示保护服务。`-y` / `EA_AUTO_APPROVE=true` 会显式跳过审批，包括未信任的 MCP 工具。危险命令识别不是安全边界，隔离与 HTTPS 部署见 [安全模型](SECURITY_MODEL.md)。

## 默认工具权限

桌面「设置 → 工具权限」与 Web 设置页可分别保存普通客户端和飞书的默认权限。飞书默认为 `full`（完全权限），普通客户端未设置时沿用 `EA_AUTO_APPROVE`，通常为 `ask`（每次询问）。保存到当前主机 `<dataDir>/settings.json`，无需重启；只影响新会话。每个会话的权限会独立保存，重启后保留。已有会话可在会话权限菜单切换；飞书可用 `/new` 创建采用新默认值的会话。

YAML 可配置：

```yaml
default_access_mode: ask
channel_access_modes:
  feishu: full
```

`full` 自动批准普通工具确认，不解除 MCP 的独立信任要求、必须回答的问题、工具启用开关或工作区路径限制。飞书选择 `ask` 后，通过已配对使用者的机器人私聊卡片允许一次或拒绝；普通工具审批两分钟未处理会拒绝，绝不会因超时自动放行。

## 受控运营部署（Guard profile）

把一次部署限定为某个仓库的运营角色（例如只维护一个网站的飞书机器人）时，用下面这组可选配置收紧工具，不需要改代码。每一段都缺省为空，不配置的部署行为不变；配置后与访问模式、`-y`、`EA_AUTO_APPROVE` 无关，放开审批也不会放开这些限制。建议配合独立的 `EA_HOME` 与 `EA_WORKSPACE`。

```yaml
strict_config: true
context_scope: project
prompt_file: SYSTEM_PROMPT.md
enable_bash: false
allowed_tools: [read, write, edit, grep, find, ls, local_time, todo_write, send_message, send_file, submit_task]
skills:
  dirs: [/srv/website/.agents/skills]
  deny: [generic-design-method]
  always_inline: [brand-rules]
file_policy:
  write_allow: ["content/**", "data/**", "assets/**", ".scratch/**"]
submit:
  gate: ["npm run lint", "npm run build"]
  include: ["content/**", "data/**", "assets/**"]
  branch_prefixes: ["bot/", "demo/"]
  base_branch: main
  preview_url: http://test.example.com/
  next_steps: "如需微调请直接回复；验收通过后由负责人合并并发布。"
```

| 配置 | 作用 |
|---|---|
| `strict_config: true` | 配置文件出现未知键、非法值，或引用的文件读不到时拒绝启动。默认加载失败只告警并忽略整个文件，对护栏部署等于无保护运行 |
| `prompt_file` | 系统提示词文件；相对路径按配置文件所在目录解析。内容替换默认的基础提示，等同于多行的 `EA_PROMPT_TEMPLATE`（环境变量仍优先）；工具说明、项目上下文和技能清单照常追加 |
| `context_scope: project` | 仅加载固定工作区根目录的指令，不加载用户目录或祖先目录。要求存在且绝对的本地目录，Web/API 不能换目录、换专家或打开终端；默认空/all 保持通用模式 |
| `skills.dirs` | 会话运行时统一应用的显式技能根目录，优先于入口传入目录；显式根不再混入个人、默认项目或市场目录。新建、恢复、刷新均一致 |
| `skills.deny` | 不向模型暴露的技能名 |
| `skills.always_inline` | 正文常驻系统提示的技能名。只在清单里列出技能并不能保证模型去读；常驻后其中的规则每一轮都在上下文里。缺失、被禁用/拒绝/过滤或格式错误时拒绝创建或重建会话 |
| `file_policy.write_allow` / `write_deny` | `write`、`edit`、`patch`、`delete_file` 只能改动匹配的工作区相对路径：`**` 跨目录，`*`、`?` 限单段；deny 优先。配置时必须有有效绝对工作区；同时检查逻辑与物理位置，拒绝工作区内的符号链接路径与多硬链接文件。`deny` 为空时不在 `write_allow` 内的一律不可写；检查不是抵御并发路径替换的 OS 沙箱 |
| `bash_policy` | 出现即启用 bash 命令策略，见下文 |
| `submit` | 配置 `gate` 后注册 `submit_task` 工具，见下文 |

**面向业务的专家建议不开放原始 bash**，如上例只保留明确列出的工具，质检交由 `submit_task`。`context_scope` 不是进程沙箱，允许执行的 TS 配置仍是构建期代码；构建要在无凭据、无生产网络、源码只读且输出目录单独可写的隔离进程中运行。下面的可选命令策略仅适合可信操作者，不作为读取隔离保证。

**bash 命令策略**只放行清单里的程序（内置默认清单，加 `allow`，减 `deny`），并且判断的是解析后的整条命令：管道、`&&`、命令替换、条件与函数体里的命令逐个检查，命令名必须是固定的程序名且不带路径，用变量或替换充当命令名、充当要写入的路径，以及无法解析的命令，一律拒绝。另有几条固定规则：

- 写入只允许落在 `file_policy.write_allow` 内，包括重定向，以及 `rm`、`mv`、`cp`、`ln`、`touch`、`mkdir`、`tee`、`sort -o` 和 `curl -o` 的目标；`/dev/null` 等设备除外。
- `git` 只读：只允许 `status`、`diff`、`log` 等查询子命令，提交、打标签、推送以及 `-c`、`--paginate` 等会执行外部程序的选项都被拒绝。
- `npm` 只运行 `package.json` 里已有的脚本（`run`、`ci` 等），脚本名之后的参数必须是单个普通单词——npm 会把它们拼进 shell 命令行；`npx` 只运行 `npx` 列出的包。
- `bash`、`sh` 只能执行工作区内、且不在 `write_allow` 里的脚本文件，不允许 `-c`、`-s` 和标准输入脚本。
- `curl` 只读，不允许上传、指定请求方法和按远程文件名落盘；`find`、`rg`、`sort` 中会执行外部命令的选项被拒绝。
- 不允许设置会改变程序解析或加载的变量，例如 `PATH`、`NODE_OPTIONS`、`LD_PRELOAD`、`GIT_DIR`、`npm_config_*`。
- `deny_args` 列出的片段只要出现在任一参数里就拒绝，例如代码托管平台的 API 地址。

默认清单不含 `sed`、`awk`、`node`、`python` 等能执行代码或原地改文件的程序，确有需要再用 `allow` 显式加入。它不是沙箱：放行的程序仍以运行用户身份执行，读取不受限制；隔离仍依靠运行账号、systemd 加固和代码托管平台的保护设置，见[安全模型](SECURITY_MODEL.md)。

**`submit_task`** 是配置后会话通往远端的唯一出口。它依次做这些事，任何一步不通过都不会创建分支或推送：

1. 必须配置非空检查命令和提交白名单（应用层可从 `file_policy.write_allow` 继承）。审计工作区、暂存区以及所有待推送提交的路径，包含删除、重命名来源及后来被还原的受保护改动。
2. 按 `gate` 的顺序执行检查，绑定暂存候选树、HEAD、分支和工作区状态。门禁改变源码、并行改动或检查失败都阻止提交；修复后必须重跑，包括重试推送。
3. 当前在主分支上时新建任务分支 `<branch_prefixes 首项><摘要>-<时间戳>`（缺省 `bot/`）；已在任务分支上时追加到该分支。
4. 完整审计后以 literal pathspec 暂存候选，提交并确认源码树一致，再将已验证 SHA 推到允许的 `refs/heads/<任务分支>`。不强推，不推主分支/HEAD/标签；拒绝任意来源分支和落后或无法验证的远端基线。推送失败保留本地提交，再次调用会重新审计和质检。
5. 配置了 `mr` 时创建合并请求，已存在则复用；失败只记为回执里的警告。

成功后返回结构化回执：改动的文件、每一步检查的结果与耗时、`preview_url` 加 `preview_paths` 的预览链接和 `next_steps` 指引。调用时传 `new_task: true`，须工作区干净且没有未推送/未整合工作才切回 `base_branch`；无法安全更新则拦截，不静默使用旧基线。其余选项：`push: false` 只提交不推送；`gate_timeout_seconds` 是单条检查命令的超时，默认 900 秒；`mr` 需要 `api_url`、`project`、`token_env`，令牌从运行进程的环境变量读取。

```dotenv
# 受控部署常用的配套环境变量
EA_BLOCKED_TOOLS=task,skill_market,save_memory,delete_file,patch,web_fetch,web_search
EA_SKILL_MARKET=0
EA_EXPERT_MARKET=0
```

`submit_task` 与其他工具一样受 `EA_ALLOWED_TOOLS` / `EA_BLOCKED_TOOLS` 过滤。

## Hooks

桌面端「设置 → Hooks」可为当前运行主机新建、编辑、启停和删除命令。保存后从下一次对应事件开始生效，包括已打开的会话。命令以运行核心的用户身份在会话工作区执行，并继承该进程的环境；只配置可信程序。配置保存在启动时确定的用户配置目录 `hooks.json`（默认 `~/.easyagent/hooks.json`，显式设置的 `EA_HOME` 可更改；桌面本地核心使用自己的 `core-home`），不会自动发现或执行项目中的 hooks，项目 `.env` 也不能更改该位置。远程桌面须使用主机所有者令牌；配对的中继设备不能管理这些可执行配置。

支持 `before_tool`、`after_tool`、`session_start`、`session_end`、`pre_compact`。前两个可按工具名精确匹配或用 `*` 匹配全部；任务开始和结束对应每次 Agent 运行，压缩前为观察事件，子代理和专家团成员也触发相应 hooks。执行前 hook 位于工具确认之前，非零退出、超时、无效响应或返回拒绝会阻止该工具调用；执行后及其他观察事件失败只记录日志。hook 命令自身不经过工具审批，也不替代后续的工具确认。

命令须使用可执行文件的绝对路径，并通过参数数组直接启动，不自动经过 shell；需要 shell 时须显式将 shell 和脚本作为命令及参数配置。默认超时 10 秒，可设置 1–60 秒。stdin 为 JSON，工具事件含 `event`、`workspace`、`tool`、`tool_call_id`、`args`，执行后还含 `result`、`result_truncated`、`is_error`；结果最多传递 32768 字节，不传图片。任务开始携带 `goal`，任务结束携带 `success`，压缩前携带上下文用量。执行前命令 stdout 为空或 `{"decision":"allow"}` 表示放行；`{"decision":"deny","reason":"原因"}` 表示拒绝。stdout 上限 16 KiB，stderr 不展示。

## 工具按需加载

默认 `off`（完整加载）。设置 → 模型连接 → 工具加载可选择 `local`（按需加载）；Web 设置页也提供相同的主机设置。保存后下一次任务生效，当前任务继续使用开始时的目录与策略。

```yaml
tool_search: local
```

也可设置 `EA_TOOL_SEARCH=local` 或 `easyagent serve --tool-search local`。启动优先级：默认值 → YAML → 环境变量 → `<dataDir>/settings.json` 的 `tool_search_mode` → 显式 CLI 参数。运行时 API 保存会更新主机策略。非法模式报错，设置不会写入客户端的主题/语言偏好。

按需模式保持基础文件、终端、交互等工具常驻；MCP 和显式标记的网页、电脑控制、技能市场工具先由 `search_tools` 检索，下一次模型请求获得匹配工具的完整参数，随后按原名执行。现有工具过滤和审批继续生效；服务的 `alwaysLoad: true` 可让该服务的 MCP 工具常驻，详见 [MCP](MCP.md)。

已安装 Skills 的名称、简介与路径仍提供给模型，正文按需读取，不经过工具搜索。搜索采用本地关键词匹配，不额外请求模型或向量服务；可能增加一次模型调用。关闭/过滤 `search_tools` 或没有延迟候选时，使用当前允许的完整工具集合。实现及恢复行为见 [设计记录](decisions/tool-discovery.md)。

## 可选能力

| 配置 | 用途 |
|---|---|
| `EA_EXECUTION_MODE=ssh`、`EA_SSH_HOST`、`EA_SSH_PORT`、`EA_SSH_WORKDIR` | SSH 执行后端；端口默认 22 |
| `EA_MCP_CONFIG` / `--mcp-config` / YAML `mcp_config` | 用户 MCP 配置文件，默认 `EA_HOME/mcp.json`；项目文件与授权见 [MCP](MCP.md) |
| `EA_KB_REPO_PATH` | 知识库目录；未设置时运行入口使用 `~/agent-lessons` |
| `EA_SKILL_MARKET`、`EA_SKILL_MARKET_BASE_URL`、`EA_SKILL_MARKET_SKILL_DIR` | 技能市场（EasyCode 官方 skill store）；默认开启，`EA_SKILL_MARKET=0` 关闭。安装到 `EA_SKILL_MARKET_SKILL_DIR`（默认 `~/.agents/skills`），下一轮或新会话生效，见 [技能市场](SKILL_MARKET.md) |
| `EA_EXPERT_MARKET`、`EA_EXPERT_MARKET_BASE_URL` | 桌面客户端自带专家和专家团目录，并通过所连接主机安装；目录随客户端更新。`EA_EXPERT_MARKET=0` 禁用主机安装接口。`EA_EXPERT_MARKET_BASE_URL` 仅供旧版远程市场接口兼容，桌面内置目录不使用它。已安装的私有专家仍受原授权策略约束。 |
| `ASR_API_KEY`、`ASR_MODEL`、`ASR_BASE_URL` | 语音识别；未设置 ASR Key 时可回退到 SiliconFlow Key |
| `EA_FEISHU_ENV_FILE`、`FEISHU_OWNER_STATE_FILE` | 托管飞书配置与配对状态，见 [飞书](FEISHU.md) |
| `FEISHU_BUILTIN_APP_SECRET` | 预注册内置应用的浏览器授权流程所需密钥；原随源码发布的值已移除并轮换，只能通过环境变量提供 |

不要将运行 `.env`、访问令牌或配对状态提交到 Git。部署更新保留这些独立文件。

### 语音识别的网关回退

`ASR_API_KEY` 与 `ASR_BASE_URL` 可显式配置专用语音服务；文件中的专用 ASR 凭据、地址与模型会保留。没有专用配置时，`SILICONFLOW_API_KEY` 使用默认 SiliconFlow 地址；否则复用 OpenAI 兼容网关的密钥和地址。显式设置其他 `ASR_BASE_URL` 时必须同时提供语音密钥，不会将网关或 SiliconFlow 凭据转发到该地址。地址可包含 `/v1`，网关需支持 `audio/transcriptions` 与 `ASR_MODEL`（默认 `TeleAI/TeleSpeechASR`）。

本机飞书设置支持扫码授权并确认保存应用凭据；授权凭据存于该主机的 EasyAgent 配置目录，不回显密钥。保存不会自动启动桥接，需另行启动或重启 `easyagent-bridge`。托管 systemd 桥接继续使用已有自建应用和使用者配对设置。扫码使用飞书注册接口，服务不可用时可使用自建应用。

## 实验性电脑控制

`EA_ENABLE_COMPUTER_USE`（默认 `false`）与 `EA_COMPUTER_APPROVAL_POLICY`（`ask` 默认，或 `auto`）控制新建/重新加载的编码会话。桌面设置保存在数据目录的 `settings.json`，启动时覆盖环境与 YAML 中的对应项；已加载会话保持配置快照。

从 v0.14.0 起，macOS 14+ 的桌面安装包内置原生 `EasyAgent Computer Use` helper，自动从应用资源目录发现，不需要安装或配置 CUA MCP。首次使用在设置中的「电脑控制」分区启用并点击「请求系统权限」，按照 macOS 提示为 EasyAgent / EasyAgent Computer Use 授予辅助功能和屏幕录制权限；返回应用会自动刷新状态。如系统要求退出重开，请重启 EasyAgent。系统授权不会被应用自动代办。v0.17.1 及此前公开包使用 ad hoc 测试签名，更新后已有授权可能因签名变化而失效：即使系统开关显示开启，进程的权限探测仍会返回未授权。此时在辅助功能和屏幕录制中移除旧 EasyAgent 条目，再用「+」添加 `/Applications/EasyAgent.app`，并退出重开；两项权限需分别处理。Linux、Windows 及旧版 macOS 暂不支持。

上述 ad hoc 问题适用于 v0.17.1 及此前的公开包。从 v0.17.2 起正式构建固定同一证书与 Bundle ID，并拒绝缺少固定签名的发布；从旧身份迁移时可能仍需确认一次系统授权。验证必须从实际 EasyAgent 进程发起：从终端或其他已授权应用启动 helper 的权限状态不能代替桌面端结果。签名配置与跨版本身份检查见 [发布指南](RELEASING.md#macos-固定代码身份)。

从 v0.15.0 起，电脑控制改为后台目标窗口模式：先由 `list_apps` 获取应用和窗口身份，再为截图、状态与动作指定 `bundle_id`、`pid`、`window_id`；坐标以目标窗口左上角为原点。截图可读取被其他应用遮挡的目标窗口，点击、文本选择、编辑与滚动通过指定窗口的辅助功能控件执行，普通按键发往目标进程，不移动用户鼠标或激活应用。文本点击与输入应放在同一动作批；未适配的控件（例如缺少辅助功能支持的画布）明确报错，不能改用全局鼠标。滚动量按窗口中心滚动区的宽高换算为滚动位置增量，正向右/下，不保证精确像素距离。你可继续使用其他应用；同时编辑同一目标窗口仍会冲突。窗口关闭、身份变化或应用不支持后台操作时明确停止，不退回全局前台控制。旧会话中的无目标动作需要重新观察并指定目标。

电脑控制包括应用与窗口列表、目标窗口截图、目标窗口的辅助功能元素树、坐标点击、文字输入、组合键、滚动及等待。截图直接作为图像回传给支持视觉输入的模型，并在会话历史中持久化；仅文本模型不能正确使用截图。每个截图像素对应目标窗口内的逻辑坐标，元素树也使用相同坐标，密码字段不读取值也不输入。截图与会话保存在本机数据目录，需按会话数据对待；图像会随模型请求发送给所选 Provider。原生 helper 不依赖 shell、AppleScript、第三方 MCP 或外部下载。

审批策略独立于编码会话的完全权限；`ask` 批次及 `auto` 中退出/注销/锁屏/强制退出组合键必须经交互批准。单批最多 20 个动作、累计等待最多 50 秒，整批先校验再执行；取消会终止 helper 并释放占用，但已发生的操作不回滚。审计列表记录实际控制过的应用，不是允许列表。已加载会话保留配置快照，新建或重新加载后生效。CLI 单独安装仍可使用可执行文件旁或 PATH 中兼容的 helper。

兼容 helper 的 CLI 契约：`status` 返回 `accessibility` / `screen_recording` 布尔值；`request-permissions` 打开权限面板；`tool screenshot --args '{"output_dir":"…"}'` 返回 `path`；`tool app_state` 返回 JSON 应用状态；`tool perform_action --args '{"actions":[…]}'` 仅整批完成时返回 `{"success":true,"focused_app":"应用 ID"}`，失败返回非零退出码或 `{"success":false,"error":"原因"}`。批次按顺序执行，不保证回滚，失败不可盲目重放。所有输出走 stdout，诊断走 stderr。

### 命令超时与自动压缩

`bash` 未指定 `timeout` 时默认等待 120 秒；模型可为构建、测试等显式指定更长秒数，用户停止任务仍会取消命令。界面显示的是本次命令的超时，而非工具的固定上限。

自动压缩估算包含消息、系统提示词和工具定义，与桌面上下文用量一致。默认超过窗口 60% 时尝试清理旧工具输出，累计至少节省 2048 tokens 才持久化；超过 80% 或侵入输出预留区（默认 16384 tokens）时直接调用 LLM 做深度摘要，不先微压缩来推迟摘要。保留最近约 20000 tokens，不删除 JSONL 中的原始会话记录。SDK 可用 `compaction.Settings` 调整比例、预留与回收阈值；没有摘要通道的 SDK 调用方只能做微压缩。

## 思考与流式响应

默认不添加思考参数，沿用当前服务和模型的默认行为。原生客户端的“全局模型配置 → 思考与流式响应”可配置以下选项；远程主机通过自身配置设置。

| 环境变量 | YAML 字段 | 行为 |
|---|---|---|
| `EA_THINKING` | `thinking` | 空值保持默认；`enabled` / `disabled` 显式请求思考开关；Anthropic 另支持 `adaptive`，仅用于支持它的模型 |
| `EA_THINKING_BUDGET` | `thinking_budget` | Anthropic `enabled` 模式必填，至少 1024 token；请求输出上限同时为预算预留回答空间 |
| `EA_REASONING_EFFORT` | `reasoning_effort` | OpenAI 兼容服务的可选推理强度；具体支持值由模型决定，留空不发送 |
| `EA_STREAM_IDLE_TIMEOUT` | — | 正数 Go 时长，例如 `300s` / `5m`；默认 300 秒。任意 body 字节到达即刷新，独立于 120 秒响应头超时 |
| `EA_MODEL_MAX_RETRIES` | — | 收到 200 响应头之前的瞬态失败（429/5xx、连接错误）的重试上限，0–10，默认 3（首次请求后最多再试 3 次）。无 `Retry-After` 时依次等待 5、10、20 秒，增加次数时单次封顶 30 秒。优先遵守秒数或 HTTP-date 形式的 `Retry-After`，单次超过 2 分钟时停止自动重试，不会提前重发。400/401/403、明确的额度/计费错误不重试；开始输出后不重试，取消立即终止。与零内容流的恢复次数独立 |
| `EA_AUTO_CONTINUE` | — | `true` / `false`（默认开启）；长回复遇到 length 截断或网关吞掉 finish_reason 时自动续写并提示用户 |

仅对支持的模型启用思考；它可能增加耗时和 token。GLM-5.3 系列强制思考，不能选择 `disabled`；其原生 API 仅支持 `max` / `high` / `low` 等指定强度，参见[智谱思考文档](https://docs.bigmodel.cn/cn/guide/capabilities/thinking)。Anthropic 签名思考块会随工具上下文完整保存和回传，参见[官方思考文档](https://platform.claude.com/docs/en/docs/build-with-claude/extended-thinking)。OpenAI Chat Completions 的 `reasoning_effort` 支持值依模型而定，参见[官方接口说明](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create)。

SSE 空流仍按原有上限退避重试；空闲超时仅在一个 body 字节都未收到时重试一次。有部分数据或调用方取消时不会自动重发。错误包含第几轮模型请求、连接尝试序号、响应头时间、首个 body 字节时间、接收字节数和最后数据距今时间，便于定位网关与上游停滞；不会记录请求正文或密钥。

自动重试只重发当前轮的模型请求，保留已经执行并保存的工具结果，不重跑整条任务。等待期间任务仍处于运行中，桌面/网页显示倒计时和次数，飞书卡片显示次数与本次等待时间；停止任务会中断等待。自动恢复失败后，支持续跑的任务仍可使用「从已保存的工具结果继续」。

## 分叉与失败续跑

`POST /sessions/{id}/fork` 支持可选 `application`：省略继承源 Agent，`""` 或 `"coding"` 为编程。知识库 Agent 已下线，旧会话保留为历史记录；知识库浏览和原有数据不受影响。`entry_id` 和 `before_message_index` 互斥；运行中仅允许本轮之前的历史分叉，整条分叉和本轮消息返回 409。带工具调用的切点自动延伸至全部工具结果；工具尚未完成时返回说明性错误。源会话继续运行。

`POST /sessions/{id}/run/continue` 接受 `{"run_id":"失败任务ID","request_id":"唯一请求ID"}`，返回 202。仅对最新失败／中断任务、且上下文停在已保存工具结果时可用；原生客户端显示“从已保存的工具结果继续”。服务重用现有上下文请求模型，不再次写入原始用户问题，也不重新执行已保存的工具；模型后续主动提出的新工具请求仍按正常权限流程处理。过期任务返回冲突；重复 `request_id` 返回同一次接受结果。

### 实验性模型请求脱敏

可在 `config.yaml` 设置 `privacy_masking: true`，或通过 `EA_PRIVACY_MASKING=1` 启用；默认关闭，环境变量优先。此功能在 Agent 对话的 Provider 请求边界对用户文本、工具结果、系统提示和历史助手文本/工具参数中的部分高置信度凭证进行可还原替换；规则包括私钥、`sk-` / GitHub token / AWS AKIA 和 Bearer。不会默认扫描手机号或邮箱，规则不保证识别全部密钥。占位符使用 `{{EA_SECRET_…}}`，与 EasyGateway 独立。

映射只存在单次请求内，回复在输出或工具执行前还原，未知占位符会导致请求失败。模型发出的工具参数仍需权限审批。历史包含原文，恢复历史时重新生成映射；此功能不加密或清理本地会话、日志、文件，不保护图片、二进制数据、工具定义及其他模型服务（例如语音、向量）。带签名的思考内容若含命中凭证会拒绝发送；若模型在签名思考中产生占位符会拒绝还原，以避免破坏签名。功能处于实验阶段，使用前先用非敏感数据验证。
