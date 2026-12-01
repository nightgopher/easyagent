package com.hwj.easyagent.mobile

import android.content.Intent
import com.hwj.easyagent.mobile.ui.ShareReview
import com.hwj.easyagent.mobile.media.loadShares
import android.content.ActivityNotFoundException
import android.net.Uri
import android.os.Bundle
import android.provider.Settings
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.ComponentActivity
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.hwj.easyagent.mobile.ui.ChatScreen
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import com.hwj.easyagent.mobile.ui.CommandScreen
import com.hwj.easyagent.mobile.ui.ConnectionScreen
import com.hwj.easyagent.mobile.ui.EasyAgentTheme
import com.hwj.easyagent.mobile.ui.EmptyHomeScreen
import com.hwj.easyagent.mobile.ui.HostsScreen
import com.hwj.easyagent.mobile.ui.LocalSettingsScreen
import com.hwj.easyagent.mobile.ui.SessionsScreen
import com.hwj.easyagent.mobile.ui.UpdateDialog
import com.hwj.easyagent.mobile.backend.LOCAL_HOST_ID
import com.hwj.easyagent.mobile.updates.updateInstallIntent

class MainActivity : ComponentActivity() {
    private val updater get() = (application as EasyAgentApp).updater
    private val installPermission = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) {
        if (updater.state.value.file == null) updater.open() // Recover a cached download after process recreation.
        else if (packageManager.canRequestPackageInstalls()) installUpdate()
        else updater.installationError("尚未允许安装更新，可点击安装更新后重新授权")
    }

    private fun installUpdate() {
        if (!packageManager.canRequestPackageInstalls()) {
            try {
                installPermission.launch(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:$packageName")))
            } catch (_: ActivityNotFoundException) { updater.installationError("无法打开安装授权设置，请在系统设置中允许 EasyAgent 安装应用") }
            return
        }
        updater.install { file ->
            try { startActivity(updateInstallIntent(this, file)) }
            catch (_: ActivityNotFoundException) { updater.installationError("系统无法打开安装器，请稍后重试") }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) handleOpen(intent)
        setContent {
            EasyAgentTheme {
                Root(application as EasyAgentApp, ::installUpdate)
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handleOpen(intent)
    }

    override fun onStart() {
        super.onStart()
        AppVisibility.foreground = true
        (application as EasyAgentApp).connections.resume()
        updater.foreground()
        syncKeepAlive(this)
    }

    override fun onStop() {
        AppVisibility.foreground = false
        super.onStop()
    }

    private fun handleOpen(intent: Intent?) {
        if (intent?.action in listOf(Intent.ACTION_SEND, Intent.ACTION_SEND_MULTIPLE)) {
            (application as EasyAgentApp).acceptShare(requireNotNull(intent))
            return
        }
        val host = intent?.getStringExtra(Notifier.EXTRA_HOST) ?: return
        val session = intent.getStringExtra(Notifier.EXTRA_SESSION) ?: return
        (application as EasyAgentApp).pendingOpen.value = OpenRequest(host, session)
    }
}

@Composable
private fun Root(app: EasyAgentApp, onInstall: () -> Unit) {
    val context = LocalContext.current
    val connections = app.connections
    val current by connections.client.collectAsStateWithLifecycle()
    val state by connections.state.collectAsStateWithLifecycle()
    val localState by app.local.state.collectAsStateWithLifecycle()
    var editing by rememberSaveable { mutableStateOf(false) }
    var editingId by rememberSaveable { mutableStateOf<String?>(null) }
    var managing by rememberSaveable { mutableStateOf(false) }
    var localSettings by rememberSaveable { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val shareError by app.shareError.collectAsStateWithLifecycle()
    LaunchedEffect(shareError) { shareError?.let { error = it; app.shareError.value = null } }
    val shares by app.shares.collectAsStateWithLifecycle()
    var dismissedShares by rememberSaveable { mutableStateOf(emptyList<String>()) }
    val pendingOpen by app.pendingOpen.collectAsStateWithLifecycle()
    val scope = rememberCoroutineScope()

    fun select(id: String) {
        try {
            if (id == LOCAL_HOST_ID) app.local.start() // 未启动时先拉起内核；已运行则幂等
            connections.select(id)
            connections.refresh() // 本机主机随启停注入/移除
            managing = false
            syncKeepAlive(context)
        } catch (_: Exception) {
            error = "无法切换运行主机，请重试"
        }
    }

    /** 启用本机运行：未配置模型时先去设置页；配置齐了就启动内核并切过去。 */
    fun toggleLocal(enabled: Boolean) {
        app.settings.localEnabled = enabled
        if (enabled) {
            if (!app.local.configured()) {
                localSettings = true
            } else {
                app.local.start()
                select(LOCAL_HOST_ID)
            }
        } else {
            app.local.stop()
            connections.refresh()
            syncKeepAlive(context)
        }
    }

    // A notification names a host: switch to it first, then its chat opens below.
    LaunchedEffect(pendingOpen) {
        val request = pendingOpen ?: return@LaunchedEffect
        if (current?.config?.id != request.host && state.hosts.any { it.id == request.host }) select(request.host)
    }

    when {
        localSettings -> LocalSettingsScreen(
            settings = app.settings,
            state = localState,
            onBack = { localSettings = false },
            onApply = {
                if (app.settings.localEnabled) {
                    // 等旧内核优雅退出后再拉新进程，端口冲突交给 pickPort 兜底。
                    scope.launch {
                        app.local.stop()
                        delay(600)
                        app.local.start()
                        select(LOCAL_HOST_ID)
                    }
                }
                localSettings = false
            },
            onStop = {
                app.local.stop()
                connections.refresh()
                syncKeepAlive(context)
            },
        )
        editing -> key(editingId) {
            ConnectionScreen(
                initial = state.hosts.firstOrNull { it.id == editingId },
                canCancel = true,
                onUpdates = app.updater::open,
                onCancel = { editing = false },
                onSave = { config ->
                    connections.save(config)
                    editing = false
                    managing = false
                },
            )
        }
        state.hosts.isEmpty() || (!managing && current == null) -> EmptyHomeScreen(
            hasSavedHosts = state.hosts.isNotEmpty(),
            localSupported = app.local.available(),
            onConnect = {
                if (state.hosts.isEmpty()) { editingId = null; editing = true }
                else managing = true
            },
            onLocal = {
                if (app.settings.localEnabled) {
                    if (app.local.configured()) { app.local.start(); select(LOCAL_HOST_ID) }
                    else localSettings = true
                } else toggleLocal(true)
            },
            onUpdates = app.updater::open,
        )
        managing -> HostsScreen(
            connections = connections,
            canGoBack = true,
            onBack = { managing = false },
            onAdd = { editingId = null; editing = true },
            onEdit = { editingId = it.id; editing = true },
            onSelect = ::select,
            onUpdates = app.updater::open,
            localState = localState,
            localSupported = app.local.available(),
            localEnabled = app.settings.localEnabled,
            onLocalToggle = ::toggleLocal,
            onLocalSettings = { localSettings = true },
        )
        else -> key(current) {
            val client = requireNotNull(current)
            var chatId by rememberSaveable { mutableStateOf("") }
            var stewardId by rememberSaveable { mutableStateOf("") }
            var stewardFailed by rememberSaveable { mutableStateOf(false) }
            var showSessions by rememberSaveable { mutableStateOf(false) }
            var commanding by rememberSaveable { mutableStateOf(false) }
            if (commanding) {
                CommandScreen(client = client.api, onBack = { commanding = false })
            } else {
            LaunchedEffect(pendingOpen) {
                val request = pendingOpen ?: return@LaunchedEffect
                if (request.host == client.config.id) {
                    chatId = request.session
                    app.pendingOpen.value = null
                }
            }
            DisposableEffect(chatId) {
                AppVisibility.openChat = if (chatId.isEmpty()) null else "${client.config.id}/$chatId"
                onDispose { AppVisibility.openChat = null }
            }
            var keepAlive by remember { mutableStateOf(app.settings.keepAlive) }
            val capture = shares.firstOrNull { it.id !in dismissedShares }
            if (capture != null) ShareReview(capture, client,
                onDone = { dismissedShares = dismissedShares + capture.id; app.shares.value = loadShares(app) },
                onOpen = { chatId = it },
            )
            // 管家是唯一的常驻入口：进入主机先解析它的会话；旧版核心没有该
            // 端点时回退到会话列表。
            LaunchedEffect(client.config.id) {
                if (stewardId.isEmpty() && !stewardFailed) {
                    client.stewardSession(onResolved = { stewardId = it }, onFailure = { stewardFailed = true })
                }
            }
            when {
                chatId.isNotEmpty() -> ChatScreen(
                    client = client,
                    sessionId = chatId,
                    onBack = { chatId = "" },
                    onOpenSession = { chatId = it },
                )
                showSessions || (stewardId.isEmpty() && stewardFailed) -> SessionsScreen(
                    client = client,
                    connections = connections,
                    onOpen = { chatId = it },
                    onSelectHost = ::select,
                    onManageHosts = { managing = true },
                    onUpdates = app.updater::open,
                    keepAlive = keepAlive,
                    onToggleKeepAlive = { enabled ->
                        keepAlive = enabled
                        app.settings.keepAlive = enabled
                        syncKeepAlive(context)
                    },
                    onShares = { dismissedShares = emptyList() },
                    pendingShares = shares.size,
                    onCommand = { commanding = true },
                    onOpenSteward = {
                        showSessions = false
                        stewardFailed = false
                        if (stewardId.isEmpty()) client.stewardSession(onResolved = { stewardId = it }, onFailure = { stewardFailed = true })
                    },
                )
                stewardId.isNotEmpty() -> ChatScreen(
                    client = client,
                    sessionId = stewardId,
                    onBack = {},
                    isHome = true,
                    onOpenSessions = { showSessions = true },
                    onOpenSession = { chatId = it },
                )
                else -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            }
            }
        }
    }
    UpdateDialog(app.updater, onInstall)
    error?.let { message ->
        AlertDialog(
            onDismissRequest = { error = null },
            title = { Text("主机连接") },
            text = { Text(message) },
            confirmButton = { TextButton(onClick = { error = null }) { Text("确定") } },
        )
    }
}
