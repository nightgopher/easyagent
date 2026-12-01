package com.hwj.easyagent.mobile

import com.hwj.easyagent.mobile.backend.ApiClient
import java.io.File
import java.net.InetAddress
import java.net.ServerSocket
import java.nio.file.Files
import java.util.concurrent.TimeUnit
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 本机运行模式的协议闭环：用真 Go 核心（go run ./cmd/easyagent serve）在
 * 127.0.0.1 上起服务，验证宿主端 ApiClient 依赖的认证与端点行为。
 * 环境配方与 LocalCore.launch() 完全一致（含 EA_DISABLE_UPDATER、隔离 .env）。
 */
class ServeCoreTest {
    @Test fun embeddedServeEnforcesAuthAndServesLoopback() {
        val root = generateSequence(File(requireNotNull(System.getProperty("user.dir")))) { it.parentFile }.first { File(it, "go.mod").exists() }
        val coreData = Files.createTempDirectory("easyagent-core-data").toFile()
        val coreHome = Files.createTempDirectory("easyagent-core-home").toFile()
        File(coreHome, "mcp.json").writeText("{}")
        val port = ServerSocket(0, 1, InetAddress.getLoopbackAddress()).use { it.localPort }
        // 从宿主环境剥离 EA_*/Provider 变量，模拟手机上无宿主配置的纯净环境。
        val env = System.getenv().filterKeys { !it.startsWith("EA_") && it != "ANTHROPIC_API_KEY" && it != "OPENAI_API_KEY" }.toMutableMap()
        env += mapOf(
            "EA_DISABLE_UPDATER" to "1",
            "EA_DATA_DIR" to coreData.path,
            "EA_HOME" to coreHome.path,
            "EA_MCP_CONFIG" to File(coreHome, "mcp.json").path,
            "EA_SERVER_API_KEY" to "testtoken123",
            "EA_ALLOW_NO_AUTH" to "0",
            "EA_ALLOWED_ORIGINS" to "",
            "EA_ENABLE_TERMINAL" to "0",
            "EA_ENABLE_BASH" to "false",
            "EA_ENV_FILE" to File(coreData, "host.env").path,
            "EA_WORKSPACE" to coreData.path,
            "EA_PROVIDER" to "openai",
            "EA_API_KEY" to "sk-dummy",
            "EA_MODEL" to "gpt-test",
        )
        val log = Files.createTempFile("easyagent-serve-", ".log").toFile()
        val process = ProcessBuilder("go", "run", "./cmd/easyagent", "serve", "--listen", "127.0.0.1:$port")
            .directory(root).redirectErrorStream(true).redirectOutput(log)
            .apply { environment().clear(); environment().putAll(env) }
            .start()
        val http = OkHttpClient.Builder().callTimeout(15, TimeUnit.SECONDS).build()
        fun get(path: String, token: String? = null): Response =
            http.newCall(Request.Builder().url("http://127.0.0.1:$port$path").apply { token?.let { header("Authorization", "Bearer $it") } }.build()).execute()
        try {
            // 首次 `go run` 要编译整个核心，给足 120s；之后命中 Go 构建缓存。
            var health: Response? = null
            val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(120)
            while (System.nanoTime() < deadline) {
                if (!process.isAlive) break
                health = runCatching { get("/health") }.getOrNull() ?: run { Thread.sleep(400); null }
                if (health != null) break
            }
            assertTrue("embedded core did not start: ${log.readText().take(2000)}", health != null && health.code == 200)
            health!!.close()
            get("/sessions").use { assertEquals(401, it.code) }
            get("/sessions", "wrong-token").use { assertEquals(401, it.code) }
            get("/sessions", "testtoken123").use {
                assertEquals(200, it.code)
                assertEquals("[]", it.body!!.string().trim())
            }
            // WS 握手走 Bearer 头（与 ApiClient.openSocket 相同的鉴权路径）。
            val opened = java.util.concurrent.CountDownLatch(1)
            val socket: WebSocket = http.newWebSocket(
                Request.Builder().url("http://127.0.0.1:$port/ws").header("Authorization", "Bearer testtoken123").build(),
                object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) { opened.countDown() }
                },
            )
            assertTrue("ws handshake with bearer token failed", opened.await(15, TimeUnit.SECONDS))
            socket.cancel()
            // ApiClient（同模块 internal）按手机端的归一化/鉴权路径再验一遍连通性。
            kotlinx.coroutines.runBlocking {
                val client = ApiClient("http://127.0.0.1:$port", "testtoken123")
                client.http.newCall(Request.Builder().url("http://127.0.0.1:$port/models").header("Authorization", "Bearer testtoken123").build()).execute().use {
                    assertEquals(200, it.code)
                }
                client.close()
            }
        } finally {
            http.dispatcher.cancelAll(); http.connectionPool.evictAll(); http.dispatcher.executorService.shutdown()
            process.outputStream.close()
            if (!process.waitFor(10, TimeUnit.SECONDS)) process.destroy()
            coreData.deleteRecursively(); coreHome.deleteRecursively(); log.delete()
        }
    }
}
