package org.memries.sync.sync

import org.memries.sync.api.Library
import org.memries.sync.api.Refused
import java.io.FileNotFoundException

/** Where a phone file stands with the library. */
enum class SyncState { NEW, DONE, FAILED }

/** One phone file the app has seen, as its database keeps it. */
data class Entry(
    val item: MediaItem,
    val hash: String? = null,
    val uploadId: String? = null,
    val state: SyncState = SyncState.NEW,
)

/** The app's record of what it has seen and sent. Room in the app, a map in tests. */
interface SyncStore {
    /** Which of [uris] are already recorded, in any state. */
    suspend fun recorded(uris: Collection<String>): Set<String>
    suspend fun add(items: List<MediaItem>)
    /** Everything still to do, oldest first. */
    suspend fun pending(): List<Entry>
    suspend fun setHash(uri: String, hash: String)
    suspend fun setUploadId(uri: String, id: String?)
    /** In the library: sent now, or found there already. */
    suspend fun done(uri: String, photo: String?)
    suspend fun failed(uri: String, reason: String)
    /** Drops the record, so the next scan takes the file afresh. */
    suspend fun forget(uri: String)
}

/** What the phone holds: MediaStore in the app. */
fun interface MediaSource {
    /** Items in [buckets]; added at or after [sinceSeconds], or all of them when null. */
    fun list(buckets: Set<String>, sinceSeconds: Long?): List<MediaItem>
}

/** SHA-256 of a file's bytes, lowercase hex, as the catalog stores it. */
fun interface Hasher {
    fun sha256(uri: String): String
}

data class Summary(val sent: Int = 0, val alreadyThere: Int = 0, val failed: Int = 0, val left: Int = 0)

/** What a sync run is doing, for the progress notification. */
data class Progress(val index: Int, val total: Int, val name: String, val sent: Long, val size: Long)

/**
 * One sync run (ADR 0034): find what is new in the chosen folders, record it,
 * skip what the library already holds, and send the rest. Network failures and
 * an expired session propagate, so the run stops and the record keeps where
 * it got to; only the server refusing a file marks that file failed.
 */
class SyncEngine(
    private val source: MediaSource,
    private val store: SyncStore,
    private val hasher: Hasher,
    private val library: Library,
    private val uploader: Uploader,
    private val batch: Int = 100,
) {
    suspend fun run(
        buckets: Set<String>,
        sinceSeconds: Long?,
        onProgress: suspend (Progress) -> Unit = {},
    ): Summary {
        discover(buckets, sinceSeconds)
        var summary = Summary()
        val todo = store.pending()
        var index = 0
        for (group in todo.chunked(batch)) {
            val hashed = group.mapNotNull { hash(it) }
            val known = library.known(hashed.mapNotNull { it.hash }.distinct())
            for (e in hashed) {
                index++
                if (e.hash in known) {
                    store.done(e.item.uri, null)
                    summary = summary.copy(alreadyThere = summary.alreadyThere + 1)
                    continue
                }
                val outcome = send(e) { sent, size -> onProgress(Progress(index, todo.size, e.item.name, sent, size)) }
                summary = when (outcome) {
                    Outcome.SENT -> summary.copy(sent = summary.sent + 1)
                    Outcome.REFUSED -> summary.copy(failed = summary.failed + 1)
                    Outcome.RESCAN -> summary
                }
            }
            index += group.size - hashed.size
        }
        return summary.copy(left = store.pending().size)
    }

    private suspend fun discover(buckets: Set<String>, sinceSeconds: Long?) {
        val found = source.list(buckets, sinceSeconds).filter { isMedia(it.name) && it.size > 0 }
        val recorded = store.recorded(found.map { it.uri })
        store.add(found.filter { it.uri !in recorded })
    }

    /** The entry with its hash, or null when the file is gone from the phone. */
    private suspend fun hash(e: Entry): Entry? {
        if (e.hash != null) return e
        return try {
            val h = hasher.sha256(e.item.uri)
            store.setHash(e.item.uri, h)
            e.copy(hash = h)
        } catch (_: FileNotFoundException) {
            store.forget(e.item.uri)
            null
        }
    }

    private enum class Outcome { SENT, REFUSED, RESCAN }

    private suspend fun send(e: Entry, progress: suspend (Long, Long) -> Unit): Outcome = try {
        val result = uploader.upload(e.item, e.uploadId, { store.setUploadId(e.item.uri, it) }, progress)
        store.done(e.item.uri, result.photo)
        Outcome.SENT
    } catch (r: Refused) {
        store.failed(e.item.uri, r.message.orEmpty())
        Outcome.REFUSED
    } catch (_: FileChanged) {
        // Edited or replaced while it was read: the next scan records it
        // again with its new size.
        store.forget(e.item.uri)
        Outcome.RESCAN
    } catch (_: FileNotFoundException) {
        store.forget(e.item.uri)
        Outcome.RESCAN
    }
}
