package io.most.app

import android.app.job.JobParameters
import android.app.job.JobService
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.launch

class ScheduledBackupJob : JobService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private data class Running(val generation: String, val registeredInterval: Long, val task: Job)
    private val tasks = mutableMapOf<Int, Running>()

    override fun onStartJob(params: JobParameters): Boolean {
        val id = params.jobId
        if (id != ScheduledBackup.PeriodicJobId && id != ScheduledBackup.FirstJobId) return false
        val generation = params.extras.getString("schedule_id") ?: return false
        val registeredInterval = params.extras.getLong(ScheduledBackup.PeriodicIntervalKey)
        if (id in tasks) return false
        val task = scope.launch(start = CoroutineStart.LAZY) {
            try {
                if (id == ScheduledBackup.PeriodicJobId && registeredInterval != BackupIntervalMillis) {
                    // Android can deliver an old persisted callback before the app opens.
                    ScheduledBackup.reconcileJob(applicationContext)
                } else {
                    io.most.shared.AppBusy.during("backup") {
                        ScheduledBackup.run(applicationContext, generation, id == ScheduledBackup.FirstJobId)
                    }
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                // Registration reconciliation or the next periodic job can recover.
            } finally {
                if (tasks[id]?.task == currentCoroutineContext()[Job]) {
                    tasks.remove(id)
                    jobFinished(params, false)
                }
            }
        }
        tasks[id] = Running(generation, registeredInterval, task)
        task.start()
        return true
    }

    override fun onStopJob(params: JobParameters): Boolean {
        val running = tasks[params.jobId] ?: return false
        if (running.generation != params.extras.getString("schedule_id") ||
            running.registeredInterval != params.extras.getLong(ScheduledBackup.PeriodicIntervalKey)
        ) return false
        tasks.remove(params.jobId)
        running.task.cancel()
        return params.jobId == ScheduledBackup.FirstJobId
    }

    override fun onDestroy() {
        tasks.clear()
        scope.cancel()
        super.onDestroy()
    }
}
