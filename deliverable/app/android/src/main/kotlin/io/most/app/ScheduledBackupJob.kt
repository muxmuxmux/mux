package io.most.app

import android.app.job.JobParameters
import android.app.job.JobService
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.launch

class ScheduledBackupJob : JobService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private var task: Job? = null

    override fun onStartJob(params: JobParameters): Boolean {
        if (task != null) return false
        task = scope.launch {
            try {
                ScheduledBackup.run(applicationContext, params.extras.getString("schedule_id"))
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                // The next period can retry a local scheduling or persistence failure.
            } finally {
                if (task == currentCoroutineContext()[Job]) {
                    task = null
                    jobFinished(params, false)
                }
            }
        }
        return true
    }

    override fun onStopJob(params: JobParameters): Boolean {
        val running = task
        task = null
        running?.cancel()
        return false
    }

    override fun onDestroy() {
        task = null
        scope.cancel()
        super.onDestroy()
    }
}
