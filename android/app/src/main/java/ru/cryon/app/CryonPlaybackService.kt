package ru.cryon.app

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.os.Bundle
import android.util.Base64
import androidx.core.content.ContextCompat
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.database.StandaloneDatabaseProvider
import androidx.media3.datasource.DefaultHttpDataSource
import androidx.media3.datasource.cache.CacheDataSource
import androidx.media3.datasource.cache.LeastRecentlyUsedCacheEvictor
import androidx.media3.datasource.cache.SimpleCache
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.audio.TeeAudioProcessor
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import androidx.media3.session.CommandButton
import androidx.media3.session.SessionCommand
import androidx.media3.session.SessionResult
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.Executors
import org.json.JSONArray
import org.json.JSONObject

/**
 * Sole owner of Android audio playback. Media3 keeps playing when the WebView
 * renderer or activity is recreated; broadcasts are informational UI updates.
 *
 * The service also keeps the queue moving ON ITS OWN. WebView JavaScript is
 * frozen while the screen is off or the app is backgrounded, so a UI-driven
 * "track ended → play next" step silently stopped playback after one track.
 * The service therefore receives the upcoming track descriptors and resolves
 * the next stream itself over the loopback API, well before the current track
 * ends; the UI only mirrors what the player has already done.
 */
@androidx.annotation.OptIn(markerClass = [androidx.media3.common.util.UnstableApi::class])
class CryonPlaybackService : MediaSessionService() {
    private var mediaSession: MediaSession? = null
    private var player: ExoPlayer? = null
    private var cache: SimpleCache? = null
    private var currentTrackId = ""
    private val queue = mutableListOf<JSONObject>()
    private var queueIndex = 0
    private var generation = 0L
    // Queue edits cancel prefetches, but only a new transport intent cancels an
    // in-flight recovery/track load. Radio may append while either is pending.
    private var transportGeneration = 0L
    private var pendingTrackId = ""
    private var repeat = "off"
    private var shuffle = false
    private var radioEpoch = 0L
    private var radioLoading = false
    private var retryRadioAt = 0L
    private var radioAnchorOffset = 0
    private val recentIds = LinkedHashSet<String>()
    private var radioEnabled = false
    private var radioSeed: JSONObject? = null
    private var flowSessionId = ""
    private var sessionSavedAt = 0L
    private var sessionSignature = ""
    private var serverBaseUrl = ""
    private var keepPlaying = false
    private var preloadingNext = false
    private val worker = Executors.newSingleThreadExecutor()
    private val radioWorker = Executors.newSingleThreadExecutor()
    private val syncWorker = Executors.newSingleThreadExecutor()
    private val cloudConnect by lazy { CloudConnectController(::cloudSnapshot, ::executeCloudCommand) { keepPlaying = false; player?.pause() } }
    private var syncConfig: JSONObject? = null
    private var syncRevision = 0L
    private var syncInflight = false
    private var syncEpoch = 0L
    private var syncingLocally = false
    private var syncSeekNonce = 0L
    private var recovering = false
    private var recoveryTrackId = ""
    private var recoveryAttempts = 0
    private var recoveryPlayedMs = 0L
    private var historyRecordedId = ""
    private var listeningEvent: JSONObject? = null
    private var listeningEventTrackId = ""
    private var selectionOrigin = "unknown"
    private var previousEndReason = "track_change"
    private var listeningPushAt = 0L
    private var listeningCheckpointAt = 0L
    private val listeningTransportSession = java.util.UUID.randomUUID().toString()
    private val journalWorker = Executors.newSingleThreadExecutor()
    private val listeningNetwork = Executors.newSingleThreadExecutor()
    private val listeningSending = java.util.concurrent.atomic.AtomicBoolean(false)
    @Volatile private var listeningProfile = ""
    private var listeningJournal: ListeningJournal? = null
    private var listeningFailures = 0
    @Volatile private var listeningRetryAt = 0L
    private fun checkpointListening() {
        val event = listeningEvent ?: return
        event.put("sequence", event.optLong("sequence") + 1)
        val snapshot = JSONObject(event.toString())
        journalWorker.execute { listeningJournal?.checkpoint(snapshot) }
    }
    private fun flushListening() {
        if (android.os.SystemClock.elapsedRealtime() < listeningRetryAt) return
        journalWorker.execute {
          val journal = listeningJournal
          if (journal != null && listeningSending.compareAndSet(false, true)) listeningNetwork.execute {
            try {
            if (journal.flush { request("/v1/listening/events", it) } == false) {
                listeningFailures++
                listeningRetryAt = android.os.SystemClock.elapsedRealtime() + (minOf(30000L, 500L shl minOf(listeningFailures, 6)) * (0.75 + Math.random() * 0.5)).toLong()
            } else { listeningFailures = 0; listeningRetryAt = 0 }
            } finally { listeningSending.set(false) }
          }
        }
    }
    private fun publishListening(state: String) {
        val event = listeningEvent ?: return
        event.put("state", state)
        checkpointListening()
        flushListening()
        listeningPushAt = android.os.SystemClock.elapsedRealtime()
    }
    private fun finishListening(state: String, reason: String = when (state) { "completed" -> "completed"; "interrupted" -> "interrupted"; else -> previousEndReason }) {
        listeningEvent?.put("endReason", reason)
        publishListening(state)
        listeningEvent = null
        listeningEventTrackId = ""
    }
    private var waitingAfterError = false
    private var commandId = 0L
    // Every state publication gets a local monotonic revision. The WebView can
    // receive a delayed broadcast after focus/visibility restoration; the
    // revision lets it ignore that stale snapshot without guessing from the
    // track position.
    private var tickerScheduled = false
    private val listening = mutableMapOf<String, LongArray>()
    private fun observeListening(p: Player) {
        val id = p.currentMediaItem?.mediaId ?: return
        val now = android.os.SystemClock.elapsedRealtime()
        val position = p.currentPosition.coerceAtLeast(0)
        val previous = listening[id]
        var heard = previous?.get(2) ?: 0L
        if (previous != null && p.isPlaying && previous.getOrElse(3) { 0L } == 1L) {
            val elapsed = now - previous[1]
            val delta = position - previous[0]
            if (elapsed in 0..5000 && delta > 0 && delta <= minOf(5000L, elapsed * 3 / 2 + 200)) {
                heard += delta
                if (listeningEventTrackId == id) listeningEvent?.let { it.put("heardMs", it.optLong("heardMs") + minOf(delta, elapsed)) }
                if (recoveryTrackId == id) {
                    recoveryPlayedMs += delta
                    if (recoveryPlayedMs >= 5000) recoveryAttempts = 0
                }
            }
        }
        listening[id] = longArrayOf(position, now, heard, if (p.isPlaying) 1L else 0L)
        if (now - listeningCheckpointAt >= 1000) { listeningCheckpointAt = now; checkpointListening() }
        if (listeningEvent != null) {
            if (p.duration > 0) listeningEvent?.put("durationMs", p.duration)
            if (now - listeningPushAt >= 5000) publishListening(if (p.isPlaying) "playing" else "paused")
        }
        if (listening.size > 100) listening.remove(listening.keys.first())
    }
    private val progressHandler = Handler(Looper.getMainLooper())
    private val progressTicker = object : Runnable {
        override fun run() {
            tickerScheduled = false
            val playbackPlayer = player ?: return
            observeListening(playbackPlayer)
            publishState(stateFor(playbackPlayer))
            maybePreloadNext(playbackPlayer)
            maybeRefillRadio()
            syncDeviceState()
            scheduleTicker()
        }
    }
    private fun scheduleTicker() {
        if (!tickerScheduled && (keepPlaying || syncConfig != null)) {
            tickerScheduled = true
            progressHandler.postDelayed(progressTicker, PROGRESS_INTERVAL_MS)
        }
    }
    private val previousCommand = SessionCommand(ACTION_PREVIOUS, Bundle.EMPTY)
    private val nextCommand = SessionCommand(ACTION_NEXT, Bundle.EMPTY)
    private val likeCommand = SessionCommand(ACTION_LIKE, Bundle.EMPTY)
    private val dislikeCommand = SessionCommand(ACTION_DISLIKE, Bundle.EMPTY)
    private val rejectedTracks = mutableSetOf<String>()
    private val feedbackWorker = Executors.newSingleThreadExecutor()
    private val analysisWorker = Executors.newSingleThreadExecutor()
    private val localAudioAnalyzer = LocalAudioAnalyzer(::submitLocalAudioAnalysis)

    private var notificationLiked = false
    private fun notificationButtons(liked: Boolean): List<CommandButton> = listOf(
        CommandButton.Builder(CommandButton.ICON_PREVIOUS)
            .setSessionCommand(previousCommand)
            .setDisplayName("Предыдущий")
            .setSlots(CommandButton.SLOT_BACK)
            .build(),
        CommandButton.Builder(CommandButton.ICON_NEXT)
            .setSessionCommand(nextCommand)
            .setDisplayName("Следующий")
            .setSlots(CommandButton.SLOT_FORWARD)
            .build(),
        CommandButton.Builder(if (liked) CommandButton.ICON_HEART_FILLED else CommandButton.ICON_HEART_UNFILLED)
            .setSessionCommand(likeCommand).setDisplayName("Добавить в библиотеку")
            .setSlots(CommandButton.SLOT_BACK_SECONDARY, CommandButton.SLOT_OVERFLOW).build(),
        CommandButton.Builder(CommandButton.ICON_THUMB_DOWN_UNFILLED)
            .setSessionCommand(dislikeCommand).setDisplayName("Не рекомендовать и пропустить")
            .setSlots(CommandButton.SLOT_FORWARD_SECONDARY, CommandButton.SLOT_OVERFLOW).build(),
    )

    override fun onCreate() {
        super.onCreate()
        cache = SimpleCache(
            File(cacheDir, "audio-cache"),
            LeastRecentlyUsedCacheEvictor(CACHE_SIZE_BYTES),
            StandaloneDatabaseProvider(this),
        )
        val dataSourceFactory = CacheDataSource.Factory()
            .setCache(requireNotNull(cache))
            // The local server downloads and verifies the complete remote file
            // before responding. Media3's default read timeout is too short for
            // that first request, especially over a VPN.
            .setUpstreamDataSourceFactory(DefaultHttpDataSource.Factory().setReadTimeoutMs(120_000))
            .setFlags(CacheDataSource.FLAG_IGNORE_CACHE_ON_ERROR)
        val teeAudioProcessor = TeeAudioProcessor(localAudioAnalyzer)
        player = ExoPlayer.Builder(this)
            .setRenderersFactory(CryonRenderersFactory(this, teeAudioProcessor))
            .setMediaSourceFactory(DefaultMediaSourceFactory(dataSourceFactory))
            .setWakeMode(C.WAKE_MODE_NETWORK)
            .setAudioAttributes(androidx.media3.common.AudioAttributes.DEFAULT, true)
            .setHandleAudioBecomingNoisy(true)
            .build()
            .also { playbackPlayer ->
                playbackPlayer.repeatMode = Player.REPEAT_MODE_OFF
                playbackPlayer.addListener(object : Player.Listener {
                    override fun onPlaybackStateChanged(playbackState: Int) {
                        if (playbackState == Player.STATE_ENDED && !radioEnabled && repeat == "off" && queueIndex >= queue.lastIndex) keepPlaying = false
                        publishState(
                            when (playbackState) {
                                Player.STATE_BUFFERING -> STATE_BUFFERING
                                Player.STATE_READY -> STATE_READY
                                Player.STATE_ENDED -> STATE_ENDED
                                else -> STATE_IDLE
                            },
                        )
                        if (playbackState == Player.STATE_ENDED) {
                            finishListening("completed")
                            val ended=queue.getOrNull(queueIndex)
                            reportDJ("completed", ended, ((ended?.optDouble("duration", 0.0) ?: 0.0)*1000).toLong())
                            resumeAfterLatePreload()
                        }
                    }

                    // Media3 advanced to the item the service queued itself. The UI
                    // mirrors this transition instead of driving it.
                    override fun onMediaItemTransition(mediaItem: MediaItem?, reason: Int) {
                        if (reason == Player.MEDIA_ITEM_TRANSITION_REASON_AUTO || reason == Player.MEDIA_ITEM_TRANSITION_REASON_REPEAT) finishListening("completed")
                        if (reason == Player.MEDIA_ITEM_TRANSITION_REASON_AUTO || reason == Player.MEDIA_ITEM_TRANSITION_REASON_REPEAT) selectionOrigin = if (radioEnabled) "radio" else "autoplay"
                        if (reason == Player.MEDIA_ITEM_TRANSITION_REASON_REPEAT) reportDJ("replay")
                        if (reason == Player.MEDIA_ITEM_TRANSITION_REASON_AUTO) {
                            val previous = queue.getOrNull(queueIndex)
                            reportDJ("completed", previous, ((previous?.optDouble("duration", 0.0) ?: 0.0) * 1000).toLong())
                        }
                        waitingAfterError = false
                        mediaItem?.mediaId?.takeIf { it.isNotEmpty() }?.let { trackId ->
                            val completingSelection = trackId == pendingTrackId
                            if (completingSelection) pendingTrackId = ""
                            if (trackId != currentTrackId && !completingSelection && pendingTrackId.isBlank()) {
                                transportGeneration++; recovering = false
                            }
                            currentTrackId = trackId
                            queue.indexOfFirst { it.optString("id") == trackId }.takeIf { it >= 0 }?.let { queueIndex = it }
                            recentIds.add(trackId)
                            while (recentIds.size > 500) recentIds.remove(recentIds.first())
                        }
                        // Keep the timeline short while retaining queue history.
                        if (playbackPlayer.currentMediaItemIndex > 0) playbackPlayer.removeMediaItems(0, playbackPlayer.currentMediaItemIndex)
                        publishState(stateFor(playbackPlayer))
                        if (playbackPlayer.isPlaying) recordCurrentHistory()
                        maybePreloadNext(playbackPlayer)
                        maybeRefillRadio()
                    }

                    override fun onIsPlayingChanged(isPlaying: Boolean) {
                        if (isPlaying) recordCurrentHistory()
                        observeListening(playbackPlayer)
                        if (!isPlaying && listeningEvent != null) publishListening("paused")
                        publishState(stateFor(playbackPlayer))
                        scheduleTicker()
                    }

                    override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
                        // An error/reprepare can clear playWhenReady internally.
                        // Preserve the user's intent until recovery finishes.
                        if (!recovering && playbackPlayer.playerError == null) keepPlaying = playWhenReady
                        publishState(stateFor(playbackPlayer))
                    }

                    override fun onPlayerError(error: PlaybackException) {
                        reportDJ("playback_error")
                        recoverCurrent(error)
                    }
                })
            }
        val sessionActivity = PendingIntent.getActivity(
            this,
            7100,
            Intent(this, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            },
            PendingIntent.FLAG_UPDATE_CURRENT or if (android.os.Build.VERSION.SDK_INT >= 23) PendingIntent.FLAG_IMMUTABLE else 0,
        )
        mediaSession = MediaSession.Builder(this, requireNotNull(player))
            .setSessionActivity(sessionActivity)
            .setMediaButtonPreferences(notificationButtons(false))
            .setCallback(object : MediaSession.Callback {
                override fun onConnect(session: MediaSession, controllerInfo: MediaSession.ControllerInfo): MediaSession.ConnectionResult {
                    val commands = MediaSession.ConnectionResult.DEFAULT_SESSION_AND_LIBRARY_COMMANDS
                        .buildUpon()
                        .add(previousCommand)
                        .add(nextCommand)
                        .add(likeCommand)
                        .add(dislikeCommand)
                        .build()
                    return MediaSession.ConnectionResult.accept(commands, MediaSession.ConnectionResult.DEFAULT_PLAYER_COMMANDS)
                }

                override fun onCustomCommand(
                    session: MediaSession,
                    controllerInfo: MediaSession.ControllerInfo,
                    customCommand: SessionCommand,
                    args: Bundle,
                ): ListenableFuture<SessionResult> {
                    if (customCommand.customAction == ACTION_LIKE) rateCurrent(1)
                    if (customCommand.customAction == ACTION_DISLIKE) rateCurrent(-1)
                    if (customCommand.customAction == ACTION_PREVIOUS || customCommand.customAction == ACTION_NEXT) {
                        if (customCommand.customAction == ACTION_NEXT) skipNext()
                        else if (session.player.currentPosition > 3000) session.player.seekTo(0)
                        else playQueueIndex((queueIndex - 1).coerceAtLeast(0))
                    }
                    return Futures.immediateFuture(SessionResult(SessionResult.RESULT_SUCCESS))
                }
            })
            .build()
        addSession(requireNotNull(mediaSession))
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        super.onStartCommand(intent, flags, startId)
        val playbackPlayer = player ?: return START_NOT_STICKY
        val incomingCommandId = intent?.getLongExtra(EXTRA_COMMAND_ID, 0L) ?: 0L
        // startService calls can be queued from the WebView and a media
        // notification at the same time. A late transport command must never
        // undo a newer user action. Queue/configuration messages use id=0 and
        // intentionally remain unordered.
        if (incomingCommandId > 0L && incomingCommandId < commandId) return START_NOT_STICKY
        commandId = maxOf(commandId, incomingCommandId)
        when (intent?.action) {
            ACTION_PLAY -> {
                generation++
                transportGeneration++
                pendingTrackId = ""
                preloadingNext = false
                recovering = false
                recoveryAttempts = 0
                historyRecordedId = ""
                waitingAfterError = false
                keepPlaying = intent.getBooleanExtra(EXTRA_AUTO_PLAY, false)
                currentTrackId = intent.getStringExtra(EXTRA_TRACK_ID).orEmpty()
                val item = MediaItem.Builder()
                    .setUri(intent.getStringExtra(EXTRA_STREAM_URL).orEmpty())
                    .setMimeType(intent.getStringExtra(EXTRA_MIME_TYPE)?.takeIf { it.isNotBlank() })
                    .setMediaId(currentTrackId)
                    .setMediaMetadata(
                        MediaMetadata.Builder()
                            .setTitle(intent.getStringExtra(EXTRA_TITLE))
                            .setArtist(intent.getStringExtra(EXTRA_ARTIST))
                            .setDurationMs(intent.getLongExtra(EXTRA_DURATION_MS, 0).takeIf { it > 0 })
                            .setArtworkUri(intent.getStringExtra(EXTRA_ARTWORK_URL)?.takeIf { it.isNotBlank() }?.let(android.net.Uri::parse))
                            .build(),
                    )
                    .build()
                playbackPlayer.setMediaItem(
                    item,
                    intent.getLongExtra(EXTRA_POSITION_MS, 0L).coerceAtLeast(0L),
                )
                playbackPlayer.prepare()
                if (intent.getBooleanExtra(EXTRA_AUTO_PLAY, false)) playbackPlayer.play()
                else playbackPlayer.pause()
            }
            ACTION_QUEUE -> updateQueue(JSONObject(intent.getStringExtra(EXTRA_QUEUE).orEmpty()))
            ACTION_CLOUD_CONNECT -> cloudConnect.configure(JSONObject(intent.getStringExtra(EXTRA_QUEUE).orEmpty()))
            ACTION_SYNC -> {
                val config = JSONObject(intent.getStringExtra(EXTRA_QUEUE).orEmpty())
                if (!config.optBoolean("enabled", true)) {
                    syncEpoch++
                    syncConfig = null
                    syncingLocally = false
                    return START_NOT_STICKY
                }
                if (syncConfig?.optString("baseUrl") != config.optString("baseUrl")) { syncEpoch++; syncRevision = 0 }
                syncRevision = maxOf(syncRevision, config.optLong("revision"))
                syncConfig = config
                syncingLocally = config.optBoolean("playbackOnThisDevice")
                syncSeekNonce = config.optLong("seekNonce")
            }
            ACTION_PAUSE -> { keepPlaying = false; playbackPlayer.pause(); publishState(stateFor(playbackPlayer)) }
            ACTION_RESUME -> {
                keepPlaying = true
                val error = playbackPlayer.playerError
                if (error != null) { recoveryAttempts = 0; recoverCurrent(error) }
                else { playbackPlayer.play(); resumeAfterLatePreload() }
            }
            ACTION_LIKE -> rateCurrent(1)
            ACTION_DISLIKE -> rateCurrent(-1)
            ACTION_NEXT -> skipNext()
            ACTION_PREVIOUS -> { if (playbackPlayer.currentPosition > 3000) playbackPlayer.seekTo(0) else playQueueIndex((queueIndex - 1).coerceAtLeast(0)) }
            ACTION_STOP -> {
                observeListening(playbackPlayer)
                finishListening("interrupted")
                cloudConnect.configure(JSONObject().put("enabled", false))
                val endedSession = djSessionId
                djSessionId = ""
                if (endedSession.isNotBlank()) feedbackWorker.execute { runCatching { request("/v1/intelligence/end", JSONObject().put("sessionId", endedSession)) } }
                syncEpoch++
                radioEpoch++
                generation++
                transportGeneration++
                pendingTrackId = ""
                preloadingNext = false
                radioLoading = false
                recovering = false
                keepPlaying = false
                syncConfig = null
                syncingLocally = false
                syncRevision = 0
                waitingAfterError = false
                queue.clear()
                playbackPlayer.stop()
                playbackPlayer.clearMediaItems()
                currentTrackId = ""
                publishState(STATE_IDLE)
            }
            ACTION_SEEK -> playbackPlayer.seekTo(intent.getLongExtra(EXTRA_POSITION_MS, 0L).coerceAtLeast(0L))
            ACTION_VOLUME -> playbackPlayer.volume = intent.getIntExtra(EXTRA_VOLUME, 100).coerceIn(0, 100) / 100f
        }
        scheduleTicker()
        return START_NOT_STICKY
    }

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaSession? = mediaSession

    override fun onTaskRemoved(rootIntent: Intent?) {
        onStartCommand(Intent(this, CryonPlaybackService::class.java).setAction(ACTION_STOP), 0, 0)
        progressHandler.removeCallbacks(progressTicker)
        tickerScheduled = false
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onDestroy() {
        player?.let { observeListening(it) }
        finishListening("interrupted")
        localAudioAnalyzer.stop()
        cloudConnect.close()
        mediaSession?.let { removeSession(it) }
        mediaSession?.release()
        mediaSession = null
        player?.release()
        player = null
        cache?.release()
        cache = null
        progressHandler.removeCallbacksAndMessages(null)
        generation++
        transportGeneration++
        pendingTrackId = ""
        journalWorker.execute { listeningNetwork.shutdown() }
        journalWorker.shutdown()
        worker.shutdown()
        radioWorker.shutdownNow()
        syncWorker.shutdownNow()
        feedbackWorker.shutdownNow()
        analysisWorker.shutdownNow()
        latestState = ""
        super.onDestroy()
    }

    private fun stateFor(playbackPlayer: Player): String = when (playbackPlayer.playbackState) {
        Player.STATE_BUFFERING -> STATE_BUFFERING
        Player.STATE_READY -> STATE_READY
        Player.STATE_ENDED -> STATE_ENDED
        else -> STATE_IDLE
    }

    private fun publishState(state: String, error: String? = null) {
        val playbackPlayer = player ?: return
        // Media3 can publish IDLE/isPlaying=false after onPlayerError. Keep a
        // terminal error visible until an explicit retry or replacement.
        val terminalError = playbackPlayer.playerError?.takeIf { !recovering && !keepPlaying && currentTrackId.isNotBlank() }
        val durationMs = playbackPlayer.duration.takeIf { it != C.TIME_UNSET }?.coerceAtLeast(0L) ?: 0L
        val payload = JSONObject().put("trackId", currentTrackId).put("state", if (terminalError != null) STATE_ERROR else state)
            .put("revision", ++stateRevision)
            .put("playing", playbackPlayer.isPlaying).put("autoPlay", keepPlaying).put("commandId", commandId)
            .put("positionMs", playbackPlayer.currentPosition.coerceAtLeast(0L))
            .put("durationMs", durationMs).put("error", error ?: terminalError?.message.orEmpty())
            .put("flowSessionId", flowSessionId).put("radioSeed", radioSeed ?: JSONObject.NULL).put("radio", radioEnabled).put("playbackOnThisDevice", syncConfig == null || syncingLocally)
        if (queue.getOrNull(queueIndex)?.optString("id") == currentTrackId) {
            payload.put("queue", JSONArray(queue)).put("currentIndex", queueIndex)
        }
        latestState = payload.toString()
        checkpointPlayerSession(playbackPlayer)
        val liked = queue.getOrNull(queueIndex)?.optBoolean("liked") == true
        if (liked != notificationLiked) {
            notificationLiked = liked
            mediaSession?.setMediaButtonPreferences(notificationButtons(liked))
        }
        sendBroadcast(
            Intent(ACTION_STATE)
                .setPackage(packageName)
                .putExtra(EXTRA_PAYLOAD, latestState)
                .putExtra(EXTRA_TRACK_ID, currentTrackId)
                .putExtra(EXTRA_STATE, state)
                .putExtra(EXTRA_PLAYING, playbackPlayer.isPlaying)
                .putExtra(EXTRA_POSITION_MS, playbackPlayer.currentPosition.coerceAtLeast(0L))
                .putExtra(EXTRA_DURATION_MS, durationMs)
                .putExtra(EXTRA_ERROR, error.orEmpty()),
        )
    }

    private fun checkpointPlayerSession(p: Player) {
        if (queue.isEmpty() || queue.getOrNull(queueIndex)?.optString("id") != currentTrackId || listeningProfile.isBlank()) return
        val now = System.currentTimeMillis()
        val signature = "$currentTrackId:${p.isPlaying}:${queue.size}:$queueIndex:$radioEnabled:$flowSessionId:$repeat:$shuffle"
        if (signature == sessionSignature && now - sessionSavedAt < 1000) return
        sessionSignature = signature
        val push = now - sessionSavedAt >= 5000
        if (push) sessionSavedAt = now
        val first = maxOf(0, queueIndex - 50)
        val snapshot = JSONObject().put("version", 2).put("queue", JSONArray(queue.drop(first).take(200)))
            .put("currentIndex", queueIndex - first).put("position", p.currentPosition.coerceAtLeast(0) / 1000.0)
            .put("isPlaying", p.isPlaying).put("radio", radioEnabled).put("radioSeed", radioSeed ?: JSONObject.NULL)
            .put("repeat", repeat).put("shuffle", shuffle).put("flowSessionId", flowSessionId).put("savedAt", now)
        val profile = listeningProfile
        journalWorker.execute {
            getSharedPreferences("player-session-$profile", Context.MODE_PRIVATE).edit().putString("snapshot", snapshot.toString()).commit()
            if (push) listeningNetwork.execute { runCatching { request("/v1/playback/session", JSONObject().put("profileId", profile).put("session", snapshot)) } }
        }
    }

    private fun updateQueue(snapshot: JSONObject) {
        selectionOrigin = snapshot.optString("selectionOrigin", "unknown").takeIf { it in setOf("manual", "playlist", "queue", "shuffle", "radio", "dj", "autoplay", "unknown") } ?: "unknown"
        previousEndReason = snapshot.optString("previousEndReason", "track_change").takeIf { it in setOf("user_skip", "track_change", "completed", "playback_error", "interrupted", "recovered") } ?: "track_change"
        val incoming = snapshot.optJSONArray("queue") ?: return
        val nextQueue = (0 until incoming.length()).map { incoming.getJSONObject(it) }
        if (nextQueue.map { it.optString("id") } != queue.map { it.optString("id") }) {
            radioEpoch++
            generation++
            preloadingNext = false
            val transportTrack = pendingTrackId.ifBlank { currentTrackId }
            if (transportTrack.isNotBlank() && nextQueue.none { it.optString("id") == transportTrack }) {
                transportGeneration++
                pendingTrackId = ""
                recovering = false
            }
            radioLoading = false
            queue.clear()
            queue.addAll(nextQueue)
        }
        queueIndex = snapshot.optInt("currentIndex").coerceIn(0, (queue.size - 1).coerceAtLeast(0))
        val incomingSeed = snapshot.optJSONObject("radioSeed")
        if (incomingSeed?.optString("id") != radioSeed?.optString("id") || radioEnabled != snapshot.optBoolean("radio")) {
            val endedSession = djSessionId
            if (endedSession.isNotBlank()) feedbackWorker.execute { runCatching { request("/v1/intelligence/end", JSONObject().put("sessionId", endedSession)) } }
            radioEpoch++; djSessionId = ""; radioLoading = false; retryRadioAt = 0L; radioAnchorOffset = 0
        }
        val incomingFlow = snapshot.optString("flowSessionId")
        if (incomingFlow != flowSessionId) { radioEpoch++; radioLoading = false; retryRadioAt = 0 }
        flowSessionId = incomingFlow
        radioSeed = incomingSeed
        radioEnabled = snapshot.optBoolean("radio")
        repeat = snapshot.optString("repeat", "off")
        shuffle = snapshot.optBoolean("shuffle")
        serverBaseUrl = snapshot.optString("serverBaseUrl", serverBaseUrl).trimEnd('/')
        val profile = snapshot.optString("profileId", "guest")
        if (profile != listeningProfile) {
            listeningProfile = profile
            journalWorker.execute { listeningJournal = ListeningJournal(this, profile) }
        }
        flushListening()
        val p = player ?: return
        p.repeatMode = if (repeat == "one") Player.REPEAT_MODE_ONE else Player.REPEAT_MODE_OFF
        // Changes to the tail must not restart the current media item.
        val expected = queue.getOrNull(queueIndex + 1)?.optString("id")
        if (!shuffle && p.mediaItemCount > p.currentMediaItemIndex + 1 && p.getMediaItemAt(p.currentMediaItemIndex + 1).mediaId != expected) {
            p.removeMediaItems(p.currentMediaItemIndex + 1, p.mediaItemCount)
        }
        maybePreloadNext(p)
        maybeRefillRadio()
    }

    private fun cloudCover(value: String): String {
        val u = android.net.Uri.parse(value)
        val h = u.host?.lowercase() ?: return ""
        if (u.scheme != "https" || u.userInfo != null || u.port != -1 || !listOf("ytimg.com","youtube.com","yandex.net","scdn.co","sndcdn.com","userapi.com","vkuserphoto.ru","mzstatic.com").any { h == it || h.endsWith(".$it") }) return ""
        return u.buildUpon().clearQuery().fragment(null).build().toString().takeIf { it.length <= 2048 } ?: ""
    }
    private fun cloudSnapshot(): JSONObject {
        val p = player
        val current = queue.getOrNull(queueIndex)
        val tracks = if (current?.optString("source") == "local") emptyList() else queue.filter { it.optString("source") != "local" }.take(200)
        val index = tracks.indexOfFirst { it.optString("id") == current?.optString("id") }
        val output = JSONArray()
        if (index >= 0) tracks.forEach { t -> output.put(JSONObject().put("service", t.optString("source")).put("trackId", t.optString("id").substringAfter(':')).put("title", t.optString("title")).put("artists", t.optJSONArray("artists") ?: JSONArray().put(t.optString("artist"))).put("duration", t.optDouble("duration", 0.0)).put("coverUrl", cloudCover(t.optString("coverUrl")))) }
        return JSONObject().put("queue", output).put("index", index.coerceAtLeast(0)).put("position", ((p?.currentPosition ?: 0L).coerceAtLeast(0) / 1000.0).coerceAtMost(86400.0)).put("playing", p?.isPlaying == true && output.length() > 0).put("volume", ((p?.volume ?: 1f) * 100).toInt()).put("shuffle", shuffle).put("repeat", repeat)
    }

    private fun executeCloudCommand(command: JSONObject, done: (Boolean) -> Unit) {
        val p = player ?: run { done(false); return }
        val kind = command.optString("kind")
        val arguments = command.optJSONObject("arguments") ?: JSONObject()
        val previous = currentTrackId
        var expected = currentTrackId
        var shouldPlay = p.isPlaying
        val oldTransportGeneration = transportGeneration
        when (kind) {
            "pause" -> { keepPlaying = false; p.pause(); done(!p.isPlaying); return }
            "state" -> { done(true); return }
            "shuffle" -> { shuffle = arguments.optInt("value") == 1; publishState(stateFor(p)); done(true); return }
            "repeat" -> { repeat = listOf("off","all","one")[arguments.optInt("value").coerceIn(0,2)]; p.repeatMode = if (repeat == "one") Player.REPEAT_MODE_ONE else Player.REPEAT_MODE_OFF; publishState(stateFor(p)); done(true); return }
            "volume" -> { p.volume = arguments.optDouble("value").toFloat().coerceIn(0f, 100f) / 100f; done(true); return }
            "seek" -> { p.seekTo((arguments.optDouble("value").coerceIn(0.0, 86400.0) * 1000).toLong()); done(true); return }
            "play" -> { keepPlaying = true; shouldPlay = true; p.play() }
            "toggle" -> { keepPlaying = !p.isPlaying; shouldPlay = keepPlaying; if (keepPlaying) p.play() else p.pause() }
            "next" -> { shouldPlay = true; skipNext() }
            "previous" -> {
                if (p.currentPosition > 3000) p.seekTo(0)
                else {
                    shouldPlay = true
                    val index = (queueIndex - 1).coerceAtLeast(0)
                    expected = queue.getOrNull(index)?.optString("id") ?: currentTrackId
                    playQueueIndex(index)
                }
            }
            "handoff" -> {
                val state = arguments.optJSONObject("snapshot") ?: run { done(false); return }
                val input = state.optJSONArray("queue") ?: run { done(false); return }
                val index = state.optInt("index")
                val converted = JSONArray()
                for (i in 0 until input.length()) {
                    val t = input.getJSONObject(i)
                    if (t.optString("service") == "local") { done(false); return }
                    val artists = t.optJSONArray("artists") ?: JSONArray()
                    converted.put(JSONObject().put("id", t.optString("service") + ":" + t.optString("trackId")).put("source", t.optString("service")).put("title", t.optString("title")).put("artists", artists).put("artist", (0 until artists.length()).joinToString(", ") { artists.optString(it) }).put("duration", t.optDouble("duration")).put("coverUrl", cloudCover(t.optString("coverUrl"))).put("playableKind", "stream"))
                }
                expected = converted.optJSONObject(index)?.optString("id") ?: run { done(false); return }
                shouldPlay = state.optBoolean("playing")
                updateQueue(JSONObject().put("queue", converted).put("currentIndex", index).put("repeat", state.optString("repeat", "off")).put("shuffle", state.optBoolean("shuffle")).put("radio", false))
                p.volume = state.optDouble("volume", 68.0).toFloat().coerceIn(0f, 100f) / 100f
                playQueueIndex(index, shouldPlay, (state.optDouble("position").coerceAtLeast(0.0) * 1000).toLong())
            }
            else -> { done(false); return }
        }
        val acceptedGeneration = transportGeneration
        val deadline = android.os.SystemClock.elapsedRealtime() + 12000
        fun observe() {
            val currentPlayer = player
            // A newer selection owns the player now. A cancelled handoff must
            // not pause that newer selection while reporting its own failure.
            if (currentPlayer == null || transportGeneration != acceptedGeneration) { done(false); return }
            if (android.os.SystemClock.elapsedRealtime() > deadline) { if (kind == "handoff") { keepPlaying = false; currentPlayer.pause() }; done(false); return }
            val identityMatches = pendingTrackId.isBlank() && if (kind == "next")
                currentTrackId != previous || transportGeneration > oldTransportGeneration else currentTrackId == expected
            if (identityMatches && currentPlayer.playbackState == Player.STATE_READY && currentPlayer.isPlaying == shouldPlay) { publishState(stateFor(currentPlayer)); done(true); return }
            progressHandler.postDelayed({ observe() }, 100)
        }
        observe()
    }

    /** The service continues receiving LAN commands when WebView is suspended. */
    private fun syncDeviceState() {
        val config = syncConfig ?: return
        if (uiForeground || syncInflight) return
        val epoch = syncEpoch
        val p = player ?: return
        val revision = syncRevision
        val localSnapshot = JSONObject(config.toString()).put("queue", JSONArray(queue)).put("currentIndex", queueIndex)
            .put("isPlaying", keepPlaying).put("progress", p.currentPosition / 1000.0)
            .put("radioSeed", radioSeed ?: JSONObject.NULL).put("radio", radioEnabled).put("repeat", repeat).put("shuffle", shuffle).put("seekNonce", syncSeekNonce)
        syncInflight = true
        syncWorker.execute {
            val result = runCatching {
                val base = config.getString("baseUrl")
                val remote = syncRequest(base, "GET", null)
                if (remote.optLong("revision") > revision) remote
                else if (syncingLocally && localSnapshot.optJSONArray("queue")?.length() != 0) {
                    localSnapshot.put("baseRevision", revision)
                    val ack = syncRequest(base, "PUT", localSnapshot)
                    localSnapshot.put("revision", ack.optLong("revision"))
                } else remote
            }
            progressHandler.post {
                syncInflight = false
                if (uiForeground || epoch != syncEpoch || syncConfig?.optString("baseUrl") != config.optString("baseUrl")) return@post
                val incoming = result.getOrNull() ?: return@post
                if (incoming.optLong("revision") <= syncRevision) return@post
                syncRevision = incoming.optLong("revision")
                val owner = incoming.optString("playbackDeviceId", "host")
                val release = incoming.optString("releaseDeviceId")
                val active = incoming.optString("activePlaybackDeviceId", owner)
                val own = release.isBlank() && active == owner && (owner == config.optString("deviceId") || (owner == "host" && config.optBoolean("isHost")))
                if (incoming.optString("deviceId") == config.optString("deviceId") && own == syncingLocally && release.isBlank()) return@post
                val currentPlayer = player ?: return@post
                if (!own) {
                    syncingLocally = false
                    keepPlaying = false
                    generation++
                    currentPlayer.stop()
                    publishState(stateFor(currentPlayer))
                    if (release == config.optString("deviceId") || (release == "host" && config.optBoolean("isHost"))) {
                        syncWorker.execute { runCatching { syncRequest(config.getString("baseUrl"), "POST", JSONObject().put("releaseDeviceId", release)) } }
                    }
                    return@post
                }
                val incomingQueue = incoming.optJSONArray("queue") ?: return@post
                val index = incoming.optInt("currentIndex")
                val incomingId = incomingQueue.optJSONObject(index)?.optString("id") ?: return@post
                val requestedPlaying = incoming.optBoolean("isPlaying")
                val wasLocal = syncingLocally
                syncingLocally = true
                updateQueue(JSONObject(incoming.toString()).put("serverBaseUrl", serverBaseUrl))
                syncConfig = JSONObject(config.toString()).put("playbackDeviceId", owner).put("volume", incoming.optInt("volume", 68)).put("muted", incoming.optBoolean("muted"))
                if (!wasLocal || incomingId != currentTrackId || currentPlayer.playbackState == Player.STATE_IDLE) playQueueIndex(index, requestedPlaying, (incoming.optDouble("progress") * 1000).toLong())
                else {
                    if (incoming.optLong("seekNonce") != syncSeekNonce) currentPlayer.seekTo((incoming.optDouble("progress") * 1000).toLong())
                    keepPlaying = requestedPlaying
                    if (requestedPlaying) currentPlayer.play() else currentPlayer.pause()
                }
                syncSeekNonce = incoming.optLong("seekNonce")
                currentPlayer.volume = if (incoming.optBoolean("muted")) 0f else incoming.optInt("volume", 68) / 100f
                publishState(stateFor(currentPlayer))
            }
        }
    }

    private fun syncRequest(base: String, method: String, body: JSONObject?): JSONObject {
        val connection = URL(base + "/v1/devices/state").openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = 3000
            connection.readTimeout = 3000
            connection.requestMethod = method
            if (body != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json")
                connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
            }
            if (connection.responseCode !in 200..299) throw java.io.IOException("Cryon sync HTTP ${connection.responseCode}")
            return JSONObject(connection.inputStream.bufferedReader().use { it.readText().ifBlank { "{}" } })
        } finally { connection.disconnect() }
    }

    private fun backendTrack(track: JSONObject): JSONObject {
        val id = track.optString("id")
        return JSONObject().put("id", id.substringAfter(':')).put("service", track.optString("source", id.substringBefore(':')))
            .put("title", track.optString("title")).put("artists", track.optJSONArray("artists") ?: JSONArray().put(track.optString("primaryArtist").ifBlank { track.optString("artist") }))
            .put("album", track.optString("album")).put("durationMs", track.optLong("duration") * 1000)
            .put("genre", track.optString("genre")).put("tags", track.optJSONArray("tags") ?: JSONArray())
            .put("isrc", track.optString("isrc")).put("releaseDate", track.optString("releaseDate"))
            .put("recommendationId", track.optString("recommendationId"))
			.put("versionInfo", track.optJSONObject("versionInfo") ?: JSONObject())
			.put("discoverySources", track.optJSONArray("discoverySources") ?: JSONArray())
			.put("playbackReason", track.optString("playbackReason"))
			.put("alternatives", track.optJSONArray("alternatives") ?: JSONArray())
            .put("artworkUrl", track.optString("coverUrl")).put("playableKind", track.optString("playableKind", "stream"))
            .put("forcedSource", track.optBoolean("forcedSource"))
            .put("externalUrl", track.optString("externalUrl"))
    }

    private fun feedbackKey(track: JSONObject): String =
        (track.optString("primaryArtist").ifBlank { track.optString("artist") }.trim() + "|" + track.optString("title").trim()).lowercase(java.util.Locale.ROOT)

    private fun rateCurrent(score: Int) {
        reportDJ(if (score == 1) "like" else "dislike")
        val track = queue.getOrNull(queueIndex)?.takeIf { it.optString("id") == currentTrackId } ?: return
        val trackCopy = JSONObject(track.toString())
        if (score == -1) {
            rejectedTracks.add(feedbackKey(track))
            generation++
            preloadingNext = false
            val p = player ?: return
            if (p.mediaItemCount > p.currentMediaItemIndex + 1) p.removeMediaItems(p.currentMediaItemIndex + 1, p.mediaItemCount)
            for (index in queue.lastIndex downTo queueIndex + 1) {
                if (rejectedTracks.contains(feedbackKey(queue[index]))) queue.removeAt(index)
            }
            skipNext()
        }
        feedbackWorker.execute {
            val result = runCatching { request("/v1/library/feedback", JSONObject().put("track", backendTrack(trackCopy)).put("score", score)) }
            progressHandler.post {
                if (player == null) return@post
                if (result.isSuccess) {
                    queue.filter { it.optString("id") == trackCopy.optString("id") }.forEach { it.put("liked", score == 1) }
                    publishState(stateFor(requireNotNull(player)))
                } else {
                    android.widget.Toast.makeText(this, "Не удалось сохранить оценку. Повторите ещё раз.", android.widget.Toast.LENGTH_SHORT).show()
                }
            }
        }
    }

    private fun recordCurrentHistory() {
        val spec = queue.getOrNull(queueIndex)?.takeIf { it.optString("id") == currentTrackId } ?: return
        if (listeningEvent == null || listeningEventTrackId != currentTrackId) {
            finishListening("skipped")
            listeningEventTrackId = currentTrackId
            listening.remove(currentTrackId)
            listeningEvent = JSONObject().put("id", java.util.UUID.randomUUID().toString())
                .put("sessionId", listeningTransportSession).put("profileId", listeningProfile).put("sequence", 0)
                .put("origin", if (spec.optString("djSessionId").isNotBlank()) "dj" else selectionOrigin)
                .put("requestId", spec.optString("recommendationId"))
                .put("track", backendTrack(spec)).put("startedAtMs", System.currentTimeMillis()).put("heardMs", 0)
                .put("durationMs", (spec.optDouble("duration", 0.0) * 1000).toLong())
                .put("offsetMinutes", java.util.TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000)
            publishListening("playing")
            // Keep the pre-journal native endpoint compatible. The Go handler
            // recognizes this envelope and admits the same event idempotently;
            // older test/host fixtures still observe their history write.
            val eventSnapshot = JSONObject(listeningEvent.toString())
            worker.execute { runCatching { request("/v1/library/history", JSONObject().put("track", backendTrack(spec)).put("event", eventSnapshot)) } }
        }
        if (historyRecordedId == currentTrackId) return
        historyRecordedId = currentTrackId
        reportDJ("playback_started", spec, 0)
    }

    private fun frontendTrack(track: JSONObject): JSONObject {
        val artists = track.optJSONArray("artists") ?: JSONArray()
        return JSONObject().put("id", track.optString("service") + ":" + track.optString("id"))
            .put("source", track.optString("service")).put("title", track.optString("title"))
            .put("genre", track.optString("genre")).put("tags", track.optJSONArray("tags") ?: JSONArray())
            .put("isrc", track.optString("isrc")).put("releaseDate", track.optString("releaseDate"))
            .put("recommendationId", track.optString("recommendationId"))
            .put("artists", artists).put("artist", (0 until artists.length()).joinToString(", ") { artists.optString(it) })
            .put("djSessionId", track.optString("djSessionId")).put("djPlanId", track.optString("djPlanId")).put("recommendationReason", track.optString("recommendationReason"))
			.put("versionInfo", track.optJSONObject("versionInfo") ?: JSONObject())
			.put("discoverySources", track.optJSONArray("discoverySources") ?: JSONArray())
			.put("playbackReason", track.optString("playbackReason"))
			.put("alternatives", track.optJSONArray("alternatives") ?: JSONArray())
            .put("primaryArtist", artists.optString(0)).put("album", track.optString("album"))
            .put("duration", track.optLong("durationMs") / 1000).put("coverUrl", track.optString("artworkUrl"))
            .put("playableKind", track.optString("playableKind", "stream")).put("quality", track.optString("quality"))
            .put("accent", "violet")
    }

    private fun request(path: String, body: JSONObject): JSONObject {
        val connection = URL(serverBaseUrl + path).openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = 15_000
            connection.readTimeout = 120_000
            connection.requestMethod = "POST"
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/json")
            connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
            if (connection.responseCode !in 200..299) throw java.io.IOException("Cryon HTTP ${connection.responseCode}")
            val text = connection.inputStream.bufferedReader().use { it.readText() }
            return if (text.isBlank()) JSONObject() else if (text.trimStart().startsWith("[")) JSONObject().put("tracks", JSONArray(text)) else JSONObject(text)
        } finally { connection.disconnect() }
    }

    private fun isAnalyzableStream(track: JSONObject): Boolean {
        val source = track.optString("source").lowercase()
        val playableKind = track.optString("playableKind", "stream").lowercase()
        return source != "local" && playableKind != "local" && playableKind != "file"
    }

    private fun submitLocalAudioAnalysis(track: JSONObject, pcm: ByteArray, sampleRate: Int, channels: Int) {
        runCatching {
            analysisWorker.execute {
                runCatching {
                    val body = JSONObject()
                        .put("track", track)
                        .put("pcmBase64", Base64.encodeToString(pcm, Base64.NO_WRAP))
                        .put("sampleRate", sampleRate)
                        .put("channels", channels)
                        .put("source", "android-stream")
                    request("/v1/intelligence/audio", body)
                }
            }
        }
    }

    private fun resolveItem(track: JSONObject, fallbackOnly: Boolean = false): MediaItem {
        val input = backendTrack(track)
        val resolved = try {
            if (fallbackOnly) throw java.io.IOException("Retry with another provider")
            request("/v1/playback/resolve", JSONObject().put("track", input).put("native", true))
        }
        catch (error: Exception) {
            if (track.optBoolean("forcedSource")) throw error
            request("/v1/playback/fallback", JSONObject().put("track", input).put("failedService", input.optString("service")).put("excludedCandidates", JSONArray()))
        }
        val stream = resolved.getString("streamUrl")
        val uri = if (stream.startsWith("/")) serverBaseUrl + stream else stream
        // Warm the loopback proxy now: YouTube may download the complete file
        // before returning its first byte, which must happen before the transition.
        if (stream.startsWith("/stream/") || uri.startsWith(serverBaseUrl + "/stream/")) {
            val warm = URL(uri).openConnection() as HttpURLConnection
            try {
                warm.connectTimeout = 15_000
                warm.readTimeout = 120_000
                warm.setRequestProperty("Range", "bytes=0-0")
                warm.inputStream.use { it.read() }
            } finally { warm.disconnect() }
        }
        return MediaItem.Builder().setMediaId(track.getString("id")).setUri(uri)
            .setMimeType(resolved.optString("mimeType").takeIf { it.isNotBlank() })
            .setMediaMetadata(MediaMetadata.Builder().setTitle(track.optString("title")).setArtist(track.optString("artist"))
                .setDurationMs((track.optLong("duration") * 1000).takeIf { it > 0 })
                .setArtworkUri(track.optString("coverUrl").takeIf { it.isNotBlank() }?.let(android.net.Uri::parse)).build()).build()
    }

    private fun recoverCurrent(error: PlaybackException) {
        if (recovering || pendingTrackId.isNotBlank()) return
        val spec = queue.getOrNull(queueIndex) ?: run { publishState(STATE_ERROR, error.message); return }
        if (recoveryTrackId != currentTrackId) { recoveryTrackId = currentTrackId; recoveryAttempts = 0 }
        if (recoveryAttempts >= 2) {
            keepPlaying = false
            player?.pause()
            publishState(STATE_ERROR, error.message ?: "Не удалось восстановить аудиопоток")
            return
        }
        recoveryAttempts++
        // Reset the budget only after five seconds of actual playback following
        // this attempt, rather than a brief READY event on another broken URL.
        recoveryPlayedMs = 0L
        val token = transportGeneration
        recovering = true
        // An explicitly selected source (and a local file) cannot switch to an
        // alternate provider. Refresh its own URL instead of rejecting retry.
        val refreshOriginal = spec.optBoolean("forcedSource") || spec.optString("source") == "local"
        worker.execute {
            val result = runCatching { resolveItem(spec, fallbackOnly = !refreshOriginal) }
            progressHandler.post {
                if (token != transportGeneration) return@post
                recovering = false
                val p = player ?: return@post
                result.onSuccess { item ->
                    val shouldPlay = keepPlaying
                    val position = p.currentPosition.coerceAtLeast(0L)
                    // Source fallback continues the same listening session.
                    if (listeningEvent != null) listeningEventTrackId = item.mediaId
                    recovering = true
                    p.setMediaItem(item, position); p.prepare()
                    keepPlaying = shouldPlay; p.playWhenReady = shouldPlay
                    recovering = false
                }
                    .onFailure {
                        if (radioEnabled && queueIndex + 1 < queue.size) playQueueIndex(queueIndex + 1)
                        else if (radioEnabled) {
                            waitingAfterError = true
                            keepPlaying = true
                            maybeRefillRadio()
                            publishState(STATE_BUFFERING, error.message)
                        } else { keepPlaying = false; publishState(STATE_ERROR, error.message ?: "Ошибка Media3") }
                    }
            }
        }
    }

    private fun maybePreloadNext(p: Player) {
        if (preloadingNext || serverBaseUrl.isBlank() || currentTrackId.isBlank() || queue.getOrNull(queueIndex)?.optString("id") != currentTrackId) return
        if (repeat == "one" || p.mediaItemCount > p.currentMediaItemIndex + 1) return
        val next = if (shuffle) queue.drop(queueIndex + 1).randomOrNull() else queue.getOrNull(queueIndex + 1)
        if (next == null) return
        preloadingNext = true
        val token = generation
        worker.execute {
            val result = runCatching { resolveItem(next) }
            progressHandler.post {
                if (token != generation) return@post
                preloadingNext = false
                val currentPlayer = player ?: return@post
                result.onSuccess { item ->
                    currentPlayer.addMediaItem(item)
                    resumeAfterLatePreload()
                }.onFailure {
                    // Skip an unavailable candidate and keep filling the radio.
                    queue.remove(next)
                    publishState(stateFor(currentPlayer))
                    maybePreloadNext(currentPlayer)
                    maybeRefillRadio()
                }
            }
        }
    }

    private fun resumeAfterLatePreload() {
        val p = player ?: return
        if ((p.playbackState != Player.STATE_ENDED && !waitingAfterError) || !keepPlaying) return
        if (p.hasNextMediaItem()) { p.seekToNextMediaItem(); p.prepare(); p.play() }
        else if (repeat == "all" && !radioEnabled && queue.isNotEmpty()) playQueueIndex(0)
        else { maybePreloadNext(p); maybeRefillRadio() }
    }

    private fun reportDJ(kind: String, track: JSONObject? = queue.getOrNull(queueIndex), playedMs: Long = player?.currentPosition ?: 0) {
        val spec = track ?: return
        val session = spec.optString("djSessionId").ifBlank { djSessionId }
        val observed = if (kind == "completed") listening.remove(spec.optString("id"))?.get(2) ?: 0L else playedMs
        val report = behaviorRequest(kind, spec, session, observed) ?: return
        feedbackWorker.execute { runCatching { request(report.first, report.second) } }
    }

    private fun behaviorRequest(kind: String, spec: JSONObject, session: String, playedMs: Long): Pair<String, JSONObject>? {
        if (session.isBlank() && kind !in listOf("playback_started", "playback_error", "like", "unlike", "dislike", "skip", "completed", "replay")) return null
        val event = JSONObject().put("id", java.util.UUID.randomUUID().toString()).put("session_id", session).put("plan_id", spec.optString("djPlanId"))
            .put("track_id", spec.optString("id")).put("kind", kind).put("played_ms", playedMs.coerceAtLeast(0)).put("duration_ms", (spec.optDouble("duration",0.0)*1000).toLong().coerceAtLeast(0))
            .put("recommendation_id", spec.optString("recommendationId"))
            .put("at", java.text.SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss.SSS'Z'", java.util.Locale.ROOT).apply {
                timeZone = java.util.TimeZone.getTimeZone("UTC")
            }.format(java.util.Date()))
        val body = if (session.isBlank()) JSONObject().put("track", backendTrack(spec)).put("event", event) else event
        return Pair(if (session.isBlank()) "/v1/intelligence/behavior" else "/v1/intelligence/feedback", body)
    }

    private fun skipNext() {
        previousEndReason = "user_skip"
        selectionOrigin = if (shuffle) "shuffle" else if (radioEnabled) "radio" else "queue"
        reportDJ("skip")
        val p = player ?: return
        keepPlaying = true
        if (shuffle && queue.size > 1) {
            val candidates = queue.indices.filter { it != queueIndex && (!radioEnabled || it > queueIndex) }
            if (candidates.isNotEmpty()) playQueueIndex(candidates.random()) else maybeRefillRadio()
        } else if (p.hasNextMediaItem()) { p.seekToNextMediaItem(); p.play() }
        else if (queueIndex + 1 < queue.size) playQueueIndex(queueIndex + 1)
        else if (repeat == "all" && !radioEnabled) playQueueIndex(0)
        else { p.seekTo(p.duration.takeIf { it != C.TIME_UNSET } ?: 0); maybePreloadNext(p); maybeRefillRadio() }
    }

    private fun playQueueIndex(index: Int, autoPlay: Boolean = true, positionMs: Long = 0) {
        val spec = queue.getOrNull(index) ?: return
        generation++
        transportGeneration++
        pendingTrackId = spec.optString("id")
        preloadingNext = false
        recovering = false
        recoveryTrackId = spec.optString("id")
        recoveryAttempts = 0
        keepPlaying = autoPlay
        val token = transportGeneration
        worker.execute {
            val result = runCatching { resolveItem(spec) }
            progressHandler.post {
                if (token != transportGeneration) return@post
                val p = player ?: return@post
                result.onSuccess { item ->
                    val resolvedIndex = queue.indexOfFirst { it.optString("id") == spec.optString("id") }
                    if (resolvedIndex < 0) { pendingTrackId = ""; return@onSuccess }
                    val shouldPlay = keepPlaying
                    queueIndex = resolvedIndex
                    if (isAnalyzableStream(spec)) localAudioAnalyzer.begin(backendTrack(spec)) else localAudioAnalyzer.stop()
                    p.setMediaItem(item, positionMs)
                    p.prepare()
                    if (shouldPlay) p.play() else p.pause()
                }
                    .onFailure { pendingTrackId = ""; publishState(STATE_ERROR, it.message) }
            }
        }
    }

    private var djSessionId = ""
    private fun maybeRefillRadio() {
        if (!radioEnabled || radioLoading || serverBaseUrl.isBlank() || queue.isEmpty() || System.currentTimeMillis() < retryRadioAt) return
        val preparedOnly = queue.size - queueIndex - 1 > 6
        if (flowSessionId.isNotBlank() && preparedOnly) return
        if (preparedOnly && queue.drop(queueIndex + 1).any { it.optString("djPlanId").isNotBlank() }) return
        val anchor = radioSeed ?: queue[(queue.lastIndex - radioAnchorOffset % minOf(queue.size, 6)).coerceAtLeast(0)]
        val token = radioEpoch
        val excluded = (if (preparedOnly) queue.take(queueIndex + 2) else queue.toList()).takeLast(200)
        val body = JSONObject().put("track", backendTrack(anchor)).put("limit", 24).put("preparedOnly", preparedOnly).put("exclude", JSONArray(excluded.map { backendTrack(it) }))
        val requestFlow = flowSessionId
        val requestSession = djSessionId
        val mode = if (radioSeed != null) "track" else "infinite"
        radioLoading = true
        radioWorker.execute {
            val result = runCatching {
                if (requestFlow.isNotBlank()) request("/v1/intelligence/flow", JSONObject().put("action", "next").put("sessionId", requestFlow).put("limit", 24)) else runCatching {
                    request("/v1/intelligence/radio", JSONObject(body.toString()).put("sessionId", requestSession).put("mode", mode))
                        .also { check(it.optJSONArray("tracks") != null) { "Intelligence route unavailable" } }
                }
                    .getOrElse { if (preparedOnly) JSONObject().put("tracks", JSONArray()) else request("/v1/recommendations/related", body) }
            }
            progressHandler.post {
                if (token != radioEpoch) return@post
                radioLoading = false
                if (!radioEnabled) return@post
                result.getOrNull()?.optString("sessionId")?.takeIf { it.isNotBlank() }?.let { djSessionId = it }
                val candidates = result.getOrNull()?.optJSONArray("tracks") ?: JSONArray()
                val prefix = queue.take(queueIndex + 2)
                val known = (if (preparedOnly) prefix else queue).map { it.optString("id") }.toMutableSet()
                val fresh = (0 until candidates.length()).map { frontendTrack(candidates.getJSONObject(it)).apply { if (requestFlow.isNotBlank()) put("flowSessionId", requestFlow) } }
                    .filter { !rejectedTracks.contains(feedbackKey(it)) && !recentIds.contains(it.optString("id")) && known.add(it.optString("id")) }.take(12)
                if (fresh.isEmpty()) { if (!preparedOnly) radioAnchorOffset++; retryRadioAt = System.currentTimeMillis() + 5000; return@post }
                radioAnchorOffset = 0
                if (preparedOnly) {
                    val added = fresh.map { it.optString("id") }.toSet()
                    val tail = queue.drop(prefix.size).filter { !added.contains(it.optString("id")) }
                    queue.clear(); queue.addAll(prefix); queue.addAll(fresh); queue.addAll(tail)
                    retryRadioAt = System.currentTimeMillis() + 5000
                    fresh.forEach { reportDJ("shown", it, 0); reportDJ("track_queued", it, 0) }
                    player?.let { publishState(stateFor(it)); maybePreloadNext(it) }
                    return@post
                }
                if (queueIndex > 100) { val remove = queueIndex - 100; repeat(remove) { queue.removeAt(0) }; queueIndex = 100 }
                queue.addAll(fresh)
                fresh.forEach { reportDJ("shown", it, 0); reportDJ("track_queued", it, 0) }
                player?.let { publishState(stateFor(it)); maybePreloadNext(it) }
            }
        }
    }

    companion object {
        // The WebView can survive service recreation in the same process.
        // Keep revisions increasing across service instances as well.
        private var stateRevision = 0L
        const val ACTION_PLAY = "ru.cryon.app.action.PLAY"
        const val ACTION_PAUSE = "ru.cryon.app.action.PAUSE"
        const val ACTION_RESUME = "ru.cryon.app.action.RESUME"
        const val ACTION_STOP = "ru.cryon.app.action.STOP"
        const val ACTION_SEEK = "ru.cryon.app.action.SEEK"
        const val ACTION_VOLUME = "ru.cryon.app.action.VOLUME"
        const val ACTION_QUEUE = "ru.cryon.app.action.QUEUE"
        const val ACTION_SYNC = "ru.cryon.app.action.SYNC"
        const val ACTION_CLOUD_CONNECT = "ru.cryon.app.action.CLOUD_CONNECT"
        const val EXTRA_QUEUE = "queue"
        const val EXTRA_PAYLOAD = "payload"
        const val EXTRA_COMMAND_ID = "commandId"
        const val ACTION_STATE = "ru.cryon.app.action.PLAYBACK_STATE"
        const val ACTION_REMOTE_COMMAND = "ru.cryon.app.action.REMOTE_COMMAND"
        const val ACTION_PREVIOUS = "ru.cryon.app.action.PREVIOUS"
        const val ACTION_NEXT = "ru.cryon.app.action.NEXT"
        const val ACTION_LIKE = "ru.cryon.app.action.LIKE"
        const val ACTION_DISLIKE = "ru.cryon.app.action.DISLIKE"
        const val EXTRA_STREAM_URL = "streamUrl"
        const val EXTRA_MIME_TYPE = "mimeType"
        const val EXTRA_TRACK_ID = "trackId"
        const val EXTRA_TITLE = "title"
        const val EXTRA_ARTIST = "artist"
        const val EXTRA_ARTWORK_URL = "artworkUrl"
        const val EXTRA_AUTO_PLAY = "autoPlay"
        const val EXTRA_POSITION_MS = "positionMs"
        const val EXTRA_VOLUME = "volume"
        const val EXTRA_STATE = "state"
        const val EXTRA_PLAYING = "playing"
        const val EXTRA_DURATION_MS = "durationMs"
        const val EXTRA_ERROR = "error"
        const val EXTRA_REMOTE_COMMAND = "remoteCommand"
        const val STATE_IDLE = "idle"
        const val STATE_BUFFERING = "buffering"
        const val STATE_READY = "ready"
        const val STATE_ENDED = "ended"
        const val STATE_ERROR = "error"
        private const val CACHE_SIZE_BYTES = 256L * 1024L * 1024L
        private const val PROGRESS_INTERVAL_MS = 500L
        @Volatile var latestState: String = ""
        @Volatile var uiForeground: Boolean = false

        fun command(context: Context, action: String, configure: Intent.() -> Unit = {}) {
            val intent = Intent(context, CryonPlaybackService::class.java).setAction(action).apply(configure)
            // A restored paused queue must not start a foreground service without
            // an active media notification. Playback promotion happens only once
            // an explicit play request reaches Media3.
            if (action == ACTION_PLAY && intent.getBooleanExtra(EXTRA_AUTO_PLAY, false)) {
                ContextCompat.startForegroundService(context, intent)
            } else {
                context.startService(intent)
            }
        }
    }
}
