package com.hwj.easyagent.mobile

import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.hwj.easyagent.mobile.backend.LocalCoreState
import com.hwj.easyagent.mobile.backend.LOCAL_HOST_ID
import okhttp3.OkHttpClient
import okhttp3.Request
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume
import org.junit.Test
import org.junit.runner.RunWith

/**
 * 本机运行在真机/模拟器上的端到端验证：内核 exec、127.0.0.1 健康检查、
 * HostConnections 注入内置主机。仅 arm64 设备执行（Go 的 android/amd64
 * 必须 cgo 外链，x86_64 CI 模拟器与 v7a 老设备无核心，自动跳过）。
 */
@RunWith(AndroidJUnit4::class)
class LocalCoreDeviceTest {
    @Test fun coreExecutesAndServesLoopback() {
        val app = ApplicationProvider.getApplicationContext<EasyAgentApp>()
        Assume.assumeTrue("此设备无内嵌核心（非 arm64），跳过", app.local.available())
        app.updater.setAutomatic(false)
        // 内核未配置模型时拒绝启动，先种入测试配置（内存 prefs 不落真实数据）。
        app.settings.localProvider = "openai"
        app.settings.setLocalApiKey("sk-dummy")
        app.settings.localModel = "gpt-test"
        app.settings.localEnabled = true
        try {
            app.local.start()
            val deadline = System.currentTimeMillis() + 60_000
            while (System.currentTimeMillis() < deadline) {
                if (app.local.state.value is LocalCoreState.Running) break
                Thread.sleep(300)
            }
            val state = app.local.state.value
            assertTrue("local core failed to run: $state", state is LocalCoreState.Running)
            app.connections.refresh() // 模拟真实 UI 流程（启停后重读注入内置主机）
            assertTrue(
                "local host not injected into connections",
                app.connections.state.value.hosts.any { it.id == LOCAL_HOST_ID },
            )
            val client = app.connections.clientFor(LOCAL_HOST_ID)
            assertTrue("local host has no client", client != null)
            // /health 恒开放；/sessions 需要 Bearer——两条都过才算协议闭环。
            val url = (state as LocalCoreState.Running).url
            OkHttpClient().newCall(Request.Builder().url("$url/health").build()).execute().use {
                assertEquals(200, it.code)
            }
            OkHttpClient().newCall(Request.Builder().url("$url/sessions").build()).execute().use {
                assertEquals(401, it.code)
            }
        } finally {
            app.local.stop()
            app.settings.localEnabled = false
            app.settings.localProvider = ""
            app.settings.setLocalApiKey("")
            app.settings.localModel = ""
            app.connections.refresh()
        }
    }
}
