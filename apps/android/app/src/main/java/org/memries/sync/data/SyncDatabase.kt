package org.memries.sync.data

import android.content.Context
import androidx.room.Dao
import androidx.room.Database
import androidx.room.Entity
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.PrimaryKey
import androidx.room.Query
import androidx.room.Room
import androidx.room.RoomDatabase
import kotlinx.coroutines.flow.Flow
import org.memries.sync.sync.Entry
import org.memries.sync.sync.MediaItem
import org.memries.sync.sync.SyncState
import org.memries.sync.sync.SyncStore

/** One phone file the app has seen, and where it stands with the library. */
@Entity(tableName = "media")
data class MediaRow(
    @PrimaryKey val uri: String,
    val name: String,
    val size: Long,
    val modifiedMillis: Long,
    val addedSeconds: Long,
    val hash: String? = null,
    /** The server's upload id while a file is part-sent (ADR 0033). */
    val uploadId: String? = null,
    val state: String = SyncState.NEW.name,
    /** The photo key, once in the library; null when it was there already. */
    val photo: String? = null,
    val error: String? = null,
    val updatedMillis: Long = System.currentTimeMillis(),
)

data class StateCount(val state: String, val n: Int)

@Dao
interface MediaDao {
    @Query("SELECT uri FROM media WHERE uri IN (:uris)")
    suspend fun recorded(uris: List<String>): List<String>

    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun insert(rows: List<MediaRow>)

    @Query("SELECT * FROM media WHERE state = 'NEW' ORDER BY addedSeconds, uri")
    suspend fun pending(): List<MediaRow>

    @Query("UPDATE media SET hash = :hash, updatedMillis = :now WHERE uri = :uri")
    suspend fun setHash(uri: String, hash: String, now: Long = System.currentTimeMillis())

    @Query("UPDATE media SET uploadId = :id, updatedMillis = :now WHERE uri = :uri")
    suspend fun setUploadId(uri: String, id: String?, now: Long = System.currentTimeMillis())

    @Query("UPDATE media SET state = 'DONE', photo = :photo, uploadId = NULL, error = NULL, updatedMillis = :now WHERE uri = :uri")
    suspend fun done(uri: String, photo: String?, now: Long = System.currentTimeMillis())

    @Query("UPDATE media SET state = 'FAILED', uploadId = NULL, error = :reason, updatedMillis = :now WHERE uri = :uri")
    suspend fun failed(uri: String, reason: String, now: Long = System.currentTimeMillis())

    @Query("DELETE FROM media WHERE uri = :uri")
    suspend fun forget(uri: String)

    /** Failed files go back in the queue: the reader asked to try them again. */
    @Query("UPDATE media SET state = 'NEW', error = NULL WHERE state = 'FAILED'")
    suspend fun retryFailed()

    @Query("SELECT state, COUNT(*) AS n FROM media GROUP BY state")
    fun counts(): Flow<List<StateCount>>

    @Query("SELECT * FROM media WHERE state = 'FAILED' ORDER BY updatedMillis DESC LIMIT 50")
    fun failures(): Flow<List<MediaRow>>
}

@Database(entities = [MediaRow::class], version = 1, exportSchema = false)
abstract class SyncDatabase : RoomDatabase() {
    abstract fun media(): MediaDao

    companion object {
        @Volatile private var instance: SyncDatabase? = null

        fun get(context: Context): SyncDatabase = instance ?: synchronized(this) {
            instance ?: Room.databaseBuilder(context.applicationContext, SyncDatabase::class.java, "sync.db")
                .build().also { instance = it }
        }
    }
}

/** The engine's record, kept in Room. */
class RoomSyncStore(private val dao: MediaDao) : SyncStore {
    override suspend fun recorded(uris: Collection<String>): Set<String> =
        // SQLite caps bound parameters; MediaStore can list tens of thousands.
        uris.chunked(500).flatMap { dao.recorded(it) }.toSet()

    override suspend fun add(items: List<MediaItem>) = dao.insert(
        items.map { MediaRow(it.uri, it.name, it.size, it.modifiedMillis, it.addedSeconds) },
    )

    override suspend fun pending(): List<Entry> = dao.pending().map {
        Entry(
            MediaItem(it.uri, it.name, it.size, it.modifiedMillis, it.addedSeconds),
            hash = it.hash,
            uploadId = it.uploadId,
            state = SyncState.valueOf(it.state),
        )
    }

    override suspend fun setHash(uri: String, hash: String) = dao.setHash(uri, hash)
    override suspend fun setUploadId(uri: String, id: String?) = dao.setUploadId(uri, id)
    override suspend fun done(uri: String, photo: String?) = dao.done(uri, photo)
    override suspend fun failed(uri: String, reason: String) = dao.failed(uri, reason)
    override suspend fun forget(uri: String) = dao.forget(uri)
}
