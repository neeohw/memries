package org.memries.sync.api

import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

class MemriesClientTest {
    private lateinit var server: MockWebServer
    private lateinit var client: MemriesClient

    @Before fun start() {
        server = MockWebServer()
        server.start()
        client = MemriesClient(server.url("/").toString(), { "tinyauth-session=abc" })
    }

    @After fun stop() = server.shutdown()

    private fun json(code: Int, body: String) =
        MockResponse().setResponseCode(code).setHeader("Content-Type", "application/json").setBody(body)

    @Test fun beginAsksForNoAlbumAndSendsTheCookie() = runTest {
        server.enqueue(json(201, """{"id":"u1","offset":0,"size":10}"""))
        val p = client.begin("a.jpg", 10, 1714831800000)
        assertEquals(Pending("u1", 0, 10), p)
        val req = server.takeRequest()
        assertEquals("POST", req.method)
        assertEquals("/api/uploads", req.path)
        assertEquals("tinyauth-session=abc", req.getHeader("Cookie"))
        val body = req.body.readUtf8()
        assertTrue(body, body.contains("\"album\":false"))
        assertTrue(body, body.contains("\"modified\":1714831800000"))
    }

    @Test fun knownSendsHashesAndReadsTheAnswer() = runTest {
        server.enqueue(json(200, """{"known":["aa"]}"""))
        assertEquals(setOf("aa"), client.known(listOf("aa", "bb")))
        val req = server.takeRequest()
        assertEquals("/api/uploads/known", req.path)
        assertEquals("""{"hashes":["aa","bb"]}""", req.body.readUtf8())
    }

    @Test fun knownOfNothingAsksNothing() = runTest {
        assertEquals(emptySet<String>(), client.known(emptyList()))
        assertEquals(0, server.requestCount)
    }

    @Test fun appendTellsProgressConflictDoneAndMissingApart() = runTest {
        server.enqueue(json(200, """{"id":"u1","offset":3,"size":10}"""))
        server.enqueue(json(409, """{"id":"u1","offset":5,"size":10}"""))
        server.enqueue(json(201, """{"photo":"p1","path":"upload/2026/05/04/a.jpg"}"""))
        server.enqueue(json(200, """{"photo":"p2","duplicate":true}"""))
        server.enqueue(MockResponse().setResponseCode(404))
        val bytes = "abcdef".toByteArray()

        assertEquals(Appended.Progress(3), client.append("u1", 0, bytes, 3))
        val first = server.takeRequest()
        assertEquals("/api/uploads/u1?offset=0&length=3", first.path)
        assertEquals("abc", first.body.readUtf8())

        assertEquals(Appended.Conflict(5), client.append("u1", 3, bytes, 3))
        assertEquals(Appended.Done(Finished("p1", "upload/2026/05/04/a.jpg")), client.append("u1", 5, bytes, 5))
        assertEquals(Appended.Done(Finished("p2", duplicate = true)), client.append("u1", 5, bytes, 5))
        assertNull(client.append("u1", 5, bytes, 5))
    }

    @Test fun theProxyAnsweringIsAnExpiredSession() = runTest {
        val proxy = listOf(
            MockResponse().setResponseCode(302).setHeader("Location", "http://auth.home/login"),
            MockResponse().setResponseCode(401),
            MockResponse().setResponseCode(200).setHeader("Content-Type", "text/html").setBody("<html>login</html>"),
        )
        for (r in proxy) {
            server.enqueue(r)
            try {
                client.status("u1")
                fail("${r.status} was not taken for an expired session")
            } catch (_: SessionExpired) {
            }
        }
    }

    @Test fun refusalsAndOutagesDiffer() = runTest {
        server.enqueue(MockResponse().setResponseCode(415).setBody("not media"))
        try {
            client.begin("a.txt", 1, 0); fail()
        } catch (e: Refused) {
            assertEquals(415, e.status)
        }
        for (code in listOf(502, 503, 507)) {
            server.enqueue(MockResponse().setResponseCode(code))
            try {
                client.begin("a.jpg", 1, 0); fail()
            } catch (e: Unavailable) {
                assertEquals(code, e.status)
            }
        }
    }
}
