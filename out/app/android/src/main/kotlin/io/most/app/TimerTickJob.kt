package io.most.app

import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.os.Build
import android.util.Log
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** A new wake during a running pass must be observed before the job is finished. */
internal class TimerWakeRequests {
    var generation = 0L
        private set

    private var pendingInThisProcess = false

    fun request() {
        generation++
    }

    fun changedSince(observed: Long): Boolean = generation != observed

    suspend fun drain(tick: suspend () -> Boolean): Boolean {
        var completedTick: Boolean
        do {
            val observed = generation
            completedTick = tick()
        } while (changedSince(observed))
        return completedTick
    }

    fun needsRegistration(hasPendingJob: Boolean): Boolean = !hasPendingJob || !pendingInThisProcess

    fun registered() {
        pendingInThisProcess = true
    }

    fun finished() {
        pendingInThisProcess = false
    }
}

class TimerTickJob : JobService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private var task: Job? = null

    override fun onStartJob(params: JobParameters): Boolean {
        task?.cancel()
        requests.registered()
        task = scope.launch {
            var retry = false
            try {
                retry = !requests.drain { withContext(Dispatchers.IO) { Alarms.tick(applicationContext) } }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (e: Exception) {
                Log.w("most", "Timer job failed", e)
                retry = true
            } finally {
                if (task == coroutineContext[Job]) {
                    task = null
                    // A fresh alarm may replace a backed-off job after this pass is finished.
                    requests.finished()
                    jobFinished(params, retry)
                }
            }
        }
        return true
    }

    override fun onStopJob(params: JobParameters): Boolean {
        val running = task
        task = null
        if (running != null) {
            running.cancel()
            requests.finished()
        }
        return true
    }

    override fun onDestroy() {
        if (task != null) requests.finished()
        task = null
        scope.cancel()
        super.onDestroy()
    }

    companion object {
        private const val Id = 117826
        // Receiver, job callbacks, and clock-rearm handoffs are serialized on main.
        private val requests = TimerWakeRequests()

        internal fun enqueue(context: Context) {
            try {
                schedule(context)
            } catch (e: Exception) {
                Log.w("most", "Could not queue timer job", e)
                runCatching { Alarms.retryHandoff(context) }
                    .onFailure { Log.w("most", "Could not re-arm timer handoff", it) }
            }
        }

        private fun schedule(context: Context) {
            val scheduler = checkNotNull(context.getSystemService(JobScheduler::class.java))
            val service = ComponentName(context, TimerTickJob::class.java)
            requests.request()
            val pending = scheduler.getPendingJob(Id)
            check(pending == null || pending.service == service)
            if (!requests.needsRegistration(pending != null)) return
            fun builder() = JobInfo.Builder(Id, service).setPersisted(true)
            val expedited = Build.VERSION.SDK_INT >= 31 && runCatching {
                scheduler.schedule(builder().setExpedited(true).build()) == JobScheduler.RESULT_SUCCESS
            }.getOrDefault(false)
            if (!expedited) check(scheduler.schedule(builder().build()) == JobScheduler.RESULT_SUCCESS)
            requests.registered()
        }
    }
}
