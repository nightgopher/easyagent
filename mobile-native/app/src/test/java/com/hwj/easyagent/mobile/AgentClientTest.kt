package com.hwj.easyagent.mobile

import com.hwj.easyagent.mobile.backend.AgentClient
import com.hwj.easyagent.mobile.backend.Envelope
import com.hwj.easyagent.mobile.backend.confirmsDelivery
import com.hwj.easyagent.mobile.backend.wireJson
import com.hwj.easyagent.mobile.ui.runFailureLabel
import com.hwj.easyagent.mobile.backend.DraftStore
import com.hwj.easyagent.mobile.backend.HostConfig
import com.hwj.easyagent.mobile.backend.LinkStatus
import com.hwj.easyagent.mobile.backend.handshakeFailure
import com.hwj.easyagent.mobile.backend.MessageQueue
import com.hwj.easyagent.mobile.backend.NoDrafts
import com.hwj.easyagent.mobile.backend.QueueItem
import com.hwj.easyagent.mobile.backend.RunInfo
import com.hwj.easyagent.mobile.backend.answerJson
import com.hwj.easyagent.mobile.backend.answersJson
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

@OptIn(ExperimentalCoroutinesApi::class)
class AgentClientTest {
    private class MemoryDrafts : DraftStore {
        val map = HashMap<String, String>()
        override fun load(hostId: String, sessionId: String): String = map["$hostId/$sessionId"].orEmpty()
        override fun save(hostId: String, sessionId: String, text: String) { map["$hostId/$sessionId"] = text }
        override fun clear(hostId: String, sessionId: String) { map.remove("$hostId/$sessionId") }
    }

    private fun withClient(drafts: DraftStore = NoDrafts, block: suspend (MockWebServer, AgentClient) -> Unit) = runBlocking {
        val main = Executors.newSingleThreadExecutor().asCoroutineDispatcher()
        val server = MockWebServer()
        server.start()
        Dispatchers.setMain(main)
        val client = AgentClient(HostConfig(server.url("/").toString().trimEnd('/'), ""), drafts)
        try {
            withContext(main) { block(server, client) }
        } finally {
            withContext(main) { client.shutdown(); client.awaitShutdown() }
            Dispatchers.resetMain()
            main.close()
            server.shutdown()
        }
    }

    @Test
    fun foregroundRetriesOnlyTransportErrorsWhileConnected() = withClient { server, client ->
        client.link.value = LinkStatus.CONNECTED
        suspend fun refresh() {
            client.refreshSessions()
            withTimeout(5_000) { while (client.sessionsLoading.value) delay(10) }
        }
        server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AT_START))
        server.enqueue(MockResponse().setBody("[]"))
        refresh()
        assertEquals(null, client.error.value)
        assertEquals(2, server.requestCount)
        server.enqueue(MockResponse().setBody("invalid-json"))
        refresh()
        assertEquals(3, server.requestCount)
        assertEquals("服务响应格式无效", client.error.value)
        server.enqueue(MockResponse().setResponseCode(503))
        refresh()
        assertEquals(4, server.requestCount)
        assertTrue(client.error.value.orEmpty().contains("503"))
    }

    @Test
    fun rejectedHandshakeStopsAutomaticRetryButNetworkFailuresReconnect() = withClient { server, client ->
        assertEquals(LinkStatus.PAIRING_REQUIRED, handshakeFailure(401, true))
        assertEquals(LinkStatus.DISCONNECTED, handshakeFailure(503, true))
        assertEquals(LinkStatus.DISCONNECTED, handshakeFailure(null, true))
        repeat(4) { server.enqueue(MockResponse().setResponseCode(401)) }
        client.start()
        withTimeout(5_000) {
            while (client.link.value != LinkStatus.AUTH_REQUIRED || client.sessionsLoading.value) delay(10)
        }
        delay(1300)
        assertEquals(2, server.requestCount)
        client.link.value = LinkStatus.PAIRING_REQUIRED
        client.resume()
        assertEquals(LinkStatus.PAIRING_REQUIRED, client.link.value)
        assertFalse(client.sessionsLoading.value)
    }

    @Test
    fun `background refresh retries a transient failure but reports HTTP errors`() = withClient { server, client ->
        client.link.value = LinkStatus.CONNECTED
        server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AT_START))
        server.enqueue(MockResponse().setBody("[]"))
        client.refreshSessions(background = true)
        withTimeout(8_000) { while (client.sessionsLoading.value) delay(10) }
        assertEquals(2, server.requestCount)
        assertEquals(null, client.error.value)
        server.enqueue(MockResponse().setResponseCode(401).setBody("{}"))
        client.refreshSessions(background = true)
        withTimeout(5_000) { while (client.sessionsLoading.value) delay(10) }
        assertEquals(3, server.requestCount)
        assertTrue(client.error.value.orEmpty().contains("401"))
    }

    @Test
    fun `queued send blocks duplicate taps and preserves newer queue revisions`() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("""{"items":[],"revision":3}""").setBodyDelay(200, TimeUnit.MILLISECONDS))
        client.link.value = LinkStatus.CONNECTED
        val session = client.chat("s1")
        session.running = true
        session.draft = "next prompt"
        session.queue = MessageQueue(items = listOf(QueueItem("newer", "queued")), revision = 4)
        client.sendPrompt(session, "next prompt")
        assertTrue("queue submission must disable sending until acknowledged", session.sending)
        client.sendPrompt(session, "next prompt")
        val request = withContext(Dispatchers.IO) { server.takeRequest(5, TimeUnit.SECONDS) }
        assertEquals("/sessions/s1/queue", request?.path)
        withTimeout(5_000) { while (session.sending) delay(10) }
        assertEquals(1, server.requestCount)
        assertEquals(4, session.queue.revision)
        assertEquals("newer", session.queue.items.single().id)
        assertEquals("", session.pendingRequest)
        assertEquals("", session.draft)
    }

    @Test
    fun `failed queue submission preserves retry identity and draft`() = withClient { server, client ->
        server.enqueue(MockResponse().setResponseCode(409).setBody("""{"error":"queue full"}"""))
        client.link.value = LinkStatus.CONNECTED
        val session = client.chat("s1")
        session.running = true
        session.draft = "keep this draft"
        client.sendPrompt(session, "keep this draft")
        val requestId = session.pendingRequest
        withTimeout(5_000) { while (client.error.value == null) delay(10) }
        assertFalse(session.sending)
        assertTrue(requestId.isNotEmpty())
        assertEquals(requestId, session.pendingRequest)
        assertEquals("keep this draft", session.sentDraft)
        assertEquals("keep this draft", session.draft)
    }

    @Test
    fun `confirm submits question answers with approval`() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("{}"))
        client.link.value = LinkStatus.CONNECTED
        val session = client.chat("s1")
        session.run = RunInfo(id = "r1", state = "waiting_confirmation")
        client.confirm(session, "c1", true, answersJson(listOf(answerJson(listOf("方案 A"), ""))))
        val request = withContext(Dispatchers.IO) { server.takeRequest(5, TimeUnit.SECONDS) }
        assertEquals("/sessions/s1/run/confirm", request?.path)
        val body = request!!.body.readUtf8()
        assertTrue(body.contains("\"confirmation_id\":\"c1\""))
        assertTrue(body.contains("\"answers\":[{\"selected\":[\"方案 A\"]}]"))
    }

    @Test
    fun `continue posts the failed run id`() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("{}"))
        client.link.value = LinkStatus.CONNECTED
        val session = client.chat("s1")
        session.run = RunInfo(id = "r9", state = "failed", canContinue = true)
        client.continueRun(session)
        val request = withContext(Dispatchers.IO) { server.takeRequest(5, TimeUnit.SECONDS) }
        assertEquals("/sessions/s1/run/continue", request?.path)
        assertTrue(request!!.body.readUtf8().contains("\"run_id\":\"r9\""))
    }

    @Test
    fun `access mode switch posts mode and updates session`() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("""{"access_mode":"full"}"""))
        client.link.value = LinkStatus.CONNECTED
        val session = client.chat("s1")
        client.setAccessMode(session, "full")
        withTimeout(5_000) { while (session.accessMode != "full") delay(10) }
        val request = withContext(Dispatchers.IO) { server.takeRequest(5, TimeUnit.SECONDS) }
        assertEquals("/sessions/s1/permissions", request?.path)
        assertTrue(request!!.body.readUtf8().contains("\"mode\":\"full\""))
    }

    @Test
    fun `models parse the host catalog`() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("""{"models":[{"id":"m1","provider":"openai","name":"Model One","context_window":128000}],"current":{"id":"m1","provider":"openai","name":"Model One"}}"""))
        val response = client.models()
        assertEquals(1, response.models.size)
        assertEquals("m1", response.models.single().id)
        assertEquals("Model One", response.models.single().name)
        assertEquals(128000, response.models.single().contextWindow)
        assertEquals("m1", response.current?.id)
    }

    @Test
    fun `queue operations post actions and adopt the returned queue`() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("""{"items":[{"id":"q1","prompt":"edited text"}],"paused":false,"revision":7}"""))
        client.link.value = LinkStatus.CONNECTED
        val session = client.chat("s1")
        session.queue = MessageQueue(items = listOf(QueueItem("q1", "old")), revision = 6)
        client.queueOp(session, "edit", "q1", "edited text")
        withTimeout(5_000) { while (session.queue.revision < 7) delay(10) }
        val request = withContext(Dispatchers.IO) { server.takeRequest(5, TimeUnit.SECONDS) }
        assertEquals("/sessions/s1/queue", request?.path)
        val body = request!!.body.readUtf8()
        assertTrue(body.contains("\"action\":\"edit\""))
        assertTrue(body.contains("\"id\":\"q1\""))
        assertTrue(body.contains("\"prompt\":\"edited text\""))
        assertEquals("edited text", session.queue.items.single().prompt)
    }

    @Test
    fun `steward session resolves the managed session`() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("""{"session_id":"steward-1","created":false}"""))
        server.enqueue(MockResponse().setBody("[]"))
        client.link.value = LinkStatus.CONNECTED
        var resolved = ""
        client.stewardSession(onResolved = { resolved = it })
        withTimeout(5_000) { while (resolved.isEmpty()) delay(10) }
        val request = withContext(Dispatchers.IO) { server.takeRequest(5, TimeUnit.SECONDS)!! }
        assertEquals("/agents/steward/session", request.path)
        assertEquals("steward-1", resolved)
    }

    @Test
    fun `drafts reload from storage and clear once the send is acknowledged`() {
        val drafts = MemoryDrafts()
        withClient(drafts) { server, client ->
            client.link.value = LinkStatus.CONNECTED
            client.saveDraft(client.chat("s1"), "还没发出去的话")
            // 新连接实例模拟进程重启：草稿从存储恢复。
            val revived = AgentClient(client.config, drafts)
            try {
                withContext(Dispatchers.Main) {
                    assertEquals("还没发出去的话", revived.chat("s1").draft)
                }
            } finally {
                withContext(Dispatchers.Main) { revived.shutdown(); revived.awaitShutdown() }
            }
            // 排队发送被确认后，草稿与存储一起清空。
            server.enqueue(MockResponse().setBody("""{"items":[],"revision":1}"""))
            val session = client.chat("s1")
            session.running = true
            client.sendPrompt(session, "还没发出去的话")
            withTimeout(5_000) { while (session.sending) delay(10) }
            assertFalse(drafts.map.containsKey("${client.storageIdentity}/s1"))
        }
    }

    @Test fun failedRunAcknowledgesDeliveryEvenIfAcceptedWasLost() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("[]"))
        val s = client.chat("s1")
        s.sentDraft = "1"
        s.draft = "1"
        s.pendingRequest = "req"
        s.deliveryUncertain = true
        val run = RunInfo(id = "r", requestId = "req", state = "failed")
        client.receive(Envelope(type = "status", sessionId = "s1", runId = "r", run = run,
            message = "API error 503: provider chatgpt does not support streaming"))
        assertFalse(s.deliveryUncertain)
        assertEquals("", s.pendingRequest)
        assertEquals("", s.draft)
        assertEquals("任务失败", s.statusText())
        assertTrue(runFailureLabel(s.run!!.error).contains("不支持流式"))
        assertTrue(runFailureLabel("API error 503").contains("已收到"))
    }

    @Test fun replayAcknowledgesOnlyMatchingRequestAndKeepsNewDraft() = withClient { _, client ->
        val s = client.chat("s1")
        s.sentDraft = "1"
        s.draft = "新的内容"
        s.pendingRequest = "req"
        val replay = Envelope(type = "replay", sessionId = "s1", seq = 4,
            events = listOf(wireJson.parseToJsonElement("""{"type":"accepted","request_id":"req","run_id":"r","seq":3}""")),
            run = RunInfo(id = "next", requestId = "other", state = "completed"))
        assertFalse(replay.confirmsDelivery("foreign"))
        assertFalse(Envelope(type = "error", requestId = "req").confirmsDelivery("req"))
        client.receive(replay)
        assertEquals("", s.pendingRequest)
        assertEquals("新的内容", s.draft)
    }

    @Test fun rejectedBeforeAdmissionKeepsDraftAndRetryIdentity() = withClient { _, client ->
        val s = client.chat("s1")
        s.sentDraft = "1"
        s.draft = "1"
        s.sending = true
        s.pendingRequest = "req"
        client.receive(Envelope(type = "error", sessionId = "s1", requestId = "req", message = "拒绝受理"))
        assertFalse(s.sending)
        assertEquals("1", s.draft)
        assertEquals("req", s.pendingRequest)
        assertEquals(null, s.run)
    }

    @Test fun timeoutChecksRunWithoutResendingPrompt() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("""{"type":"snapshot","session_id":"s1","run":{"run_id":"r","request_id":"req","state":"failed","error":"API error 503"}}"""))
        val s = client.chat("s1")
        s.sentDraft = "1"
        s.draft = "1"
        s.sending = true
        s.pendingRequest = "req"
        client.verifyDelivery(s, "req")
        withTimeout(5_000) { while (s.sending) delay(10) }
        val request = server.takeRequest(1, TimeUnit.SECONDS)
        assertEquals("GET", request?.method)
        assertEquals("/sessions/s1/run", request?.path)
        assertEquals(1, server.requestCount)
        assertFalse(s.deliveryUncertain)
        assertEquals("failed", s.run?.state)
        assertEquals("", s.draft)
    }

    @Test fun unrelatedRunDoesNotClearDraftAndLateReceiptClearsWarning() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("""{"type":"snapshot","session_id":"s1","run":{"run_id":"old","request_id":"other","state":"completed"}}"""))
        val s = client.chat("s1")
        s.sentDraft = "1"
        s.draft = "1"
        s.sending = true
        s.pendingRequest = "req"
        client.verifyDelivery(s, "req")
        withTimeout(5_000) { while (s.sending) delay(10) }
        assertTrue(s.deliveryUncertain)
        assertEquals("1", s.draft)
        client.receive(Envelope(type = "accepted", sessionId = "s1", requestId = "req", runId = "r"))
        assertFalse(s.deliveryUncertain)
        assertEquals("", s.draft)
    }

    @Test fun slowDeliveryCheckCannotOverwriteNewerReceipt() = withClient { server, client ->
        server.enqueue(MockResponse().setBody("""{"type":"snapshot","session_id":"s1","reset":true}""")
            .setBodyDelay(200, TimeUnit.MILLISECONDS))
        val s = client.chat("s1")
        s.sending = true
        s.pendingRequest = "req"
        client.verifyDelivery(s, "req")
        withContext(Dispatchers.IO) { assertTrue(server.takeRequest(5, TimeUnit.SECONDS) != null) }
        client.receive(Envelope(type = "accepted", sessionId = "s1", requestId = "req", runId = "r", state = "running"))
        delay(400)
        assertEquals("r", s.runId)
        assertFalse(s.deliveryUncertain)
    }
}
