package ru.cryon.app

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
import java.nio.ByteBuffer
import java.nio.ByteOrder

/** Real embedded Go core + Android SQLite, using an isolated library. */
@RunWith(AndroidJUnit4::class)
class RecommendationBackendTest {
    @Test fun localCollectionsMetadataBehaviorAndReopen() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val data = File(context.filesDir, "recommendations-${SystemClock.elapsedRealtime()}")
        mobile.Mobile.stop()
        var base = mobile.Mobile.start(data.absolutePath)
        fun request(path: String, body: JSONObject? = null): String {
            val connection = URL(base + path).openConnection() as HttpURLConnection
            try {
                connection.connectTimeout = 5000; connection.readTimeout = 30000
                if (body != null) {
                    connection.requestMethod = "POST"; connection.doOutput = true
                    connection.setRequestProperty("Content-Type", "application/json")
                    connection.outputStream.use { it.write(body.toString().toByteArray()) }
                }
                check(connection.responseCode == 200) { "$path: ${connection.responseCode}" }
                return connection.inputStream.bufferedReader().use { it.readText() }
            } finally { connection.disconnect() }
        }
        fun rpc(method: String, args: JSONArray = JSONArray()): Any {
            val result = JSONObject(request("/api/call", JSONObject().put("method", method).put("args", args)))
            check(result.optBoolean("ok")) { result.toString() }
            return result.opt("result") ?: JSONObject.NULL
        }
        val track = JSONObject().put("id", "fixture").put("service", "local")
            .put("title", "Recommendation fixture").put("artists", JSONArray().put("Fixture artist"))
            .put("genre", "rock").put("tags", JSONArray().put("indie"))
            .put("isrc", "USAAA2600001").put("playableKind", "stream")
        try {
			val discovery = JSONObject()
			for (id in listOf("deezer", "lastfm", "yandex", "vk", "soundcloud", "youtube", "spotify")) discovery.put(id, false)
			val policy = JSONObject(request("/v1/music/sources", JSONObject().put("discovery", discovery).put("playback", JSONObject().put("yandex", true).put("vk", false).put("soundcloud", false).put("youtube", false).put("local", true))))
			check(!policy.getJSONObject("discovery").getBoolean("yandex") && policy.getJSONObject("playback").getBoolean("yandex"))
			val rules = JSONObject().put("preferOriginal", true).put("explicitPolicy", "avoid").put("allowRadioEdits", false).put("allowLive", false).put("allowRemix", false).put("allowOtherVariants", false)
			rpc("SetPlaybackPreferences", JSONArray().put(JSONObject().put("versions", rules).put("sourcePriority", JSONObject())))
			val music = File(data, "fixture-music").apply { mkdirs() }
			val pcmSize = 8000 * 2 * 180
			val wav = ByteBuffer.allocate(44 + pcmSize).order(ByteOrder.LITTLE_ENDIAN)
			wav.put("RIFF".toByteArray()).putInt(36 + pcmSize).put("WAVEfmt ".toByteArray()).putInt(16).putShort(1).putShort(1).putInt(8000).putInt(16000).putShort(2).putShort(16).put("data".toByteArray()).putInt(pcmSize)
			File(music, "1--180000--Fixture artist - Recommendation fixture.wav").writeBytes(wav.array())
			val scanned = rpc("AddLocalFolder", JSONArray().put(music.absolutePath)) as JSONArray
			check(scanned.length() == 1)
			track.put("id", scanned.getJSONObject(0).getString("id")).put("durationMs", 180000)
            rpc("AddFavorite", JSONArray().put(track))
            val before = rpc("ListDailyMix", JSONArray().put(1)) as JSONArray
            check(before.length() == 1 && before.getJSONObject(0).getString("genre") == "rock")
            val diagnostic = JSONObject(request("/v1/recommendations/diagnostics?kind=daily"))
            check(diagnostic.getInt("final") == 1 && !diagnostic.getBoolean("aiUsed"))
            val behavior = JSONObject().put("track", track).put("event", JSONObject()
                .put("id", "android-idempotency").put("kind", "completed")
                .put("duration_ms", 180000).put("played_ms", 170000))
            request("/v1/intelligence/behavior", behavior)
            request("/v1/intelligence/behavior", behavior)
            mobile.Mobile.stop()
            base = mobile.Mobile.start(data.absolutePath)
			val restoredPolicy = JSONObject(request("/v1/music/sources"))
			check(!restoredPolicy.getJSONObject("discovery").getBoolean("yandex") && restoredPolicy.getJSONObject("playback").getBoolean("yandex"))
			val restoredRules = (rpc("GetPlaybackPreferences") as JSONObject).getJSONObject("versions")
			check(restoredRules.getBoolean("preferOriginal") && restoredRules.getString("explicitPolicy") == "avoid" && !restoredRules.getBoolean("allowRadioEdits") && !restoredRules.getBoolean("allowLive"))
            val favorites = rpc("ListFavorites") as JSONArray
            check(favorites.length() == 1)
            check(favorites.getJSONObject(0).getString("isrc") == "USAAA2600001")
            check(favorites.getJSONObject(0).getJSONArray("tags").getString(0) == "indie")
            val restored = JSONObject(request("/v1/recommendations/diagnostics?kind=daily"))
            check(restored.getString("id") == diagnostic.getString("id"))
            rpc("SetRecoFeedback", JSONArray().put("Fixture artist").put("Recommendation fixture").put(-1))
            val blocked = rpc("ListDailyMix", JSONArray().put(1)) as JSONArray
            check(blocked.length() == 0)
            val empty = JSONObject(request("/v1/recommendations/diagnostics?kind=daily"))
            check(empty.getString("emptyReason").isNotBlank())
        } finally { mobile.Mobile.stop() }
    }
}
