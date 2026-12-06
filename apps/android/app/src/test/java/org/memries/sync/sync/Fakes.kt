package org.memries.sync.sync

import org.memries.sync.api.Appended
import org.memries.sync.api.Finished
import org.memries.sync.api.Library
import org.memries.sync.api.Pending
import org.memries.sync.api.Refused
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.FileNotFoundException
import java.io.InputStream
import java.security.MessageDigest

fun sha256(b: ByteArray): String = MessageDigest.getInstance("SHA-256").digest(b).joinToString("") { "%02x".format(it) }

/** The phone: files by uri. */
class FakePhone : MediaSource, MediaReader, Hasher {
    val files = linkedMapOf<String, Pair<MediaItem, ByteArray>>()

    fun put(uri: String, name: String, bytes: ByteArray, added: Long = 100): MediaItem {
        val item = MediaItem(uri, name, bytes.size.toLong(), 1_000, added)
        files[uri] = item to bytes
        return item
    }

    override fun list(buckets: Set<String>, sinceSeconds: Long?) =
        files.values.map { it.first }.filter { sinceSeconds == null || it.addedSeconds >= sinceSeconds }

    override fun open(uri: String, offset: Long): InputStream {
        val b = files[uri]?.second ?: throw FileNotFoundException(uri)
        return ByteArrayInputStream(b, offset.toInt(), b.size - offset.toInt())
    }

    override fun sha256(uri: String) = sha256(files[uri]?.second ?: throw FileNotFoundException(uri))
}

/** The server's resumable protocol, in memory. */
class FakeLibrary : Library {
    class Upload(val name: String, val size: Long, val data: ByteArrayOutputStream = ByteArrayOutputStream())

    val held = mutableSetOf<String>()
    val uploads = mutableMapOf<String, Upload>()
    val finished = mutableListOf<String>()
    val knownAsked = mutableListOf<List<String>>()
    var chunks = 0
    var refuse: Set<String> = emptySet()
    /** Appends after which the server "loses" the upload once. */
    var loseAfter = -1
    private var next = 0

    override suspend fun known(hashes: List<String>): Set<String> {
        knownAsked += hashes
        return hashes.filter { it in held }.toSet()
    }

    override suspend fun begin(name: String, size: Long, modifiedMillis: Long): Pending {
        if (name in refuse) throw Refused(415, "not media")
        val id = "u${next++}"
        uploads[id] = Upload(name, size)
        return Pending(id, 0, size)
    }

    override suspend fun status(id: String) = uploads[id]?.let { Pending(id, it.data.size().toLong(), it.size) }

    override suspend fun append(id: String, offset: Long, bytes: ByteArray, length: Int): Appended? {
        val u = uploads[id] ?: return null
        if (offset != u.data.size().toLong()) return Appended.Conflict(u.data.size().toLong())
        u.data.write(bytes, 0, length)
        chunks++
        if (chunks == loseAfter) {
            uploads.remove(id)
            return null
        }
        if (u.data.size().toLong() < u.size) return Appended.Progress(u.data.size().toLong())
        uploads.remove(id)
        val hash = sha256(u.data.toByteArray())
        val dup = !held.add(hash)
        finished += u.name
        return Appended.Done(Finished("p-$hash".take(10), duplicate = dup))
    }
}

/** The app's database, in memory. */
class FakeStore : SyncStore {
    val rows = linkedMapOf<String, Entry>()
    val failures = mutableMapOf<String, String>()

    override suspend fun recorded(uris: Collection<String>) = uris.filter { it in rows }.toSet()
    override suspend fun add(items: List<MediaItem>) = items.forEach { rows[it.uri] = Entry(it) }
    override suspend fun pending() = rows.values.filter { it.state == SyncState.NEW }.sortedBy { it.item.addedSeconds }
    override suspend fun setHash(uri: String, hash: String) { rows[uri] = rows[uri]!!.copy(hash = hash) }
    override suspend fun setUploadId(uri: String, id: String?) { rows[uri] = rows[uri]!!.copy(uploadId = id) }
    override suspend fun done(uri: String, photo: String?) { rows[uri] = rows[uri]!!.copy(state = SyncState.DONE, uploadId = null) }
    override suspend fun failed(uri: String, reason: String) {
        rows[uri] = rows[uri]!!.copy(state = SyncState.FAILED, uploadId = null)
        failures[uri] = reason
    }
    override suspend fun forget(uri: String) { rows.remove(uri) }
}
