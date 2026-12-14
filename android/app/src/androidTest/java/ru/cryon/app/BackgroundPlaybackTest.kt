package ru.cryon.app

import android.content.Intent
import android.content.ComponentName
import androidx.media3.common.Player
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import androidx.media3.session.SessionCommand
import android.os.Bundle
import android.os.SystemClock
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Test
import org.junit.After
import org.junit.Before
import androidx.test.runner.lifecycle.ActivityLifecycleMonitorRegistry
import androidx.test.runner.lifecycle.Stage
import org.junit.runner.RunWith
import org.json.JSONArray
import org.json.JSONObject
import java.net.ServerSocket
import java.net.URL
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicInteger

/** Real Media3 transitions with the UI backgrounded and screen switched off. */
@RunWith(AndroidJUnit4::class)
class BackgroundPlaybackTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext

    @Before fun wakeScreen() {
        instrumentation.uiAutomation.executeShellCommand("input keyevent 224").close()
        instrumentation.uiAutomation.executeShellCommand("wm dismiss-keyguard").close()
    }

    @After fun releaseActivities() {
        instrumentation.runOnMainSync {
            val monitor = ActivityLifecycleMonitorRegistry.getInstance()
            Stage.values().flatMap { monitor.getActivitiesInStage(it).toList() }.distinct().forEach {
                (it as? PlaybackTestActivity)?.releaseWebView()
                it.finish()
            }
        }
        instrumentation.waitForIdleSync()
        command(CryonPlaybackService.ACTION_STOP)
        waitFor { state().optString("trackId").isBlank() && !state().optBoolean("autoPlay") }
        CryonPlaybackService.uiForeground = false
    }

    private fun command(action: String, configure: Intent.() -> Unit = {}) {
        instrumentation.runOnMainSync { CryonPlaybackService.command(context, action, configure) }
    }

    private fun waitFor(timeout: Long = 15_000, predicate: () -> Boolean) {
        val end = System.currentTimeMillis() + timeout
        while (System.currentTimeMillis() < end) { if (predicate()) return; Thread.sleep(100) }
        check(predicate()) { "Timed out. Player: ${CryonPlaybackService.latestState}" }
    }

    private fun state(): JSONObject = JSONObject(CryonPlaybackService.latestState.ifBlank { "{}" })

    @Test fun intelligenceStatusWorksWithEmbeddedGoAndAndroidSQLite() {
        // Read-only against the normal local backend; no credentials or settings
        // are changed. This also exercises the actual Android SQLite JSON query.
        val base = mobile.Mobile.start(context.filesDir.absolutePath)
        val connection = URL(base.trimEnd('/') + "/v1/intelligence/config").openConnection() as java.net.HttpURLConnection
        try {
            connection.connectTimeout = 5000
            connection.readTimeout = 5000
            check(connection.responseCode == 200)
            val status = JSONObject(connection.inputStream.bufferedReader().use { it.readText() })
            check(!status.has("apiKey")) { "Saved key exposed" }
            check(status.has("configured") && status.has("dailySegments") && status.has("events")) { "Invalid status: $status" }
            check(status.getJSONObject("events").has("unfamiliar_artist_likes")) { "Android SQLite metrics unavailable" }
        } finally { connection.disconnect() }
    }

    @Test fun aiRadioCarriesPlanAndFeedbackWithoutWebView() {
        Fixture().use { fixture ->
            fixture.intelligenceEnabled = true
            try {
                start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), true)
                waitFor { fixture.djEvents.any { it.optString("kind") == "shown" && it.optString("plan_id") == "test-plan" } }
                waitFor { fixture.djInputs.size >= 2 }
                check(fixture.relatedRequests.get() == 0) { "AI route incorrectly fell back" }
                check(fixture.djInputs.drop(1).all { it.optString("sessionId") == "test-session" }) { "Lost session" }
                waitFor { fixture.djEvents.any { it.optString("kind") == "completed" && it.optString("plan_id") == "test-plan" } }
            } finally { command(CryonPlaybackService.ACTION_STOP) }
        }
    }

    private fun start(fixture: Fixture, tracks: JSONArray, radio: Boolean, seed: JSONObject? = null, awaitPlaying: Boolean = true): android.app.Activity {
        // Android 15 requires an activity or established foreground service to
        // request initial audio focus. Subsequent transitions run in the background.
        val launch = Intent(context, PlaybackTestActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        val activity = instrumentation.startActivitySync(launch)
        Thread.sleep(500)
        command(CryonPlaybackService.ACTION_STOP)
        command(CryonPlaybackService.ACTION_QUEUE) {
            putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("queue", tracks).put("currentIndex", 0)
                .put("radio", radio).put("radioSeed", seed ?: JSONObject.NULL).put("serverBaseUrl", fixture.base).toString())
        }
        command(CryonPlaybackService.ACTION_PLAY) {
            putExtra(CryonPlaybackService.EXTRA_TRACK_ID, tracks.getJSONObject(0).getString("id"))
            putExtra(CryonPlaybackService.EXTRA_STREAM_URL, fixture.stream("first"))
            putExtra(CryonPlaybackService.EXTRA_AUTO_PLAY, true)
        }
        if (awaitPlaying) waitFor { state().optBoolean("playing") }
        // Keep the task present, as with pressing Home. Finishing its root can
        // trigger onTaskRemoved, which deliberately stops playback.
        instrumentation.runOnMainSync { activity.moveTaskToBack(true) }
        return activity
    }


    @Test fun radioKeepsAdvancingWithNoActivityAndScreenOff() {
        Fixture().use { fixture ->
            try {
                start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), true)
                instrumentation.uiAutomation.executeShellCommand("input keyevent 223").close()
                val played = mutableSetOf<String>()
                val end = System.currentTimeMillis() + 16_000
                while (System.currentTimeMillis() < end) { played.add(state().optString("trackId")); Thread.sleep(250) }
                check(played.filter { it.isNotBlank() }.size >= 5) { "Radio stopped: $played; ${state()}" }
                check(fixture.relatedRequests.get() >= 2) { "Radio did not replenish repeatedly" }
                check(fixture.historyRequests.get() >= 5) { "Background tracks were not recorded in history" }
                check(state().optBoolean("playing")) { "Screen-off playback stopped" }
            } finally {
                instrumentation.uiAutomation.executeShellCommand("input keyevent 224").close()
                command(CryonPlaybackService.ACTION_STOP)
            }
        }
    }

    @Test fun radioRefillSurvivesSelectingAnotherFavoriteWhileRequestLoads() {
        Fixture(20).use { fixture ->
            try {
                fixture.relatedDelayMs = 3000
                val queue = JSONArray().put(fixture.track(0)).put(fixture.track(1))
                start(fixture, queue, true)
                waitFor { fixture.relatedRequests.get() == 1 }
                command(CryonPlaybackService.ACTION_QUEUE) {
                    putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("queue", queue).put("currentIndex", 1)
                        .put("radio", true).put("serverBaseUrl", fixture.base).toString())
                }
                command(CryonPlaybackService.ACTION_PLAY) {
                    putExtra(CryonPlaybackService.EXTRA_TRACK_ID, fixture.track(1).getString("id"))
                    putExtra(CryonPlaybackService.EXTRA_STREAM_URL, fixture.stream("second"))
                    putExtra(CryonPlaybackService.EXTRA_AUTO_PLAY, true)
                }
                waitFor { (state().optJSONArray("queue")?.length() ?: 0) >= 6 }
                check(state().optBoolean("radio")) { "Favorite playback disabled radio" }
                check(state().optBoolean("autoPlay")) { "Refill cleared playback intent: ${state()}" }
                waitFor { state().optString("trackId") == fixture.id(1) && state().optBoolean("playing") }
                Thread.sleep(1200)
                check(state().optBoolean("playing")) { "Refill paused selected favorite: ${state()}" }
                check(fixture.relatedRequests.get() <= 2) { "Track selection restarted the in-flight refill" }
            } finally { command(CryonPlaybackService.ACTION_STOP) }
        }
    }

    @Test fun focusedRadioKeepsOriginalSeedDuringBackgroundRefills() {
        Fixture().use { fixture ->
            try {
                val seed = fixture.track(0)
                start(fixture, JSONArray().put(seed).put(fixture.track(1)), true, seed)
                waitFor { fixture.relatedRequests.get() >= 2 }
                check(fixture.radioInputs.all { it.getJSONObject("track").getString("id") == fixture.id(0).substringAfter(':') }) { "Radio drifted away from seed" }
                check(fixture.radioInputs.all { (it.optJSONArray("exclude")?.length() ?: 0) >= 2 }) { "Radio omitted queue exclusions" }
                check(state().getJSONObject("radioSeed").getString("id") == fixture.id(0)) { "Seed was lost in player state" }
            } finally { command(CryonPlaybackService.ACTION_STOP) }
        }
    }

    @Test fun lanNextAndPauseWorkWithoutWebView() {
        Fixture(30).use { fixture ->
            try {
                val queue = JSONArray().put(fixture.track(0)).put(fixture.track(1)).put(fixture.track(2))
                start(fixture, queue, false)
                command(CryonPlaybackService.ACTION_SYNC) {
                    putExtra(CryonPlaybackService.EXTRA_QUEUE, fixture.snapshot(queue, 0).put("baseUrl", fixture.base)
                        .put("deviceId", "phone").put("isHost", false).put("playbackOnThisDevice", true).toString())
                }
                fixture.remoteChange(queue, 2, true)
                waitFor { state().optString("trackId") == fixture.id(2) && state().optBoolean("playing") }
                fixture.remoteChange(queue, 2, false)
                waitFor { !state().optBoolean("autoPlay") && !state().optBoolean("playing") }
            } finally { command(CryonPlaybackService.ACTION_STOP) }
        }
    }

    @Test fun pauseIsPreservedWhenNextStreamResolvesLate() {
        Fixture().use { fixture ->
            try {
                fixture.resolveDelayMs = 800
                start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false)
                command(CryonPlaybackService.ACTION_NEXT)
                command(CryonPlaybackService.ACTION_PAUSE)
                Thread.sleep(3000)
                check(!state().optBoolean("playing") && !state().optBoolean("autoPlay")) { "Late preload resumed paused playback: ${state()}" }
            } finally { command(CryonPlaybackService.ACTION_STOP) }
        }
    }

    @Test fun backgroundHandoffStopsAudioBeforeAcknowledgingRelease() {
        Fixture().use { fixture ->
            try {
                val queue = JSONArray().put(fixture.track(0)).put(fixture.track(1))
                start(fixture, queue, true)
                command(CryonPlaybackService.ACTION_SYNC) {
                    putExtra(CryonPlaybackService.EXTRA_QUEUE, fixture.snapshot(queue, 0).put("baseUrl", fixture.base)
                        .put("deviceId", "phone").put("isHost", false).put("playbackOnThisDevice", true).toString())
                }
                fixture.requestHandoff(queue)
                waitFor { fixture.releaseRequests.get() > 0 }
                check(!state().optBoolean("playing") && !state().optBoolean("playbackOnThisDevice")) { "Old device still playing: ${state()}" }
                fixture.remoteChange(queue, 0, true)
                waitFor { state().optBoolean("playbackOnThisDevice") && state().optBoolean("playing") }
                check(state().optString("trackId") == fixture.id(0)) { "Return handoff lost the current track" }
            } finally { command(CryonPlaybackService.ACTION_STOP) }
        }
    }

    @Test fun foregroundWebViewDoesNotEchoObservationsAndKeepsUserCommands() {
        Fixture(30).use { fixture ->
            var activity: PlaybackTestActivity? = null
            try {
                command(CryonPlaybackService.ACTION_STOP)
                val tracks = JSONArray().put(fixture.track(0)).put(fixture.track(1).put("source", "soundcloud").put("id", "soundcloud:test-1"))
                val launch = Intent(context, PlaybackTestActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    .putExtra("testBase", fixture.base).putExtra("testQueue", tracks.toString())
                activity = instrumentation.startActivitySync(launch) as PlaybackTestActivity
                val foreground = activity
                fun js(script: String): String {
                    val latch = CountDownLatch(1)
                    var result = ""
                    instrumentation.runOnMainSync { foreground.webView!!.evaluateJavascript(script) { result = it; latch.countDown() } }
                    check(latch.await(5, TimeUnit.SECONDS)) { "WebView did not respond" }
                    return result
                }
                fun counts() = JSONObject(org.json.JSONTokener(js("JSON.stringify(window.testCommands)")).nextValue() as String)
                try { waitFor { state().optBoolean("playing") } }
                catch (error: Exception) { throw IllegalStateException("Foreground start failed: " + js("JSON.stringify({commands:window.testCommands,state:window.testPlayer?.getState(),body:document.body.innerText})"), error) }
                Thread.sleep(3500)
                check(state().optBoolean("playing") && state().optLong("positionMs") > 2000) { "Foreground playback stalled: ${state()}" }
                val initial = counts()
                check(initial.optInt("play") == 1 && initial.optInt("pause") <= 1 && initial.optInt("resume") <= 1) { "UI echoed state: $initial" }
                js("window.testPlayer.getState().pause()")
                waitFor { !state().optBoolean("playing") && !state().optBoolean("autoPlay") }
                Thread.sleep(1200)
                check(!state().optBoolean("playing")) { "Pause was overwritten" }
                js("window.testPlayer.getState().play()")
                waitFor { state().optBoolean("playing") }
                js("window.testPlayer.getState().seek(12)")
                waitFor { state().optLong("positionMs") >= 12000 }
                js("window.testPlayer.getState().next()")
                waitFor { state().optString("trackId") == "soundcloud:test-1" && state().optBoolean("playing") }
                Thread.sleep(1500)
                check(state().optBoolean("playing")) { "Source switch lost autoplay" }
                val final = counts()
                check(final.optInt("play") == 2 && final.optInt("pause") <= 3 && final.optInt("resume") <= 2) { "Transport oscillated: $final" }
            } finally {
                command(CryonPlaybackService.ACTION_STOP)
                instrumentation.runOnMainSync { activity?.finish() }
                CryonPlaybackService.uiForeground = false
            }
        }
    }

    @Test fun returningFromScreenOffKeepsNativeQueuePosition() {
        Fixture(8).use { fixture ->
            var activity: PlaybackTestActivity? = null
            try {
                val tracks = JSONArray().apply { repeat(12) { put(fixture.track(it)) } }
                val launch = Intent(context, PlaybackTestActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    .putExtra("testBase", fixture.base).putExtra("testQueue", tracks.toString())
                activity = instrumentation.startActivitySync(launch) as PlaybackTestActivity
                val foreground = activity
                fun js(script: String): String {
                    val latch = CountDownLatch(1)
                    var result = ""
                    instrumentation.runOnMainSync { foreground.webView!!.evaluateJavascript(script) { result = it; latch.countDown() } }
                    check(latch.await(5, TimeUnit.SECONDS)) { "WebView did not respond" }
                    return result
                }
                waitFor { state().optBoolean("playing") }
                val stale = state().toString()
                instrumentation.runOnMainSync { foreground.moveTaskToBack(true) }
                instrumentation.uiAutomation.executeShellCommand("input keyevent 223").close()
                Thread.sleep(11000)
                val current = state().getString("trackId")
                check(current != fixture.id(0)) { "Queue did not advance in background" }
                instrumentation.uiAutomation.executeShellCommand("input keyevent 224").close()
                instrumentation.uiAutomation.executeShellCommand("wm dismiss-keyguard").close()
                instrumentation.runOnMainSync { context.startActivity(Intent(context, PlaybackTestActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_REORDER_TO_FRONT)) }
                waitFor { CryonPlaybackService.uiForeground }
                // Simulate a broadcast queued before lock-screen suspension.
                js("window.dispatchEvent(new CustomEvent('cryon:native-playback',{detail:$stale}))")
                Thread.sleep(1000)
                check(state().getString("trackId") == current) { "Resume skipped native tracks: ${state()}" }
                check(js("window.testPlayer.getState().currentTrack()?.id") == JSONObject.quote(current)) { "UI restored an old queue index" }
                val counts = JSONObject(org.json.JSONTokener(js("JSON.stringify(window.testCommands)")).nextValue() as String)
                check(counts.getInt("play") == 1) { "Resume replayed tracks: $counts" }
                check(state().optBoolean("playing")) { "Resume paused playback" }
            } finally {
                instrumentation.uiAutomation.executeShellCommand("input keyevent 224").close()
                command(CryonPlaybackService.ACTION_STOP)
                instrumentation.runOnMainSync { activity?.finish() }
            }
        }
    }

    @Test fun cloudOutagePreservesLocalAudioUntilExplicitOwnershipChange() {
        Fixture(60).use { fixture ->
            fixture.cloudEnabled = true
            try {
                start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false)
                waitFor { state().optBoolean("playing") }
                command(CryonPlaybackService.ACTION_CLOUD_CONNECT) {
                    putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("enabled", true)
                        .put("baseUrl", fixture.base).put("profileId", "test-profile").toString())
                }
                waitFor { fixture.cloudHeartbeats.get() > 0 }
                val confirmed = fixture.cloudHeartbeats.get()
                fixture.cloudOnline = false
                val end = SystemClock.elapsedRealtime() + 25_000
                while (SystemClock.elapsedRealtime() < end) {
                    check(state().optBoolean("playing") && state().optBoolean("autoPlay")) { "Cloud outage paused local audio: ${state()}" }
                    Thread.sleep(250)
                }
                fixture.cloudOnline = true
                waitFor(20_000) { fixture.cloudHeartbeats.get() > confirmed }
                check(state().optBoolean("playing")) { "Reconnect paused the owner" }
                fixture.cloudOwner = "other-device"
                waitFor { !state().optBoolean("playing") && !state().optBoolean("autoPlay") }
            } finally { command(CryonPlaybackService.ACTION_STOP) }
        }
    }

    @Test fun cloudPreviousAcknowledgesTheTrackItActuallySelected() {
        Fixture(60).use { fixture ->
            fixture.cloudEnabled = true
            start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false)
            command(CryonPlaybackService.ACTION_NEXT)
            waitFor { state().optString("trackId") == fixture.id(1) && state().optBoolean("playing") }
            command(CryonPlaybackService.ACTION_PAUSE)
            command(CryonPlaybackService.ACTION_SEEK) { putExtra(CryonPlaybackService.EXTRA_POSITION_MS, 0L) }
            waitFor { !state().optBoolean("playing") && state().optLong("positionMs") < 500 }
            command(CryonPlaybackService.ACTION_CLOUD_CONNECT) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("enabled", true)
                    .put("baseUrl", fixture.base).put("profileId", "test-profile").toString())
            }
            fixture.cloudCommands.add(fixture.cloudCommand("previous-case", "previous"))
            waitFor(20_000) { fixture.cloudAcks.containsKey("previous-case") }
            check(fixture.cloudAcks["previous-case"] == "completed" && state().optString("trackId") == fixture.id(0)) {
                "Previous changed the track but failed its acknowledgement: ${fixture.cloudAcks} ${state()}"
            }
        }
    }

    @Test fun cancelledCloudHandoffDoesNotPauseANewerLocalPlay() {
        Fixture(60).use { fixture ->
            fixture.cloudEnabled = true
            start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false)
            fixture.resolveDelayMs = 4000
            val beforeResolve = fixture.resolveRequests.get()
            command(CryonPlaybackService.ACTION_CLOUD_CONNECT) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("enabled", true)
                    .put("baseUrl", fixture.base).put("profileId", "test-profile").toString())
            }
            val tracks = JSONArray().apply {
                for (i in 1..2) put(JSONObject().put("service", "youtube").put("trackId", fixture.id(i).substringAfter(':'))
                    .put("title", "Track $i").put("artists", JSONArray().put("Artist")).put("duration", 60))
            }
            fixture.cloudCommands.add(fixture.cloudCommand("cancelled-handoff", "handoff", JSONObject().put("snapshot",
                JSONObject().put("queue", tracks).put("index", 0).put("playing", true).put("position", 0))))
            waitFor { fixture.resolveRequests.get() > beforeResolve }
            command(CryonPlaybackService.ACTION_PLAY) {
                putExtra(CryonPlaybackService.EXTRA_TRACK_ID, fixture.id(2))
                putExtra(CryonPlaybackService.EXTRA_STREAM_URL, fixture.stream("user-selected"))
                putExtra(CryonPlaybackService.EXTRA_AUTO_PLAY, true)
            }
            waitFor { fixture.cloudAcks.containsKey("cancelled-handoff") }
            check(fixture.cloudAcks["cancelled-handoff"] == "failed") { "Handoff completed before the cancellation was exercised" }
            Thread.sleep(1000)
            check(state().optString("trackId") == fixture.id(2) && state().optBoolean("playing") && state().optBoolean("autoPlay")) {
                "Cancelled handoff paused the newer user selection: ${state()}"
            }
        }
    }

    @Test fun cloudNextWaitsForTheRequestedStreamBeforeAcknowledging() {
        Fixture(60).use { fixture ->
            fixture.cloudEnabled = true
            fixture.resolveDelayMs = 1800
            start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false)
            command(CryonPlaybackService.ACTION_CLOUD_CONNECT) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("enabled", true)
                    .put("baseUrl", fixture.base).put("profileId", "test-profile").toString())
            }
            fixture.cloudCommands.add(fixture.cloudCommand("next-case", "next"))
            waitFor { fixture.cloudAcks.containsKey("next-case") }
            check(fixture.cloudAcks["next-case"] == "completed" && state().optString("trackId") == fixture.id(1)
                && state().optBoolean("playing")) { "Next acknowledged before the requested stream started: ${state()}" }
        }
    }

    @Test fun cloudHandoffSurvivesATailEditWhileTargetStreamResolves() {
        Fixture(60).use { fixture ->
            fixture.cloudEnabled = true
            start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false)
            fixture.resolveDelayMs = 1800
            val beforeResolve = fixture.resolveRequests.get()
            command(CryonPlaybackService.ACTION_CLOUD_CONNECT) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("enabled", true)
                    .put("baseUrl", fixture.base).put("profileId", "test-profile").toString())
            }
            val tracks = JSONArray().apply {
                for (i in 1..2) put(JSONObject().put("service", "youtube").put("trackId", fixture.id(i).substringAfter(':'))
                    .put("title", "Track $i").put("artists", JSONArray().put("Artist")).put("duration", 60))
            }
            fixture.cloudCommands.add(fixture.cloudCommand("tail-handoff", "handoff", JSONObject().put("snapshot",
                JSONObject().put("queue", tracks).put("index", 0).put("playing", true).put("position", 0))))
            waitFor { fixture.resolveRequests.get() > beforeResolve }
            command(CryonPlaybackService.ACTION_QUEUE) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject()
                    .put("queue", JSONArray().put(fixture.track(1)).put(fixture.track(2)).put(fixture.track(3)))
                    .put("currentIndex", 0).put("radio", false).put("serverBaseUrl", fixture.base).toString())
            }
            waitFor { fixture.cloudAcks.containsKey("tail-handoff") }
            check(fixture.cloudAcks["tail-handoff"] == "completed" && state().optString("trackId") == fixture.id(1)
                && state().optBoolean("playing")) { "Tail edit cancelled the pending handoff: ${state()}" }
        }
    }

    @Test fun cloudNextCanRepeatTheOnlyQueuedTrack() {
        Fixture(30).use { fixture ->
            fixture.cloudEnabled = true
            start(fixture, JSONArray().put(fixture.track(0)), false)
            command(CryonPlaybackService.ACTION_QUEUE) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("queue", JSONArray().put(fixture.track(0)))
                    .put("currentIndex", 0).put("radio", false).put("repeat", "all").put("serverBaseUrl", fixture.base).toString())
            }
            waitFor { state().optLong("positionMs") > 3000 }
            fixture.resolveDelayMs = 800
            command(CryonPlaybackService.ACTION_CLOUD_CONNECT) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("enabled", true)
                    .put("baseUrl", fixture.base).put("profileId", "test-profile").toString())
            }
            fixture.cloudCommands.add(fixture.cloudCommand("repeat-single", "next"))
            waitFor { fixture.cloudAcks.containsKey("repeat-single") }
            check(fixture.cloudAcks["repeat-single"] == "completed" && state().optString("trackId") == fixture.id(0)
                && state().optBoolean("playing") && state().optLong("positionMs") < 2000) { "Single-track repeat was acknowledged incorrectly: ${state()}" }
        }
    }

    @Test fun cloudPreviousSeeksAPausedTrackWithoutResumingIt() {
        Fixture(60).use { fixture ->
            fixture.cloudEnabled = true
            start(fixture, JSONArray().put(fixture.track(0)), false)
            command(CryonPlaybackService.ACTION_PAUSE)
            command(CryonPlaybackService.ACTION_SEEK) { putExtra(CryonPlaybackService.EXTRA_POSITION_MS, 10000L) }
            waitFor { !state().optBoolean("playing") && state().optLong("positionMs") >= 10000 }
            command(CryonPlaybackService.ACTION_CLOUD_CONNECT) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("enabled", true)
                    .put("baseUrl", fixture.base).put("profileId", "test-profile").toString())
            }
            fixture.cloudCommands.add(fixture.cloudCommand("paused-previous", "previous"))
            waitFor { fixture.cloudAcks.containsKey("paused-previous") }
            check(fixture.cloudAcks["paused-previous"] == "completed" && !state().optBoolean("playing")
                && !state().optBoolean("autoPlay") && state().optLong("positionMs") < 1000) { "Previous did not preserve the paused transport: ${state()}" }
        }
    }

    @Test fun screenOffRadioSoak() {
        val args = InstrumentationRegistry.getArguments()
        val seconds = args.getString("cryonSoakSeconds")?.toIntOrNull() ?: 0
        org.junit.Assume.assumeTrue("Set cryonSoakSeconds=60..3600 for the explicit stability run", seconds in 60..3600)
        val retain = args.getString("cryonRetainFixtureRequests") == "1"
        val output = java.io.File(context.getExternalFilesDir(null), "quality-phase2-retention-${if (retain) "retained" else "bounded"}-$seconds.jsonl")
        check(!output.exists()) { "Preserve the previous retention measurement: $output" }
        Fixture(1, recordRequests = retain).use { fixture ->
            fun sample(stage: String, elapsed: Long) {
                val jvm = Runtime.getRuntime()
                output.appendText(JSONObject().put("stage", stage).put("elapsedSeconds", elapsed)
                    .put("pssKb", android.os.Debug.getPss()).put("javaUsedBytes", jvm.totalMemory() - jvm.freeMemory())
                    .put("nativeAllocatedBytes", android.os.Debug.getNativeHeapAllocatedSize())
                    .put("threads", Thread.getAllStackTraces().size)
                    .put("retainedFixtureRequests", fixture.radioInputs.size + fixture.djInputs.size + fixture.djEvents.size)
                    .put("queueSize", state().optJSONArray("queue")?.length() ?: 0).toString() + "\n")
            }
            try {
                start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), true)
                instrumentation.uiAutomation.executeShellCommand("input keyevent 223").close()
                Thread.sleep(3000) // Warm up codecs, cache and background workers.
                val initialPss = android.os.Debug.getPss()
                val initialThreads = Thread.getAllStackTraces().size
                var peakPss = initialPss
                val played = mutableSetOf<String>()
                val begin = SystemClock.elapsedRealtime()
                val end = begin + seconds * 1000L
                var nextSample = 0L
                var unexpectedPauses = 0
                while (SystemClock.elapsedRealtime() < end) {
                    val observed = state()
                    check(observed.optString("state") != CryonPlaybackService.STATE_ERROR) { "Playback error: $observed" }
                    if (!observed.optBoolean("playing") && !observed.optBoolean("autoPlay")) unexpectedPauses++
                    played.add(observed.optString("trackId"))
                    peakPss = maxOf(peakPss, android.os.Debug.getPss())
                    val elapsed = (SystemClock.elapsedRealtime() - begin) / 1000
                    if (elapsed >= nextSample) { sample("playing", elapsed); nextSample += 30 }
                    Thread.sleep(500)
                }
                val metrics = JSONObject().put("seconds", seconds).put("uniqueTracks", played.count { it.isNotBlank() })
                    .put("historyWrites", fixture.historyRequests.get()).put("unexpectedPauses", unexpectedPauses)
                    .put("pssStartKb", initialPss).put("pssEndKb", android.os.Debug.getPss()).put("pssPeakKb", peakPss)
                    .put("threadsStart", initialThreads).put("threadsEnd", Thread.getAllStackTraces().size)
                android.util.Log.i("CryonQualitySoak", metrics.toString())
                check(unexpectedPauses == 0 && played.size >= seconds / 3) { "Playback degraded: $metrics" }
                sample("completed", seconds.toLong())
                instrumentation.runOnMainSync { context.stopService(Intent(context, CryonPlaybackService::class.java)) }
                waitFor { CryonPlaybackService.latestState.isBlank() }
                Thread.sleep(1000)
                Runtime.getRuntime().gc(); Thread.sleep(2000)
                sample("released-retaining-fixture-after-gc", seconds.toLong())
                fixture.radioInputs.clear(); fixture.djInputs.clear(); fixture.djEvents.clear()
                Runtime.getRuntime().gc(); Thread.sleep(2000)
                sample("released-cleared-fixture-after-gc", seconds.toLong())
            } finally {
                instrumentation.uiAutomation.executeShellCommand("input keyevent 224").close()
                command(CryonPlaybackService.ACTION_STOP)
            }
        }
    }

    @Test fun notificationControllerCanSeekAndRateAfterConnectingBeforeTrackLoad() {
        Fixture(30).use { fixture ->
            val activity = instrumentation.startActivitySync(Intent(context, PlaybackTestActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            var controller: MediaController? = null
            try {
                command(CryonPlaybackService.ACTION_STOP)
                var future: com.google.common.util.concurrent.ListenableFuture<MediaController>? = null
                instrumentation.runOnMainSync { future = MediaController.Builder(context, SessionToken(context, ComponentName(context, CryonPlaybackService::class.java))).buildAsync() }
                controller = future!!.get(10, TimeUnit.SECONDS)
                val remote = controller
                val tracks = JSONArray().put(fixture.track(0)).put(fixture.track(1))
                command(CryonPlaybackService.ACTION_QUEUE) { putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("queue", tracks).put("currentIndex", 0).put("serverBaseUrl", fixture.base).toString()) }
                command(CryonPlaybackService.ACTION_PLAY) {
                    putExtra(CryonPlaybackService.EXTRA_TRACK_ID, fixture.id(0))
                    putExtra(CryonPlaybackService.EXTRA_STREAM_URL, fixture.stream("first"))
                    putExtra(CryonPlaybackService.EXTRA_AUTO_PLAY, true)
                }
                waitFor { state().optBoolean("playing") }
                instrumentation.runOnMainSync {
                    check(remote.isCommandAvailable(Player.COMMAND_SEEK_IN_CURRENT_MEDIA_ITEM)) { "Notification seek remained disabled" }
                    remote.pause()
                    remote.seekTo(12000)
                    remote.sendCustomCommand(SessionCommand(CryonPlaybackService.ACTION_LIKE, Bundle.EMPTY), Bundle.EMPTY)
                }
                waitFor { state().optLong("positionMs") >= 12000 && !state().optBoolean("playing") && fixture.feedbackScores.contains(1) }
                instrumentation.runOnMainSync { remote.sendCustomCommand(SessionCommand(CryonPlaybackService.ACTION_DISLIKE, Bundle.EMPTY), Bundle.EMPTY) }
                waitFor { fixture.feedbackScores.contains(-1) && state().optString("trackId") == fixture.id(1) && state().optBoolean("playing") }
                instrumentation.runOnMainSync {
                    val manager = context.getSystemService(android.content.Context.ACTIVITY_SERVICE) as android.app.ActivityManager
                    manager.appTasks.forEach { it.finishAndRemoveTask() }
                }
                waitFor { !state().optBoolean("playing") && state().optString("trackId").isBlank() }
            } finally {
                instrumentation.runOnMainSync { controller?.release(); activity.finish() }
                command(CryonPlaybackService.ACTION_STOP)
            }
        }
    }

    @Test fun permanentStreamFailureDoesNotRetryForever() {
        Fixture(30).use { fixture ->
            fixture.streamOnline = false
            fixture.fallbackResolves = true
            start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false, awaitPlaying = false)
            waitFor(20_000) { state().optString("state") == CryonPlaybackService.STATE_ERROR && !state().optBoolean("autoPlay") }
            val attempts = fixture.fallbackRequests.get()
            Thread.sleep(2000)
            check(fixture.fallbackRequests.get() == attempts && attempts <= 2) { "Unbounded recovery: ${fixture.fallbackRequests}" }
            fixture.streamOnline = true
            command(CryonPlaybackService.ACTION_RESUME)
            waitFor { state().optBoolean("playing") && state().optString("trackId") == fixture.id(0) }
            command(CryonPlaybackService.ACTION_NEXT)
            waitFor { state().optBoolean("playing") && state().optString("trackId") == fixture.id(1) }
        }
    }

    @Test fun queueTailChangeDoesNotCancelCurrentRecovery() {
        Fixture(30).use { fixture ->
            fixture.streamOnline = false
            fixture.fallbackResolves = true
            fixture.resolveDelayMs = 1800
            start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false, awaitPlaying = false)
            waitFor { fixture.fallbackRequests.get() > 0 }
            fixture.streamOnline = true
            command(CryonPlaybackService.ACTION_QUEUE) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject()
                    .put("queue", JSONArray().put(fixture.track(0)).put(fixture.track(1)).put(fixture.track(2)))
                    .put("currentIndex", 0).put("radio", false).put("serverBaseUrl", fixture.base).toString())
            }
            waitFor { state().optBoolean("playing") && state().optString("trackId") == fixture.id(0) }
        }
    }

    @Test fun explicitlySelectedSourceCanResumeAfterItsStreamRecovers() {
        Fixture(30).use { fixture ->
            fixture.streamOnline = false
            start(fixture, JSONArray().put(fixture.track(0).put("forcedSource", true)), false, awaitPlaying = false)
            waitFor(20_000) { state().optString("state") == CryonPlaybackService.STATE_ERROR && !state().optBoolean("autoPlay") }
            fixture.streamOnline = true
            command(CryonPlaybackService.ACTION_RESUME)
            waitFor { state().optBoolean("playing") && state().optString("trackId") == fixture.id(0) }
            check(fixture.resolveRequests.get() > 0 && fixture.fallbackRequests.get() == 0) {
                "Retry did not refresh the explicitly selected provider"
            }
        }
    }

    @Test fun recreatedWebViewCanControlServiceWithFutureCommandCounter() {
        Fixture(30).use { fixture ->
            val activity = start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false) as PlaybackTestActivity
            val future = (System.currentTimeMillis() + 86_400_000) * 1000
            command(CryonPlaybackService.ACTION_PAUSE) { putExtra(CryonPlaybackService.EXTRA_COMMAND_ID, future) }
            waitFor { !state().optBoolean("autoPlay") && state().optLong("commandId") == future }
            instrumentation.runOnMainSync {
                activity.loadFixture(fixture.base, state().getJSONArray("queue").toString())
                context.startActivity(Intent(context, PlaybackTestActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_REORDER_TO_FRONT))
            }
            val ready = CountDownLatch(1)
            waitFor {
                instrumentation.runOnMainSync { activity.webView?.evaluateJavascript("typeof window.testPlayer === 'function'") {
                    if (it == "true") ready.countDown()
                } }
                ready.count == 0L
            }
            Thread.sleep(500)
            instrumentation.runOnMainSync { activity.webView!!.evaluateJavascript("window.testPlayer.getState().play()", null) }
            waitFor { state().optBoolean("playing") && state().optLong("commandId") > future }
        }
    }

    @Test fun queueTailChangeDoesNotCancelExplicitNextWhileResolving() {
        Fixture(30).use { fixture ->
            fixture.resolveDelayMs = 1800
            start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false)
            command(CryonPlaybackService.ACTION_NEXT)
            command(CryonPlaybackService.ACTION_QUEUE) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject()
                    .put("queue", JSONArray().put(fixture.track(0)).put(fixture.track(1)).put(fixture.track(2)))
                    .put("currentIndex", 0).put("radio", false).put("serverBaseUrl", fixture.base).toString())
            }
            waitFor { state().optBoolean("playing") && state().optString("trackId") == fixture.id(1) }
        }
    }

    @Test fun persistentMarkerAcrossProcessDeath() {
        val phase = InstrumentationRegistry.getArguments().getString("cryonPersistencePhase")
        org.junit.Assume.assumeTrue("Explicit isolated write/verify process-death check", phase in listOf("write", "verify"))
        val base = mobile.Mobile.start(java.io.File(context.filesDir, "quality-process-death").absolutePath)
        val connection = URL(base + "/api/call").openConnection() as java.net.HttpURLConnection
        try {
            connection.requestMethod = "POST"; connection.doOutput = true
            connection.connectTimeout = 5000; connection.readTimeout = 10000
            connection.setRequestProperty("Content-Type", "application/json")
            val args = JSONArray().put("quality.phase2.marker")
            if (phase == "write") args.put("keep-after-process-death")
            connection.outputStream.use { it.write(JSONObject().put("method", if (phase == "write") "SetSetting" else "GetSetting").put("args", args).toString().toByteArray()) }
            check(connection.responseCode == 200)
            val result = JSONObject(connection.inputStream.bufferedReader().use { it.readText() })
            check(result.optBoolean("ok")) { result.toString() }
            if (phase == "verify") check(result.optString("result") == "keep-after-process-death") { "Committed setting lost" }
        } finally { connection.disconnect() }
        // Intentionally leave Go/SQLite running; the host terminates the package.
    }

    @Test fun livePublicCompressedStreamsDecodeAndSeek() {
        org.junit.Assume.assumeTrue("Explicit live-network probe", InstrumentationRegistry.getArguments().getString("cryonLivePublicAudio") == "1")
        Fixture(600).use { fixture ->
            val activity = start(fixture, JSONArray().put(fixture.track(0)), false)
            try {
                for ((index, url) in listOf("https://www.soundhelix.com/examples/mp3/SoundHelix-Song-1.mp3", "https://ice1.somafm.com/groovesalad-128-mp3").withIndex()) {
                    command(CryonPlaybackService.ACTION_PLAY) {
                        putExtra(CryonPlaybackService.EXTRA_TRACK_ID, fixture.id(0))
                        putExtra(CryonPlaybackService.EXTRA_STREAM_URL, url)
                        putExtra(CryonPlaybackService.EXTRA_AUTO_PLAY, true)
                    }
                    waitFor(45_000) { state().optBoolean("playing") && state().optLong("positionMs") > 2000 }
                    if (index == 0) {
                        command(CryonPlaybackService.ACTION_SEEK) { putExtra(CryonPlaybackService.EXTRA_POSITION_MS, 35000L) }
                        waitFor(30_000) { state().optBoolean("playing") && state().optLong("positionMs") > 36000 }
                    }
                }
            } finally { instrumentation.runOnMainSync { activity.finish() } }
        }
    }

    @Test fun corruptedMediaCacheDoesNotPoisonTheNextOnlinePlayback() {
        Fixture(30).use { fixture ->
            fixture.fallbackResolves = true
            val activity = start(fixture, JSONArray().put(fixture.track(0)), false)
            val url = fixture.base + "/stream/" + fixture.id(0)
            fun playCachedUrl() = command(CryonPlaybackService.ACTION_PLAY) {
                putExtra(CryonPlaybackService.EXTRA_TRACK_ID, fixture.id(0))
                putExtra(CryonPlaybackService.EXTRA_STREAM_URL, url)
                putExtra(CryonPlaybackService.EXTRA_AUTO_PLAY, true)
            }
            playCachedUrl()
            waitFor { state().optBoolean("playing") && state().optLong("positionMs") > 1000 }
            instrumentation.runOnMainSync { context.stopService(Intent(context, CryonPlaybackService::class.java)) }
            waitFor { CryonPlaybackService.latestState.isBlank() }
            val database = androidx.media3.database.StandaloneDatabaseProvider(context)
            val disk = androidx.media3.datasource.cache.SimpleCache(java.io.File(context.cacheDir, "audio-cache"),
                androidx.media3.datasource.cache.LeastRecentlyUsedCacheEvictor(256L * 1024 * 1024), database)
            try {
                val spans = disk.getCachedSpans(url)
                check(spans.isNotEmpty()) { "The real Media3 download did not enter the cache" }
                for (span in spans) {
                    val file = checkNotNull(span.file)
                    check(file.length() < 2_000_000)
                    file.writeBytes(ByteArray(file.length().toInt()) { 0x42 })
                }
            } finally { disk.release(); database.close() }
            instrumentation.runOnMainSync {
                context.startActivity(Intent(context, PlaybackTestActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_REORDER_TO_FRONT))
            }
            Thread.sleep(500)
            command(CryonPlaybackService.ACTION_QUEUE) {
                putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("queue", JSONArray().put(fixture.track(0)))
                    .put("currentIndex", 0).put("radio", false).put("serverBaseUrl", fixture.base).toString())
            }
            playCachedUrl()
            waitFor(20_000) { state().optBoolean("playing") && state().optLong("positionMs") > 1000 }
            instrumentation.runOnMainSync { activity.finish() }
        }
    }

    @Test fun transientAudioFocusLossDoesNotSkipOrOverrideUserPause() {
        Fixture(90).use { fixture ->
            start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), false)
            val audio = context.getSystemService(android.media.AudioManager::class.java)
            val request = android.media.AudioFocusRequest.Builder(android.media.AudioManager.AUDIOFOCUS_GAIN_TRANSIENT)
                .setAudioAttributes(android.media.AudioAttributes.Builder()
                    .setUsage(android.media.AudioAttributes.USAGE_VOICE_COMMUNICATION)
                    .setContentType(android.media.AudioAttributes.CONTENT_TYPE_SPEECH).build())
                .setOnAudioFocusChangeListener({ }, android.os.Handler(android.os.Looper.getMainLooper())).build()
            try {
                check(audio.requestAudioFocus(request) == android.media.AudioManager.AUDIOFOCUS_REQUEST_GRANTED)
                waitFor { !state().optBoolean("playing") }
                check(state().optString("trackId") == fixture.id(0))
                audio.abandonAudioFocusRequest(request)
                waitFor { state().optBoolean("playing") }
                check(audio.requestAudioFocus(request) == android.media.AudioManager.AUDIOFOCUS_REQUEST_GRANTED)
                waitFor { !state().optBoolean("playing") }
                command(CryonPlaybackService.ACTION_PAUSE)
                waitFor { !state().optBoolean("autoPlay") }
                audio.abandonAudioFocusRequest(request)
                Thread.sleep(1500)
                check(!state().optBoolean("playing") && !state().optBoolean("autoPlay") && state().optString("trackId") == fixture.id(0))
            } finally { audio.abandonAudioFocusRequest(request) }
        }
    }

    @Test fun emulatorDozeAndPowerSaverPreserveForegroundPlayback() {
        org.junit.Assume.assumeTrue("Explicit isolated emulator power-mode check",
            InstrumentationRegistry.getArguments().getString("cryonEmulatorPowerProbe") == "1")
        fun shell(command: String): String = android.os.ParcelFileDescriptor.AutoCloseInputStream(
            instrumentation.uiAutomation.executeShellCommand(command)).bufferedReader().use { it.readText() }
        val power = context.getSystemService(android.os.PowerManager::class.java)
        val wasSaving = power.isPowerSaveMode
        try {
            Fixture(90).use { fixture ->
                start(fixture, JSONArray().put(fixture.track(0)), false)
                shell("dumpsys battery unplug")
                // A fully charged emulator automatically disables battery saver.
                shell("dumpsys battery set level 50")
                waitFor { shell("dumpsys power").let { it.contains("mIsPowered=false") && it.contains("mBatteryLevel=50") } }
                shell("cmd power set-mode 1")
                waitFor { power.isPowerSaveMode }
                shell("input keyevent 223")
                shell("dumpsys deviceidle force-idle")
                waitFor { power.isDeviceIdleMode }
                val before = state().optLong("positionMs")
                val end = SystemClock.elapsedRealtime() + 15_000
                while (SystemClock.elapsedRealtime() < end) {
                    check(state().optBoolean("playing") && state().optBoolean("autoPlay")) { "Power mode paused audio: ${state()}" }
                    Thread.sleep(250)
                }
                check(state().optLong("positionMs") >= before + 10_000) { "Audio stopped advancing in Doze" }
            }
        } finally {
            shell("dumpsys deviceidle unforce")
            shell("cmd power set-mode ${if (wasSaving) 1 else 0}")
            shell("dumpsys battery reset")
            shell("input keyevent 224")
        }
    }

    /** One uninterrupted run; 1/3/6 hour checkpoints are not separate restarts. */
    @Test fun extendedMixedPlaybackSoak() {
        val args = InstrumentationRegistry.getArguments()
        val seconds = args.getString("cryonExtendedSoakSeconds")?.toIntOrNull() ?: 0
        val foregroundInterval = args.getString("cryonForegroundIntervalSeconds")?.toLongOrNull()?.coerceAtLeast(30) ?: 300L
        org.junit.Assume.assumeTrue("Explicit audit run, 60..43200 seconds", seconds in 60..43200)
        val musicPath = args.getString("cryonMusicFile")
        val music = musicPath?.let { java.io.File(it).inputStream().use { input ->
            val buffer = ByteArray(128_000)
            buffer.copyOf(input.read(buffer).also { check(it > 32_000) { "Missing compressed music fixture" } })
        } }
        org.junit.Assume.assumeTrue("Provide an actual compressed music sample", music != null)
        val output = java.io.File(context.getExternalFilesDir(null), "quality-phase2-memory-$seconds.jsonl")
        check(!output.exists()) { "Preserve the previous audit output before another run: $output" }
        fun goMemory(collect: Boolean): Any = runCatching {
            JSONObject(mobile.Mobile::class.java.getMethod("qualityMemoryStats", Boolean::class.javaPrimitiveType)
                .invoke(null, collect) as String)
        }.getOrElse { JSONObject().put("unavailable", it.javaClass.simpleName) }
        fun sample(stage: String, elapsed: Long, fixture: Fixture) {
            val m = android.os.Debug.MemoryInfo()
            android.os.Debug.getMemoryInfo(m)
            val jvm = Runtime.getRuntime()
            val metrics = JSONObject().put("stage", stage).put("elapsedSeconds", elapsed)
                .put("pssKb", m.totalPss).put("privateDirtyKb", m.totalPrivateDirty)
                .put("javaUsedBytes", jvm.totalMemory() - jvm.freeMemory())
                .put("nativeAllocatedBytes", android.os.Debug.getNativeHeapAllocatedSize())
                .put("summary", JSONObject(m.memoryStats)).put("gc", JSONObject(android.os.Debug.getRuntimeStats()))
                .put("threads", Thread.getAllStackTraces().size).put("processCpuMs", android.os.Process.getElapsedCpuTime())
                .put("go", goMemory(false)).put("historyRequests", fixture.historyRequests.get())
                .put("resolveRequests", fixture.resolveRequests.get()).put("retainedFixtureRequests", fixture.radioInputs.size + fixture.djInputs.size + fixture.djEvents.size)
                .put("queueSize", state().optJSONArray("queue")?.length() ?: 0)
                .put("cacheBytes", context.cacheDir.walkTopDown().filter { it.isFile }.sumOf { it.length() })
                .put("media3CacheBytes", java.io.File(context.cacheDir, "audio-cache").walkTopDown().filter { it.isFile }.sumOf { it.length() })
                .put("goStreamCacheBytes", java.io.File(context.filesDir, "quality-phase2/streams").walkTopDown().filter { it.isFile }.sumOf { it.length() })
                .put("webViewProfileBytes", java.io.File(context.applicationInfo.dataDir, "app_webview").walkTopDown().filter { it.isFile }.sumOf { it.length() })
            output.appendText(metrics.toString() + "\n")
            android.util.Log.i("CryonQualityPhase2", metrics.toString())
        }
        Fixture(5, recordRequests = false, compressedMusic = music).use { fixture ->
            mobile.Mobile.start(java.io.File(context.filesDir, "quality-phase2").absolutePath)
            fixture.cloudEnabled = true
            try {
                val activity = start(fixture, JSONArray().put(fixture.track(0)).put(fixture.track(1)), true) as PlaybackTestActivity
                command(CryonPlaybackService.ACTION_VOLUME) { putExtra(CryonPlaybackService.EXTRA_VOLUME, 0) }
                command(CryonPlaybackService.ACTION_CLOUD_CONNECT) {
                    putExtra(CryonPlaybackService.EXTRA_QUEUE, JSONObject().put("enabled", true).put("baseUrl", fixture.base).put("profileId", "test-profile").toString())
                }
                waitFor { state().optBoolean("playing") }
                instrumentation.uiAutomation.executeShellCommand("input keyevent 223").close()
                val begin = SystemClock.elapsedRealtime()
                var nextSample = 0L
                var nextControl = 60L
                var nextForeground = foregroundInterval
                var previousId = ""
                var transitions = 0
                var lastMovement = begin
                var previousPosition = -1L
                while (true) {
                    val now = SystemClock.elapsedRealtime()
                    val elapsed = (now - begin) / 1000
                    if (elapsed >= seconds) break
                    val observed = state()
                    check(observed.optString("state") != CryonPlaybackService.STATE_ERROR && observed.optBoolean("autoPlay")) { "Unexpected interruption after ${elapsed}s: $observed" }
                    val id = observed.optString("trackId")
                    val position = observed.optLong("positionMs")
                    if (id != previousId || position != previousPosition) lastMovement = now
                    check(now - lastMovement < 30_000) { "No audio progress for 30 seconds: $observed" }
                    if (id != previousId && id.isNotBlank()) transitions++
                    previousId = id; previousPosition = position
                    if (elapsed >= nextSample) {
                        sample("playing", elapsed, fixture)
                        android.util.Log.i("CryonQualityPhase2", "transitions=$transitions elapsed=$elapsed")
                        nextSample += 30
                    }
                    if (elapsed >= nextControl) {
                        command(CryonPlaybackService.ACTION_PAUSE)
                        waitFor { !state().optBoolean("playing") }
                        command(CryonPlaybackService.ACTION_SEEK) { putExtra(CryonPlaybackService.EXTRA_POSITION_MS, 1000L) }
                        command(CryonPlaybackService.ACTION_VOLUME) { putExtra(CryonPlaybackService.EXTRA_VOLUME, if (nextControl % 120 == 0L) 17 else 0) }
                        command(CryonPlaybackService.ACTION_RESUME)
                        waitFor { state().optBoolean("playing") }
                        nextControl += 60
                    }
                    // Outage only the isolated Cloud fixture, never the host network.
                    fixture.cloudOnline = elapsed % 600 !in 300..324
                    if (elapsed >= nextForeground) {
                        instrumentation.uiAutomation.executeShellCommand("input keyevent 224").close()
                        instrumentation.uiAutomation.executeShellCommand("wm dismiss-keyguard").close()
                        instrumentation.runOnMainSync {
                            activity.loadFixture(fixture.base, state().optJSONArray("queue")?.toString() ?: "[]")
                            context.startActivity(Intent(context, PlaybackTestActivity::class.java)
                                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_REORDER_TO_FRONT))
                        }
                        waitFor { CryonPlaybackService.uiForeground }
                        Thread.sleep(1500)
                        check(state().optBoolean("autoPlay")) { "Foreground return stopped playback" }
                        sample("foreground", elapsed, fixture)
                        instrumentation.runOnMainSync { activity.moveTaskToBack(true); activity.releaseWebView() }
                        CryonPlaybackService.uiForeground = false
                        instrumentation.uiAutomation.executeShellCommand("input keyevent 223").close()
                        nextForeground += foregroundInterval
                    }
                    Thread.sleep(500)
                }
                sample("completed", seconds.toLong(), fixture)
                check(transitions >= seconds / 15) { "Too few transitions: $transitions" }
            } finally {
                instrumentation.uiAutomation.executeShellCommand("input keyevent 224").close()
                command(CryonPlaybackService.ACTION_STOP)
                instrumentation.runOnMainSync { context.stopService(Intent(context, CryonPlaybackService::class.java)) }
                mobile.Mobile.stop()
                Thread.sleep(3000)
                sample("released-before-gc", seconds.toLong(), fixture)
                Runtime.getRuntime().gc(); goMemory(true)
                Thread.sleep(5000)
                sample("released-after-gc", seconds.toLong(), fixture)
            }
        }
    }

    private class Fixture(private val durationSeconds: Int = 2, private val recordRequests: Boolean = true, private val compressedMusic: ByteArray? = null) : AutoCloseable {
        private val socket = ServerSocket(0)
        private val executor = Executors.newCachedThreadPool()
        private val instance = java.util.UUID.randomUUID().toString()
        val base = "http://127.0.0.1:${socket.localPort}"
        fun stream(name: String) = "$base/stream/$instance/$name"
        val relatedRequests = AtomicInteger()
        val releaseRequests = AtomicInteger()
        val historyRequests = AtomicInteger()
        val resolveRequests = AtomicInteger()
        val fallbackRequests = AtomicInteger()
        @Volatile var streamOnline = true
        @Volatile var fallbackResolves = false
        val cloudHeartbeats = AtomicInteger()
        @Volatile var cloudEnabled = false
        @Volatile var cloudOnline = true
        @Volatile var cloudOwner = "phone"
        val cloudCommands = java.util.concurrent.ConcurrentLinkedQueue<JSONObject>()
        val cloudAcks = java.util.concurrent.ConcurrentHashMap<String, String>()
        fun cloudCommand(id: String, kind: String, arguments: JSONObject = JSONObject()): JSONObject =
            JSONObject().put("id", id).put("kind", kind).put("arguments", arguments).put("profileId", "test-profile")
                .put("expiresAt", java.text.SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", java.util.Locale.ROOT)
                    .apply { timeZone = java.util.TimeZone.getTimeZone("UTC") }.format(java.util.Date(System.currentTimeMillis() + 60_000)))
        val feedbackScores = java.util.concurrent.CopyOnWriteArrayList<Int>()
        @Volatile var resolveDelayMs = 0L
        @Volatile var relatedDelayMs = 0L
        private val nextTrack = AtomicInteger(2)
        private var shared = JSONObject()
        private val wav = ByteBuffer.allocate(durationSeconds * 16_000 + 44).order(ByteOrder.LITTLE_ENDIAN).apply {
            put("RIFF".toByteArray()); putInt(durationSeconds * 16_000 + 36); put("WAVEfmt ".toByteArray()); putInt(16)
            putShort(1); putShort(1); putInt(8000); putInt(16000); putShort(2); putShort(16)
            put("data".toByteArray()); putInt(durationSeconds * 16_000); repeat(durationSeconds * 8000) { putShort(0) }
        }.array()
        init {
            executor.execute {
                while (!socket.isClosed) {
                    val peer = runCatching { socket.accept() }.getOrNull() ?: break
                    try {
                    executor.execute {
                        runCatching { peer.use {
                            val input = peer.getInputStream().buffered()
                            fun line(): String { val bytes = mutableListOf<Byte>(); while (true) { val b = input.read(); if (b < 0 || b == 10) break; if (b != 13) bytes.add(b.toByte()) }; return bytes.toByteArray().toString(Charsets.UTF_8) }
                            val request = line().split(' ')
                            val headers = mutableMapOf<String, String>()
                            while (true) { val header = line(); if (header.isBlank()) break; headers[header.substringBefore(':').lowercase()] = header.substringAfter(':').trim() }
                            val body = ByteArray(headers["content-length"]?.toIntOrNull() ?: 0)
                            var offset = 0
                            while (offset < body.size) { val n = input.read(body, offset, body.size - offset); if (n < 0) break; offset += n }
                            val json = if (body.isEmpty()) JSONObject() else JSONObject(body.toString(Charsets.UTF_8))
                            val path = request.getOrElse(1) { "" }
                            val response: ByteArray = when {
                                request[0] == "OPTIONS" -> "{}".toByteArray()
                                path == "/api/call" && cloudEnabled -> {
                                    val result = when (json.optString("method")) {
                                        "CloudActiveProfile" -> JSONObject().put("id", "test-profile").put("guest", false)
                                        "CloudConnectHeartbeatForProfile" -> {
                                            if (cloudOnline) cloudHeartbeats.incrementAndGet()
                                            JSONObject().put("deviceId", "phone").put("ownerDeviceId", cloudOwner)
                                        }
                                        "CloudConnectPollForProfile" -> JSONArray().apply { while (true) put(cloudCommands.poll() ?: break) }
                                        "CloudConnectAck" -> {
                                            json.getJSONArray("args").let { cloudAcks[it.getString(0)] = it.getString(1) }
                                            JSONObject()
                                        }
                                        else -> JSONObject()
                                    }
                                    JSONObject().put("ok", cloudOnline).put("result", result).toString().toByteArray()
                                }
                                path == "/v1/library/feedback" -> { feedbackScores.add(json.optInt("score")); "{}".toByteArray() }
                                path == "/v1/library/history" -> { historyRequests.incrementAndGet(); "{}".toByteArray() }
                                path == "/v1/intelligence/feedback" -> { if (recordRequests) djEvents.add(json); "{}".toByteArray() }
                                path == "/v1/intelligence/radio" && intelligenceEnabled -> {
                                    if (recordRequests) djInputs.add(json)
                                    val candidates = JSONArray().apply { repeat(4) {
                                        val track = track(nextTrack.getAndIncrement())
                                        put(JSONObject().put("id", track.getString("id").substringAfter(':')).put("service", "youtube").put("title", track.getString("title")).put("artists", JSONArray().put("Artist")).put("durationMs", 2000)
                                            .put("djSessionId", "test-session").put("djPlanId", "test-plan").put("recommendationReason", "Рекомендовано Cryon AI"))
                                    } }
                                    JSONObject().put("sessionId", "test-session").put("tracks", candidates).toString().toByteArray()
                                }
                                path.startsWith("/stream/") -> compressedMusic ?: wav
                                path == "/v1/playback/resolve" || (path == "/v1/playback/fallback" && fallbackResolves) -> {
                                    resolveRequests.incrementAndGet()
                                    if (path == "/v1/playback/fallback") fallbackRequests.incrementAndGet()
                                    Thread.sleep(resolveDelayMs)
                                    JSONObject().put("track", json.getJSONObject("track")).put("streamUrl", "/stream/" + json.getJSONObject("track").getString("id")).toString().toByteArray()
                                }
                                path == "/v1/recommendations/related" -> {
                                    if (recordRequests) radioInputs.add(json)
                                    relatedRequests.incrementAndGet()
                                    Thread.sleep(relatedDelayMs)
                                    JSONArray().apply { repeat(4) { val track = track(nextTrack.getAndIncrement()); put(JSONObject().put("id", track.getString("id").substringAfter(':')).put("service", "youtube").put("title", track.getString("title")).put("artists", JSONArray().put("Artist")).put("durationMs", 2000)) } }.toString().toByteArray()
                                }
                                path == "/v1/devices/state" -> synchronized(this) {
                                    if (request[0] == "PUT") shared = JSONObject(json.toString()).put("revision", shared.optLong("revision") + 1)
                                    if (request[0] == "POST") { releaseRequests.incrementAndGet(); shared.put("activePlaybackDeviceId", shared.optString("playbackDeviceId")).remove("releaseDeviceId"); shared.put("revision", shared.optLong("revision") + 1) }
                                    shared.toString().toByteArray()
                                }
                                else -> "{}".toByteArray()
                            }
                            peer.getOutputStream().apply {
                                val status = if (path.startsWith("/stream/") && !streamOnline && headers["range"] != "bytes=0-0") "503 Service Unavailable" else "200 OK"
                                write("HTTP/1.1 $status\r\nAccess-Control-Allow-Origin: *\r\nAccess-Control-Allow-Headers: *\r\nAccess-Control-Allow-Methods: *\r\nContent-Length: ${response.size}\r\nContent-Type: ${if (path.startsWith("/stream/")) if (compressedMusic != null) "audio/mpeg" else "audio/wav" else "application/json"}\r\nConnection: close\r\n\r\n".toByteArray())
                                write(response); flush()
                            }
                        } }
                    }
                    } catch (closed: java.util.concurrent.RejectedExecutionException) {
                        peer.close()
                        if (!executor.isShutdown) throw closed
                        break
                    }
                }
            }
        }
        // Every fixture models a separate library. IDs must not collide with
        // the player's recent-radio exclusion list from earlier test cases.
        fun id(index: Int) = "youtube:test-$instance-$index"
        val radioInputs = java.util.concurrent.CopyOnWriteArrayList<JSONObject>()
        @Volatile var intelligenceEnabled = false
        val djInputs = java.util.concurrent.CopyOnWriteArrayList<JSONObject>()
        val djEvents = java.util.concurrent.CopyOnWriteArrayList<JSONObject>()
        fun track(id: Int) = JSONObject().put("id", id(id)).put("source", "youtube").put("title", "Track $id").put("artist", "Artist").put("duration", durationSeconds).put("accent", "violet")
        fun snapshot(queue: JSONArray, index: Int) = JSONObject().put("queue", queue).put("currentIndex", index).put("playbackDeviceId", "phone").put("isPlaying", true).put("progress", 0).put("volume", 50)
        fun remoteChange(queue: JSONArray, index: Int, playing: Boolean) = synchronized(this) {
            shared = snapshot(queue, index).put("deviceId", "desktop").put("revision", shared.optLong("revision") + 1).put("isPlaying", playing)
        }
        fun requestHandoff(queue: JSONArray) = synchronized(this) {
            shared = snapshot(queue, 0).put("deviceId", "desktop").put("revision", shared.optLong("revision") + 1)
                .put("playbackDeviceId", "host").put("activePlaybackDeviceId", "").put("releaseDeviceId", "phone")
        }
        override fun close() { socket.close(); executor.shutdownNow() }
    }
}
