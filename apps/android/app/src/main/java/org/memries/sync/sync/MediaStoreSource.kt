package org.memries.sync.sync

import android.Manifest
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import androidx.core.net.toUri
import android.os.ParcelFileDescriptor
import android.provider.MediaStore
import androidx.core.content.ContextCompat
import java.io.FileNotFoundException
import java.io.InputStream
import java.security.MessageDigest

/** A MediaStore folder (bucket) the reader can choose. */
data class Bucket(val id: String, val name: String, val path: String, val count: Int)

/**
 * The phone's photos and videos through MediaStore: listing, original bytes
 * and their SHA-256.
 *
 * Bytes are read with [MediaStore.setRequireOriginal] when the app holds
 * ACCESS_MEDIA_LOCATION. Without it Android hands out a copy with the GPS
 * tags removed: the library would lose where a photo was taken, and its hash
 * would match no copy indexed from anywhere else.
 */
class MediaStoreSource(context: Context) : MediaSource, MediaReader, Hasher {
    private val app = context.applicationContext
    private val resolver = app.contentResolver

    override fun list(buckets: Set<String>, sinceSeconds: Long?): List<MediaItem> {
        val where = mutableListOf(
            "${MediaStore.Files.FileColumns.MEDIA_TYPE} IN (${MediaStore.Files.FileColumns.MEDIA_TYPE_IMAGE}, ${MediaStore.Files.FileColumns.MEDIA_TYPE_VIDEO})",
            "${MediaStore.MediaColumns.IS_PENDING} = 0",
        )
        val args = mutableListOf<String>()
        if (buckets.isEmpty()) {
            where += "${MediaStore.MediaColumns.RELATIVE_PATH} = ?"
            args += CAMERA_PATH
        } else {
            where += "${MediaStore.MediaColumns.BUCKET_ID} IN (${buckets.joinToString { "?" }})"
            args += buckets
        }
        if (sinceSeconds != null) {
            where += "${MediaStore.MediaColumns.DATE_ADDED} >= ?"
            args += sinceSeconds.toString()
        }
        val cols = arrayOf(
            MediaStore.Files.FileColumns._ID,
            MediaStore.Files.FileColumns.MEDIA_TYPE,
            MediaStore.MediaColumns.DISPLAY_NAME,
            MediaStore.MediaColumns.SIZE,
            MediaStore.MediaColumns.DATE_TAKEN,
            MediaStore.MediaColumns.DATE_MODIFIED,
            MediaStore.MediaColumns.DATE_ADDED,
        )
        val items = mutableListOf<MediaItem>()
        resolver.query(FILES, cols, where.joinToString(" AND "), args.toTypedArray(),
            "${MediaStore.MediaColumns.DATE_ADDED} ASC")?.use { c ->
            while (c.moveToNext()) {
                val id = c.getLong(0)
                val collection = if (c.getInt(1) == MediaStore.Files.FileColumns.MEDIA_TYPE_VIDEO) VIDEOS else IMAGES
                val taken = c.getLong(4)
                items += MediaItem(
                    uri = ContentUris.withAppendedId(collection, id).toString(),
                    name = c.getString(2) ?: continue,
                    size = c.getLong(3),
                    // DATE_TAKEN is milliseconds, DATE_MODIFIED seconds.
                    modifiedMillis = if (taken > 0) taken else c.getLong(5) * 1000,
                    addedSeconds = c.getLong(6),
                )
            }
        }
        return items
    }

    /** Every folder holding photos or videos, for the settings screen. */
    fun buckets(): List<Bucket> {
        val cols = arrayOf(
            MediaStore.MediaColumns.BUCKET_ID,
            MediaStore.MediaColumns.BUCKET_DISPLAY_NAME,
            MediaStore.MediaColumns.RELATIVE_PATH,
        )
        val where = "${MediaStore.Files.FileColumns.MEDIA_TYPE} IN (${MediaStore.Files.FileColumns.MEDIA_TYPE_IMAGE}, ${MediaStore.Files.FileColumns.MEDIA_TYPE_VIDEO})"
        val found = linkedMapOf<String, Bucket>()
        resolver.query(FILES, cols, where, null, null)?.use { c ->
            while (c.moveToNext()) {
                val id = c.getString(0) ?: continue
                val b = found[id]
                found[id] = b?.copy(count = b.count + 1)
                    ?: Bucket(id, c.getString(1).orEmpty(), c.getString(2).orEmpty(), 1)
            }
        }
        return found.values.sortedWith(compareByDescending<Bucket> { it.path == CAMERA_PATH }.thenBy { it.name.lowercase() })
    }

    override fun open(uri: String, offset: Long): InputStream {
        val pfd = resolver.openFileDescriptor(original(uri.toUri()), "r")
            ?: throw FileNotFoundException(uri)
        val stream = ParcelFileDescriptor.AutoCloseInputStream(pfd)
        if (offset > 0) stream.channel.position(offset)
        return stream
    }

    override fun sha256(uri: String): String {
        val md = MessageDigest.getInstance("SHA-256")
        val buf = ByteArray(1 shl 20)
        open(uri, 0).use { s ->
            while (true) {
                val n = s.read(buf)
                if (n < 0) break
                md.update(buf, 0, n)
            }
        }
        return md.digest().joinToString("") { "%02x".format(it) }
    }

    private fun original(uri: Uri): Uri =
        if (ContextCompat.checkSelfPermission(app, Manifest.permission.ACCESS_MEDIA_LOCATION) == PackageManager.PERMISSION_GRANTED) {
            MediaStore.setRequireOriginal(uri)
        } else {
            uri
        }

    companion object {
        const val CAMERA_PATH = "DCIM/Camera/"
        private val FILES: Uri = MediaStore.Files.getContentUri(MediaStore.VOLUME_EXTERNAL)
        private val IMAGES: Uri = MediaStore.Images.Media.getContentUri(MediaStore.VOLUME_EXTERNAL)
        private val VIDEOS: Uri = MediaStore.Video.Media.getContentUri(MediaStore.VOLUME_EXTERNAL)
    }
}
