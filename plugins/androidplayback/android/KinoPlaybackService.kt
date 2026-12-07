package dev.mygo

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.graphics.Matrix
import android.graphics.SurfaceTexture
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.view.Surface
import android.view.TextureView
import androidx.annotation.OptIn
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.ForwardingPlayer
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackException
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.VideoSize
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import org.json.JSONObject
import java.io.File

internal data class KinoOpenArgs(
    val contentUri: String,
    val title: String,
    val sourceName: String,
    val thumbPath: String,
    val startPosMs: Long,
    val rate: Float,
    val autoPlay: Boolean,
    val hasNext: Boolean,
    val hasPrev: Boolean,
    val scaleMode: String,
    val seekStepSec: Int,
    val backgroundPlay: Boolean
)

internal class KinoVideoTextureView(context: Context) : TextureView(context), TextureView.SurfaceTextureListener {
    private var surface: Surface? = null

    init {
        surfaceTextureListener = this
        addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
            KinoPlaybackEngine.updateTransform(this)
        }
    }

    fun currentSurface(): Surface? {
        val st = surfaceTexture ?: return null
        if (surface == null) {
            surface = Surface(st)
        }
        return surface
    }

    fun applyTransform(videoW: Int, videoH: Int, scaleMode: String) {
        if (videoW <= 0 || videoH <= 0 || width == 0 || height == 0) return
        val vw = videoW.toFloat()
        val vh = videoH.toFloat()
        val k = if (scaleMode == "cover") {
            maxOf(width / vw, height / vh)
        } else {
            minOf(width / vw, height / vh)
        }
        val sx = vw * k / width
        val sy = vh * k / height
        val m = Matrix()
        m.setScale(sx, sy, width / 2f, height / 2f)
        setTransform(m)
    }

    override fun onSurfaceTextureAvailable(st: SurfaceTexture, w: Int, h: Int) {
        surface?.release()
        surface = Surface(st)
        KinoPlaybackEngine.attachSurfaceView(this)
    }

    override fun onSurfaceTextureSizeChanged(st: SurfaceTexture, w: Int, h: Int) {
        KinoPlaybackEngine.updateTransform(this)
    }

    override fun onSurfaceTextureDestroyed(st: SurfaceTexture): Boolean {
        KinoPlaybackEngine.detachSurfaceView(this)
        surface?.release()
        surface = null
        return true
    }

    override fun onSurfaceTextureUpdated(st: SurfaceTexture) {}
}

internal object KinoPlaybackEngine {
    private val mainHandler = Handler(Looper.getMainLooper())
    var service: KinoPlaybackService? = null
    var player: ExoPlayer? = null
    var session: MediaSession? = null
    var activeView: KinoVideoTextureView? = null

    var pendingOpen: KinoOpenArgs? = null
    var seekStepMs: Long = 10_000L
    var backgroundPlay: Boolean = true
    var hasNext: Boolean = false
    var hasPrev: Boolean = false
    var scaleMode: String = "contain"
    var videoWidth: Int = 0
    var videoHeight: Int = 0
    var appInBackground: Boolean = false
    var lastError: String = ""

    private val tickRunnable = object : Runnable {
        override fun run() {
            val p = player
            if (p != null && p.isPlaying) {
                emitState()
                mainHandler.postDelayed(this, 250L)
            }
        }
    }

    fun open(ctx: Context, args: KinoOpenArgs) {
        lastError = ""
        scaleMode = args.scaleMode
        seekStepMs = args.seekStepSec.coerceAtLeast(1) * 1000L
        backgroundPlay = args.backgroundPlay
        hasNext = args.hasNext
        hasPrev = args.hasPrev

        val svcIntent = Intent(ctx, KinoPlaybackService::class.java)
        try {
            ctx.startService(svcIntent)
        } catch (_: IllegalStateException) {
            ContextCompat.startForegroundService(ctx, svcIntent)
        }

        val p = player
        if (p == null) {
            pendingOpen = args
            return
        }
        pendingOpen = null
        applyOpen(p, args)
    }

    fun applyOpen(p: ExoPlayer, args: KinoOpenArgs) {
        val metaBuilder = MediaMetadata.Builder()
            .setTitle(args.title.ifEmpty { "Kino Video" })
            .setArtist(args.sourceName.ifEmpty { "Kino" })
        if (args.thumbPath.isNotEmpty()) {
            val f = File(args.thumbPath)
            if (f.exists() && f.length() in 1L..2_000_000L) {
                runCatching { f.readBytes() }.getOrNull()?.let { bytes ->
                    metaBuilder.setArtworkData(bytes, MediaMetadata.PICTURE_TYPE_FRONT_COVER)
                }
            }
        }

        val item = MediaItem.Builder()
            .setUri(Uri.parse(args.contentUri))
            .setMediaMetadata(metaBuilder.build())
            .build()

        p.playbackParameters = PlaybackParameters(args.rate.coerceAtLeast(0.25f))
        p.setMediaItem(item, args.startPosMs.coerceAtLeast(0L))
        p.prepare()
        p.playWhenReady = args.autoPlay
        if (!appInBackground) {
            attachCurrentSurface()
        } else {
            p.clearVideoSurface()
        }
        if (args.autoPlay) {
            service?.ensureForegroundIfPlaying()
        }
        emitState()
        restartTicker()
    }

    fun play() {
        player?.let {
            if (it.playbackState == Player.STATE_ENDED) {
                it.seekTo(0L)
            }
            it.playWhenReady = true
            it.play()
            emitState()
            restartTicker()
        }
    }

    fun pause() {
        player?.let {
            it.playWhenReady = false
            it.pause()
            emitState()
            stopTicker()
        }
    }

    fun seekTo(posMs: Long) {
        player?.let {
            it.seekTo(posMs.coerceAtLeast(0L))
            emitState()
        }
    }

    fun setRate(rate: Float) {
        player?.let {
            it.playbackParameters = PlaybackParameters(rate.coerceAtLeast(0.25f))
            emitState()
        }
    }

    fun updateScaleMode(mode: String) {
        scaleMode = mode
        activeView?.let { updateTransform(it) }
    }

    fun updateSeekStep(sec: Int) {
        seekStepMs = sec.coerceAtLeast(1) * 1000L
    }

    fun updateBackgroundPlay(enabled: Boolean) {
        backgroundPlay = enabled
        if (enabled) {
            service?.ensureForegroundIfPlaying()
        }
    }

    fun onBackground() {
        appInBackground = true
        player?.clearVideoSurface()
        if (backgroundPlay) {
            service?.ensureForegroundIfPlaying()
        } else {
            pause()
        }
    }

    fun onForeground() {
        appInBackground = false
        attachCurrentSurface()
    }

    fun stop(ctx: Context) {
        pendingOpen = null
        appInBackground = false
        stopTicker()
        val svc = service
        if (svc != null) {
            svc.shutdownAndStop()
        } else {
            player?.let {
                it.playWhenReady = false
                it.stop()
                it.clearMediaItems()
                it.clearVideoSurface()
            }
            ctx.stopService(Intent(ctx, KinoPlaybackService::class.java))
        }
        emitState()
    }

    fun attachSurfaceView(view: KinoVideoTextureView) {
        activeView = view
        if (!appInBackground) {
            val s = view.currentSurface()
            if (s != null) {
                player?.setVideoSurface(s)
            }
        }
        updateTransform(view)
    }

    fun detachSurfaceView(view: KinoVideoTextureView) {
        if (activeView === view) {
            player?.clearVideoSurface()
            activeView = null
        }
    }

    private fun attachCurrentSurface() {
        val v = activeView ?: return
        val s = v.currentSurface() ?: return
        player?.setVideoSurface(s)
        updateTransform(v)
    }

    fun updateTransform(view: KinoVideoTextureView) {
        view.applyTransform(videoWidth, videoHeight, scaleMode)
    }

    fun restartTicker() {
        mainHandler.removeCallbacks(tickRunnable)
        if (player?.isPlaying == true) {
            mainHandler.postDelayed(tickRunnable, 250L)
        }
    }

    fun stopTicker() {
        mainHandler.removeCallbacks(tickRunnable)
    }

    fun emitState() {
        val p = player
        if (p == null) {
            PluginHost.emit(
                "androidplayback",
                "state",
                JSONObject()
                    .put("ready", false)
                    .put("playing", false)
                    .put("ended", false)
                    .put("positionMs", 0L)
                    .put("durationMs", 0L)
                    .put("width", 0)
                    .put("height", 0)
                    .put("rate", 1.0)
                    .put("error", lastError)
            )
            return
        }
        val state = p.playbackState
        val dur = p.duration.takeIf { it != C.TIME_UNSET && it > 0L } ?: 0L
        val pos = p.currentPosition.coerceAtLeast(0L)
        val ready = state == Player.STATE_READY || state == Player.STATE_ENDED
        PluginHost.emit(
            "androidplayback",
            "state",
            JSONObject()
                .put("ready", ready)
                .put("playing", p.isPlaying)
                .put("ended", state == Player.STATE_ENDED)
                .put("positionMs", pos)
                .put("durationMs", dur)
                .put("width", videoWidth)
                .put("height", videoHeight)
                .put("rate", p.playbackParameters.speed.toDouble())
                .put("error", lastError)
        )
    }

    fun emitRemote(command: String, posMs: Long = 0L) {
        PluginHost.emit(
            "androidplayback",
            "remoteCommand",
            JSONObject().put("command", command).put("positionMs", posMs)
        )
    }
}

class KinoPlaybackService : MediaSessionService() {
    private var ownPlayer: ExoPlayer? = null
    private var ownSession: MediaSession? = null

    @OptIn(UnstableApi::class)
    override fun onCreate() {
        super.onCreate()
        KinoPlaybackEngine.service = this

        val audioAttrs = AudioAttributes.Builder()
            .setUsage(C.USAGE_MEDIA)
            .setContentType(C.AUDIO_CONTENT_TYPE_MOVIE)
            .build()

        val exo = ExoPlayer.Builder(this)
            .setAudioAttributes(audioAttrs, true)
            .setHandleAudioBecomingNoisy(true)
            .setWakeMode(C.WAKE_MODE_LOCAL)
            .build()

        exo.addListener(object : Player.Listener {
            override fun onPlaybackStateChanged(playbackState: Int) {
                KinoPlaybackEngine.emitState()
                if (playbackState == Player.STATE_ENDED) {
                    KinoPlaybackEngine.stopTicker()
                }
            }

            override fun onIsPlayingChanged(isPlaying: Boolean) {
                KinoPlaybackEngine.emitState()
                if (isPlaying) {
                    ensureForegroundIfPlaying()
                    KinoPlaybackEngine.restartTicker()
                } else {
                    KinoPlaybackEngine.stopTicker()
                }
            }

            override fun onVideoSizeChanged(videoSize: VideoSize) {
                KinoPlaybackEngine.videoWidth = videoSize.width
                KinoPlaybackEngine.videoHeight = videoSize.height
                KinoPlaybackEngine.activeView?.let { KinoPlaybackEngine.updateTransform(it) }
                KinoPlaybackEngine.emitState()
            }

            override fun onPlayerError(error: PlaybackException) {
                KinoPlaybackEngine.lastError = error.localizedMessage ?: error.errorCodeName
                KinoPlaybackEngine.stopTicker()
                KinoPlaybackEngine.emitState()
            }
        })

        val forwarding = object : ForwardingPlayer(exo) {
            override fun isCommandAvailable(command: Int): Boolean {
                return getAvailableCommands().contains(command)
            }

            override fun getAvailableCommands(): Player.Commands {
                val builder = super.getAvailableCommands().buildUpon()
                if (KinoPlaybackEngine.hasNext) builder.add(COMMAND_SEEK_TO_NEXT) else builder.remove(COMMAND_SEEK_TO_NEXT)
                if (KinoPlaybackEngine.hasPrev) builder.add(COMMAND_SEEK_TO_PREVIOUS) else builder.remove(COMMAND_SEEK_TO_PREVIOUS)
                builder.add(COMMAND_SEEK_BACK)
                builder.add(COMMAND_SEEK_FORWARD)
                return builder.build()
            }

            override fun getSeekBackIncrement(): Long = KinoPlaybackEngine.seekStepMs
            override fun getSeekForwardIncrement(): Long = KinoPlaybackEngine.seekStepMs

            override fun seekBack() {
                val target = (currentPosition - KinoPlaybackEngine.seekStepMs).coerceAtLeast(0L)
                seekTo(target)
                KinoPlaybackEngine.emitState()
            }

            override fun seekForward() {
                val dur = duration.takeIf { it != C.TIME_UNSET && it > 0L }
                var target = currentPosition + KinoPlaybackEngine.seekStepMs
                if (dur != null) target = target.coerceAtMost(dur)
                seekTo(target)
                KinoPlaybackEngine.emitState()
            }

            override fun seekToNext() {
                KinoPlaybackEngine.emitRemote("next")
            }

            override fun seekToPrevious() {
                KinoPlaybackEngine.emitRemote("prev")
            }
        }

        val launchIntent = Intent(this, MyGoActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            putExtra("kino.open_player", true)
        }
        val sessionActivity = PendingIntent.getActivity(
            this,
            0,
            launchIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val mediaSession = MediaSession.Builder(this, forwarding)
            .setSessionActivity(sessionActivity)
            .build()

        ownPlayer = exo
        ownSession = mediaSession
        KinoPlaybackEngine.player = exo
        KinoPlaybackEngine.session = mediaSession
        addSession(mediaSession)

        KinoPlaybackEngine.pendingOpen?.let { args ->
            KinoPlaybackEngine.pendingOpen = null
            KinoPlaybackEngine.applyOpen(exo, args)
        }
    }

    @OptIn(UnstableApi::class)
    fun ensureForegroundIfPlaying() {
        val p = ownPlayer ?: return
        val s = ownSession ?: return
        val st = p.playbackState
        if (p.playWhenReady && (st == Player.STATE_READY || st == Player.STATE_BUFFERING)) {
            onUpdateNotification(s, true)
        }
    }

    fun shutdownAndStop() {
        KinoPlaybackEngine.stopTicker()
        ownPlayer?.let { p ->
            p.playWhenReady = false
            p.stop()
            p.clearMediaItems()
            p.clearVideoSurface()
            p.release()
        }
        ownPlayer = null
        ownSession?.let { s ->
            removeSession(s)
            s.release()
        }
        ownSession = null
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        if (KinoPlaybackEngine.service === this) {
            KinoPlaybackEngine.player = null
            KinoPlaybackEngine.session = null
            KinoPlaybackEngine.service = null
        }
        stopSelf()
    }

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaSession? {
        return ownSession
    }

    override fun onTaskRemoved(rootIntent: Intent?) {
        val p = ownPlayer
        if (p == null || !p.playWhenReady || !KinoPlaybackEngine.backgroundPlay) {
            shutdownAndStop()
        }
    }

    override fun onDestroy() {
        KinoPlaybackEngine.stopTicker()
        ownSession?.let { s ->
            removeSession(s)
            s.release()
        }
        ownSession = null
        ownPlayer?.let { p ->
            p.clearVideoSurface()
            p.release()
        }
        ownPlayer = null
        if (KinoPlaybackEngine.service === this) {
            KinoPlaybackEngine.session = null
            KinoPlaybackEngine.player = null
            KinoPlaybackEngine.service = null
        }
        super.onDestroy()
    }
}
