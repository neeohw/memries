package org.memries.sync.sync

import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import org.memries.sync.api.SessionExpired
import org.memries.sync.api.Library

class SyncEngineTest {
    private val phone = FakePhone()
    private val server = FakeLibrary()
    private val store = FakeStore()

    private fun engine(library: Library = server, batch: Int = 100) =
        SyncEngine(phone, store, phone, library, Uploader(library, phone, chunkBytes = 4), batch)

    @Test fun sendsWhatIsNewAndSkipsWhatTheLibraryHolds() = runTest {
        val there = "already".toByteArray()
        phone.put("c://1", "IMG_1.jpg", there)
        phone.put("c://2", "IMG_2.jpg", "fresh bytes".toByteArray())
        server.held += sha256(there)

        val s = engine().run(emptySet(), null)

        assertEquals(Summary(sent = 1, alreadyThere = 1), s)
        assertEquals(listOf("IMG_2.jpg"), server.finished)
        assertTrue(store.rows.values.all { it.state == SyncState.DONE })
        // A second run sends nothing and asks nothing.
        server.knownAsked.clear()
        assertEquals(Summary(), engine().run(emptySet(), null))
        assertTrue(server.knownAsked.isEmpty())
    }

    @Test fun onlyMediaTheIndexerAcceptsSinceSyncWasSwitchedOn() = runTest {
        phone.put("c://old", "old.jpg", "old".toByteArray(), added = 10)
        phone.put("c://txt", "notes.txt", "text".toByteArray(), added = 200)
        phone.put("c://empty", "empty.jpg", ByteArray(0), added = 200)
        phone.put("c://new", "new.MOV", "video".toByteArray(), added = 200)

        engine().run(emptySet(), sinceSeconds = 100)

        assertEquals(listOf("new.MOV"), server.finished)
        assertEquals(setOf("c://new"), store.rows.keys)
    }

    @Test fun aRefusedFileIsMarkedFailedAndTheRunGoesOn() = runTest {
        phone.put("c://1", "bad.jpg", "x".toByteArray())
        phone.put("c://2", "good.jpg", "y".toByteArray())
        server.refuse = setOf("bad.jpg")

        val s = engine().run(emptySet(), null)

        assertEquals(1, s.sent)
        assertEquals(1, s.failed)
        assertEquals(SyncState.FAILED, store.rows["c://1"]!!.state)
        assertTrue(store.failures["c://1"]!!.contains("415"))
    }

    @Test fun anExpiredSessionStopsTheRunAndKeepsTheQueue() = runTest {
        phone.put("c://1", "a.jpg", "a".toByteArray())
        val expired = object : Library by server {
            override suspend fun known(hashes: List<String>): Set<String> = throw SessionExpired()
        }
        try {
            engine(expired).run(emptySet(), null)
            fail("ran on with an expired session")
        } catch (_: SessionExpired) {
        }
        // Recorded and hashed, still waiting for the next run.
        val e = store.rows["c://1"]!!
        assertEquals(SyncState.NEW, e.state)
        assertEquals(sha256("a".toByteArray()), e.hash)
    }

    @Test fun asksAboutHashesInBatches() = runTest {
        for (i in 1..5) phone.put("c://$i", "$i.jpg", "file $i".toByteArray(), added = i.toLong())
        engine(batch = 2).run(emptySet(), null)
        assertEquals(listOf(2, 2, 1), server.knownAsked.map { it.size })
        assertEquals(5, server.finished.size)
    }

    @Test fun aFileGoneFromThePhoneIsForgotten() = runTest {
        phone.put("c://1", "a.jpg", "a".toByteArray())
        val gone = object : MediaSource by phone, Hasher {
            override fun sha256(uri: String): String = throw java.io.FileNotFoundException(uri)
        }
        SyncEngine(gone, store, gone, server, Uploader(server, phone)).run(emptySet(), null)
        assertTrue(store.rows.isEmpty())
    }
}
