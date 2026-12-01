package com.hwj.easyagent.mobile

import android.app.Application
import coil.ImageLoader
import android.content.Intent
import kotlinx.coroutines.*
import com.hwj.easyagent.mobile.backend.HostConnections
import com.hwj.easyagent.mobile.backend.SettingsStore
import kotlinx.coroutines.flow.MutableStateFlow
import com.hwj.easyagent.mobile.backend.LocalCore
import com.hwj.easyagent.mobile.updates.AppUpdater
import com.hwj.easyagent.mobile.updates.createAppUpdater
import okhttp3.OkHttpClient

/** A host and session to open, e.g. after tapping a notification. */
data class OpenRequest(val host: String, val session: String)

class EasyAgentApp : Application() {
    lateinit var connections: HostConnections
        private set
    lateinit var settings: SettingsStore
        private set
    lateinit var local: LocalCore
        private set
    lateinit var imageLoader: ImageLoader
        private set
    internal lateinit var updater: AppUpdater

    val shareError = MutableStateFlow<String?>(null)
    val shares = MutableStateFlow<List<com.hwj.easyagent.mobile.media.SharedCapture>>(emptyList())

    /** Set by MainActivity from a notification's intent; consumed by the UI. */
    val pendingOpen = MutableStateFlow<OpenRequest?>(null)

    private val shareScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    fun acceptShare(intent: Intent) {
        shareScope.launch {
            try {
                com.hwj.easyagent.mobile.media.receiveShare(this@EasyAgentApp, intent)
                shares.value = withContext(Dispatchers.IO) { com.hwj.easyagent.mobile.media.loadShares(this@EasyAgentApp) }
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                shareError.value = "无法接收分享：${e.message}"
            }
        }
    }

    override fun onCreate() {
        super.onCreate()
        shares.value = com.hwj.easyagent.mobile.media.loadShares(this)
        updater = createAppUpdater(this)
        settings = SettingsStore(this)
        local = LocalCore(this, settings)
        val notifier = Notifier(this)
        connections = HostConnections(settings, { client, alert -> notifier.post(client, alert) }, localHost = local::hostConfig)
        // 附件图片的共享加载器：按图片地址匹配已保存主机并注入 Bearer 令牌，自带内存与磁盘缓存。
        val http = OkHttpClient.Builder().followRedirects(false).build()
        imageLoader = ImageLoader.Builder(this)
            .callFactory(okhttp3.Call.Factory { request ->
                val token = connections.tokenFor(request.url.toString())
                val authenticated = if (token.isNullOrEmpty()) request else request.newBuilder().header("Authorization", "Bearer $token").build()
                // Relay attachments use the same pinned transport as REST/chat.
                (connections.httpFor(request.url.toString()) ?: http).newCall(authenticated)
            })
            .crossfade(true)
            .build()
    }
}
