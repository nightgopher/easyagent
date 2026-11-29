<div align="center">

# EasyAgent

**把你的编程 Agent，装进桌面、手机和飞书。**

原生桌面端 · Android 手机端 · Web 工作区 · 终端 TUI · 飞书机器人，全端共用同一套本地优先会话。<br />
在对话中读写代码、按步审批工具执行，离开电脑也能随时查看进度与接收交付文件。

简体中文 · [English](README_EN.md)

[![Release](https://img.shields.io/github/v/release/nightgopher/easyagent?color=34d399&label=release&style=flat-square)](https://github.com/nightgopher/easyagent/releases/latest)
[![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux%20%7C%20Android-1f2d2e?style=flat-square)](https://nightgopher.github.io/easy-suite/download/)
[![Built with](https://img.shields.io/badge/built%20with-Go%20%2B%20MyGo-00ADD8?style=flat-square)](go.mod)
[![License](https://img.shields.io/github/license/nightgopher/easyagent?color=38bdf8&style=flat-square)](LICENSE)

<br />

[![下载 macOS Apple Silicon](https://img.shields.io/badge/macOS-Apple%20Silicon%20.dmg-11181c?style=for-the-badge&logo=apple&logoColor=white)](https://github.com/nightgopher/easyagent/releases/latest/download/easyagent-native-darwin-arm64.dmg)
[![下载 Windows 版](https://img.shields.io/badge/Windows-x64%20setup.exe-0078D4?style=for-the-badge&logo=windows&logoColor=white)](https://github.com/nightgopher/easyagent/releases/latest/download/easyagent-native-windows-amd64-setup.exe)
[![下载 Linux 版](https://img.shields.io/badge/Linux-.deb%20%2F%20tar.gz-1d4ed8?style=for-the-badge&logo=linux&logoColor=white)](https://github.com/nightgopher/easyagent/releases/latest)
[![下载 Android APK](https://img.shields.io/badge/Android-APK%20%E4%B8%8B%E8%BD%BD-15803d?style=for-the-badge&logo=android&logoColor=white)](https://github.com/nightgopher/easyagent/releases/latest/download/easyagent-android.apk)

<br />

[官方网站](https://nightgopher.github.io/easy-suite/) · [下载中心](https://nightgopher.github.io/easy-suite/download/) · [52 秒宣传片](https://nightgopher.github.io/easy-suite/#easyagent) · [文档中心](https://nightgopher.github.io/easy-suite/docs/) · [参与贡献](docs/CONTRIBUTING.md)

<br />

<img src="https://nightgopher.github.io/easy-suite/screenshots/easyagent-desktop.webp" alt="EasyAgent 原生桌面客户端" width="860" />

</div>

---

## 核心体验

- **原生桌面，开箱顺滑**：Go / MyGo 原生客户端，支持切换本机与多台远程主机，凭据存在系统钥匙串，告别网页卡顿。
- **离开电脑，手机和飞书接着用**：Android 原生客户端随时查看输出、审批敏感命令；飞书长连接机器人支持实时刷新卡片并直达交付文件。
- **工具审批与长会话不丢进度**：每一步文件修改、终端命令都可按步确认；Web / 终端断线可恢复，历史会话按工作区归档。
- **主流模型自由接入**：支持 OpenAI、Anthropic (Claude)、智谱 GLM 等兼容接口；配合 [EasyGateway](https://github.com/nightgopher/easygateway) 可实现多模型自动切换与 GPT 等订阅额度复用。
- **MCP 与技能市场**：原生支持 MCP 工具扩展（stdio / Streamable HTTP / OAuth），内置技能市场一键安装到 `~/.agents/skills`。

## 52 秒产品宣传片

点击封面前往官网观看完整 1080p 演示（原生桌面、个人管家与 Android 远程审批）：

[![观看 EasyAgent 52 秒产品宣传片](https://nightgopher.github.io/easy-suite/videos/easyagent-promo-poster.jpg)](https://nightgopher.github.io/easy-suite/#easyagent)

## 快速开始

### 1. 桌面端 / 手机端

从上方按钮或 [Easy Suite 下载页](https://nightgopher.github.io/easy-suite/download/) 安装对应版本：
- **macOS**：打开 `.dmg` 拖入 Applications；可在「设置 → 通用 → 命令行」一键启用 `easyagent` 终端命令。
- **Windows**：运行 `setup.exe` 安装向导完成安装（x64）。
- **Linux**：安装 `.deb` 包，或使用 `tar.gz` + 安装脚本（支持应用内自动更新）。
- **Android**：下载 `.apk` 安装后，扫码或填写主机地址连接桌面 / 服务器。
- **模型连接**：在桌面端「设置 → 模型连接」填入你的 OpenAI / Claude / 智谱 GLM 密钥，或填入本地 [EasyGateway](https://github.com/nightgopher/easygateway) 地址（默认 `http://localhost:4001`）。

### 2. 命令行一键安装（macOS / Linux）

```bash
curl -fsSL https://raw.githubusercontent.com/nightgopher/easyagent/main/scripts/install.sh | bash
```

在项目目录配置 `.env`（或 `~/.easyagent/.env`）：

```dotenv
EA_PROVIDER=openai
EA_BASE_URL=http://localhost:4001   # 或其他 OpenAI 兼容服务地址
EA_MODEL=your-model-id
EA_API_KEY=your-api-key
```

常用命令：

```bash
easyagent                                 # 交互式终端 TUI（按步询问工具审批）
easyagent -y                              # 自动批准模式
easyagent run -p "分析这个项目"            # 执行单次任务并退出
easyagent serve --listen 127.0.0.1:8080   # 启动 Web 工作区
easyagent update                          # 校验 SHA-256 并升级到最新 Release
```

<details>
<summary>TUI 常用快捷键</summary>

| 按键 / 命令 | 作用 |
|---|---|
| `Enter` / `Ctrl+J` | 发送消息 / 换行 |
| `Ctrl+P` 或 `/models` | 打开可搜索模型选择器 |
| `Ctrl+G` 或 `/sessions` | 打开会话选择器与历史搜索 |
| `Ctrl+R` | 搜索当前会话输入历史并回填 |
| `Ctrl+O` / `Ctrl+T` | 展开最近工具组 / 进入工具浏览 |
| `F2` / `F3` | 复制最近回复 / 复制完整对话与工具结果 |
| `/loop 5m <任务>` | 创建定时循环任务（`/loop clear` 停止） |

</details>

## 从源码构建

需要 Go（具体版本见 [go.mod](go.mod)）：

```bash
git clone https://github.com/nightgopher/easyagent.git
cd easyagent
make build
cp .env.example .env && ./bin/easyagent
```

## 文档与开发

- 完整使用手册、配置项与部署说明请访问 **[Easy Suite 在线文档中心](https://nightgopher.github.io/easy-suite/docs/)**。
- 源码架构、SDK 边界与贡献规范见仓库内 [docs/](docs/)（含 [架构说明](docs/ARCHITECTURE.md) 与 [贡献指南](docs/CONTRIBUTING.md)）。

## 许可

项目代码使用 [MIT License](LICENSE)，第三方组件许可保留在各自目录。
