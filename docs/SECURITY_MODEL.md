# 安全模型与部署加固

EasyAgent 以启动它的系统用户身份运行，工具能做的事不超过这个用户的权限。本页说明哪些检查是安全边界、哪些只是提醒，以及远程部署时应当加上的隔离和传输加密。

## 威胁模型

主要风险来自**提示注入**：网页（`web_fetch`）、MCP 工具结果、仓库里的文件都可能包含诱导模型执行命令的文字。模型一旦被诱导，能动用的就是当前启用的工具。

| 机制 | 是否安全边界 | 说明 |
|---|---|---|
| API 令牌（`EA_SERVER_API_KEY`） | 是 | 非回环访问必须携带；常量时间比较，错误令牌过多会临时封禁来源 |
| 文件工具路径策略 | 是 | `read`/`write`/`edit` 等默认限制在工作区，检查绝对路径、相对路径与符号链接；`EA_ALLOW_OUTSIDE_WORKSPACE` 或 CLI `-y` 才放开（`--allow-outside-workspace=false` 可在 `-y` 下单独收回） |
| 工具审批 | 部分 | serve 模式下写文件、删文件、未信任的 MCP 工具需要客户端批准；`-y` / `EA_AUTO_APPROVE=true` 会全部跳过，且 CLI 的 `-y` 同时解除文件工具的路径限制（见下） |
| Bash 危险命令识别 | **否** | bash 只有命中危险规则时才请求审批，普通命令直接执行。规则只认出常见的破坏性写法（递归删除、覆盖重定向、提权、`curl \| sh`、`eval` 等）；变量拼接、脚本文件、别名等写法都能绕过，**没命中不代表命令安全** |
| Bash 工具本身 | **否** | 默认启用，将运行用户的 shell 交给模型，路径策略对它不生效；可通过工具设置或 `EA_ENABLE_BASH=false` 关闭 |
| Guard profile 文件白名单 | 是 | 配置 `file_policy` 后，`write`/`edit`/`patch`/`delete_file` 只能改动白名单路径，按符号链接解析后的位置判断；`-y`、`EA_ALLOW_OUTSIDE_WORKSPACE` 和访问模式都不解除它 |
| Guard profile 命令策略 | **否**（强约束） | 配置 `bash_policy` 后只放行清单内的程序，git 只读，写入限于白名单，无法静态判断的一律拒绝。它拦得住失误和直接的尝试，但放行的程序仍以运行用户身份执行，读取也不受限 |
| `submit_task` 门禁 | 工具调用边界，不是进程沙箱 | 检查非空门禁与白名单，审计全部待推送提交，绑定质检源码树和 SHA；只推任务分支、不强推、不推标签。允许修改的 TS 配置仍会在构建时执行，可信门禁命令也会启动进程；构建必须隔离凭据、网络和宿主写权限。主分支/发布标签还需平台保护规则 |
| 可选模型请求凭证脱敏（`EA_PRIVACY_MASKING=1`） | **否**（防误发辅助） | 默认关闭；开启后在发往对话模型前于内存中可逆替换高置信度密钥、私钥与 Bearer，返回后还原。仅作防误泄辅助，不替代凭据隔离或轮换（见下文） |

EasyAgent 不在工具内部实现进程级沙箱（bwrap、sandbox-exec 等）。这与 [pi](https://github.com/earendil-works/pi) 的取舍一致：隔离交给操作系统和容器做，比在工具里维护一套不完整的规则更可靠。容器之上还有更进一步的形态：把整个实例变成可冻结、可迁移、按策略出网的沙箱 Actor，见 [Substrate 沙箱部署探索](./SUBSTRATE.md)。

## 可选模型请求凭证脱敏

当使用直连上游模型（不经过独立网关脱敏层）且上下文可能意外带入敏感凭据时，可通过环境变量 `EA_PRIVACY_MASKING=1` 或配置文件 `privacy_masking: true` 显式开启实验性可还原脱敏（默认关闭；详见[配置说明](CONFIG.md)）。

- **工作原理**：覆盖应用注册的对话 Provider（OpenAI / Anthropic / Codex / EasyCode）。每次请求在内存中建立隔离映射，先扫描完整上下文中的高置信度 API Key、私钥与 Bearer 凭据，发送前替换为占位符；模型返回文本流和工具参数流后在执行工具与持久化前还原。若出现无法识别的未知占位符，会阻止对应工具调用；若签名推理内容无法安全替换，会直接拒绝请求。
- **保护边界**：
  - 映射仅驻留于单次请求内存，不落盘；**本机会话历史仍保存原始文本**；
  - 默认不匹配普通邮箱或手机号；不覆盖图片、二进制内容、工具定义，也不覆盖 ASR / Embedding 等非对话模型服务；
  - 属于降低误发风险的辅助层，**不承诺识别所有自定义密钥格式**，更不能替代凭据隔离、最小权限与密钥轮换。

## 推荐的部署组合

**受控运营部署（机器人直接服务非技术用户）**：三层一起用，缺一层都不算写死。工具层用[Guard profile](CONFIG.md#受控运营部署guard-profile)限制文件写入、bash 命令，并让所有提交经过 `submit_task` 的门禁；托管平台层把主分支设为保护分支、发布标签设为保护标签，机器人只用 Developer 级令牌，这样即使工具层被绕过也推不进主分支、打不了发布标签；系统层仍按下面的专用账号和 systemd 加固运行。
**本机使用（桌面客户端、终端 TUI）**：保持工具审批开启，不要长期使用 `-y`（它同时跳过审批并解除路径限制）；需要让 agent 跑不受信任的仓库时，用下面的容器方式。

**桌面端直连（让其他设备连接这台电脑）**：设置 →「手机远程访问」→「同一网络直连」把“本机使用”的姿态延伸到自己信任的其他设备，与下面的“远程主机”部署是两回事。

- 核心仍以登录用户身份运行，能做的事与本人在此使用 EasyAgent 相同；持有令牌的设备等同于此登录用户，令牌只分享给自己的设备。
- 核心继续在回环地址服务本机界面，另外只监听你选定的那个网卡地址，不绑定全部接口。地址暂不可用时持续重试，本机使用不受影响。来源地址保持为设备的真实地址：非回环请求必须携带令牌，错误令牌按来源限流，远程访问管理仍只接受本机请求。
- 令牌是 256 位随机值，只存系统钥匙串；`connections.json` 只记录地址与端口。关闭直连或重新生成令牌后，旧令牌立即失效。
- 点击「生成直连二维码」时，桌面端在选定地址临时监听另一个端口。二维码携带一次性票据和随机密钥，手机提交票据后用密钥解密 AES-GCM 加密的直连令牌。配对窗口最长 5 分钟，领取、取消或离开设置后关闭。不要分享或截图转发二维码。二维码过期不会撤销已领取的令牌。
- 传输是明文 HTTP，只应在加密组网（如 Tailscale）或完全可信的网络里使用；在公共 Wi-Fi 这类不可信网络下保持关闭。需要跨不可信网络时，改用中继配对或 HTTPS 反向代理。
- macOS 开启了系统防火墙时，首次监听可能弹出“是否接受传入网络连接”的确认，需要在这台电脑上同意。

**远程主机 / 迷你主机**：

1. 用专门的系统用户运行，不要用自己的登录用户，也不要用 root。
2. 优先使用正式发布的服务端 deb 包。它自带的 systemd 单元已经做了以下限制：
   - 文件系统只读（`ProtectSystem=strict`），只有 `/var/lib/easyagent` 可写；
   - 看不到 `/home`（`ProtectHome=true`），所以 `~/.ssh`、`~/.aws` 这类凭据对 bash 不可见；
   - 不能提权（`NoNewPrivileges`、空的 `CapabilityBoundingSet`、`RestrictSUIDSGID`）；
   - 独立的 `/tmp` 和 `/dev`，不能改内核参数、模块、时钟和主机名。
   需要让 agent 访问其他目录时，用 `systemctl edit easyagent` 追加 `ReadWritePaths=`，不要直接关掉这些选项。
3. 需要更强的隔离（例如让 agent 处理来路不明的仓库），把整个服务放进容器，只挂载工作目录：

   ```bash
   docker run --rm -it \
     --user "$(id -u):$(id -g)" \
     -v "$PWD:/work" -w /work \
     -e EA_PROVIDER -e EA_MODEL -e EA_BASE_URL -e EA_API_KEY \
     -e EA_SERVER_API_KEY -e EA_ENABLE_BASH=true \
     -p 127.0.0.1:8080:8080 \
     <装有 easyagent 的镜像> easyagent serve --listen :8080
   ```

   容器里看不到宿主机的家目录和凭据；端口只绑定到 `127.0.0.1`，再由下面的反向代理对外提供 HTTPS。

## HTTPS

`easyagent serve` 只提供明文 HTTP。监听非回环地址时会在启动日志里给出警告。令牌通过 `Authorization` 头传输，明文链路上任何能抓包的人都能拿到它，所以**跨网络访问必须经过 HTTPS 反向代理**，或者只在可信的内网 / VPN（如 Tailscale）里使用。

做法是让 EasyAgent 只监听回环地址，由反向代理终止 TLS：

```bash
easyagent serve --listen 127.0.0.1:8080
```

**Caddy**（自动申请证书）：

```caddyfile
agent.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

**Nginx**（流式输出和 WebSocket 需要关闭缓冲并转发升级头）：

```nginx
server {
    listen 443 ssl;
    server_name agent.example.com;
    ssl_certificate     /etc/letsencrypt/live/agent.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/agent.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_buffering off;
        proxy_read_timeout 1h;
    }
}
```

反向代理转发过来的请求来源是 `127.0.0.1`，EasyAgent 会把它当作本机请求：没设令牌时本机请求免认证，错误令牌限流也不对回环来源生效（不信任 `X-Forwarded-For`）。所以使用反向代理时**必须设置 `EA_SERVER_API_KEY`**，并在代理上自行限制请求频率。

桌面端和手机端连接远程主机时，地址填 `https://agent.example.com`。

## 验证 systemd 服务包

在一次性的 Ubuntu/systemd 虚拟机或 CI runner 中，先用 `scripts/build-server-deb.sh` 构建候选源码的 deb，再运行：

```sh
sudo python3 scripts/check_systemd.py --deb /path/to/easyagent-server_<version>-1_<arch>.deb
```

脚本拒绝已有 EasyAgent 安装的机器；安装完成后验证两个单元、健康检查、429/503 恢复、前台 bash、后台启动/读取/终止、带认证的 PTY、飞书桥接 TLS/WS 握手，并比较加固前后的 systemd 暴露评分。模型与飞书均连接本地模拟服务，不需要业务凭据，不发送实际消息。结束时卸载验收包。PR 的 `Linux systemd` 工作流执行相同脚本。

2026-10-22 在隔离的 Ubuntu 24.04 arm64、systemd 255 上通过上述检查，暴露评分从 9.0 降为 6.2。此结果验证部署约束及功能兼容性，不代表对真实飞书账号或公网链路的验收。
