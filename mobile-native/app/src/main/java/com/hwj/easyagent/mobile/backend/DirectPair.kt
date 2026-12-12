package com.hwj.easyagent.mobile.backend

import java.net.InetAddress
import java.net.Proxy
import java.util.Base64
import java.util.concurrent.TimeUnit
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

internal class DirectPair private constructor(
    private val raw: String,
    val address: String,
    private val endpoint: String,
    private val ticket: String,
    private val key: ByteArray,
) {
    companion object {
        private const val invalid = "直连二维码无效，请重新扫码"
        private val client = OkHttpClient.Builder().proxy(Proxy.NO_PROXY)
            .followRedirects(false).retryOnConnectionFailure(false)
            .callTimeout(10, TimeUnit.SECONDS).build()

        fun parse(raw: String): DirectPair {
            val fields = raw.split('|', limit = 7)
            require(fields.size == 6 && fields[0] == "EA1") { invalid }
            val ip = fields[1]
            require(ip.length in 3..45 && (ip.matches(Regex("""([0-9]{1,3}\.){3}[0-9]{1,3}""")) ||
                (':' in ip && ip.matches(Regex("[A-Fa-f0-9:]+"))))) { invalid }
            val addr = runCatching { InetAddress.getByName(ip) }.getOrNull()
            require(addr != null && !addr.isLoopbackAddress && !addr.isAnyLocalAddress &&
                !addr.isLinkLocalAddress && !addr.isMulticastAddress) { invalid }
            val host = if (':' in ip) "[$ip]" else ip
            fun port(i: Int) = requireNotNull(fields[i].toIntOrNull()?.takeIf { it in 1..65535 }) { invalid }
            val format = Regex("[A-Za-z0-9+/]{43}=")
            require(fields[4].matches(format) && fields[5].matches(format)) { invalid }
            return DirectPair(raw, "http://$host:${port(2)}", "http://$host:${port(3)}/pair",
                fields[4], Base64.getDecoder().decode(fields[5]))
        }
    }

    internal fun open(box: ByteArray): HostConfig {
        require(box.size == 92) { invalid }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, box, 0, 12))
        cipher.updateAAD(raw.toByteArray())
        val token = cipher.doFinal(box, 12, box.size - 12).decodeToString()
        require(token.matches(Regex("[0-9a-f]{64}"))) { invalid }
        return HostConfig(ApiClient.normalize(address), token, name = "我的电脑 · 直连")
    }

    suspend fun claim(): HostConfig = withContext(Dispatchers.IO) {
        val request = Request.Builder().url(endpoint).header("X-EA-Ticket", ticket)
            .post(byteArrayOf().toRequestBody()).build()
        try {
            client.newCall(request).execute().use {
                require(it.code == 200) { invalid }
                open(it.peekBody(93).bytes())
            }
        } catch (e: java.util.concurrent.CancellationException) {
            throw e
        } catch (_: Exception) {
            throw IllegalArgumentException("直连配对失败。请确认手机与电脑在同一网络，重新生成二维码后再试，或手动填写地址。")
        }
    }
}
