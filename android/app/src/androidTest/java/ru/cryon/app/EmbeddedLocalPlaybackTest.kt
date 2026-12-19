package ru.cryon.app

import android.content.Intent
import android.os.SystemClock
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.net.HttpURLConnection
import java.net.URL

/** Real Go RPC/resolver/local-file serving, SQLite and Media3; no audio API fixture. */
@RunWith(AndroidJUnit4::class)
class EmbeddedLocalPlaybackTest {
    @Test fun previouslyCommittedAuditLibraryCanReopenAfterHostRestart() {
        val args = InstrumentationRegistry.getArguments()
        val name = args.getString("cryonRestoreAuditFolder") ?: ""
        assumeTrue("Explicit audit data from before the host restart", name.matches(Regex("quality-embedded-local-[0-9]+")))
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val data = File(context.filesDir, name)
        check(data.isDirectory) { "Missing isolated audit library: $name" }
        mobile.Mobile.stop()
        try {
            val base = mobile.Mobile.start(data.absolutePath)
            fun rpc(method: String): JSONArray {
                val c = URL("$base/api/call").openConnection() as HttpURLConnection
                try {
                    c.requestMethod = "POST"; c.doOutput = true; c.connectTimeout = 5000; c.readTimeout = 30000
                    c.setRequestProperty("Content-Type", "application/json")
                    c.outputStream.use { it.write(JSONObject().put("method", method).put("args", JSONArray()).toString().toByteArray()) }
                    check(c.responseCode == 200)
                    val response = JSONObject(c.inputStream.bufferedReader().use { it.readText() })
                    check(response.optBoolean("ok")) { "Restore $method failed: $response" }
                    return response.getJSONArray("result")
                } finally { c.disconnect() }
            }
            val folders = rpc("ListLocalFolders")
            val history = rpc("ListHistory")
            val expectedAudio = File(context.filesDir, "quality-local-audio-${name.substringAfterLast('-')}")
            check((0 until folders.length()).any { folders.getString(it) == expectedAudio.absolutePath } && expectedAudio.isDirectory) {
                "Restored folders: $folders"
            }
            val minimumHistory = args.getString("cryonRestoreHistory")?.toIntOrNull() ?: 2
            check(history.length() >= minimumHistory) { "Committed history was lost: $history" }
            val end = SystemClock.elapsedRealtime() + 20000
            var tracks = rpc("ListLocalTracks")
            while (tracks.length() != 2 && SystemClock.elapsedRealtime() < end) { Thread.sleep(100); tracks = rpc("ListLocalTracks") }
            check(tracks.length() == 2) { "Imported audio was lost: $tracks" }
            val result = JSONObject().put("auditData", name).put("folders", folders.length())
                .put("history", history.length()).put("tracks", tracks.length()).put("reopened", true)
            File(context.getExternalFilesDir(null), "quality-phase2-host-restart-restored.json").writeText(result.toString())
            android.util.Log.i("CryonEmbeddedLocalTest", result.toString())
        } finally { mobile.Mobile.stop() }
    }

    @Test fun importedMusicAdvancesSeeksAndSurvivesBackendReopen() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val args = InstrumentationRegistry.getArguments()
        assumeTrue("Explicit isolated embedded-backend audio check", args.getString("cryonEmbeddedLocalAudio") == "1")
        val context = instrumentation.targetContext
        val label = SystemClock.elapsedRealtime().toString()
        val audio = File(context.filesDir, "quality-local-audio-$label").apply { check(mkdirs()) }
        for ((index, path) in listOf("/data/local/tmp/cryon-phase2-music.mp3", "/data/local/tmp/cryon-phase2-music-2.mp3").withIndex()) {
            check(File(path).isFile) { "Missing public MP3 fixture: $path" }
            File(path).copyTo(File(audio, "song-$index.mp3"))
        }
        val data = File(context.filesDir, "quality-embedded-local-$label").absolutePath
        mobile.Mobile.stop() // Other embedded-backend tests may leave their instance running.
        val backendStarted = SystemClock.elapsedRealtime()
        var base = mobile.Mobile.start(data)
        val backendStartMs = SystemClock.elapsedRealtime() - backendStarted
        fun post(path: String, body: JSONObject): JSONObject {
            val c = URL(base + path).openConnection() as HttpURLConnection
            try {
                c.requestMethod = "POST"; c.doOutput = true; c.connectTimeout = 5000; c.readTimeout = 30000
                c.setRequestProperty("Content-Type", "application/json")
                c.outputStream.use { it.write(body.toString().toByteArray()) }
                check(c.responseCode == 200) { "Embedded API $path returned ${c.responseCode}" }
                return JSONObject(c.inputStream.bufferedReader().use { it.readText() })
            } finally { c.disconnect() }
        }
        fun rpc(method: String, values: JSONArray = JSONArray()): Any {
            val response = post("/api/call", JSONObject().put("method", method).put("args", values))
            check(response.optBoolean("ok")) { "Embedded $method failed: $response" }
            return response.get("result")
        }
        fun state() = JSONObject(CryonPlaybackService.latestState.ifBlank { "{}" })
        fun waitFor(condition: () -> Boolean) {
            val deadline = SystemClock.elapsedRealtime() + 20000
            while (SystemClock.elapsedRealtime() < deadline) { if (condition()) return; Thread.sleep(100) }
            check(condition()) { "Embedded audio stopped progressing: ${state()}" }
        }
        fun command(action: String, configure: Intent.() -> Unit = {}) = instrumentation.runOnMainSync {
            CryonPlaybackService.command(context, action, configure)
        }
        instrumentation.uiAutomation.executeShellCommand("input keyevent 224").close()
        instrumentation.uiAutomation.executeShellCommand("wm dismiss-keyguard").close()
        val activity = instrumentation.startActivitySync(Intent(context, PlaybackTestActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        try {
            Thread.sleep(500)
            rpc("ContinueAsGuest")
            val imported = rpc("AddLocalFolder", JSONArray().put(audio.absolutePath)) as JSONArray
            check(imported.length() == 2) { "Expected two distinct real MP3 files: $imported" }
            val tracks = JSONArray()
            for (i in 0 until imported.length()) {
                val t = imported.getJSONObject(i)
                tracks.put(JSONObject().put("id", "local:" + t.getString("id")).put("source", "local")
                    .put("title", t.optString("title")).put("artists", t.optJSONArray("artists") ?: JSONArray())
                    .put("duration", t.optLong("durationMs") / 1000).put("forcedSource", true))
            }
            val first = tracks.getJSONObject(0).getString("id")
            val second = tracks.getJSONObject(1).getString("id")
            command(CryonPlaybackService.ACTION_QUEUE) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("queue", tracks).put("currentIndex", 0)
                    .put("repeat", "all").put("radio", false).put("serverBaseUrl", base).toString())
            }
            val resolved = post("/v1/playback/resolve", JSONObject().put("track", imported.getJSONObject(0)).put("native", true))
            val playStarted = SystemClock.elapsedRealtime()
            command(CryonPlaybackService.ACTION_PLAY) {
                putExtra(CryonPlaybackService.EXTRA_TRACK_ID, first)
                putExtra(CryonPlaybackService.EXTRA_STREAM_URL, base + resolved.getString("streamUrl"))
                putExtra(CryonPlaybackService.EXTRA_AUTO_PLAY, true)
            }
            command(CryonPlaybackService.ACTION_VOLUME) { putExtra(CryonPlaybackService.EXTRA_VOLUME, 0) }
            waitFor { state().optBoolean("playing") && state().optLong("positionMs") > 1000 }
            val firstProgressMs = SystemClock.elapsedRealtime() - playStarted
            instrumentation.runOnMainSync { activity.moveTaskToBack(true) }
            instrumentation.uiAutomation.executeShellCommand("input keyevent 223").close()
            val duration = state().optLong("durationMs")
            check(duration > 40000)
            command(CryonPlaybackService.ACTION_SEEK) { putExtra(CryonPlaybackService.EXTRA_POSITION_MS, duration - 2000) }
            waitFor { state().optString("trackId") == second && state().optBoolean("playing") }
            command(CryonPlaybackService.ACTION_SEEK) { putExtra(CryonPlaybackService.EXTRA_POSITION_MS, 35000L) }
            waitFor { state().optLong("positionMs") > 36000 && state().optBoolean("playing") }
            command(CryonPlaybackService.ACTION_PAUSE)
            waitFor { !state().optBoolean("playing") }
            command(CryonPlaybackService.ACTION_RESUME)
            waitFor { state().optBoolean("playing") }
            command(CryonPlaybackService.ACTION_NEXT)
            waitFor { state().optString("trackId") == first && state().optBoolean("playing") }
            Thread.sleep(10000)
            check(state().optBoolean("playing") && state().optLong("positionMs") > 8000)
            val historyBefore = (rpc("ListHistory") as JSONArray).length()
            check(historyBefore >= 2)
            command(CryonPlaybackService.ACTION_STOP)
            instrumentation.runOnMainSync { context.stopService(Intent(context, CryonPlaybackService::class.java)) }
            mobile.Mobile.stop()
            check(runCatching {
                java.net.Socket().use { it.connect(java.net.InetSocketAddress("127.0.0.1", 8899), 500) }
            }.isFailure) { "LAN server survived backend shutdown" }
            base = mobile.Mobile.start(data)
            val lan = URL("http://127.0.0.1:8899/v1/system/health").openConnection() as HttpURLConnection
            try {
                lan.connectTimeout = 5000; lan.readTimeout = 5000
                check(lan.responseCode == 200) { "LAN server did not restart: ${lan.responseCode}" }
            } finally { lan.disconnect() }
            val restoredFolders = rpc("ListLocalFolders") as JSONArray
            check((0 until restoredFolders.length()).any { restoredFolders.getString(it) == audio.absolutePath }) {
                "Local folders were not restored: $restoredFolders"
            }
            val restoredHistory = rpc("ListHistory") as JSONArray
            check(restoredHistory.length() >= historyBefore) {
                "History was not restored: before=$historyBefore after=${restoredHistory.length()}"
            }
            waitFor { (rpc("ListLocalTracks") as JSONArray).length() == 2 }
            val result = JSONObject().put("tracks", imported.length()).put("historyBefore", historyBefore)
                .put("historyAfter", restoredHistory.length()).put("firstDurationMs", duration)
                .put("backendStartMs", backendStartMs).put("firstProgressBeyond1sMs", firstProgressMs)
                .put("automaticTransition", true).put("seek35s", true).put("repeatAllNext", true)
                .put("backendReopen", true).put("lanListenerReleasedAndReopened", true)
            File(context.getExternalFilesDir(null), "quality-phase2-embedded-local-$label.json").writeText(result.toString())
            android.util.Log.i("CryonEmbeddedLocalTest", result.toString())
        } finally {
            instrumentation.uiAutomation.executeShellCommand("input keyevent 224").close()
            instrumentation.runOnMainSync { context.stopService(Intent(context, CryonPlaybackService::class.java)); activity.finish() }
            mobile.Mobile.stop()
        }
    }
}
