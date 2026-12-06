package org.memries.sync.api

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.IOException
import java.util.concurrent.TimeUnit

/** An upload in progress, as the server sees it (ADR 0033). */
@Serializable
data class Pending(val id: String, val offset: Long, val size: Long)

/** A finished file: added, or already in the library. */
@Serializable
data class Finished(
    val photo: String,
    val path: String = "",
    val duplicate: Boolean = false,
)

sealed interface Appended {
    /** Bytes are still missing; send from [offset]. */
    data class Progress(val offset: Long) : Appended

    /** The server holds another offset than the one sent; carry on from it. */
    data class Conflict(val offset: Long) : Appended

    data class Done(val result: Finished) : Appended
}

/**
 * The cookie expired or was revoked: the proxy answered instead of Memries.
 * Nothing is retried with it; the reader signs in again (ADR 0034).
 */
class SessionExpired : IOException("session expired")

/** The server refused the file, and asking again will not change that. */
class Refused(val status: Int, message: String) : IOException("$status: $message")

/** Worth trying again later: the box is restarting, full, or not accepting uploads. */
class Unavailable(val status: Int, message: String) : IOException("$status: $message")

/** What the sync needs from the server: the resumable upload protocol plus `known`. */
interface Library {
    suspend fun known(hashes: List<String>): Set<String>
    suspend fun begin(name: String, size: Long, modifiedMillis: Long): Pending

    /** How far an upload got; null when the server no longer has it. */
    suspend fun status(id: String): Pending?

    /** Appends bytes[0 until length] at offset; null when the server no longer has the upload. */
    suspend fun append(id: String, offset: Long, bytes: ByteArray, length: Int): Appended?
}

/**
 * Talks to Memries at the browser's address, through the forward-auth proxy
 * in front of it, carrying the session cookie the sign-in WebView received
 * (ADR 0034). Redirects are never followed: a redirect is the proxy sending
 * an expired session to its login page.
 */
class MemriesClient(
    baseUrl: String,
    private val cookie: () -> String?,
    http: OkHttpClient = defaultHttp(),
) : Library {
    private val base = baseUrl.trimEnd('/')
    private val http = http.newBuilder().followRedirects(false).followSslRedirects(false).build()

    /** Confirms the session reaches Memries: GET /api/me. */
    suspend fun me(): Boolean = call(get("/api/me")) { true }

    override suspend fun known(hashes: List<String>): Set<String> {
        if (hashes.isEmpty()) return emptySet()
        val body = json.encodeToString(KnownRequest(hashes))
        return call(post("/api/uploads/known", body)) { r ->
            json.decodeFromString<KnownResponse>(r.body!!.string()).known.toSet()
        }
    }

    override suspend fun begin(name: String, size: Long, modifiedMillis: Long): Pending {
        val body = json.encodeToString(BeginRequest(name, size, modifiedMillis, album = false))
        return call(post("/api/uploads", body)) { r -> json.decodeFromString(r.body!!.string()) }
    }

    override suspend fun status(id: String): Pending? =
        call(get("/api/uploads/$id"), missing = { null }) { r -> json.decodeFromString(r.body!!.string()) }

    override suspend fun append(id: String, offset: Long, bytes: ByteArray, length: Int): Appended? {
        val req = request("/api/uploads/$id?offset=$offset&length=$length")
            .patch(bytes.toRequestBody(OCTETS, 0, length))
            .build()
        return call(req, missing = { null }, conflict = { r -> Appended.Conflict(pending(r).offset) }) { r ->
            val text = r.body!!.string()
            when (r.code) {
                200 -> if (text.contains("\"photo\"")) {
                    Appended.Done(json.decodeFromString(text))
                } else {
                    Appended.Progress(json.decodeFromString<Pending>(text).offset)
                }
                else -> Appended.Done(json.decodeFromString(text))
            }
        }
    }

    private fun pending(r: Response): Pending = json.decodeFromString(r.body!!.string())

    private fun request(path: String) = Request.Builder()
        .url(base + path)
        .header("Accept", "application/json")
        .apply { cookie()?.takeIf { it.isNotBlank() }?.let { header("Cookie", it) } }

    private fun get(path: String) = request(path).get().build()

    private fun post(path: String, body: String) = request(path).post(body.toRequestBody(JSON)).build()

    private suspend fun <T> call(
        req: Request,
        missing: ((Response) -> T)? = null,
        conflict: ((Response) -> T)? = null,
        ok: (Response) -> T,
    ): T = withContext(Dispatchers.IO) { http.newCall(req).execute().use { r -> answer(req, r, missing, conflict, ok) } }

    private fun <T> answer(
        req: Request,
        r: Response,
        missing: ((Response) -> T)?,
        conflict: ((Response) -> T)?,
        ok: (Response) -> T,
    ): T = when {
        // The proxy, not Memries: an expired session redirected to the
        // login page, refused outright, or served the page itself.
        r.isRedirect || r.code == 401 || r.code == 403 -> throw SessionExpired()
        r.isSuccessful && r.header("Content-Type").orEmpty().startsWith("text/html") -> throw SessionExpired()
        r.isSuccessful -> ok(r)
        r.code == 404 && missing != null -> missing(r)
        r.code == 409 && conflict != null -> conflict(r)
        // No Folder accepts uploads, the disk is full, or the box is
        // restarting behind its web server: all pass with time.
        r.code >= 500 || r.code == 408 || r.code == 429 -> throw Unavailable(r.code, r.message(req))
        else -> throw Refused(r.code, r.message(req))
    }

    private fun Response.message(req: Request): String =
        runCatching { body?.string()?.trim()?.take(200) }.getOrNull().orEmpty().ifEmpty { "${req.method} ${req.url.encodedPath}" }

    @Serializable
    private data class KnownRequest(val hashes: List<String>)

    @Serializable
    private data class KnownResponse(val known: List<String>)

    @Serializable
    private data class BeginRequest(val name: String, val size: Long, val modified: Long, val album: Boolean)

    companion object {
        private val JSON = "application/json".toMediaType()
        private val OCTETS = "application/octet-stream".toMediaType()
        private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }

        /**
         * The last chunk waits for the indexer, which for a long video means
         * reading the whole file and grabbing a poster frame on a small board.
         */
        fun defaultHttp(): OkHttpClient = OkHttpClient.Builder()
            .connectTimeout(20, TimeUnit.SECONDS)
            .writeTimeout(2, TimeUnit.MINUTES)
            .readTimeout(10, TimeUnit.MINUTES)
            .build()
    }
}
