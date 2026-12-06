package org.memries.sync.sync

import java.io.InputStream

/** One photo or video on the phone, as MediaStore lists it. */
data class MediaItem(
    /** The content URI: the item's identity in the app's database. */
    val uri: String,
    val name: String,
    val size: Long,
    /** When it was taken, else when it was last modified, in epoch milliseconds. */
    val modifiedMillis: Long,
    /** When MediaStore first saw it, in epoch seconds: what "since sync was switched on" compares. */
    val addedSeconds: Long,
)

/** Reads a media item's bytes. */
fun interface MediaReader {
    /** Opens the item at [offset]: its original bytes, location included. */
    fun open(uri: String, offset: Long): InputStream
}

/**
 * The extensions the indexer accepts: index.IsMedia and video.IsVideo on the
 * server. A file it would not index is never sent.
 */
private val MEDIA_EXTENSIONS = setOf(
    "jpg", "jpeg", "png", "webp", "gif", "heic", "heif",
    "mov", "mp4", "m4v", "webm",
)

fun isMedia(name: String): Boolean =
    name.substringAfterLast('.', "").lowercase() in MEDIA_EXTENSIONS
