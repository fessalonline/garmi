package dev.garmi.hello

import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.BatteryManager
import android.os.VibrationEffect
import android.os.Vibrator
import org.json.JSONObject

/**
 * Native side of pkg/mobile.Capabilities. Each capability listed in
 * supported() is implemented in call(); anything else must throw an
 * exception whose message starts with "unavailable".
 */
class GarmiHost(private val context: Context) : mobile.Host {
    override fun supported(): String = "share,haptics,battery,network"

    override fun call(capability: String, method: String, payload: String): String {
        val args = JSONObject(payload)
        return when ("$capability.$method") {
            "share.share" -> {
                val send = Intent(Intent.ACTION_SEND).apply {
                    type = "text/plain"
                    putExtra(Intent.EXTRA_SUBJECT, args.optString("title"))
                    putExtra(Intent.EXTRA_TEXT, listOf(args.optString("text"), args.optString("url")).filter { it.isNotEmpty() }.joinToString(" "))
                }
                context.startActivity(Intent.createChooser(send, null).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                "{}"
            }
            "haptics.impact" -> {
                @Suppress("DEPRECATION")
                val v = context.getSystemService(Context.VIBRATOR_SERVICE) as Vibrator
                val ms = when (args.optString("style")) { "light" -> 10L; "heavy", "error" -> 40L; else -> 20L }
                v.vibrate(VibrationEffect.createOneShot(ms, VibrationEffect.DEFAULT_AMPLITUDE))
                "{}"
            }
            "battery.status" -> {
                val s = context.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
                val level = s?.getIntExtra(BatteryManager.EXTRA_LEVEL, -1) ?: -1
                val scale = s?.getIntExtra(BatteryManager.EXTRA_SCALE, 100) ?: 100
                val plugged = (s?.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0) ?: 0) != 0
                JSONObject().put("level", level.toDouble() / scale).put("charging", plugged).toString()
            }
            "network.status" -> {
                val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
                val caps = cm.getNetworkCapabilities(cm.activeNetwork)
                val type = when {
                    caps == null -> "none"
                    caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
                    caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
                    caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
                    else -> "unknown"
                }
                JSONObject().put("connected", caps != null).put("type", type).put("metered", cm.isActiveNetworkMetered).toString()
            }
            else -> throw Exception("unavailable: $capability.$method is not implemented in GarmiHost.kt")
        }
    }
}
