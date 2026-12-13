package ru.cryon.app

import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.util.concurrent.Executors

/** No Cloud secrets in Kotlin: authenticated requests stay in the Go core.
 * Only the existing loopback bridge is reachable, with a fixed command set.
 * Media3 keeps control when WebView timers are suspended. Android may still
 * suspend/kill the process; presence then expires on the server.
 */
internal class CloudConnectController(
    private val snapshot: () -> JSONObject,
    private val execute: (JSONObject, (Boolean) -> Unit) -> Unit,
    private val pause: () -> Unit,
) {
    private val main = Handler(Looper.getMainLooper())
    private val worker = Executors.newSingleThreadExecutor()
    private var config: JSONObject? = null
    private var epoch = 0L
    private var inflight = false
    private var failures = 0
    private var nextAttempt = 0L
    private var owner = false
    private var awaitingOwnerUntil = 0L
    private var closed = false
    private val tick = object : Runnable {
        override fun run() {
            if (closed) return
            // Connect is an optional control channel. Temporary loopback/cloud
            // failures must not pause an already playing Media3 stream. Only an
            // explicit handoff timeout is allowed to stop playback because the
            // target may otherwise start while this device still owns audio.
            if (!CryonPlaybackService.uiForeground && awaitingOwnerUntil > 0 &&
                SystemClock.elapsedRealtime() > awaitingOwnerUntil) {
                pause(); owner = false; awaitingOwnerUntil = 0
            }
            runOnce()
            main.postDelayed(this, 1000)
        }
    }

    fun configure(value: JSONObject) {
        val base = value.optString("baseUrl").trimEnd('/')
        val uri = runCatching { URI(base) }.getOrNull()
        val allowed = uri?.scheme == "http" && uri.host == "127.0.0.1" && uri.port > 0 && uri.rawPath.isNullOrEmpty()
        val next = if (value.optBoolean("enabled") && allowed && value.optString("profileId").isNotBlank()) value else null
        if (next?.optString("profileId") != config?.optString("profileId") || next?.optString("baseUrl") != config?.optString("baseUrl")) {
            epoch++; owner = false; awaitingOwnerUntil = 0; failures = 0; nextAttempt = 0
        }
        config = next
        main.removeCallbacks(tick)
        if (next != null && !closed) main.post(tick)
    }

    private fun rpc(base: String, method: String, args: JSONArray = JSONArray()): Any? {
        val c = URL(base + "/api/call").openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 5000; c.readTimeout = 20000; c.requestMethod = "POST"; c.doOutput = true
            c.setRequestProperty("Content-Type", "application/json")
            c.outputStream.use { it.write(JSONObject().put("method", method).put("args", args).toString().toByteArray(Charsets.UTF_8)) }
            if (c.responseCode !in 200..299) throw java.io.IOException("Connect bridge unavailable")
            val response = JSONObject(c.inputStream.bufferedReader().use { it.readText() })
            if (!response.optBoolean("ok", true)) throw java.io.IOException("Connect operation failed")
            return response.opt("result").takeUnless { it == JSONObject.NULL }
        } finally { c.disconnect() }
    }

    private fun runOnce() {
        val settings = config ?: return
        if (CryonPlaybackService.uiForeground || inflight || SystemClock.elapsedRealtime() < nextAttempt) return
        val token = epoch
        val state = snapshot() // Main-thread snapshot; worker never reads ExoPlayer.
        val base = settings.getString("baseUrl")
        val profile = settings.getString("profileId")
        inflight = true
        worker.execute {
            val result = runCatching {
                val current = rpc(base, "CloudActiveProfile") as JSONObject
                if (current.optBoolean("guest") || current.optString("id") != profile) throw java.io.IOException("Profile changed")
                val presence = rpc(base, "CloudConnectHeartbeatForProfile", JSONArray().put(profile).put(state).put(settings.optBoolean("remoteEnabled", true))) as JSONObject
                val commands = if (settings.optBoolean("remoteEnabled", true)) rpc(base, "CloudConnectPollForProfile", JSONArray().put(profile)) as JSONArray else JSONArray()
                Pair(presence, commands)
            }
            main.post {
                if (closed || token != epoch) { inflight = false; return@post }
                result.onFailure {
                    inflight = false; failures = (failures + 1).coerceAtMost(6)
                    nextAttempt = SystemClock.elapsedRealtime() + (1000L shl failures) + (0..500).random()
                }.onSuccess { (presence, commands) ->
                    failures = 0; nextAttempt = 0
                    val ownerId = presence.optString("ownerDeviceId")
                    val owns = ownerId.isNotBlank() && ownerId == presence.optString("deviceId")
                    if (owner && ownerId.isNotBlank() && !owns && awaitingOwnerUntil == 0L) pause()
                    owner = owns
                    if (owns) awaitingOwnerUntil = 0
                    executeNext(base, profile, token, commands, 0)
                }
            }
        }
    }

    private fun executeNext(base: String, profile: String, token: Long, commands: JSONArray, index: Int) {
        if (closed || token != epoch || index >= commands.length()) { inflight = false; return }
        val command = commands.getJSONObject(index)
        val valid = command.optString("profileId") == profile &&
            runCatching { java.text.SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ssX", java.util.Locale.ROOT).parse(command.getString("expiresAt").replace(Regex("\\.\\d+(?=Z|[+-])"), ""))!!.time > System.currentTimeMillis() }.getOrDefault(false)
        if (!valid) { finish(base, token, command, false) { executeNext(base, profile, token, commands, index + 1) }; return }
        execute(command) { success ->
            if (closed || token != epoch) { inflight = false; return@execute }
            if (success && command.optString("kind") == "handoff") awaitingOwnerUntil = SystemClock.elapsedRealtime() + 20000
            finish(base, token, command, success) { executeNext(base, profile, token, commands, index + 1) }
        }
    }

    private fun finish(base: String, token: Long, command: JSONObject, success: Boolean, next: () -> Unit) {
        worker.execute {
            runCatching { rpc(base, "CloudConnectAck", JSONArray().put(command.getString("id")).put(if (success) "completed" else "failed").put(if (success) "ok" else "execution_failed")) }
            main.post { if (!closed && token == epoch) next() else inflight = false }
        }
    }

    fun close() { closed = true; epoch++; config = null; main.removeCallbacksAndMessages(null); worker.shutdownNow() }
}
