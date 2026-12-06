package org.memries.sync.sync

import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.fail
import org.junit.Test

class UploaderTest {
    private val phone = FakePhone()
    private val server = FakeLibrary()

    @Test fun sendsInChunksAndForgetsTheIdWhenDone() = runTest {
        val bytes = ByteArray(10) { it.toByte() }
        val item = phone.put("content://1", "a.jpg", bytes)
        val ids = mutableListOf<String?>()
        val done = Uploader(server, phone, chunkBytes = 4).upload(item, null, { ids += it })
        assertEquals(3, server.chunks)
        assertEquals(listOf("u0", null), ids)
        assertEquals(listOf("a.jpg"), server.finished)
        assertEquals(false, done.duplicate)
    }

    @Test fun resumesFromTheServersOffset() = runTest {
        val bytes = ByteArray(10) { it.toByte() }
        val item = phone.put("content://1", "a.jpg", bytes)
        val p = server.begin("a.jpg", 10, 0)
        server.append(p.id, 0, bytes, 6)
        Uploader(server, phone, chunkBytes = 4).upload(item, p.id, {})
        assertEquals(listOf("a.jpg"), server.finished)
        assertEquals(sha256(bytes), server.held.single())
    }

    @Test fun beginsAgainWhenTheServerLostTheUpload() = runTest {
        val bytes = ByteArray(10) { it.toByte() }
        val item = phone.put("content://1", "a.jpg", bytes)
        server.loseAfter = 2
        var last: String? = "x"
        Uploader(server, phone, chunkBytes = 4).upload(item, null, { last = it })
        assertEquals(listOf("a.jpg"), server.finished)
        assertEquals(sha256(bytes), server.held.single())
        assertNull(last)
    }

    @Test fun aFileShorterThanMediaStoreSaidIsChanged() = runTest {
        val item = phone.put("content://1", "a.jpg", ByteArray(10)).copy(size = 12)
        try {
            Uploader(server, phone, chunkBytes = 4).upload(item, null, {})
            fail("sent a file that changed")
        } catch (_: FileChanged) {
        }
    }

    @Test fun readFullyFillsAcrossShortReads() {
        val src = object : java.io.InputStream() {
            var i = 0
            override fun read() = if (i < 5) i++ else -1
            override fun read(b: ByteArray, off: Int, len: Int): Int {
                if (i >= 5) return -1
                b[off] = i++.toByte(); return 1
            }
        }
        val buf = ByteArray(8)
        assertEquals(5, src.readFully(buf, 8))
        assertArrayEquals(byteArrayOf(0, 1, 2, 3, 4), buf.copyOf(5))
    }
}
