package dev.mygo

import android.content.Intent
import org.json.JSONObject

class AndroidPlaybackPlugin : MyGoPlugin {
    init {
        PluginHost.registerView("kinoplayer") { context, _, _ ->
            KinoVideoTextureView(context)
        }
        val prevIntent = PluginHost.onIntent
        PluginHost.onIntent = { intent: Intent ->
            prevIntent?.invoke(intent)
            if (intent.getBooleanExtra("kino.open_player", false)) {
                intent.removeExtra("kino.open_player")
                PluginHost.emit("androidplayback", "openPlayer", null)
            }
        }
    }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "open" -> {
                val openArgs = KinoOpenArgs(
                    contentUri = args.optString("contentUri"),
                    title = args.optString("title"),
                    sourceName = args.optString("sourceName"),
                    thumbPath = args.optString("thumbPath"),
                    startPosMs = args.optLong("startPosMs", 0L),
                    rate = args.optDouble("rate", 1.0).toFloat(),
                    autoPlay = args.optBoolean("autoPlay", true),
                    hasNext = args.optBoolean("hasNext", false),
                    hasPrev = args.optBoolean("hasPrev", false),
                    scaleMode = args.optString("scaleMode", "contain"),
                    seekStepSec = args.optInt("seekStepSec", 10),
                    backgroundPlay = args.optBoolean("backgroundPlay", true)
                )
                KinoPlaybackEngine.open(PluginHost.context, openArgs)
                reply.success(null)
            }
            "play" -> {
                KinoPlaybackEngine.play()
                reply.success(null)
            }
            "pause" -> {
                KinoPlaybackEngine.pause()
                reply.success(null)
            }
            "seekTo" -> {
                KinoPlaybackEngine.seekTo(args.optLong("positionMs", 0L))
                reply.success(null)
            }
            "setRate" -> {
                KinoPlaybackEngine.setRate(args.optDouble("rate", 1.0).toFloat())
                reply.success(null)
            }
            "setScaleMode" -> {
                KinoPlaybackEngine.updateScaleMode(args.optString("mode", "contain"))
                reply.success(null)
            }
            "setSeekStep" -> {
                KinoPlaybackEngine.updateSeekStep(args.optInt("sec", 10))
                reply.success(null)
            }
            "setBackgroundPlay" -> {
                KinoPlaybackEngine.updateBackgroundPlay(args.optBoolean("enabled", true))
                reply.success(null)
            }
            "onBackground" -> {
                KinoPlaybackEngine.onBackground()
                reply.success(null)
            }
            "onForeground" -> {
                KinoPlaybackEngine.onForeground()
                reply.success(null)
            }
            "stop" -> {
                KinoPlaybackEngine.stop(PluginHost.context)
                reply.success(null)
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }
}
