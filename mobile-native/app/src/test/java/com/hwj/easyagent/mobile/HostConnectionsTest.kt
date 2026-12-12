package com.hwj.easyagent.mobile

import com.hwj.easyagent.mobile.backend.HostConfig
import com.hwj.easyagent.mobile.backend.HostConnections
import com.hwj.easyagent.mobile.backend.LinkStatus
import com.hwj.easyagent.mobile.backend.SettingsStore
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.*
import org.junit.Test
import java.util.Collections
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicInteger

@OptIn(ExperimentalCoroutinesApi::class)
class HostConnectionsTest {
    private class Host(val id: String) {
        val sockets = AtomicInteger()
        val prompts = AtomicInteger()
        val subscriptions = AtomicInteger()
        val pending = AtomicInteger()
        val peak = AtomicInteger()
        val authorizations = Collections.synchronizedList(mutableListOf<Pair<String, String?>>())
        @Volatile var socket: WebSocket? = null
        val server = MockWebServer().apply {
            dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    authorizations.add(request.path.orEmpty() to request.getHeader("Authorization"))
                    return if (request.path == "/ws") {
                        sockets.incrementAndGet()
                        MockResponse().withWebSocketUpgrade(object : WebSocketListener() {
                            override fun onOpen(webSocket: WebSocket, response: Response) { socket = webSocket }
                            override fun onMessage(webSocket: WebSocket, text: String) {
                                when (Json.parseToJsonElement(text).jsonObject["type"]?.jsonPrimitive?.content) {
                                    "prompt" -> prompts.incrementAndGet()
                                    "subscribe" -> subscriptions.incrementAndGet()
                                }
                            }
                            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) { webSocket.close(code, reason) }
                        })
                    } else {
                        val path = request.path.orEmpty()
                        if (path.startsWith("/sessions/slow-") && path.endsWith("/run")) {
                            peak.accumulateAndGet(pending.incrementAndGet(), ::maxOf)
                            try { Thread.sleep(100) } finally { pending.decrementAndGet() }
                        }
                        val body = when {
                            request.path == "/sessions" -> """[{"id":"shared","title":"$id session"}]"""
                            path.endsWith("/run") -> """{"type":"snapshot","session_id":"${path.split('/')[2]}","messages":[]}"""
                            request.path?.endsWith("/info") == true -> """{"access_mode":"ask","workspace":"/fixture"}"""
                            else -> "{}"
                        }
                        MockResponse().setBody(body)
                    }
                }
            }
            start()
        }
        val config get() = HostConfig(server.url("/").toString().trimEnd('/'), "$id-token", id, id)
    }

    private suspend fun eventually(check: () -> Boolean) {
        withTimeout(8_000) { while (!check()) delay(10) }
    }

    private fun withHosts(block: suspend (Host, Host, SettingsStore, MemoryPreferences, HostConnections) -> Unit) = runBlocking {
        val main = Executors.newSingleThreadExecutor().asCoroutineDispatcher()
        val a = Host("a")
        val b = Host("b")
        Dispatchers.setMain(main)
        val prefs = MemoryPreferences()
        val settings = SettingsStore(prefs, TestTokenCipher)
        settings.save(a.config)
        settings.save(b.config)
        val connections = withContext(main) { HostConnections(settings) }
        val initialClients = withContext(main) { listOfNotNull(connections.clientFor("a"), connections.clientFor("b")) }
        try {
            withContext(main) {
                eventually {
                    listOf("a", "b").all { id ->
                        connections.clientFor(id)?.let { it.link.value == LinkStatus.CONNECTED && it.sessions.value.isNotEmpty() } == true
                    } && a.socket != null && b.socket != null &&
                        listOf(a, b).all { host -> synchronized(host.authorizations) { host.authorizations.any { it.first.endsWith("/run") } } }
                }
                block(a, b, settings, prefs, connections)
            }
        } finally {
            withContext(main) {
                val clients = initialClients + connections.state.value.hosts.mapNotNull { connections.clientFor(it.id) }
                connections.shutdown()
                clients.forEach { it.awaitShutdown() }
            }
            Dispatchers.resetMain()
            main.close()
            a.server.shutdown()
            b.server.shutdown()
        }
    }

    @Test
    fun `switching preserves separate clients sessions drafts and credentials even for identical session IDs`() = withHosts { a, b, settings, _, connections ->
        val ca = connections.clientFor("a")!!
        val cb = connections.clientFor("b")!!
        eventually { ca.sessions.value.isNotEmpty() && cb.sessions.value.isNotEmpty() }
        val sa = ca.chat("shared")
        val sb = cb.chat("shared")
        sa.draft = "draft for a"
        sb.draft = "draft for b"
        sa.running = true
        a.socket!!.send("""{"type":"event","session_id":"shared","seq":1,"event":{"type":"text_delta","text_delta":"only a"}}""")
        eventually { sa.messages.isNotEmpty() }
        connections.select("a")
        connections.select("b")
        connections.select("a")
        assertSame(ca, connections.client.value)
        assertSame(cb, connections.clientFor("b"))
        assertSame(ca.api.http, connections.httpFor(a.config.url + "/attachment/a.png"))
        assertSame(cb.api.http, connections.httpFor(b.config.url + "/attachment/b.png"))
        assertEquals("a", settings.load().activeId)
        assertEquals("draft for a", sa.draft)
        assertEquals("draft for b", sb.draft)
        assertEquals("only a", sa.messages.single().text)
        assertTrue(sb.messages.isEmpty())
        assertEquals("a session", ca.sessions.value.single().title)
        assertEquals("b session", cb.sessions.value.single().title)
        assertEquals(1, a.sockets.get())
        assertEquals(1, b.sockets.get())
        for (host in listOf(a, b)) {
            // Network callbacks still append while resume() refreshes sessions.
            // synchronizedList requires its monitor while obtaining a snapshot.
            val authorizations = synchronized(host.authorizations) { host.authorizations.toList() }
            assertTrue(authorizations.any { it.first == "/ws" })
            assertTrue(authorizations.any { it.first == "/sessions" })
            assertTrue(authorizations.all { it.second == "Bearer ${host.id}-token" })
        }
    }

    @Test
    fun `inactive host reconnects independently and removal stops only its connection`() = withHosts { a, b, _, _, connections ->
        val ca = connections.clientFor("a")!!
        val cb = connections.clientFor("b")!!
        ca.chat("shared").draft = "keep through reconnect"
        assertSame(cb, connections.client.value)
        a.socket!!.close(1012, "restart")
        eventually { a.sockets.get() == 2 && ca.link.value == LinkStatus.CONNECTED }
        assertSame(cb, connections.client.value)
        assertEquals(LinkStatus.CONNECTED, cb.link.value)
        assertEquals(1, b.sockets.get())
        assertEquals("keep through reconnect", ca.chat("shared").draft)
        connections.remove("a")
        assertNull(connections.clientFor("a"))
        assertNull(connections.httpFor(a.config.url + "/attachment/a.png"))
        assertSame(cb.api.http, connections.httpFor(b.config.url + "/attachment/b.png"))
        assertSame(cb, connections.client.value)
        assertEquals(LinkStatus.DISCONNECTED, ca.link.value)
        delay(1_200)
        assertEquals(2, a.sockets.get())
        connections.remove("b")
        assertNull(connections.client.value)
        assertNull(connections.httpFor(b.config.url + "/attachment/b.png"))
        assertTrue(connections.state.value.hosts.isEmpty())
    }

    @Test
    fun `background acceptance clears only the submitted hosts unchanged draft`() = withHosts { a, _, _, _, connections ->
        val sa = connections.clientFor("a")!!.chat("shared")
        val sb = connections.clientFor("b")!!.chat("shared")
        sa.draft = "submitted"
        sa.sentDraft = "submitted"
        sa.pendingRequest = "request-a"
        sa.sending = true
        sb.draft = "other host draft"
        a.socket!!.send("""{"type":"accepted","session_id":"shared","request_id":"request-a"}""")
        eventually { !sa.sending }
        assertEquals("", sa.draft)
        assertEquals("other host draft", sb.draft)
        sa.draft = "newer draft"
        sa.pendingRequest = "request-a2"
        sa.sending = true
        a.socket!!.send("""{"type":"accepted","session_id":"shared","request_id":"request-a2"}""")
        eventually { !sa.sending }
        assertEquals("newer draft", sa.draft)
    }

    @Test
    fun `name edits preserve connection but changed endpoint cannot inherit old host state`() = withHosts { a, _, _, _, connections ->
        val original = connections.clientFor("a")!!
        original.chat("shared").draft = "belongs to old endpoint"
        connections.save(a.config.copy(name = "Renamed"))
        assertSame(original, connections.clientFor("a"))
        val other = Host("other")
        try {
            connections.save(other.config.copy(id = "a"))
            val replaced = connections.clientFor("a")!!
            assertNotSame(original, replaced)
            assertEquals(LinkStatus.DISCONNECTED, original.link.value)
            assertEquals("", replaced.chat("shared").draft)
            assertEquals("b", connections.clientFor("b")!!.config.id)
        } finally {
            val replaced = connections.clientFor("a")
            connections.remove("a")
            replaced?.awaitShutdown()
            other.server.shutdown()
        }
    }

    @Test
    fun `failed save or selection preserves active connection and all local state`() = withHosts { a, _, _, prefs, connections ->
        val active = connections.client.value
        prefs.failCommit = true
        assertThrows(IllegalStateException::class.java) { connections.select("a") }
        assertThrows(IllegalStateException::class.java) { connections.save(a.config.copy(token = "new-token")) }
        assertThrows(IllegalStateException::class.java) { connections.remove("b") }
        assertSame(active, connections.client.value)
        assertEquals("b", connections.state.value.activeId)
        assertEquals(2, connections.state.value.hosts.size)
    }

    @Test
    fun `unreadable host credentials never become anonymous network requests`() = withHosts { _, b, settings, prefs, connections ->
        connections.shutdown()
        val before = b.server.requestCount
        prefs.edit().putString("token:b", "broken").commit()
        val restarted = HostConnections(settings)
        try {
            assertNull(restarted.client.value)
            assertNull(restarted.clientFor("b"))
            assertNull(restarted.state.value.hosts.last().token)
            restarted.select("a")
            eventually { restarted.client.value?.link?.value == LinkStatus.CONNECTED }
            assertEquals(before, b.server.requestCount)
        } finally {
            val clients = restarted.state.value.hosts.mapNotNull { restarted.clientFor(it.id) }
            restarted.shutdown()
            clients.forEach { it.awaitShutdown() }
        }
    }

    @Test
    fun foregroundReconcilesSharedSessionOnlyOnce() = withHosts { a, _, _, _, connections ->
        val client = connections.clientFor("a")!!
        eventually { a.subscriptions.get() > 0 && !client.sessionsLoading.value }
        fun count(path: String) = synchronized(a.authorizations) { a.authorizations.count { it.first == path } }
        val before = count("/sessions/shared/run")
        val lists = count("/sessions")
        client.resume()
        eventually { count("/sessions") > lists && !client.sessionsLoading.value && count("/sessions/shared/run") > before }
        delay(300)
        assertEquals(1, count("/sessions/shared/run") - before)
        assertEquals(1, a.subscriptions.get())
        assertEquals(1, a.sockets.get())
    }

    @Test
    fun activeHostReconnectsWithoutReplayingUnconfirmedPrompt() = withHosts { a, b, _, _, connections ->
        val client = connections.clientFor("b")!!
        val session = client.chat("shared")
        eventually { b.subscriptions.get() == 1 }
        session.draft = "unconfirmed"
        client.sendPrompt(session, session.draft)
        eventually { b.prompts.get() == 1 }
        repeat(3) { round ->
            val old = b.socket!!
            assertTrue(old.close(1012, "restart"))
            eventually { client.link.value == LinkStatus.DISCONNECTED }
            if (round > 0) connections.resume()
            eventually { b.socket !== old && client.link.value == LinkStatus.CONNECTED }
        }
        delay(1200)
        assertEquals(4, b.sockets.get())
        assertEquals(4, b.subscriptions.get())
        assertEquals(1, a.sockets.get())
        assertEquals(1, b.prompts.get())
        assertEquals("unconfirmed", session.draft)
        assertTrue(session.deliveryUncertain)
    }

    @Test
    fun foregroundBoundsSnapshotRequestsAndOpeningReadsInfoOnce() = withHosts { a, _, _, _, connections ->
        val client = connections.clientFor("a")!!
        client.open("shared")
        eventually { client.chat("shared").workspace == "/fixture" }
        repeat(14) { client.chat("slow-$it") }
        client.resume()
        eventually {
            synchronized(a.authorizations) { a.authorizations.count { it.first.startsWith("/sessions/slow-") } == 14 } &&
                a.pending.get() == 0
        }
        assertTrue(a.peak.get() in 1..3)
        assertEquals(1, synchronized(a.authorizations) { a.authorizations.count { it.first.endsWith("/info") } })
    }
}
