package ru.cryon.app

import android.content.Context
import org.json.JSONObject

/** Transport checkpoints while the embedded backend is unavailable. Each
 * profile owns a separate file; SQLite is the authoritative history. */
class ListeningJournal(context: Context, profile: String) {
    private val preferences = context.getSharedPreferences("listening-outbox-$profile", Context.MODE_PRIVATE)
    private val pending = JSONObject(preferences.getString("events", "{}") ?: "{}")
    init {
        pending.keys().forEach { id ->
            val entry = pending.getJSONObject(id)
            val event = entry.getJSONObject("event")
            if (!terminal(event)) event.put("state", "interrupted").put("sequence", event.optLong("sequence") + 1)
        }
        persist()
    }
    private fun terminal(event: JSONObject) = event.optString("state") in listOf("completed", "skipped", "interrupted")
    private fun persist() { check(preferences.edit().putString("events", pending.toString()).commit()) { "Listening checkpoint not saved" } }
    @Synchronized fun checkpoint(event: JSONObject) {
        val previous = pending.optJSONObject(event.getString("id"))
        val acknowledged = previous?.optLong("ack", -1) ?: -1
        if (previous != null && previous.getJSONObject("event").optLong("sequence") > event.optLong("sequence")) return
        pending.put(event.getString("id"), JSONObject().put("event", JSONObject(event.toString())).put("ack", acknowledged))
        persist()
    }
    fun flush(send: (JSONObject) -> Unit): Boolean {
        val snapshots = synchronized(this) { pending.keys().asSequence().map { pending.getJSONObject(it).getJSONObject("event").let { e -> JSONObject(e.toString()) } }.toList() }
        for (event in snapshots) {
            val id = event.getString("id")
            val sequence = event.optLong("sequence")
            val needed = synchronized(this) { pending.optJSONObject(id)?.optLong("ack", -1)?.let { it < sequence } ?: false }
            if (!needed) continue
            try { send(event) } catch (_: Exception) { return false }
            synchronized(this) {
                val current = pending.optJSONObject(id)
                if (current != null) {
                    current.put("ack", maxOf(current.optLong("ack", -1), sequence))
                    val latest = current.getJSONObject("event")
                    if (terminal(latest) && latest.optLong("sequence") <= sequence) pending.remove(id)
                    persist()
                }
            }
        }
        return true
    }
}
