package ru.cryon.app

import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import mobile.Mobile
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.Executors
import java.util.concurrent.Future

/** OS-scheduled sync uses the Go profile/session boundary; Kotlin never holds tokens. */
class CloudSyncJobService : JobService() {
    private val executor = Executors.newSingleThreadExecutor()
    private var task: Future<*>? = null
    override fun onStartJob(params: JobParameters): Boolean {
        task = executor.submit {
            val retry = runCatching {
                Mobile.setSecretProtector(CloudSecretProtector())
                val base = Mobile.start(filesDir.absolutePath)
                fun rpc(method: String): JSONObject {
                    val connection = URL("$base/api/call").openConnection() as HttpURLConnection
                    try {
                        connection.requestMethod = "POST"
                        connection.connectTimeout = 10000
                        connection.readTimeout = 30000
                        connection.doOutput = true
                        connection.setRequestProperty("Content-Type", "application/json")
                        connection.outputStream.use { it.write(JSONObject().put("method", method).put("args", org.json.JSONArray()).toString().toByteArray()) }
                        val result = JSONObject(connection.inputStream.bufferedReader().use { it.readText() })
                        check(result.optBoolean("ok")) { result.optString("error") }
                        return result
                    } finally { connection.disconnect() }
                }
                if (!rpc("CloudActiveProfile").getJSONObject("result").getBoolean("guest")) rpc("CloudSyncOnce")
            }.isFailure
            jobFinished(params, retry)
        }
        return true
    }
    override fun onStopJob(params: JobParameters): Boolean { task?.cancel(true); return true }
    override fun onDestroy() { executor.shutdownNow(); super.onDestroy() }
    companion object {
        private const val JOB_ID = 0x435359
        fun schedule(context: Context) {
            val scheduler = context.getSystemService(Context.JOB_SCHEDULER_SERVICE) as JobScheduler
            if (scheduler.getPendingJob(JOB_ID) == null) {
                scheduler.schedule(JobInfo.Builder(JOB_ID, ComponentName(context, CloudSyncJobService::class.java))
                    .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                    .setPersisted(true).setPeriodic(15 * 60 * 1000L).build())
            }
        }
    }
}
