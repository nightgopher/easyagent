# EasyAgent Android 手机端

EasyAgent 的 Android 原生客户端（Kotlin + Jetpack Compose，无 WebView），定位与 `desktop-native/` 对应：保存并切换多台运行主机（远程 Go 服务），复用 core 的认证 REST + `/ws` WebSocket 协议，做"口袋里的 Agent 遥控器"——对话、下发任务、审批、查看状态。

桌面主宿主 MyGo（`desktop-native/`）当前只支持 macOS/Windows/Linux 桌面与浏览器，没有 Android 目标，因此手机端不与桌面端共用 UI 框架；两者共享的是同一套协议语义（`desktop-native/backend.go` 的连接模型与 `projection.go` 的信封投影，本目录 `backend/` 包下为等价移植并带 JVM 单元测试）。

## 本机运行（内嵌 Go 核心）

除了连接远程主机，APK 还内置完整的 Go 核心（`cmd/easyagent serve`，交叉编译为 `jniLibs/arm64-v8a/libeasyagent-core.so`，由 `KeepAliveService` 保活的进程从 `nativeLibraryDir` 启动）：无需电脑即可在手机上运行 Agent，模型 API Key 直接保存在本机（Keystore 加密）。内核监听 `127.0.0.1` 并强制 Bearer 令牌；"本机"在主机列表中是一个内置条目（固定 id `local`，端口与令牌跨重启稳定），复用全部远程协议的会话、审批与通知链路。环境配方与桌面 `local_backend.go` 一致，另加 `EA_DISABLE_UPDATER=1`（自升级禁用，升级走 APK 应用内更新）。

- 仅 arm64 设备可用：Go 的 android/amd64 必须 cgo 外链，x86_64 与 v7a 设备无内核，本机入口自动降级为不可用（APK 保持 universal，远程模式不受影响）。
- M1 范围：文件工具限定在应用私有 workspace，bash/终端/MCP/skills 关闭；语音转写依赖主机的 `/asr/transcribe`，本机模式暂不可用（后续接端侧识别）。
- 工具注入点：`backend/LocalCore.kt`（进程控制）、`SettingsStore` 的 `local:*` 配置区、`ui/LocalSettingsScreen`（模型配置）。

## 功能

- 运行主机配置：可命名并保存多个服务地址 + 服务令牌（`EA_SERVER_API_KEY`，未设置时使用 `EA_API_KEY`），支持测试、编辑和移除；令牌按主机经 Android Keystore AES-GCM 加密落盘。
- 主机切换：会话列表顶部的下拉按钮快速切换，或从「更多 → 管理运行主机」添加和管理。各主机独立连接、重连、会话缓存与持久化草稿；切换不清空草稿或断开其他连接。保存的主机及所选主机在重启后恢复；旧版单主机配置自动迁移，无需重新输入令牌。
- 会话列表：拉取/新建/重命名/置顶/归档/删除，下拉刷新；待处理、进行中和未读结果优先，其余按置顶与项目分组。新建时可选项目目录和模型。手机上新建的会话默认**完全权限**（工具自动执行，`ask_user` 提问仍会弹出），可在聊天页「会话操作 → 权限」随时切回每次询问；「更多 → 后台保持连接」控制前台服务保活（默认开启）。
- 聊天：历史恢复（`GET /sessions/{id}/run` 快照）、流式文本与思考；完成后突出最终回答并折叠过程，运行中、失败和中断保留过程。工具调用卡片（参数/输出/详情、失败展开）、错误与上下文压缩提示、待发消息队列卡片（逐条编辑/立即发送/移除、暂停/恢复）。标题下方显示任务状态、上下文占用百分比（窗口已知时）与连接状态；「会话操作」可切换权限模式、切换模型（`GET /models`）、手动压缩上下文。
- 任务控制：运行中排队发送（`POST /queue`）、停止当前任务、工具审批（批准/拒绝）、失败任务一键继续（`POST /sessions/{id}/run/continue`，服务端 `can_continue` 时显示继续按钮）。
- 审批与问答：工具审批卡片可查看参数；`ask_user` 问答渲染成回答表单——每题按单选/多选列出选项（含说明），末尾固定「其他」自填项，按问题顺序提交 `answers`（`POST /run/confirm`），也可跳过；参数异常或解析失败时退回普通批准/拒绝卡片。问答类通知只给「跳过」，点通知本体回到会话作答。
- 附件与图片：输入框「+」可拍照、从相册多选或选择文件，上传到 `POST /sessions/{id}/attachments` 后随下一条消息发送；输入框上方显示缩略图，可移除。照片超过 4 MiB 或边长超过 2560 像素时自动缩放压缩为 JPEG，其他文件超过 4 MiB 直接提示。会话流里的用户图片经共享图片加载器（Coil）显示缩略图——按主机地址自动注入令牌、内存与磁盘缓存、按目标尺寸降采样；点按全屏查看，支持双指缩放、拖动与双击复位。
- 草稿：输入框内容按主机+会话落盘（发送成功后清空），进程被系统回收后重开应用可恢复。
- 语音输入：点麦克风开始录音（16 kHz WAV，最长 2 分钟），可取消；结束后由运行主机的 `POST /asr/transcribe` 转写，文字填入输入框供修改，不会直接发送。转写失败可重试或放弃；主机未配置 ASR 时显示服务端错误。
- 循环任务：聊天页右上角「循环任务」查看当前会话的 `/loop`（内容、间隔、剩余时间、上次执行），可以停止，或选择间隔（5 分钟–1 小时）和持续时间（1 小时–3 天）新建；新建通过主机的 `/loop` 命令完成，与 TUI 行为一致。循环只保存在服务进程内存中，服务重启后需要重新设置。
- WebSocket 断线自动重连（1s 起指数退避，上限 15s），重连后按 `after_seq` 续订，不丢事件。
- 后台保活：默认开启的前台服务（常驻低优先级通知，`dataSync` 类型）在应用退到后台后维持进程与 WebSocket，让审批和结果通知能送达；可在会话列表「更多 → 后台保持连接」关闭。进程被杀后由系统拉起并自动恢复各主机连接。
- 应用更新：启动或回到前台时自动检查正式版本（最多每 6 小时一次，可关闭）；连接页、运行主机页和会话列表「更多 → 检查更新」均可手动检查。展示新版本和更新说明，确认后下载并显示进度，支持取消、失败重试；已下载的完整 APK 可在重新检查后复用。下载流量独立于运行主机，不携带主机令牌。
- 通知：打开过的会话出现待审批（或待回答），或运行结束（完成、失败、中断）时发通知。正在前台查看该会话时不打扰。待审批通知可以直接点「批准」「拒绝」，点通知本身会切到对应主机并打开会话。首次发送消息时（Android 13 及以上）会请求通知权限，拒绝后不再发送。
  - 限制：不开启后台保活时，通知依赖 App 进程和 WebSocket 存活，App 被系统回收后收不到；服务端对无人处理的审批两分钟后自动拒绝。只覆盖本次运行中打开过的会话（订阅过的会话）。

## 安装正式 APK

下载 [正式 APK](https://github.com/nightgopher/easyagent/releases/latest/download/easyagent-android.apk)（Android 8.0 / API 26 及以上）。如果手机浏览器直接下载 APK 反复中断，可改用 [ZIP 备用包](https://github.com/nightgopher/easyagent/releases/latest/download/easyagent-android.zip)（从 v0.19.2 起提供），解压后打开其中的 `easyagent-android.apk` 安装；ZIP 内的 APK 与同一 Release 的独立 APK 完全一致。

在 Android 上打开 APK 并允许本次来源安装，或使用 `adb install -r easyagent-android.apk`。两种下载格式均可对照同一 [Release](https://github.com/nightgopher/easyagent/releases/latest) 的 `checksums.txt` 验证 SHA-256。

从 v0.19.0 起 APK 使用固定发布证书，后续正式 APK 可以覆盖更新并保留应用数据；此前自行构建的 Debug APK 签名不同，不能直接覆盖，迁移前需自行保留连接信息，再卸载旧 Debug 应用。

从 v0.25.0 起可在应用内更新：检查新版本 → 查看说明并下载 → 安装更新。客户端核对 GitHub Release（GitHub 连接失败时改用 Gitee 镜像 `weijian-huang/easyagent`，下载也会在两处之间互为备用）、`release.json`、APK 大小与 SHA-256，并验证包名、递增版本号、Android 系统要求及与已安装应用一致的签名；安装前再次校验文件。首次点击安装会引导到 Android 的「允许此来源安装应用」，返回后打开系统安装确认。拒绝授权或取消安装会保留下载，可稍后继续；覆盖安装保留主机配置和加密凭据。应用被系统结束时不会保证后台下载继续，残留的未完成文件会清理，重开后可手动检查并重试。

v0.24.0 及更早版本尚无应用内更新入口，需要先手动下载并覆盖安装一次 v0.25.0 或更新版本；之后即可使用上述流程。

## 从源码构建

需要 JDK 17 与 Android SDK（compileSdk 35，minSdk 26）：

```sh
cd mobile-native
JAVA_HOME=<jdk17路径> ANDROID_HOME=<sdk路径> ./gradlew assembleDebug
# 产物 app/build/outputs/apk/debug/app-debug.apk
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

首次构建会从 google()/mavenCentral() 拉取 AGP/Kotlin/Compose 依赖。协议层测试：

```sh
./gradlew --no-daemon :app:testDebugUnitTest :app:lintDebug :app:assembleDebug
```

Verify CI 与正式 Release 的验证阶段均执行上述单元测试、Lint 与 Debug APK 构建。开发版 versionName 从 `desktop-native/mygo.json` 读取，Debug versionCode 为 1；正式构建由发布脚本注入与 tag 对应的版本和递增 versionCode。

UI 验收使用仓库根目录的 `bash scripts/check-android-ui.sh`（生成同证书测试升级包，再运行当前版本），需已启动 Android 模拟器或连接测试设备。`Android UI` 工作流覆盖 API 31/34/35，正式 Release 的 Android 构建等待该矩阵通过。用例启动实际 Activity，连接带认证的本地 HTTP/WebSocket 模拟服务，覆盖凭据、主机切换、草稿、流式对话、审批、排队、停止、重连、横屏与深色模式；不调用真实模型。发布前按 [Android 验收清单](../docs/QA_ANDROID.md) 记录候选版本与人工项目。

演练正式构建（需要设置 `JAVA_HOME`、`ANDROID_HOME` 并安装 Build Tools 35.0.1），从仓库根目录运行：

```sh
python3 scripts/build-android.py build /tmp/easyagent-android-check --test-signing
```

输出目录须不存在。演练使用一次性密钥，验证 Release APK 的版本、应用标识、签名和非 Debug 属性，不使用正式私钥。正式发布与证书配置见 [发布指南](../docs/RELEASING.md#android-签名与发布)。

## 源码边界

- `backend/`：REST / WebSocket、Wire 类型、事件投影和 Android Keystore 凭据存储。
- `ui/`：连接、会话、聊天与 Compose 组件；`MainActivity.kt` 为系统入口。
- `app/src/test/`：协议投影与 HTTP 交互的 JVM 回归测试，不要求真实模型或运行主机。

手机端通过同一套 [核心 API](../docs/API.md) 与服务通信。Go 服务、桌面模块与 Android 工程的构建和依赖相互独立，见 [架构](../docs/ARCHITECTURE.md#客户端与构建单元)。

## 连接说明

手机需能访问运行主机：家庭局域网，或接入与主机相同的 tailnet 后使用其虚拟网地址。地址形如 `http://<主机>:8080`；tailnet 链路由 WireGuard 加密，应用内允许明文 HTTP（`usesCleartextTraffic`）。令牌与网页端登录用的服务令牌相同：优先使用 core 的 `EA_SERVER_API_KEY`，未配置时兼容使用 `EA_API_KEY`。

部署相关的地址与密钥不写入本仓库。

首次启动没有配置时会显示未连接主页，点击「连接电脑」进入连接页，也可返回主页。可先测试，再「保存并连接」；暂时离线的主机也可保存，客户端会持续重试。令牌无法解密时，该主机不会发送无认证请求，可在「运行主机」页重新编辑令牌。移除连接只删除此手机的配置、凭据与缓存，不删除服务器会话；修改地址或令牌会重建该连接的会话缓存，以免跨主机复用状态。

扫码远程访问：添加主机页可选择「扫码配对电脑」或「粘贴配对码」，对应电脑设置 → 手机远程访问。连接通过端到端 TLS 中继，支持现有聊天、审批和附件，无需 VPN；接入码仅在电脑首次注册时使用。配对码 5 分钟有效、只能消费一次，设备凭据经 Keystore 加密。已有直连主机继续可用。详见[远程访问说明](../docs/RELAY_ACCESS_DESIGN.md)。集成单测还需要根 `go.mod` 对应的 Go，用于运行本地中继测试服务。

## 手机收集与成果

- 系统分享菜单可接收文本、链接、图片、PDF 和二进制文件（来源 App 必须提供内容 URI）。最多 8 个附件，沿用 4 MiB 上传限制及图片压缩；先复制到本机私有目录，确认后上传，支持稍后处理。纯文本可存入主机收件箱，文件可带入新会话草稿，仍需点击发送才执行。
- 「更多 → 收件箱」查看已收集的材料，并带入新会话整理；「待处理分享」恢复本机暂存内容。
- 聊天页「文件与知识」浏览当前项目、搜索和预览知识、查看项目未提交 Git 差异；支持 Markdown、图片和分页 PDF 预览。可将文件/知识引用到下一条消息，或将已完成回答保存为新的 Markdown 文件（不覆盖同名文件）。
- 文本、已上传附件、文件引用和重试请求 ID 保存到本机私有存储，按主机身份隔离；删除主机连接同时清除其草稿。恢复前台时补查最近 12 个未归档会话及已经打开的任务，结果显示未读标记；打开结果后标记已读。

## 边界与已知限制

- Markdown 渲染标题、列表、引用、表格、分隔线、围栏代码块（带语言标签与复制按钮）与行内加粗/斜体/删除线/行内代码/链接；不支持代码语法高亮与 Markdown 图片。
- 聊天投影缓存保留在应用进程内；切换主机不会丢失，结束应用进程后通过快照与订阅恢复。输入框草稿已按主机+会话落盘。
- 未实现：会话分支（fork）、任务文件变更/回滚视图、手机编辑现有文件、MCP/技能市场、本地核心进程模式（手机端只连远程主机）。需要时按 desktop-native 对应实现逐步补齐。
- 权限模式按会话保存在服务端：手机切到「完全」后，同一会话在桌面/TUI 里同样是完全权限；「完全」只跳过工具审批，`ask_user` 提问仍会等待回答。
- 明文 HTTP 任意开启：仅在私有网络/tailnet 内使用；接入公网主机时请配置 HTTPS。
