package com.hwj.easyagent.mobile.backend

import java.util.Base64
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class DirectPairTest {
    @Test fun opensDirectPairAndRejectsChanges() {
        val raw = "EA1|192.168.1.10|41000|43000|AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=|AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
        val box = Base64.getDecoder().decode("AAECAwQFBgcICQoLJmO3eqSEo3rsIPbq0IgZDOK35lWRGj4dWQaE5HwIYdNgcc+dzqBz+RXFHozp5klZjzgB7Du3wrte9kt4eYKUj+jEKNAQnlIu10nDnGtPgdk=")
        val result = DirectPair.parse(raw).open(box)
        assertEquals("http://192.168.1.10:41000", result.url)
        assertEquals("a".repeat(64), result.token)
        assertTrue(runCatching { DirectPair.parse(raw.replace("41000", "41001")).open(box) }.isFailure)
        assertTrue(runCatching { DirectPair.parse(raw.replace("192.168.1.10", "127.0.0.1")) }.isFailure)
        assertTrue(runCatching { DirectPair.parse(raw.replace("192.168.1.10", "host.example")) }.isFailure)
    }
}
