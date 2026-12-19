package ru.cryon.app

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.net.HttpURLConnection
import java.net.URL

/** Exercises the shipped Android SQLite driver, migration and shared API. */
@RunWith(AndroidJUnit4::class)
class ListeningBackendTest {
    @Test fun cumulativeEventsCollectionsAndReportsSurviveReopen() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val data = File(context.filesDir, "stats-test-${System.nanoTime()}").apply { check(mkdirs()) }
        mobile.Mobile.stop()
        var base = mobile.Mobile.start(data.absolutePath)
        fun call(path: String, method: String = "GET", body: JSONObject? = null): String {
            val c = URL(base + path).openConnection() as HttpURLConnection
            try {
                c.requestMethod = method; c.connectTimeout = 5000; c.readTimeout = 15000
                if (body != null) { c.doOutput = true; c.setRequestProperty("Content-Type", "application/json"); c.outputStream.use { it.write(body.toString().toByteArray()) } }
                check(c.responseCode in 200..299) { "$path: ${c.responseCode} ${c.errorStream?.bufferedReader()?.readText()}" }
                return if (c.responseCode == 204) "" else c.inputStream.bufferedReader().use { it.readText() }
            } finally { c.disconnect() }
        }
        try {
            val track = JSONObject().put("id", "one").put("service", "local").put("title", "Песня")
                .put("artists", JSONArray().put("Артист")).put("genre", "Рок").put("playableKind", "stream")
            val event = JSONObject().put("id", "android-test").put("track", track).put("startedAtMs", System.currentTimeMillis() - 120000)
                .put("heardMs", 29000).put("durationMs", 180000).put("state", "playing").put("offsetMinutes", 420)
            call("/v1/listening/events", "POST", event)
            check(JSONObject(call("/v1/listening/stats")).getInt("plays") == 0)
            event.put("heardMs", 35000).put("state", "completed")
            repeat(2) { call("/v1/listening/events", "POST", event) }
            val stats = JSONObject(call("/v1/listening/stats?offsetMinutes=420"))
            check(stats.getInt("plays") == 1 && stats.getLong("heardMs") == 35000L)
            check(JSONArray(call("/v1/listening/history?search=" + java.net.URLEncoder.encode("песня", "UTF-8"))).length() == 1)
            val definition = JSONObject().put("title", "Проверка").put("match", "all").put("rules", JSONArray()
                .put(JSONObject().put("field", "artist").put("operator", "equals").put("value", "артист"))
                .put(JSONObject().put("field", "favorite_artist").put("operator", "equals").put("value", "0")))
            check(JSONObject(call("/v1/library/smart/preview", "POST", definition)).getInt("count") == 1)
            call("/v1/library/smart", "POST", definition)
            call("/v1/listening/reports", "POST", JSONObject().put("title", "Итог").put("filter", JSONObject()).put("offsetMinutes", 420))
            mobile.Mobile.stop(); base = mobile.Mobile.start(data.absolutePath)
            check(JSONArray(call("/v1/library/smart")).length() == 1)
            check(JSONArray(call("/v1/listening/reports")).getJSONObject(0).getJSONObject("stats").getInt("plays") == 1)
            check(JSONObject(call("/v1/listening/stats")).getLong("heardMs") == 35000L)
        } finally { mobile.Mobile.stop() }
    }
}
