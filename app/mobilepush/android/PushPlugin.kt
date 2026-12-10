package dev.mygo

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.os.Build
import android.util.Base64
import java.io.File
import java.security.SecureRandom
import java.util.Locale
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import com.google.firebase.FirebaseApp
import com.google.firebase.FirebaseOptions
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import org.json.JSONObject

class PushPlugin : MyGoPlugin {
    private var listening = false

    init {
        PluginHost.onIntent = { if (listening) opened(it) }
    }

    private fun opened(i: android.content.Intent) {
        val extras = i.extras ?: return
        if (!extras.containsKey("google.message_id")) return
        val o = JSONObject()
        for (k in extras.keySet()) extras.getString(k)?.let { o.put(k, it) }
        i.removeExtra("google.message_id") // once, as an Activity made again has it still
        PluginHost.emit("push", "opened", o)
    }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "previewKey" -> {
                val id = args.optString("id")
                val result = JSONObject().put("language", Locale.getDefault().toLanguageTag())
                if (id.matches(Regex("[a-f0-9]{16}"))) {
                    try {
                        val key = previewKey(PluginHost.context, id, create = true)
                        if (key != null) result.put("key", Base64.encodeToString(key, Base64.NO_WRAP))
                    } catch (_: Exception) {}
                }
                reply.success(result)
            }
            "configure" -> {
                val context = PluginHost.context
                try {
                    initializeFirebase(context, args)
                    context.getSharedPreferences("paddock-firebase", Context.MODE_PRIVATE)
                        .edit().putString("options", args.toString()).apply()
                } catch (_: IllegalArgumentException) {
                    reply.failure(PluginFailure("InvalidFirebase", "Firebase configuration is invalid"))
                    return
                }
                reply.success(null)
            }
            "register" -> {
                val perms = if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.POST_NOTIFICATIONS) else emptyArray()
                PluginHost.requestPermissions(perms) { granted ->
                    if (!granted) {
                        reply.failure(PluginFailure("Denied", "notifications are not allowed"))
                        return@requestPermissions
                    }
                    if (FirebaseApp.getApps(PluginHost.context).isEmpty()) {
                        reply.failure(PluginFailure("NoFirebase", "call push.Configure first"))
                        return@requestPermissions
                    }
                    FirebaseMessaging.getInstance().token.addOnCompleteListener { t ->
                        if (t.isSuccessful) reply.success(JSONObject().put("token", t.result))
                        else reply.failure(PluginFailure("Failed", t.exception?.toString() ?: ""))
                    }
                }
            }
            "listenOpened" -> {
                // What Firebase opens the app with, as the user tapped a notification.
                listening = true
                PluginHost.activity?.intent?.let { opened(it) }
                reply.success(null)
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }
}

/** What Firebase hears of the app's messages. */
class PushService : FirebaseMessagingService() {
    override fun onCreate() {
        super.onCreate()
        val config = getSharedPreferences("paddock-firebase", Context.MODE_PRIVATE).getString("options", null)
        if (config != null) runCatching { initializeFirebase(this, JSONObject(config)) }
    }

    override fun onNewToken(token: String) = PluginHost.emit("push", "token", token)

    override fun onMessageReceived(m: RemoteMessage) {
        m.data["preview"]?.let {
            showPreview(m, it)
            return
        }
        val o = JSONObject()
        for ((k, v) in m.data) o.put(k, v)
        m.notification?.let { o.put("title", it.title).put("body", it.body) }
        PluginHost.emit("push", "message", o)
    }

    private fun showPreview(message: RemoteMessage, encoded: String) {
        val preview = runCatching {
            val bytes = Base64.decode(encoded, Base64.DEFAULT)
            require(bytes.size >= 36)
            val hub = bytes.copyOfRange(0, 8)
            val id = hub.joinToString("") { "%02x".format(it.toInt() and 255) }
            val key = previewKey(this, id) ?: return@runCatching null
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.DECRYPT_MODE, SecretKeySpec(key, "AES"),
                GCMParameterSpec(128, bytes.copyOfRange(8, 20)))
            cipher.updateAAD("paddock-push-v1".toByteArray() + hub)
            JSONObject(String(cipher.doFinal(bytes, 20, bytes.size - 20), Charsets.UTF_8))
        }.getOrNull()
        val zh = Locale.getDefault().language == "zh"
        val body = preview?.optString("body")?.takeIf { it.isNotBlank() }
            ?: if (zh) "有 Agent 需要你处理" else "An agent needs you"
        val title = preview?.optString("title")?.takeIf { it.isNotBlank() } ?: "Paddock"
        val kind = message.data["kind"].orEmpty()
        val launch = packageManager.getLaunchIntentForPackage(packageName) ?: return
        launch.addFlags(android.content.Intent.FLAG_ACTIVITY_CLEAR_TOP)
        launch.putExtra("google.message_id", message.messageId ?: "paddock-push")
        launch.putExtra("kind", kind)
        val tap = PendingIntent.getActivity(this, kind.hashCode(), launch,
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val manager = getSystemService(NotificationManager::class.java)
        val channel = "paddock_agents"
        val builder = if (Build.VERSION.SDK_INT >= 26) {
            manager.createNotificationChannel(NotificationChannel(
                channel, if (zh) "Agent 通知" else "Agent notifications", NotificationManager.IMPORTANCE_DEFAULT))
            Notification.Builder(this, channel)
        } else {
            Notification.Builder(this).setDefaults(Notification.DEFAULT_SOUND)
        }
        builder.setSmallIcon(android.R.drawable.stat_notify_chat)
            .setContentTitle(title).setContentText(body).setStyle(Notification.BigTextStyle().bigText(body))
            .setContentIntent(tap).setAutoCancel(true)
        message.data["badge"]?.toIntOrNull()?.let { builder.setNumber(it) }
        manager.notify(kind.hashCode(), builder.build())
    }
}

@Synchronized
private fun previewKey(context: Context, id: String, create: Boolean = false): ByteArray? {
    val file = File(context.noBackupFilesDir, "push-" + id)
    if (file.exists()) return file.readBytes().takeIf { it.size == 32 }
    if (!create) return null
    val key = ByteArray(32).also { SecureRandom().nextBytes(it) }
    val atomic = android.util.AtomicFile(file)
    val output = atomic.startWrite()
    try {
        output.write(key)
        atomic.finishWrite(output)
    } catch (error: Exception) {
        atomic.failWrite(output)
        throw error
    }
    return key
}

private fun initializeFirebase(context: Context, config: JSONObject) {
    if (FirebaseApp.getApps(context).isEmpty()) {
        FirebaseApp.initializeApp(context, FirebaseOptions.Builder()
            .setProjectId(config.optString("projectId"))
            .setApplicationId(config.optString("appId"))
            .setApiKey(config.optString("apiKey"))
            .setGcmSenderId(config.optString("senderId"))
            .build())
    }
}
