<div align="center">

# EasyAgent

**A Go-powered personal AI coding assistant and agent workbench — native desktop, Android, web, terminal TUI, and Feishu.**

Read and edit code in conversation, approve tools step-by-step, and keep resumable sessions across every device.<br />
Local-first, open-source, and backed by a reusable Go SDK.

[简体中文](README.md) · English

[![Release](https://img.shields.io/github/v/release/nightgopher/easyagent?color=34d399&label=release&style=flat-square)](https://github.com/nightgopher/easyagent/releases/latest)
[![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux%20%7C%20Android-1f2d2e?style=flat-square)](https://nightgopher.github.io/easy-suite/download/)
[![Built with](https://img.shields.io/badge/built%20with-Go%20%2B%20MyGo-00ADD8?style=flat-square)](go.mod)
[![License](https://img.shields.io/github/license/nightgopher/easyagent?color=38bdf8&style=flat-square)](LICENSE)

<br />

[![Download macOS Apple Silicon](https://img.shields.io/badge/macOS-Apple%20Silicon%20.dmg-11181c?style=for-the-badge&logo=apple&logoColor=white)](https://github.com/nightgopher/easyagent/releases/latest/download/easyagent-native-darwin-arm64.dmg)
[![Download Windows](https://img.shields.io/badge/Windows-x64%20setup.exe-0078D4?style=for-the-badge&logo=windows&logoColor=white)](https://github.com/nightgopher/easyagent/releases/latest/download/easyagent-native-windows-amd64-setup.exe)
[![Download Linux](https://img.shields.io/badge/Linux-.deb%20%2F%20tar.gz-1d4ed8?style=for-the-badge&logo=linux&logoColor=white)](https://github.com/nightgopher/easyagent/releases/latest)
[![Download Android APK](https://img.shields.io/badge/Android-APK%20Download-15803d?style=for-the-badge&logo=android&logoColor=white)](https://github.com/nightgopher/easyagent/releases/latest/download/easyagent-android.apk)

<br />

[Website](https://nightgopher.github.io/easy-suite/) · [Downloads](https://nightgopher.github.io/easy-suite/download/) · [52s Promo Video](https://nightgopher.github.io/easy-suite/#easyagent) · [Docs](https://nightgopher.github.io/easy-suite/docs/) · [Contributing](docs/CONTRIBUTING.md)

<br />

<img src="https://nightgopher.github.io/easy-suite/screenshots/easyagent-desktop.webp" alt="EasyAgent Native Desktop" width="860" />

</div>

---

> Documentation is Chinese-first. See [README.md](README.md) and the [Online Docs Center](https://nightgopher.github.io/easy-suite/docs/) for full manuals; this page covers the essentials in English.

## Highlights

- **Native Desktop**: Go / MyGo desktop app with local & remote host switching, slash commands, tool approval, and system keychain credential storage.
- **Mobile & Feishu Companion**: Native Kotlin / Jetpack Compose Android app for remote host switching and approvals, plus Feishu bot integration with streaming cards and file delivery.
- **Web Workspace & Terminal TUI**: Full-screen TUI with `/loop` scheduled tasks and resumable browser workspace.
- **Any Model & Gateway**: Works with OpenAI, Anthropic, Zhipu GLM, or [EasyGateway](https://github.com/nightgopher/easygateway) for multi-model fallback and subscription quota sharing.
- **MCP & Skills**: Official Go SDK MCP transports (stdio / Streamable HTTP / OAuth) and shared skill market (`~/.agents/skills`).

## Quickstart

One-line CLI install (macOS / Linux):

```bash
curl -fsSL https://raw.githubusercontent.com/nightgopher/easyagent/main/scripts/install.sh | bash
```

Minimal configuration (`EA_*` prefix in `.env` or `~/.easyagent/.env`):

```dotenv
EA_PROVIDER=openai
EA_BASE_URL=http://localhost:4001
EA_MODEL=your-model-id
EA_API_KEY=your-api-key
```

Run TUI or Web workspace:

```bash
easyagent                                 # interactive TUI
easyagent serve --listen 127.0.0.1:8080   # web workspace & HTTP API
```

Or build from source (requires Go — see [go.mod](go.mod)):

```bash
git clone https://github.com/nightgopher/easyagent.git
cd easyagent
make build
cp .env.example .env && ./bin/easyagent
```

## Security & Contributing

- Report vulnerabilities privately via GitHub's **Report a vulnerability** button on the [Security tab](https://github.com/nightgopher/easyagent/security) — see [SECURITY.md](SECURITY.md).
- See [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md) for the full verify pipeline (Go tests, vet, golangci-lint, race + coverage gates, govulncheck, and Android checks).
