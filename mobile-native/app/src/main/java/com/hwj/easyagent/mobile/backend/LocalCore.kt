package com.hwj.easyagent.mobile.backend

import android.content.Context
import java.io.File
import java.net.HttpURLConnection
import java.net.ServerSocket
import java.net.URL
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/** 本机运行内核的进程状态机。 */
sealed interface LocalCoreState {
    data object Stopped : LocalCoreState
    data object Starting : LocalCoreState
    data class Running(val url: String) : LocalCoreState
    data class Failed(val message: String) : LocalCoreState
}

/**
 * 内嵌 Go 核心的进程控制器（本机运行模式）。
 *
 * 核心二进制随 APK 打包为 jniLibs/arm64-v8a/libeasyagent-core.so；Android 10+ 的
 * W^X 策略禁止 exec 数据目录文件，但 legacy 抽取（useLegacyPackaging）后
 * nativeLibraryDir 下的 .so 可执行——这是 ProcessBuilder 的启动路径。
 *
 * serve 模式监听 127.0.0.1 并要求 Bearer 令牌。端口与令牌首次生成后持久化，
 * 让 AgentClient.storageIdentity 跨重启稳定（草稿与已读标记不丢）。
 * 环境配方与桌面 local_backend.go 一致，另加 EA_DISABLE_UPDATER=1 禁自升级。
 */
class LocalCore(private val context: Context, private val settings: SettingsStore) {

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val mutableState = MutableStateFlow<LocalCoreState>(LocalCoreState.Stopped)
    val state = mutableState.asStateFlow()
    private val process = AtomicReference<Process?>(null)
    private var consecutiveCrashes = 0

    /** 此设备能否运行内嵌核心：ABI 匹配且 .so 已随 APK 落到 nativeLibraryDir。 */
    fun available(): Boolean = coreBinary().isFile

    /** 模型三要素是否已配置（serve 模式缺 provider 会启动失败，先引导去设置页）。 */
    fun configured(): Boolean = settings.localConfigured()

    /** 本机主机的连接配置；不可用或未启用时为 null，由 HostConnections 注入内置主机。 */
    fun hostConfig(): HostConfig? {
        if (!available() || !settings.localEnabled) return null
        val token = settings.localToken() ?: return null
        return HostConfig("http://127.0.0.1:${settings.localPort}", token, LOCAL_HOST_ID, "本机运行")
    }

    /** 幂等启动：已在跑或正在启动时直接返回。失败经 [state] 上报。 */
    fun start() {
        if (!available()) {
            mutableState.value = LocalCoreState.Failed("此设备不支持本机运行（需要 arm64 设备）")
            return
        }
        if (!settings.localConfigured()) {
            mutableState.value = LocalCoreState.Failed("请先在设置里填写模型提供方、API Key 和模型名")
            return
        }
        if (process.get() != null || mutableState.value is LocalCoreState.Starting || mutableState.value is LocalCoreState.Running) return
        // 同步生成令牌：hostConfig() 随即可用，HostConnections 注入内置主机不依赖内核启动完成。
        settings.ensureLocalToken()
        mutableState.value = LocalCoreState.Starting
        scope.launch { launch() }
    }

    /** 停止内核（SIGTERM 走 Go 的优雅退出路径；超时强杀）。 */
    fun stop() {
        val current = process.getAndSet(null) ?: return
        current.destroy()
        scope.launch {
            val exited = withTimeoutOrNull(5_000) { withContext(Dispatchers.IO) { current.waitFor() } }
            if (exited == null) current.destroyForcibly()
        }
    }

    private suspend fun launch() = withContext(Dispatchers.IO) {
        try {
            val port = pickPort()
            settings.localPort = port
            val token = settings.ensureLocalToken()
            val coreDir = File(context.filesDir, "local-core").apply {
                File(this, "core-data").mkdirs()
                File(this, "core-home").mkdirs()
                File(this, "workspace").mkdirs()
                File(this, "core-home/mcp.json").takeIf { !it.exists() }?.writeText("{}")
            }
            val env = buildMap {
                put("EA_DISABLE_UPDATER", "1")
                put("EA_DATA_DIR", File(coreDir, "core-data").absolutePath)
                put("EA_HOME", File(coreDir, "core-home").absolutePath)
                put("EA_MCP_CONFIG", File(coreDir, "core-home/mcp.json").absolutePath)
                put("EA_SERVER_API_KEY", token)
                put("EA_ALLOW_NO_AUTH", "0")
                put("EA_ALLOWED_ORIGINS", "")
                put("EA_ENABLE_TERMINAL", "0")
                put("EA_ENABLE_BASH", "false")
                // .env 不存在即可：隔离宿主环境，手机配置全部走显式 env。
                put("EA_ENV_FILE", File(coreDir, "host.env").absolutePath)
                put("EA_WORKSPACE", File(coreDir, "workspace").absolutePath)
                put("EA_PROVIDER", settings.localProvider)
                put("EA_MODEL", settings.localModel)
                if (settings.localBaseUrl.isNotBlank()) put("EA_BASE_URL", settings.localBaseUrl)
                put("EA_API_KEY", requireNotNull(settings.localApiKey()))
            }
            val builder = ProcessBuilder(coreBinary().absolutePath, "serve", "--listen", "127.0.0.1:$port")
                .redirectErrorStream(true)
            builder.environment().clear()
            builder.environment().putAll(env)
            val started = builder.start()
            // 独立线程排空 stdout，防止管道写满阻塞内核；协程继续做健康轮询。
            // 进程退出/被杀时流会抛异常，必须吞掉——Android 上线程未捕获异常
            // 会经默认 handler 崩掉整个宿主进程。
            Thread {
                try {
                    started.inputStream.use { it.readBytes() }
                } catch (_: Exception) {
                }
            }.apply { isDaemon = true; name = "local-core-stdout" }.start()
            if (!process.compareAndSet(null, started)) {
                started.destroy()
                return@withContext
            }
            val url = "http://127.0.0.1:$port"
            val deadline = System.currentTimeMillis() + HEALTH_TIMEOUT_MS
            while (System.currentTimeMillis() < deadline && process.get() === started && isActive) {
                if (healthy(url, token)) {
                    consecutiveCrashes = 0
                    mutableState.value = LocalCoreState.Running(url)
                    watchExit(started, url, token)
                    return@withContext
                }
                if (started.isAlive) delay(400) else break
            }
            if (process.compareAndSet(started, null)) {
                started.destroy()
                mutableState.value = LocalCoreState.Failed("核心启动超时或提前退出")
            }
        } catch (e: Exception) {
            process.set(null)
            mutableState.value = LocalCoreState.Failed(e.message ?: "无法启动内嵌核心")
        }
    }

    /** 监听内核意外退出：自动重启几次，仍失败则落 Failed（UI 可再手动启动）。 */
    private fun watchExit(started: Process, url: String, token: String) {
        scope.launch {
            val code = withContext(Dispatchers.IO) { started.waitFor() }
            if (process.getAndSet(null) !== started) return@launch // 主动 stop()，无需处理
            mutableState.value = LocalCoreState.Stopped
            if (!settings.localEnabled) return@launch
            if (++consecutiveCrashes <= MAX_CRASH_RESTARTS) {
                delay(2_000)
                if (settings.localEnabled && process.get() == null) {
                    mutableState.value = LocalCoreState.Starting
                    launch()
                }
            } else {
                mutableState.value = LocalCoreState.Failed("核心连续退出（code=$code），已停止自动重启；请在设置中重试")
            }
        }
    }

    private fun pickPort(): Int {
        val wanted = settings.localPort
        for (candidate in wanted..wanted + 20) {
            try {
                ServerSocket(candidate, 1, java.net.InetAddress.getLoopbackAddress()).close()
                return candidate
            } catch (_: Exception) {
            }
        }
        // 全部被占：交由内核在显式端口上失败，错误经 state 上报。
        return wanted
    }

    private fun healthy(url: String, token: String): Boolean = try {
        val connection = URL("$url/health").openConnection() as HttpURLConnection
        connection.connectTimeout = 1_000
        connection.readTimeout = 1_000
        connection.setRequestProperty("Authorization", "Bearer $token")
        val ok = connection.responseCode == 200
        connection.disconnect()
        ok
    } catch (_: Exception) {
        false
    }

    private fun coreBinary(): File = File(context.applicationInfo.nativeLibraryDir, "libeasyagent-core.so")

    companion object {
        /** 本机内核的默认监听端口；被占用时顺延并持久化。 */
        const val DEFAULT_PORT = 18080
        private const val HEALTH_TIMEOUT_MS = 30_000L
        private const val MAX_CRASH_RESTARTS = 5
    }
}
