package io.most.app

import android.content.Context
import android.content.pm.ApplicationInfo
import android.os.SystemClock
import android.provider.Settings
import android.util.AtomicFile
import io.most.shared.AppUpdatePolicy
import io.most.shared.AppUpdates
import io.most.shared.ManagedUpdateComputer
import io.most.shared.ManagedUpdateEnrollment
import io.most.shared.rethrowCancellation
import java.io.File
import java.io.FileNotFoundException
import java.io.PrintWriter
import java.io.RandomAccessFile
import java.security.MessageDigest
import java.time.Instant
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/** The app and the managed operator share the app's commit gate. Android still owns APK installation. */
internal object AndroidManagedCutover {
    private val gate = Mutex()
    private val json = Json { ignoreUnknownKeys = false }
    private val enrolled = MutableStateFlow<Enrollment?>(null)
    private val computerState = MutableStateFlow(ManagedUpdateComputer())
    private var prepared: Prepared? = null // serialized by gate; never survives a service epoch
    private const val MAX_PRIVATE_RECORD = 48 * 1024
    private const val MAX_RECENT_LOG = 245_000

    @Serializable
    private data class Enrollment(val id: String, val publicKey: String)

    private data class Prepared(
        val enrollment: String,
        val epoch: String,
        val target: CutoverTarget,
        val key: String,
        val baseline: ManagedCutoverSample,
        val expiresUptimeMs: Long,
    ) {
        fun matches(request: CutoverRequest): Boolean = enrollment == request.enrollment && epoch == request.epoch &&
            target == request.target && SystemClock.elapsedRealtime() < expiresUptimeMs
    }

    @Serializable
    private data class Grant(
        val enrollment: String,
        val priorEpoch: String,
        val target: CutoverTarget,
        val key: String,
        val baseline: ManagedCutoverSample,
        val boot: Int,
        val createdUptimeMs: Long,
    ) {
        fun current(boot: Int, uptime: Long): Boolean = this.boot == boot &&
            createdUptimeMs in 0..uptime && uptime - createdUptimeMs < MANAGED_CUTOVER_READBACK_SECONDS * 1000
    }

    suspend fun initialize(context: Context) = gate.withLock {
        if (!eligible(context)) return@withLock
        refreshEnrollment(context)
        AppUpdates.managedEnrollment.value = object : ManagedUpdateEnrollment {
            override val computer = computerState
            override suspend fun enroll(publicKey: String): Boolean = withContext(Dispatchers.IO) {
                val public = cutoverPublicKey(publicKey) ?: return@withContext false
                gate.withLock {
                    try {
                        if (!eligible(context) || enrollment(context) != null) return@withLock false
                        clearGrant(context)
                        val next = Enrollment(newCutoverNonce(), publicKey)
                        write(enrollmentFile(context), json.encodeToString(Enrollment.serializer(), next))
                        computerState.value = ManagedUpdateComputer(true, cutoverFingerprint(public), next.id)
                        enrolled.value = next
                        true
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        false
                    }
                }
            }

            override suspend fun remove(): Boolean = withContext(Dispatchers.IO) {
                gate.withLock {
                    try {
                        // Removing consent from the UI invalidates later requests immediately.
                        enrolled.value = null
                        computerState.value = ManagedUpdateComputer()
                        prepared = null
                        enrollmentFile(context).delete()
                        clearGrant(context)
                        check(enrollment(context) == null)
                        true
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        refreshEnrollment(context)
                        false
                    }
                }
            }
        }
    }

    /** Retire expired private proofs on the existing update tick. No independent wake or polling. */
    suspend fun retireExpiredGrant(context: Context): Unit = gate.withLock {
        if (prepared?.expiresUptimeMs?.let { SystemClock.elapsedRealtime() >= it } == true) prepared = null
        if (grantFile(context).baseFile.exists()) {
            val owner = enrollment(context)
            if (owner == null) clearGrant(context) else activeGrant(context, owner.id)
        }
        Unit
    }

    /** Called on IO by either GitHub install entry. A valid managed grant covers both. */
    suspend fun installFromGitHub(context: Context, install: () -> Boolean): Boolean = gate.withLock {
        // The default GitHub route has no managed grant file. A damaged enrollment alone
        // does not prevent updates; an unreadable concurrent grant fails closed.
        if (grantFile(context).baseFile.exists()) {
            val owner = enrollment(context)
            if (owner != null && activeGrant(context, owner.id) != null) return@withLock false
        }
        install()
    }

    class Endpoint(private val context: Context, scope: CoroutineScope) {
        private data class Epoch(val id: String, val unix: Long, val uptime: Long) {
            fun now(): Long = unix + (SystemClock.elapsedRealtime() - uptime) / 1000
        }

        @Volatile private var epoch: Epoch? = null
        private val requests = Channel<Call>(capacity = 1)
        private val monitor = Any()
        // The worker authenticates before consuming a nonce. The bound never drops a fresh nonce.
        private val used = CutoverNonces()
        private var pending: Call? = null
        private var verified: CutoverVerifiedReceipt? = null

        init {
            scope.launch(Dispatchers.IO) {
                try { initialize(context) } catch (e: Exception) { e.rethrowCancellation() }
                epoch = Epoch(newCutoverNonce(), currentSeconds(), SystemClock.elapsedRealtime())
                for (call in requests) {
                    val result = try {
                        handle(call)
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        CutoverReply("unavailable", call.request.nonce, "unready")
                    }
                    synchronized(monitor) {
                        if (pending === call) call.reply = result
                    }
                }
            }
        }

        /** Android invokes Service.dump on the main handler. It never authenticates, hashes, or reads disk here. */
        fun dump(args: Array<out String>, writer: PrintWriter) {
            if (args.size !in 2..4 || args[0] != MANAGED_CUTOVER_PROTOCOL) return
            val serviceEpoch = epoch ?: return
            val owner = enrolled.value ?: return
            if (args.size == 2 && args[1] == "hello") {
                val info = buildJsonObject {
                    put("status", "hello")
                    put("epoch", serviceEpoch.id)
                    put("enrollment", owner.id)
                }
                writer.println(MANAGED_CUTOVER_PREFIX + info)
                return
            }
            if (args.size != 4 || args[1] != "request") return
            val request = CutoverRequest.parse(args[2], args[3]) ?: return
            val response = synchronized(monitor) { accept(request, args[2], args[3], serviceEpoch, owner.id) }
            writer.println(MANAGED_CUTOVER_PREFIX + json.encodeToString(CutoverReply.serializer(), response))
        }

        private fun accept(request: CutoverRequest, payload: String, signature: String, epoch: Epoch, owner: String): CutoverReply {
            val now = epoch.now()
            val current = pending
            if (request.epoch != epoch.id || request.enrollment != owner || !request.fresh(now)) {
                return CutoverReply("unavailable", request.nonce, "expired")
            }
            if (current != null && current.request.fresh(now)) {
                if (current.payload != payload || current.signature != signature) {
                    return CutoverReply("held", request.nonce, "busy")
                }
                val reply = current.reply ?: return CutoverReply("pending", request.nonce)
                pending = null
                if (reply.status == "verified") {
                    verified = CutoverVerifiedReceipt(current.request, current.payload, current.signature, reply)
                }
                return reply
            }
            verified = verified?.takeIf { it.fresh(now) }
            verified?.replay(now, epoch.id, owner, payload, signature)?.let { return it }
            if (!used.available(request.nonce, now)) return CutoverReply("unavailable", request.nonce, "expired")
            val call = Call(request, payload, signature)
            if (!requests.trySend(call).isSuccess) return CutoverReply("held", request.nonce, "busy")
            pending = call
            return CutoverReply("pending", request.nonce)
        }

        private suspend fun handle(call: Call): CutoverReply = gate.withLock {
            val request = call.request
            val serviceEpoch = epoch ?: return@withLock CutoverReply("unavailable", request.nonce, "expired")
            val owner = enrollment(context)
            val key = owner?.let { cutoverPublicKey(it.publicKey) }
            if (owner == null || key == null || owner.id != request.enrollment || !request.signedBy(key)) {
                return@withLock CutoverReply("unavailable", request.nonce, "binding")
            }
            synchronized(monitor) {
                if (pending !== call || !used.claim(request, serviceEpoch.now())) {
                    return@withLock CutoverReply("unavailable", request.nonce, "expired")
                }
            }
            respond(context, request) {
                synchronized(monitor) { pending === call && request.fresh(serviceEpoch.now()) }
            }
        }
    }

    private class Call(val request: CutoverRequest, val payload: String, val signature: String) {
        var reply: CutoverReply? = null
    }

    private fun success(request: CutoverRequest, status: String, state: ManagedCutoverSample, commitBefore: Long? = null) =
        CutoverReply(status, request.nonce, store = state.store, graph = state.graph,
            connected_bridges = state.connected_bridges.size, connected_mail = state.connected_mail.size,
            commit_before = commitBefore)

    private suspend fun respond(context: Context, req: CutoverRequest, stillFresh: () -> Boolean): CutoverReply {
        fun hold(reason: String) = CutoverReply("held", req.nonce, reason)
        val installed = installedApk(context) ?: return hold("binding")
        val grant = activeGrant(context, req.enrollment)
        if (req.verb == ManagedCutoverVerb.Postflight) {
            if (installed != req.target.candidate) return hold("binding")
            if (grant == null) return hold("expired")
            if (grant.target != req.target || grant.priorEpoch == req.epoch) return hold("binding")
            val current = sample(grant.key) ?: return hold("unready")
            val prior = grant.baseline
            if (current.store != prior.store || current.graph != prior.graph || current.configured != prior.configured) return hold("identity")
            if (!current.preserves(prior) || current.startup_recovered) return hold("unready")
            if (AndroidAppUpdate.conditions(context).jobs.isNotEmpty()) return hold("busy")
            currentCoroutineContext().ensureActive()
            if (!stillFresh()) return hold("expired")
            clearGrant(context)
            return success(req, "verified", current)
        }
        if (installed != req.target.prior) return hold("binding")
        if (req.verb == ManagedCutoverVerb.Cancel) {
            if (grant == null || grant.target != req.target) return hold("binding")
            currentCoroutineContext().ensureActive()
            if (!stillFresh()) return hold("expired")
            clearGrant(context)
            return CutoverReply("cancelled", req.nonce)
        }
        // The shell's owned staging session is checked by the operator. These are all sessions
        // owned by the app itself, including ones awaiting Android's confirmation after a restart.
        if (grant != null || context.packageManager.packageInstaller.mySessions.isNotEmpty()) return hold("conflict")
        val preflight = req.verb == ManagedCutoverVerb.Preflight
        val before = if (preflight) null else (prepared?.takeIf { it.matches(req) } ?: return hold("binding"))
        val key = before?.key ?: newCutoverNonce()
        val current = sample(key) ?: return hold("unready")
        if (before != null && !current.preserves(before.baseline)) return hold("identity")
        if (current.unsettled != 0 || current.in_flight != 0 || !quiet(context)) return hold("busy")
        val now = System.currentTimeMillis()
        currentCoroutineContext().ensureActive()
        if (!req.fresh(now / 1000) || !stillFresh()) return hold("expired")
        if (preflight) {
            prepared = Prepared(req.enrollment, req.epoch, req.target, key, current, SystemClock.elapsedRealtime() + 300_000L)
            return success(req, "ready", current)
        }
        val created = Grant(req.enrollment, req.epoch, req.target, key, current, bootCount(context), SystemClock.elapsedRealtime())
        write(grantFile(context), json.encodeToString(Grant.serializer(), created))
        prepared = null
        return success(req, "granted", current, now / 1000 + MANAGED_CUTOVER_COMMIT_SECONDS)
    }

    private fun quiet(context: Context): Boolean {
        val now = AndroidAppUpdate.conditions(context)
        if (now.callActive || now.recording || now.sendsInFlight != 0 || now.jobs.isNotEmpty()) return false
        if (ScheduledBackup.get(context)?.pendingWrite == true) return false
        return !recentCutoverTraffic(context.filesDir.resolve("most/logs/most.log"), currentSeconds())
    }

    internal fun recentCutoverTraffic(file: File, now: Long): Boolean {
        val lines = RandomAccessFile(file, "r").use { reader ->
            val length = reader.length()
            val skip = (length - MAX_RECENT_LOG).coerceAtLeast(0)
            reader.seek(skip)
            val bytes = ByteArray((length - skip).toInt()).also(reader::readFully)
            val tail = bytes.decodeToString()
            if (skip > 0) tail.substringAfter('\n', "") else tail
        }
        return lines.lineSequence().any { line ->
            val row = runCatching { json.parseToJsonElement(line).jsonObject }.getOrNull() ?: return@any false
            val time = row["time"]?.jsonPrimitive?.contentOrNull ?: return@any false
            val whenSeconds = runCatching { Instant.parse(time).epochSecond }.getOrNull() ?: return@any false
            if (whenSeconds !in (now - 120)..(now + 5)) return@any false
            val message = row["message"]?.jsonPrimitive?.contentOrNull.orEmpty()
            val passive = message in passiveLocalSend || (row["network"]?.jsonPrimitive?.contentOrNull == "localsend" &&
                message in setOf("LocalSend on", "LocalSend off"))
            recentWork.containsMatchIn(message) || (!passive && line.contains("localsend", ignoreCase = true))
        }
    }

    private val recentWork = Regex(
        "^(?:Broadcast step (?:queued|started)|Sending (?:multi-send|broadcast)|DM provisioned for multi-send|Explicit multi-send retry queued)|" +
            "(?:backup write started|photo download started|resuming google photos downloads|provider archive download started)",
        RegexOption.IGNORE_CASE,
    )
    private val passiveLocalSend = setOf(
        "LocalSend health checks follow the app", "LocalSend Wi-Fi link changed", "LocalSend network changed; rejoining discovery",
        "LocalSend discovery rejoined", "LocalSend discovery was quiet; rejoined and announcing",
    )

    private fun sample(key: String): ManagedCutoverSample? {
        if (!AndroidCore.isOpenForManagedCutover()) return null
        if (!cutoverHexPattern.matches(key)) return null
        val bytes = ByteArray(32) { index -> key.substring(index * 2, index * 2 + 2).toInt(16).toByte() }
        val raw = try {
            MostNative.managedCutover(bytes)
        } catch (_: LinkageError) {
            return null
        } finally {
            bytes.fill(0)
        } ?: return null
        return json.decodeFromString(ManagedCutoverSample.serializer(), raw.decodeToString()).takeIf { it.valid() }
    }

    private fun installedApk(context: Context): CutoverApk? {
        val installed = AndroidAppUpdate.installedIdentity(context)
        if (!AppUpdatePolicy.officialDirectPackage(installed) || installed.versionCode != BuildConfig.VERSION_CODE.toLong() || !eligible(context)) return null
        val packageFile = File(context.applicationInfo.sourceDir)
        val length = packageFile.length()
        val modified = packageFile.lastModified()
        if (length <= 0 || modified <= 0) return null
        val hash = MessageDigest.getInstance("SHA-256")
        packageFile.inputStream().buffered().use { stream ->
            val buffer = ByteArray(128 * 1024)
            while (true) {
                val count = stream.read(buffer)
                if (count < 0) break
                hash.update(buffer, 0, count)
            }
        }
        if (packageFile.length() != length || packageFile.lastModified() != modified || AndroidAppUpdate.installedIdentity(context) != installed) return null
        return CutoverApk(installed.versionCode, cutoverHex(hash.digest()))
    }

    private fun eligible(context: Context): Boolean = BuildConfig.DIRECT_EDITION &&
        context.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE == 0 &&
        AppUpdatePolicy.officialDirectPackage(AndroidAppUpdate.installedIdentity(context))

    private fun refreshEnrollment(context: Context) {
        val record = runCatching { enrollment(context) }
        val state = record.getOrNull()
        val key = state?.let { cutoverPublicKey(it.publicKey) }
        enrolled.value = state?.takeIf { key != null && cutoverHexPattern.matches(it.id) }
        val valid = enrolled.value
        computerState.value = when {
            valid != null && key != null -> ManagedUpdateComputer(true, cutoverFingerprint(key), valid.id)
            state != null || record.isFailure -> ManagedUpdateComputer(enrolled = true)
            else -> ManagedUpdateComputer()
        }
    }

    private fun activeGrant(context: Context, enrollment: String): Grant? {
        val file = grantFile(context)
        val record = read(file)?.let { json.decodeFromString(Grant.serializer(), it) } ?: return null
        if (record.enrollment == enrollment && record.current(bootCount(context), SystemClock.elapsedRealtime())) return record
        clearGrant(context)
        return null
    }

    private fun clearGrant(context: Context) {
        val file = grantFile(context)
        file.delete()
        check(read(file) == null)
    }

    private fun enrollment(context: Context): Enrollment? = read(enrollmentFile(context))?.let { json.decodeFromString(Enrollment.serializer(), it) }
    private fun grantFile(context: Context) = AtomicFile(context.noBackupFilesDir.resolve("managed-cutover-grant.json"))
    private fun enrollmentFile(context: Context) = AtomicFile(context.noBackupFilesDir.resolve("managed-cutover-enrollment.json"))

    private fun read(file: AtomicFile): String? = try {
        file.openRead().use { input ->
            val bytes = ByteArray(MAX_PRIVATE_RECORD + 1)
            var read = 0
            while (read < bytes.size) {
                val count = input.read(bytes, read, bytes.size - read)
                if (count < 0) break
                read += count
            }
            check(read <= MAX_PRIVATE_RECORD)
            bytes.decodeToString(endIndex = read)
        }
    } catch (e: FileNotFoundException) {
        if (file.baseFile.exists()) throw e
        null
    }

    private fun write(file: AtomicFile, data: String) {
        val bytes = data.encodeToByteArray()
        check(bytes.size <= MAX_PRIVATE_RECORD)
        val stream = file.startWrite()
        try {
            stream.write(bytes)
            file.finishWrite(stream)
        } catch (e: Exception) {
            file.failWrite(stream)
            throw e
        }
        // Some platform versions report a failed rename in logs instead of throwing.
        check(read(file) == data)
    }

    private fun bootCount(context: Context): Int = Settings.Global.getInt(context.contentResolver, Settings.Global.BOOT_COUNT)
    private fun currentSeconds(): Long = System.currentTimeMillis() / 1000
}
