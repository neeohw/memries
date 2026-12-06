package org.memries.sync.sync

import org.memries.sync.api.Appended
import org.memries.sync.api.Finished
import org.memries.sync.api.Library
import java.io.IOException
import java.io.InputStream

/**
 * Sends one file over the resumable protocol (ADR 0033): begin once, append
 * 4 MiB chunks, and carry on from whatever offset the server reports. The
 * upload id is handed to [remember] as soon as it exists, so a reboot in the
 * middle of a video continues it instead of starting again.
 */
class Uploader(
    private val library: Library,
    private val reader: MediaReader,
    private val chunkBytes: Int = CHUNK_BYTES,
) {
    suspend fun upload(
        item: MediaItem,
        uploadId: String?,
        remember: suspend (String?) -> Unit,
        progress: suspend (sent: Long, size: Long) -> Unit = { _, _ -> },
    ): Finished {
        var resumeFrom = uploadId
        // Twice at most: a remembered upload the server no longer has
        // (untouched for 48 hours, or cancelled) is begun again once.
        repeat(2) {
            val done = send(item, resumeFrom, remember, progress)
            if (done != null) return done
            remember(null)
            resumeFrom = null
        }
        throw IOException("the server lost the upload of ${item.name} twice")
    }

    /** One upload id from start to end; null when the server lost it. */
    private suspend fun send(
        item: MediaItem,
        uploadId: String?,
        remember: suspend (String?) -> Unit,
        progress: suspend (sent: Long, size: Long) -> Unit,
    ): Finished? {
        var pending = uploadId?.let { library.status(it) }
        if (pending == null || pending.size != item.size) {
            pending = library.begin(item.name, item.size, item.modifiedMillis)
            remember(pending.id)
        }
        val id = pending.id
        var offset = pending.offset
        val buf = ByteArray(chunkBytes)
        while (true) {
            progress(offset, item.size)
            val want = minOf(chunkBytes.toLong(), item.size - offset).toInt()
            val n = reader.open(item.uri, offset).use { it.readFully(buf, want) }
            if (n != want) {
                // The file on the phone is not the size MediaStore gave: it
                // changed under us. The next scan sees it afresh.
                throw FileChanged(item)
            }
            when (val a = library.append(id, offset, buf, n) ?: return null) {
                is Appended.Progress -> offset = a.offset
                is Appended.Conflict -> offset = a.offset
                is Appended.Done -> {
                    remember(null)
                    progress(item.size, item.size)
                    return a.result
                }
            }
        }
    }

    companion object {
        /** The server's chunk: upload.MaxChunkBytes allows it, the browser sends it. */
        const val CHUNK_BYTES = 4 shl 20
    }
}

/** The file on the phone is no longer what MediaStore described. */
class FileChanged(item: MediaItem) : IOException("${item.name} changed while it was being sent")

/** Reads up to [want] bytes into [buf]; fewer only at the end of the stream. */
internal fun InputStream.readFully(buf: ByteArray, want: Int): Int {
    var total = 0
    while (total < want) {
        val n = read(buf, total, want - total)
        if (n < 0) break
        total += n
    }
    return total
}
