package dev.mygo

import android.database.Cursor
import android.database.sqlite.SQLiteDatabase
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.concurrent.Executors

class AndroidStorePlugin : MyGoPlugin {
    private val dbExecutor = Executors.newSingleThreadExecutor()
    private val dbs = HashMap<Long, SQLiteDatabase>()
    private var nextId = 1L

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "open" -> open(args, reply)
            "execute" -> execute(args, reply)
            "query" -> query(args, reply)
            "transaction" -> transaction(args, reply)
            "close" -> close(args, reply)
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    private fun open(args: JSONObject, reply: PluginReply) {
        val path = args.optString("path")
        if (path.isEmpty()) {
            reply.failure(PluginFailure("InvalidArgs", "missing path"))
            return
        }
        dbExecutor.execute {
            try {
                val db = if (path == ":memory:") {
                    SQLiteDatabase.create(null)
                } else {
                    File(path).parentFile?.mkdirs()
                    SQLiteDatabase.openOrCreateDatabase(path, null).apply {
                        enableWriteAheadLogging()
                    }
                }
                db.setForeignKeyConstraintsEnabled(true)
                val id = nextId++
                dbs[id] = db
                reply.success(JSONObject().put("id", id))
            } catch (e: Exception) {
                reply.failure(PluginFailure("OpenFailed", e.message ?: e.toString()))
            }
        }
    }

    private fun execute(args: JSONObject, reply: PluginReply) {
        val id = args.optLong("id")
        val sql = args.optString("sql")
        val rawArgs = args.optJSONArray("args")
        dbExecutor.execute {
            val db = dbs[id]
            if (db == null) {
                reply.failure(PluginFailure("Closed", "database closed"))
                return@execute
            }
            try {
                val bindArgs = toBindArgs(rawArgs)
                if (bindArgs.isEmpty()) {
                    db.execSQL(sql)
                } else {
                    db.execSQL(sql, bindArgs)
                }
                reply.success(null)
            } catch (e: Exception) {
                reply.failure(PluginFailure("ExecuteFailed", e.message ?: e.toString()))
            }
        }
    }

    private fun query(args: JSONObject, reply: PluginReply) {
        val id = args.optLong("id")
        val sql = args.optString("sql")
        val rawArgs = args.optJSONArray("args")
        dbExecutor.execute {
            val db = dbs[id]
            if (db == null) {
                reply.failure(PluginFailure("Closed", "database closed"))
                return@execute
            }
            try {
                val selArgs = toQueryArgs(rawArgs)
                val rows = JSONArray()
                db.rawQuery(sql, selArgs).use { cursor ->
                    val cols = cursor.columnCount
                    while (cursor.moveToNext()) {
                        val row = JSONArray()
                        for (i in 0 until cols) {
                            when (cursor.getType(i)) {
                                Cursor.FIELD_TYPE_NULL -> row.put(JSONObject.NULL)
                                Cursor.FIELD_TYPE_INTEGER -> row.put(cursor.getLong(i))
                                Cursor.FIELD_TYPE_FLOAT -> row.put(cursor.getDouble(i))
                                Cursor.FIELD_TYPE_STRING -> row.put(cursor.getString(i))
                                Cursor.FIELD_TYPE_BLOB -> row.put(Base64.encodeToString(cursor.getBlob(i), Base64.NO_WRAP))
                                else -> row.put(JSONObject.NULL)
                            }
                        }
                        rows.put(row)
                    }
                }
                reply.success(JSONObject().put("rows", rows))
            } catch (e: Exception) {
                reply.failure(PluginFailure("QueryFailed", e.message ?: e.toString()))
            }
        }
    }

    private fun transaction(args: JSONObject, reply: PluginReply) {
        val id = args.optLong("id")
        val stmts = args.optJSONArray("statements") ?: JSONArray()
        dbExecutor.execute {
            val db = dbs[id]
            if (db == null) {
                reply.failure(PluginFailure("Closed", "database closed"))
                return@execute
            }
            db.beginTransactionNonExclusive()
            try {
                for (i in 0 until stmts.length()) {
                    val stmt = stmts.getJSONObject(i)
                    val sql = stmt.optString("sql")
                    val bindArgs = toBindArgs(stmt.optJSONArray("args"))
                    if (bindArgs.isEmpty()) {
                        db.execSQL(sql)
                    } else {
                        db.execSQL(sql, bindArgs)
                    }
                }
                db.setTransactionSuccessful()
                reply.success(null)
            } catch (e: Exception) {
                reply.failure(PluginFailure("TxFailed", e.message ?: e.toString()))
            } finally {
                db.endTransaction()
            }
        }
    }

    private fun close(args: JSONObject, reply: PluginReply) {
        val id = args.optLong("id")
        dbExecutor.execute {
            val db = dbs.remove(id)
            if (db != null) {
                runCatching { db.close() }
            }
            reply.success(null)
        }
    }

    private fun toBindArgs(arr: JSONArray?): Array<Any?> {
        if (arr == null || arr.length() == 0) return emptyArray()
        return Array(arr.length()) { i ->
            when (val v = arr.get(i)) {
                JSONObject.NULL -> null
                is Boolean -> if (v) 1L else 0L
                is Int -> v.toLong()
                is Long -> v
                is Number -> v.toDouble()
                else -> v.toString()
            }
        }
    }

    private fun toQueryArgs(arr: JSONArray?): Array<String>? {
        if (arr == null || arr.length() == 0) return null
        return Array(arr.length()) { i ->
            when (val v = arr.get(i)) {
                JSONObject.NULL -> ""
                is Boolean -> if (v) "1" else "0"
                else -> v.toString()
            }
        }
    }
}
