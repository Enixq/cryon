package ru.cryon.app

import android.content.Context
import androidx.media3.common.C
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.audio.DefaultAudioSink
import androidx.media3.exoplayer.audio.TeeAudioProcessor
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import org.json.JSONObject

/** Captures a short PCM window from the native Media3 stream for local analysis. */
class LocalAudioAnalyzer(
    private val onWindowReady: (JSONObject, ByteArray, Int, Int) -> Unit,
) : TeeAudioProcessor.AudioBufferSink {
    companion object {
        private const val TARGET_DURATION_MS = 6_000L
        private const val MAX_BYTES = 2_000_000
    }

    private val lock = Any()
    private var active = false
    private var submitted = false
    private var track = JSONObject()
    private var sampleRate = 0
    private var channelCount = 0
    private var encoding = C.ENCODING_INVALID
    private var pcm = ByteArrayOutputStream(MAX_BYTES)

    fun begin(track: JSONObject) {
        synchronized(lock) {
            active = true
            submitted = false
            this.track = JSONObject(track.toString())
            pcm = ByteArrayOutputStream(MAX_BYTES)
        }
    }

    fun stop() {
        synchronized(lock) {
            active = false
            submitted = false
            pcm.reset()
        }
    }

    override fun flush(sampleRate: Int, channelCount: Int, encoding: Int) {
        synchronized(lock) {
            this.sampleRate = sampleRate
            this.channelCount = channelCount
            this.encoding = encoding
        }
    }

    override fun handleBuffer(buffer: ByteBuffer) {
        var ready: Quadruple<JSONObject, ByteArray, Int, Int>? = null
        synchronized(lock) {
            if (!active || submitted || encoding != C.ENCODING_PCM_16BIT || sampleRate <= 0 || channelCount <= 0) return
            val remaining = MAX_BYTES - pcm.size()
            if (remaining <= 0) {
                submitted = true
                active = false
                ready = Quadruple(JSONObject(track.toString()), pcm.toByteArray(), sampleRate, channelCount)
            } else {
                val count = minOf(buffer.remaining(), remaining)
                if (count <= 0) return
                val copy = ByteArray(count)
                buffer.duplicate().get(copy)
                pcm.write(copy)
                val bytesPerSecond = sampleRate.toLong() * channelCount.toLong() * 2L
                val reachedTarget = bytesPerSecond > 0 && pcm.size().toLong() * 1_000L >= bytesPerSecond * TARGET_DURATION_MS
                if (reachedTarget || pcm.size() >= MAX_BYTES) {
                    submitted = true
                    active = false
                    ready = Quadruple(JSONObject(track.toString()), pcm.toByteArray(), sampleRate, channelCount)
                }
            }
        }
        ready?.let { onWindowReady(it.first, it.second, it.third, it.fourth) }
    }

    private data class Quadruple<A, B, C, D>(val first: A, val second: B, val third: C, val fourth: D)
}

class CryonRenderersFactory(
    context: Context,
    private val teeAudioProcessor: TeeAudioProcessor,
) : DefaultRenderersFactory(context) {
    override fun buildAudioSink(
        context: Context,
        enableFloatOutput: Boolean,
        enableAudioTrackPlaybackParams: Boolean,
    ): AudioSink = DefaultAudioSink.Builder(context)
        .setEnableFloatOutput(enableFloatOutput)
        .setEnableAudioTrackPlaybackParams(enableAudioTrackPlaybackParams)
        .setAudioProcessors(arrayOf(teeAudioProcessor))
        .build()
}
