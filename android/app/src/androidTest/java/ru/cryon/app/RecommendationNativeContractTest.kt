package ru.cryon.app

import android.database.sqlite.SQLiteDatabase
import android.os.SystemClock
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.net.HttpURLConnection
import java.net.URL

/** Exercises the service's real native mapper and event builder before Go/SQLite. */
@RunWith(AndroidJUnit4::class)
class RecommendationNativeContractTest {
    @Test fun nativeQueueMetadataDislikeAndRecommendationSurviveReopen() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val data = File(context.filesDir, "native-recommendation-${SystemClock.elapsedRealtime()}")
        val service = CryonPlaybackService()
        fun convert(name: String, track: JSONObject): JSONObject =
            CryonPlaybackService::class.java.getDeclaredMethod(name, JSONObject::class.java).apply { isAccessible = true }.invoke(service, track) as JSONObject
        val backend = JSONObject().put("id", "native-one").put("service", "local").put("title", "Native Song")
            .put("artists", JSONArray().put("Native Artist")).put("genre", "rock").put("tags", JSONArray().put("indie"))
            .put("isrc", "USAAA2600001").put("releaseDate", "2026-12-14").put("recommendationId", "native-generation")
            .put("durationMs", 180000).put("playableKind", "stream")
			.put("versionInfo", JSONObject().put("kind", "original").put("contentRating", "explicit").put("source", "local").put("confidence", 1))
			.put("discoverySources", JSONArray().put("deezer").put("lastfm"))
			.put("playbackReason", "Original; stream checked").put("alternatives", JSONArray())
        val queued = convert("frontendTrack", backend)
        val restored = convert("backendTrack", queued)
        for (key in listOf("genre", "tags", "isrc", "releaseDate", "recommendationId", "versionInfo", "discoverySources", "playbackReason", "alternatives")) {
            check(restored.get(key).toString() == backend.get(key).toString()) { "Native round trip lost $key" }
        }
        val builder = CryonPlaybackService::class.java.getDeclaredMethod("behaviorRequest", String::class.java, JSONObject::class.java, String::class.java, java.lang.Long.TYPE).apply { isAccessible = true }
        @Suppress("UNCHECKED_CAST")
        val ordinary = builder.invoke(service, "dislike", queued, "", 1000L) as Pair<String, JSONObject>?
        check(ordinary != null && ordinary.first == "/v1/intelligence/behavior") { "Ordinary dislike was dropped" }
        check(ordinary.second.getJSONObject("event").getString("recommendation_id") == "native-generation")
        @Suppress("UNCHECKED_CAST")
        val dj = builder.invoke(service, "dislike", queued, "dj-session", 1000L) as Pair<String, JSONObject>
        check(dj.first == "/v1/intelligence/feedback" && dj.second.getString("recommendation_id") == "native-generation")

        mobile.Mobile.stop()
        var base = mobile.Mobile.start(data.absolutePath)
        fun request(path: String, body: JSONObject): String {
            val c = URL(base + path).openConnection() as HttpURLConnection
            try {
                c.connectTimeout = 5000; c.readTimeout = 30000; c.requestMethod = "POST"; c.doOutput = true
                c.setRequestProperty("Content-Type", "application/json")
                c.outputStream.use { it.write(body.toString().toByteArray()) }
                check(c.responseCode == 200) { "$path: ${c.responseCode}" }
                return c.inputStream.bufferedReader().use { it.readText() }
            } finally { c.disconnect() }
        }
        fun rpc(method: String, args: JSONArray = JSONArray()): Any {
            val result = JSONObject(request("/api/call", JSONObject().put("method", method).put("args", args)))
            check(result.optBoolean("ok")) { result.toString() }
            return result.opt("result") ?: JSONObject.NULL
        }
        try {
            rpc("AddFavorite", JSONArray().put(restored))
            rpc("AddHistory", JSONArray().put(restored))
            request(ordinary.first, ordinary.second)
            request(ordinary.first, ordinary.second)
            mobile.Mobile.stop()
            val dbFile = data.walkTopDown().first { it.name == "cryon.db" }
            SQLiteDatabase.openDatabase(dbFile.absolutePath, null, SQLiteDatabase.OPEN_READONLY).use { db ->
                db.rawQuery("SELECT value FROM settings WHERE key='intelligence.private.reactions'", null).use { rows ->
                    check(rows.moveToFirst())
                    val events = JSONArray(rows.getString(0))
                    val dislikes = (0 until events.length()).map { events.getJSONObject(it) }.filter { it.getJSONObject("event").getString("kind") == "dislike" }
                    check(dislikes.size == 1) { "Duplicate delivery created multiple events" }
                    check(dislikes.single().getJSONObject("event").getString("recommendation_id") == "native-generation")
                    check(dislikes.single().getJSONObject("track").getString("isrc") == "USAAA2600001")
                }
            }
            base = mobile.Mobile.start(data.absolutePath)
            val favorites = rpc("ListFavorites") as JSONArray
            check(favorites.getJSONObject(0).getString("isrc") == "USAAA2600001")
            check(favorites.getJSONObject(0).getString("releaseDate") == "2026-12-14")
			check(favorites.getJSONObject(0).getJSONObject("versionInfo").getString("kind") == "original")
			check(favorites.getJSONObject(0).getJSONArray("discoverySources").length() == 2)
        } finally { mobile.Mobile.stop() }
    }
}
