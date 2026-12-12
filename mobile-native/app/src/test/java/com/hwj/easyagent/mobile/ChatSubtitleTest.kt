package com.hwj.easyagent.mobile

import com.hwj.easyagent.mobile.backend.LinkStatus
import com.hwj.easyagent.mobile.ui.chatSubtitle
import org.junit.Assert.assertEquals
import org.junit.Test

class ChatSubtitleTest {
    @Test fun showSessionStateOnlyWithALiveConnection() {
        assertEquals("连接中", chatSubtitle(LinkStatus.CONNECTING, "就绪", null))
        assertEquals("正在重连", chatSubtitle(LinkStatus.DISCONNECTED, "就绪", 30))
        assertEquals("正在重连", chatSubtitle(LinkStatus.DISCONNECTED, "生成中", null))
        assertEquals("就绪 · 已连接", chatSubtitle(LinkStatus.CONNECTED, "就绪", null))
        assertEquals("生成中 · 上下文 30% · 已连接", chatSubtitle(LinkStatus.CONNECTED, "生成中", 30))
    }
}
