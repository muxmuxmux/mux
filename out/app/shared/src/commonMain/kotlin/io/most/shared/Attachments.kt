package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.builtins.nullable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// The composer's attachment, emoji and voice buttons and their sheets (views.md "Attachments and
// emoji"). Screens add them with one call to ComposerMediaButtons.

suspend fun Api.sendLocation(conversationId: Long, lat: Double, lng: Double, name: String = "",
    profileId: String? = null, accountId: String? = null): Item =
    client.request("channel.send_location", buildJsonObject {
        put("conversation_id", conversationId); put("lat", lat); put("lng", lng); put("name", name)
        profileId?.let { put("profile_id", it) }
        accountId?.let { put("account_id", it) }
    })

suspend fun Api.recentStickers(): List<Item> = client.request("media.recent_stickers", buildJsonObject { put("limit", 48) })

/** The kinds nearly every chat network takes, for a composer whose network's own list is unknown. */
val CommonMedia = MediaFeatures(kinds = mapOf("image" to MediaKind(), "video" to MediaKind(), "file" to MediaKind()))

/**
 * What a composer offers for its target (views.md "Composer"): the chat's own media when they list
 * any, else [network]'s 1:1 media, else [CommonMedia]; an unknown or empty list never leaves the
 * composer with emoji alone. Null only for a conversation the core says takes no files (an email or
 * GitHub thread).
 */
fun composerMedia(features: ChatFeatures, network: MediaFeatures? = null): MediaFeatures? {
    if (features.known && !features.attachable) return null
    return features.media?.takeIf { it.offersAny } ?: network?.takeIf { it.offersAny } ?: CommonMedia
}

/** The media for a reply target: an existing chat's own (with [loaded] its features), or a "new chat" network's. */
fun composerMedia(target: ReplyTarget, loaded: (Long) -> ChatFeatures): MediaFeatures? = when (target) {
    is ReplyTarget.Existing -> composerMedia(loaded(target.channel.id))
    is ReplyTarget.New -> composerMedia(ChatFeatures.Unknown, target.option.media)
    is ReplyTarget.Email -> null
}

/** The kind a picked file is sent as, or null when the network takes none that fits. */
fun sendKind(source: PickSource, file: PickedFile, media: MediaFeatures): String? {
    val m = file.mime
    fun ok(kind: String) = media.kinds[kind]?.let {
        it.takes(m) || it.mimeTypes.isEmpty() || (media.localPreparation && it.canFit(kind) && m != "image/gif")
    } == true
    return when (source) {
        PickSource.Camera -> "image".takeIf { ok(it) }
        PickSource.Gallery -> when {
            m == "image/gif" && ok("gif") -> "gif"
            m.startsWith("video/") -> "video".takeIf { ok(it) }
            m.startsWith("image/") -> "image".takeIf { ok(it) }
            else -> "file".takeIf { ok(it) }
        } ?: "file".takeIf { !media.localPreparation && ok(it) }
        PickSource.File, PickSource.Contact, PickSource.Event -> "file".takeIf { media.kinds.containsKey(it) }
    }
}

internal data class GalleryAttachment(val file: PickedFile, val kind: String, val captions: Boolean)

internal data class GallerySubmission(val submitted: Int, val error: String?)

internal suspend fun Api.sendGallerySelection(
    conversationId: Long,
    files: List<GalleryAttachment>,
    caption: String,
    replyTo: String?,
    profileId: String? = null,
    captionLast: Boolean = false,
): GallerySubmission {
    // The mux assistant takes the caption as its instruction, so it follows every file there.
    val captionIndex = if (captionLast) files.indexOfLast { it.captions } else files.indexOfFirst { it.captions }
    var submitted = 0
    var firstError: String? = null
    for ((index, attachment) in files.withIndex()) {
        val error = runAction {
            val item = sendMedia(conversationId, attachment.kind, attachment.file,
                caption = caption.takeIf { index == captionIndex }.orEmpty(),
                replyTo = replyTo.takeIf { index == 0 }, profileId = profileId)
            if (item.chatSendProfileId.isBlank() && item.sendStatus in setOf("failed", "uncertain")) {
                throw CoreError(item.sendError.ifBlank { "Couldn’t confirm a file submission" })
            }
        }
        if (error == null) submitted++ else if (firstError == null) firstError = error
    }
    return GallerySubmission(submitted, firstError?.let { "Submitted $submitted of ${files.size} files. $it" })
}

private fun formatDuration(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    return "${s / 60}:${(s % 60).toString().padStart(2, '0')}"
}

internal data class SharedAttachments(val attachments: List<GalleryAttachment>, val error: String?)

/** Which shared files a route takes, and why the rest are left out (views.md "Sharing to mux"). */
internal fun sharedAttachments(files: List<PickedFile>, media: MediaFeatures?): SharedAttachments {
    if (files.isEmpty()) return SharedAttachments(emptyList(), null)
    if (media == null || media.kinds.isEmpty()) {
        return SharedAttachments(emptyList(), "This chat doesn’t take files, so the shared ${if (files.size == 1) "file was" else "files were"} not attached")
    }
    val taken = files.mapNotNull { file ->
        sendKind(PickSource.Gallery, file, media)?.let { GalleryAttachment(file, it, media.kinds[it]?.caption == true) }
    }
    val left = files.size - taken.size
    val error = when {
        left == 0 -> null
        files.size == 1 -> "This chat doesn’t take this kind of file, so it was not attached"
        else -> "This chat doesn’t take $left of the ${files.size} shared files, so ${if (left == 1) "it was" else "they were"} not attached"
    }
    return SharedAttachments(taken, error)
}

private sealed interface Pending {
    data class Location(val destination: ComposerLocationDestination) : Pending
    data object Event : Pending
    data object Emoji : Pending
}

private data class ComposerLocationDestination(
    val conversationId: Long?, val route: ComposerAttachmentRoute?, val profileId: String, val activeProfile: String,
    val accessRevision: Int,
)

/**
 * The attachment, emoji and microphone buttons of a composer, with every sheet and dialog they open.
 * [media] is what to offer (see [composerMedia]); null leaves only the emoji button. A chat not
 * started yet has no [conversationId] but a [startConversation], which runs when the user taps Send
 * in the composer or an action sheet (views.md "Reply channel").
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ComposerMediaButtons(
    api: Api,
    conversationId: Long?,
    media: MediaFeatures?,
    onInsertText: (String) -> Unit,
    replyTo: () -> String? = { null },
    onSent: () -> Unit = {},
    onError: (String?) -> Unit,
    startConversation: (suspend () -> Long)? = null,
    /** Mux AI receives the text after its files have been stored. */
    textAfterFiles: Boolean = false,
    supportsSeparateText: Boolean = false,
    onAttachmentSent: ((String?, Boolean) -> Unit)? = null,
    /** For Talk mode: a group chat says who is speaking; the mux assistant's replies stream (talk-mode.md). */
    talkGroup: Boolean = false,
    talkMux: Boolean = false,
    /** The destination key ("c:<id>", "p:<id>") whose shared files this composer takes (views.md "Sharing to mux"). */
    shareKey: String? = null,
    /** False while the chat's features are still loading, so shared files wait for the real ones. */
    mediaKnown: Boolean = true,
    immediatePreview: Boolean = false,
    immediateQuote: () -> Item? = { null },
    onImmediatePreview: (String?) -> Unit = {},
    restoreImmediateQuote: (String?) -> Unit = {},
) {
    val scope = rememberCoroutineScope()
    val profiles = LocalProfiles.current
    val profileId = profiles?.scopeId
    val draftProfile = profiles?.active ?: GlobalProfileId
    val attachmentDraft = LocalComposerAttachments.current
    val currentDraft by rememberUpdatedState(attachmentDraft)
    var pickerOwner by remember { mutableStateOf<ComposerAttachments?>(null) }
    var cameraCapture by rememberSaveable(stateSaver = jsonSaver(ComposerCameraCapture.serializer().nullable)) {
        mutableStateOf<ComposerCameraCapture?>(null)
    }
    var awaitingGalleryBatch by remember { mutableStateOf(false) }
    var sheet by remember { mutableStateOf(false) }
    var pending by remember(attachmentDraft) { mutableStateOf<Pending?>(null) }
    var sending by remember { mutableStateOf(false) }
    val canSend = conversationId != null || startConversation != null
    val canAttach = canSend && media != null && media.offersAny
    val offered = media
    @Suppress("NAME_SHADOWING") val media = media ?: MediaFeatures()
    val currentMedia by rememberUpdatedState(offered?.takeIf { canAttach && mediaKnown })
    val deviceLocation = platformCapabilities.deviceSources
    val locationChoices = locationOptions(offered?.takeIf { canAttach && mediaKnown }, deviceLocation)
    val locationAccess = rememberMapLocationAccess(api, enabled = locationChoices.isNotEmpty(), protectSources = true)
    val locationDestination = ComposerLocationDestination(conversationId, attachmentDraft?.route,
        profileId ?: EverythingProfileId, draftProfile, locationAccess.value)
    val currentLocationDestination by rememberUpdatedState(locationDestination)
    val locationActive = LocalScreenActive.current
    val locationActiveNow by rememberUpdatedState(locationActive)
    var locationError by remember(locationDestination) { mutableStateOf<String?>(null) }
    val pendingLocation = pending as? Pending.Location
    LaunchedEffect(pendingLocation, locationDestination, locationActive, locationChoices) {
        if (pendingLocation != null && (pendingLocation.destination != locationDestination || !locationActive || locationChoices.isEmpty())) {
            pending = null
        }
    }
    OnAppBackground { if (pending is Pending.Location) pending = null }
    val currentFileEnabled by rememberUpdatedState(attachmentDraft != null && canAttach && !sending)
    val currentAccept by rememberUpdatedState(onAttachmentSent)
    val currentSent by rememberUpdatedState(onSent)

    suspend fun submitFiles(files: List<ComposerAttachment>, text: String): ComposerAttachmentResult {
        val draft = attachmentDraft ?: return ComposerAttachmentResult(error = "The selected chat changed.")
        val verified = currentMedia ?: return ComposerAttachmentResult(error = "This chat’s attachment permissions aren’t ready.")
        val entries = files.map { entry ->
            val capabilities = verified.kinds[entry.kind]
            if (capabilities == null || sendKind(entry.source, entry.file, verified) != entry.kind)
                return ComposerAttachmentResult(error = "This chat doesn’t take ${entry.file.name}.")
            entry to capabilities
        }
        if (text.isNotEmpty() && (textAfterFiles || entries.none { it.second.caption }) && !supportsSeparateText)
            return ComposerAttachmentResult(error = "This chat doesn’t take accompanying messages. Remove the text or choose an attachment that takes a caption.")
        fun current(): Boolean = draft.submit != null && currentDraft === draft && currentMedia == verified &&
            (profiles?.active ?: GlobalProfileId) == draftProfile && profiles?.scopeId == profileId
        if (!current()) return ComposerAttachmentResult(error = "The selected chat changed.")
        val reply = replyTo()
        val destination = conversationId ?: draft.startedConversationId ?: try {
            val started = startConversation?.invoke() ?: return ComposerAttachmentResult(error = "This chat can’t be opened.")
            if (started <= 0) return ComposerAttachmentResult(error = "This chat can’t be opened.")
            draft.bindStartedConversation(started)
            started
        } catch (e: Exception) {
            e.rethrowCancellation()
            return ComposerAttachmentResult(error = e.message ?: "This chat couldn’t be opened.")
        }
        val previews = api.immediateChatSends
        val attempts = mutableMapOf<Long, ImmediateChatSend>()
        val dispatching = mutableSetOf<String>()
        val finished = mutableSetOf<String>()
        val route = draft.route?.account?.takeIf { draft.previewSubmission && immediatePreview && conversationId != null }?.let {
            ImmediateChatRoute(destination, it, profileId ?: EverythingProfileId)
        }
        if (route != null) {
            val captionIndex = if (textAfterFiles || text.isEmpty()) -1 else entries.indexOfFirst { it.second.caption }
            val quoteSummary = immediateQuote()?.takeIf { it.nativeId == reply }?.summary
            try {
                entries.forEachIndexed { index, (entry, _) ->
                    attempts[entry.id] = previews.add(route, text.takeIf { index == captionIndex }.orEmpty(),
                        entry.file, quoteSummary.takeIf { index == 0 })
                }
                if (text.isNotEmpty() && captionIndex < 0) attempts[0] = previews.add(route, text)
            } catch (e: CoreError) {
                attempts.values.forEach(previews::remove)
                return ComposerAttachmentResult(error = e.message, quote = reply)
            }
            onImmediatePreview(reply)
        }

        suspend fun submitAttempt(attempt: ImmediateChatSend?, send: suspend (() -> Unit) -> Item): Item {
            return try {
                send { attempt?.let { dispatching.add(it.id) } }.also { item ->
                    attempt?.let { previews.acknowledged(it, item); finished.add(it.id) }
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                attempt?.let {
                    if ((e as? CoreError)?.code == NotQueued) previews.rejected(it, e.message.orEmpty())
                    else previews.unconfirmed(it)
                    finished.add(it.id)
                }
                throw e
            }
        }

        suspend fun sendBatch(): ComposerAttachmentResult =
            submitComposerAttachments(destination, entries, text, reply, textAfterFiles, ::current,
                sendFile = { entry, caption, quoted ->
                    val sendFile: suspend () -> Item = {
                        val attempt = attempts[entry.id]
                        submitAttempt(attempt) { started ->
                            api.sendMedia(destination, entry.kind, entry.file, caption, quoted, profileId,
                                stillCurrent = ::current, immediate = attempt, onDispatch = started)
                        }
                    }
                    entry.clipboard?.send(sendFile) ?: sendFile()
                },
                sendText = { body ->
                    val attempt = attempts[0]
                    submitAttempt(attempt) { started ->
                        started()
                        api.sendMessage(destination, body, profileId = profileId, immediate = attempt)
                    }
                },
                onAccepted = { if (route == null) draft.remove(it.id) else it.clipboard?.discard() },
                onUnconfirmed = { if (route == null) draft.markUnconfirmed(it.id) })
        val result = try {
            if (route == null) sendBatch() else previews.submitInOrder(route, ::sendBatch)
        } finally {
            attempts.values.filter { it.id !in finished }.forEach {
                if (it.id in dispatching) previews.unconfirmed(it) else previews.remove(it)
            }
        }
        if (currentDraft === draft && result.accepted > 0) {
            currentAccept?.invoke(reply.takeIf { route == null }, result.textItem != null) ?: currentSent()
        }
        return result
    }
    DisposableEffect(attachmentDraft) {
        onDispose { attachmentDraft?.submit = null }
    }
    androidx.compose.runtime.SideEffect {
        attachmentDraft?.submit = if (canAttach && mediaKnown) ::submitFiles else null
        attachmentDraft?.immediate = immediatePreview && conversationId != null && attachmentDraft?.route?.chat == conversationId
        attachmentDraft?.restoreQuote = restoreImmediateQuote
    }

    // The inline voice panel (views.md "Voice"). Switching the chat or the Send channel discards it.
    val recorder = rememberVoiceRecorder()
    var voice by remember { mutableStateOf<VoiceSession?>(null) }
    var voiceDraft by remember { mutableStateOf<VoiceDraft?>(null) }
    var voiceModel by remember { mutableStateOf(false) }
    // The composer's draft: the transcript goes in at the cursor and Send text is its Send.
    val voiceHost = LocalComposerVoice.current
    val voiceOpen = voice?.let { it.phase != VoicePhase.Closed } == true
    LaunchedEffect(voiceOpen) {
        voiceHost?.active?.value = voiceOpen
        if (!voiceOpen) {
            // A recording that could not start says why.
            voice?.error?.let { onError(it) }
            voice = null
            voiceDraft = null
        }
    }
    val floating = LocalFloatingMuxAI.current
    var talk by remember { mutableStateOf(TalkLaunch.take(conversationId)) }
    var listeningProfile by remember(conversationId) { mutableStateOf<String?>(null) }

    fun muxTalkProfile(): String? {
        if (!talkMux) return null
        if (floating != null) return floating.activeTalkProfile()
        return FloatingMuxAIPage.profile.value?.takeIf { FloatingMuxAIPage.foreground.value && !IncognitoState.on }
    }

    fun muxTalkFailure(message: String) {
        talk = false
        listeningProfile = null
        if (floating != null) floating.state.finishTalkWithError(message) else onError(message)
    }

    fun startMuxTalk() {
        val active = muxTalkProfile()
        if (active == null || !recorder.available) {
            floating?.state?.stopTalk()
            return
        }
        if (talk) return
        if (recorder.captureInProgress || voice != null || AppBusy.kinds().any { it == "Talk" || it == "voice note" }) {
            muxTalkFailure("The microphone is already in use.")
            return
        }
        api.itemTextState.prepareTalkAudio()
        listeningProfile = active
        talk = true
    }

    val floatingTalk = floating?.state?.talkRequest ?: 0
    LaunchedEffect(floatingTalk, talkMux) {
        if (floatingTalk > 0 && talkMux && floating != null && floating.state.takeTalk(floating.profileId)) startMuxTalk()
    }
    var talkFor by remember { mutableStateOf(conversationId) }
    // Without a recorder (desktop) there is no talk area, so the composer stays as it is.
    LaunchedEffect(talk) { voiceHost?.talk?.value = talk && recorder.available }
    LaunchedEffect(conversationId) {
        voice?.close()
        voice = null
        // Switching the chat or the Send channel leaves Talk mode, unless it was opened in it.
        if (talkFor != conversationId) {
            talkFor = conversationId
            talk = TalkLaunch.take(conversationId)
        }
    }
    androidx.compose.runtime.DisposableEffect(Unit) {
        onDispose {
            voice?.close()
            voiceHost?.active?.value = false
            voiceHost?.talk?.value = false
        }
    }

    fun addFiles(owner: ComposerAttachments?, source: PickSource, files: List<PickedFile>): Boolean {
        if (files.isEmpty()) return false
        if (owner == null || owner !== currentDraft || !currentFileEnabled || owner.busy) {
            onError("The chat changed. Select the files again.")
            return false
        }
        val route = currentMedia ?: offered
        val picked = files.map { file -> file to route?.let { sendKind(source, file, it) } }
        if (picked.any { it.second == null }) {
            onError("This chat does not take one or more of these files")
            return false
        }
        for ((file, kind) in picked) owner.add(source, file, checkNotNull(kind))
        owner.error = null
        onError(null)
        return true
    }
    fun addPicked(source: PickSource, files: List<PickedFile>) {
        val owner = pickerOwner
        pickerOwner = null
        awaitingGalleryBatch = false
        addFiles(owner, source, files)
    }
    val capture = cameraCapture
    val profilesReady = profiles?.loaded != false
    LaunchedEffect(capture, attachmentDraft, draftProfile, profileId, profilesReady, mediaKnown) {
        val photo = capture?.photo ?: return@LaunchedEffect
        if (cameraCapture !== capture || profiles?.loaded == false) return@LaunchedEffect
        val owner = capture.draftFor(currentDraft, pickerOwner, profiles?.active ?: GlobalProfileId, profiles?.scopeId)
        if (owner != null && !mediaKnown) return@LaunchedEffect
        cameraCapture = null
        pickerOwner = null
        reportCameraDraft(addFiles(owner, PickSource.Camera, listOf(photo)))
    }
    val pick = rememberPicker(
        onPicked = { source, file ->
            if (source != PickSource.Camera) {
                addPicked(source, listOfNotNull(file))
            } else if (file == null) {
                cameraCapture = null
                pickerOwner = null
            } else {
                val expected = cameraCapture
                if (expected == null) {
                    pickerOwner = null
                    reportCameraDraft(false)
                    onError("The chat changed. Open Camera to take the photo again.")
                } else cameraCapture = expected.copy(photo = file)
            }
        },
        onError = { cameraCapture = null; pickerOwner = null; awaitingGalleryBatch = false; onError(it) },
        onGalleryPicked = if (conversationId != null || awaitingGalleryBatch) {
            { files -> addPicked(PickSource.Gallery, files) }
        } else null,
    )
    fun pickForComposer(source: PickSource) {
        val owner = attachmentDraft ?: return
        if (!currentFileEnabled || owner.busy || pickerOwner != null || cameraCapture != null) return
        if (source == PickSource.Camera) {
            val route = owner.route ?: return
            cameraCapture = ComposerCameraCapture(route, draftProfile, profileId)
        }
        pickerOwner = owner
        awaitingGalleryBatch = source == PickSource.Gallery && conversationId != null
        pick(source)
    }

    val dropHost = LocalChatFileDrop.current
    if (dropHost != null && attachmentDraft != null) {
        val ready by rememberUpdatedState {
            currentDraft === attachmentDraft && currentFileEnabled && !attachmentDraft.busy &&
                (profiles?.active ?: GlobalProfileId) == draftProfile && profiles?.scopeId == profileId &&
                pickerOwner == null && cameraCapture == null && !voiceOpen && !talk && pending == null &&
                currentMedia?.kinds?.keys?.any { it == "file" || it == "image" || it == "gif" || it == "video" } == true
        }
        val receive by rememberUpdatedState<(List<PickedFile>) -> Boolean> { addFiles(attachmentDraft, PickSource.Gallery, it) }
        val report by rememberUpdatedState(onError)
        DisposableEffect(dropHost, attachmentDraft, draftProfile, profileId) {
            val receiver = ChatFileDropReceiver({ ready() }, { receive(it) }, { report(it) })
            dropHost.receiver = receiver
            onDispose { if (dropHost.receiver === receiver) dropHost.receiver = null }
        }
    }

    // Share targets enqueue paths for review only after this chat’s media capabilities arrive.
    LaunchedEffect(shareKey, draftProfile, mediaKnown, canSend, attachmentDraft, attachmentDraft?.busy, ShareLaunch.revision) {
        val draft = attachmentDraft ?: return@LaunchedEffect
        if (shareKey == null || !mediaKnown || !canSend || draft.busy) return@LaunchedEffect
        val files = ShareLaunch.take(shareKey, draftProfile)
        if (files.isEmpty()) return@LaunchedEffect
        val taken = sharedAttachments(files, offered)
        taken.error?.let { onError(it) }
        for (entry in taken.attachments) draft.add(PickSource.Gallery, entry.file, entry.kind)
        draft.error = null
    }
    val pasteLimits = media.kinds.filterKeys { it in setOf("image", "gif", "file") }.values
    val pasteByteLimit = if (pasteLimits.any { it.maxSize <= 0 }) Long.MAX_VALUE else pasteLimits.maxOfOrNull { it.maxSize } ?: 0
    val fitClipboardImage = media.localPreparation && media.kinds["image"]?.canFit("image") == true
    val pasteImage = rememberComposerImagePaste(
        enabled = attachmentDraft != null && !attachmentDraft.busy && canAttach && mediaKnown && !sending && !voiceOpen && !talk &&
            pending == null && pasteLimits.isNotEmpty(),
        maxBytes = if (fitClipboardImage) maxOf(pasteByteLimit, 32L * 1024 * 1024) else pasteByteLimit,
        onError = onError,
    ) { file ->
        val draft = attachmentDraft
        val route = currentMedia
        val kind = route?.let { sendKind(PickSource.Gallery, file.file, it) }
        val maxSize = kind?.let { route?.kinds?.get(it)?.maxSize } ?: 0
        val canFitImage = kind == "image" && route?.localPreparation == true && route.kinds["image"]?.canFit("image") == true
        if (draft == null || currentDraft !== draft || draft.busy || !currentFileEnabled) false
        else if (kind == null || (!canFitImage && maxSize > 0 && file.bytes > maxSize)) {
            onError(if (kind == null) "This chat does not take this kind of image" else "The image is too large for this chat")
            false
        } else {
            draft.add(PickSource.Gallery, file.file, kind, file)
            draft.error = null
            true
        }
    }
    val services = rememberDeviceServices()
    val liveRunner = rememberLiveShareRunner()

    fun send(block: suspend (Long) -> Unit) {
        if (!canSend || sending) return
        sending = true
        scope.launch {
            // A "new chat" target starts its 1:1 only now, on the user's tap on Send.
            val err = runAction { block(conversationId ?: startConversation!!()) }
            sending = false
            if (err == null) { pending = null; onSent() }
            onError(err)
        }
    }

    fun stillOnLocationRoute(request: Pending.Location): Boolean =
        pending === request && request.destination == currentLocationDestination && locationActiveNow &&
            AppForeground.visible.value && request.destination.accessRevision == locationAccess.value &&
            request.destination.activeProfile == (profiles?.active ?: GlobalProfileId) &&
            request.destination.profileId == (profiles?.scopeId ?: EverythingProfileId)

    fun sendSelectedLocation(request: Pending.Location, lat: Double, lng: Double, label: String, durationS: Long? = null) {
        if (!stillOnLocationRoute(request) || sending) return
        locationError = null
        sending = true
        scope.launch {
            try {
                var unconfirmed = false
                val error = runAction {
                    check(stillOnLocationRoute(request)) { "The selected chat changed. Open Location again." }
                    val dest = request.destination
                    val id = dest.conversationId ?: startConversation!!()
                    check(stillOnLocationRoute(request)) { "The selected chat changed. Open Location again." }
                    val account = dest.route?.account
                    if (durationS == null) {
                        unconfirmed = api.sendLocation(id, lat, lng, label, dest.profileId, account).sendStatus == "uncertain"
                    } else {
                        val info = api.liveStart(id, lat, lng, durationS, dest.profileId, account)
                        try {
                            check(stillOnLocationRoute(request)) { "The selected chat changed. Open Location again." }
                            liveRunner.start(info)
                        } catch (failure: Exception) {
                            kotlinx.coroutines.withContext(kotlinx.coroutines.NonCancellable) { runCatching { api.liveStop(info.shareId) } }
                            throw failure
                        }
                        LiveShares.refresh(api)
                    }
                }
                if (stillOnLocationRoute(request)) {
                    if (error == null) {
                        pending = null
                        onSent()
                        if (unconfirmed) onError("Delivery could not be confirmed. Check the chat before trying again.")
                    } else locationError = error
                }
            } finally {
                sending = false
            }
        }
    }

    // The composer toolbar (views.md "Composer"): the supported attachment actions inline as outline
    // icons, then emoji and the microphone. "+" appears only when not every action fits, and its
    // sheet then holds just the ones that didn't.
    class Action(val icon: androidx.compose.ui.graphics.vector.ImageVector, val label: String, val run: () -> Unit)
    val k = media.kinds
    val actions = if (!canAttach) emptyList() else buildList {
        if (attachmentDraft != null && platformCapabilities.deviceSources && k.containsKey("image"))
            add(Action(Glyphs.Camera, "Camera") { pickForComposer(PickSource.Camera) })
        if (attachmentDraft != null && (k.containsKey("image") || k.containsKey("video")))
            add(Action(Glyphs.Gallery, "Gallery") { pickForComposer(PickSource.Gallery) })
        if (attachmentDraft != null && k.containsKey("file")) add(Action(Glyphs.Attach, "File") { pickForComposer(PickSource.File) })
        // One Location entry for a point and, where the network keeps it moving, a live location
        // (location-sharing.md "Sending"); none where the network takes neither.
        if (locationChoices.isNotEmpty() && locationActive && (conversationId != null || attachmentDraft?.route != null)) {
            add(Action(Glyphs.Place, "Location") {
                locationError = null
                pending = Pending.Location(locationDestination)
            })
        }
        if (attachmentDraft != null && platformCapabilities.deviceSources && k.containsKey("file"))
            add(Action(Glyphs.Contact, "Contact") { pickForComposer(PickSource.Contact) })
        if (attachmentDraft != null && platformCapabilities.deviceSources && k.containsKey("file"))
            add(Action(Glyphs.Event, "Event") { if (!attachmentDraft.busy) pending = Pending.Event })
    }
    // The microphone is in every composer that can send text (views.md "Voice").
    val mic = recorder.available && (voiceHost != null || canSend)
    // The mux chat loads the speech model as it opens; other chats load it on the mic press, when
    // recording starts (talk-mode.md "Loading speech"). Mere visibility loads nothing: the model is big.
    LaunchedEffect(mic, talkMux) { if (mic && talkMux) api.itemTextState.liveTranscriber.warmUp() }
    // What didn't fit, for the "+" sheet; a plain holder, as writing state while composing would loop.
    val overflowHolder = remember { arrayOf<List<Any>>(emptyList()) }
    // Sends from the voice panel, only on the user's tap; the panel closes once the send is accepted.
    fun sendVoiceNote(session: VoiceSession) {
        if (!canSend || sending) return
        sending = true
        scope.launch {
            val file = session.takeVoice()
            if (file == null) {
                sending = false
                session.sendFailed("The recording was too short")
                return@launch
            }
            // Never left at "sending": a send that doesn't answer in time fails with a reason.
            val started = nowMillis()
            val err = kotlinx.coroutines.withTimeoutOrNull(TalkSender.VOICE_TIMEOUT_MS) {
                runAction { api.sendMedia(conversationId ?: startConversation!!(), "voice", file, replyTo = replyTo(), profileId = profileId) } ?: ""
            }.let { if (it == null) "Sending the voice note timed out" else it.ifEmpty { null } }
            voiceLog("voice panel send stage=voice ms=${nowMillis() - started} ok=${err == null}")
            sending = false
            if (err == null) {
                // The voice note went instead of the text: only this recording's transcript leaves the draft.
                voiceDraft?.clear()
                session.close()
                onSent()
            } else session.sendFailed(err)
        }
    }

    // Send text (or Insert): the finished transcript stays in the composer's draft, after the
    // user's own text, and goes through the composer's own Send (views.md "Voice").
    fun sendTranscript(session: VoiceSession) {
        if (sending) return
        val host = voiceHost
        val binding = voiceDraft
        sending = true
        scope.launch {
            try {
                if (host != null && binding != null) {
                    binding.push(session.finish())
                    voiceLog("voice panel send stage=composer")
                    // Let the composer recompose with the new draft before its Send reads it, without
                    // waiting on frames that may not come.
                    kotlinx.coroutines.withTimeoutOrNull(500) {
                        androidx.compose.runtime.withFrameNanos {}
                        androidx.compose.runtime.withFrameNanos {}
                    }
                    session.close()
                    if (host.draft().isNotBlank()) host.send?.invoke()
                } else {
                    val text = session.takeText()
                    if (text == null) { session.sendFailed("Nothing to send yet"); return@launch }
                    val started = nowMillis()
                    val err = kotlinx.coroutines.withTimeoutOrNull(TalkSender.TEXT_TIMEOUT_MS) {
                        runAction { api.sendMessage(conversationId ?: startConversation!!(), text, replyTo(), profileId = profileId) } ?: ""
                    }.let { if (it == null) "Sending timed out" else it.ifEmpty { null } }
                    voiceLog("voice panel send stage=text ms=${nowMillis() - started} ok=${err == null}")
                    if (err == null) { session.close(); onSent() } else session.sendFailed(err)
                }
            } finally {
                sending = false
            }
        }
    }

    val openTalkSettings = LocalOpenTalkSettings.current
    if (talk && mic) {
        TalkPanel(api, conversationId, talkGroup, talkMux, recorder, voiceHost,
            sendability = if (canSend) voiceSendability(media) else VoiceSendability.No("This chat doesn't take voice messages"),
            voiceLimitMs = media?.kinds?.get("voice")?.maxDurationS?.takeIf { it > 0 }?.let { it * 1000 },
            sendVoice = { file -> runAction { api.sendMedia(conversationId ?: startConversation!!(), "voice", file, replyTo = replyTo(), profileId = profileId) }.also { if (it == null) onSent() } },
            // TalkSender bounds both sends with a timeout.
            sendText = { text -> runAction {
                val target = conversationId ?: startConversation!!()
                if (floating != null) floating.send(api, target, text)
                else api.sendMessage(target, text, replyTo(), profileId = profileId)
            }.also { if (it == null) onSent() } },
            onExit = { talk = false; listeningProfile = null; floating?.state?.stopTalk() },
            onSettings = { openTalkSettings?.invoke() },
            listenOnEntry = listeningProfile != null,
            consumeListeningRequest = {
                val allowed = listeningProfile != null && listeningProfile == muxTalkProfile()
                listeningProfile = null
                if (!allowed) {
                    talk = false
                    floating?.state?.stopTalk()
                }
                allowed
            },
            onInitialCaptureFailure = ::muxTalkFailure)
        return
    }

    val session = voice
    val binding = voiceDraft
    if (session != null && binding != null && voiceHost != null) BindVoiceDraft(binding, session, voiceHost)
    if (session != null && voiceOpen) VoicePanel(session, sending, voiceMaxDurationMs(media),
        textLabel = if (voiceHost != null && voiceHost.send == null) "Insert" else "Send text",
        canSendText = if (voiceHost != null) {
            (session.phase == VoicePhase.Recording && session.hasSpeechModel) || session.transcript.isNotBlank() ||
                (voiceHost.send != null && voiceHost.draft().isNotBlank())
        } else session.canSendText,
        onSendVoice = { sendVoiceNote(session) },
        onSendText = { sendTranscript(session) },
        onGetModel = { voiceModel = true },
        onClear = {
            voiceDraft?.clear()
            session.clear()
        },
        showTranscript = voiceHost == null)
    else androidx.compose.foundation.layout.BoxWithConstraints {
        // Plain icons with at least 40 dp touch targets (views.md "Composer").
        val slot = 40.dp
        // Emoji and the microphone always stay; the rest fill what is left.
        val fixed = 1 + (if (mic) 2 else 0)
        val room = ((maxWidth / slot).toInt() - fixed).coerceAtLeast(0)
        val pasteAction = pasteImage.takeIf { showAttachmentPasteImage }?.let { Action(MenuGlyphs.Copy, "Paste image", it) }
        val inline = if (pasteAction == null && actions.size <= room) actions else actions.take((room - 1).coerceAtLeast(0))
        val overflow = actions.drop(inline.size) + listOfNotNull(pasteAction)
        overflowHolder[0] = overflow
        Row(verticalAlignment = Alignment.CenterVertically) {
            @Composable
            fun tool(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String, onClick: () -> Unit) {
                androidx.compose.material3.IconButton(onClick = onClick, modifier = Modifier.size(slot)) {
                    androidx.compose.material3.Icon(icon, contentDescription = label, modifier = Modifier.size(20.dp),
                        tint = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            for (a in inline) tool(a.icon, a.label, a.run)
            if (overflow.isNotEmpty()) tool(Glyphs.Add, "More attachments") { sheet = true }
            tool(Glyphs.Smiley, "Emoji") { pending = Pending.Emoji }
            if (mic) tool(Glyphs.Talk, "Talk mode") {
                when {
                    floating != null -> {
                        if (floating.activeTalkProfile() != null && !floating.state.talkPending && !floating.state.showingTalk) {
                            api.itemTextState.prepareTalkAudio()
                        }
                        floating.talk()
                    }
                    talkMux -> startMuxTalk()
                    else -> {
                        voice?.close()
                        api.itemTextState.prepareTalkAudio()
                        talk = true
                    }
                }
            }
            if (mic) tool(Glyphs.Mic, "Record voice") {
                if (voice == null) {
                    onError(null)
                    val sendability = if (canSend) voiceSendability(media) else VoiceSendability.No("This chat doesn't take voice messages")
                    val session = VoiceSession(recorder, sendability, voiceMaxDurationMs(media),
                        api.itemTextState.liveTranscriber, scope)
                    voiceDraft = voiceHost?.let { VoiceDraft(it, session) }
                    voice = session
                    session.start()
                }
            }
        }
    }

    if (sheet) {
        ModalBottomSheet(onDismissRequest = { sheet = false }) {
            Column(Modifier.fillMaxWidth().padding(bottom = 24.dp)) {
                @Suppress("UNCHECKED_CAST")
                for (a in overflowHolder[0] as List<Action>) {
                    Row(Modifier.fillMaxWidth().clickable { sheet = false; a.run() }.padding(horizontal = 24.dp, vertical = 14.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        androidx.compose.material3.Icon(a.icon, contentDescription = null, modifier = Modifier.size(22.dp),
                            tint = MaterialTheme.colorScheme.onSurfaceVariant)
                        Spacer(Modifier.width(16.dp))
                        Text(a.label, style = MaterialTheme.typography.bodyLarge)
                    }
                }
            }
        }
    }


    if (voiceModel) SpeechModelDialog(api.itemTextState, onDismiss = { voiceModel = false }, onInstalled = { voiceModel = false })

    when (val action = pending) {
        is Pending.Location -> if (action.destination == locationDestination && locationActive) {
            LocationSheet(
                services, locationChoices, sending,
                untilStopped = media?.liveLocationUntilStopped == true, incognito = IncognitoState.on,
                deviceLocation = deviceLocation, submissionError = locationError,
                onSendPoint = { lat, lng, label -> sendSelectedLocation(action, lat, lng, label) },
                onShareLive = { lat, lng, duration -> sendSelectedLocation(action, lat, lng, "", duration) },
                onError = { locationError = it },
                onDismiss = { if (!sending) pending = null },
            )
        }
        Pending.Event -> EventPicker(services, onPicked = { ev ->
            val draft = attachmentDraft
            if (draft != null && currentDraft === draft && !draft.busy && currentMedia?.kinds?.containsKey("file") == true) {
                val name = ev.title.replace(Regex("[^A-Za-z0-9 _-]"), "").trim().ifBlank { "event" } + ".ics"
                val path = services.writeTempFile(name, buildIcs(ev, "${nowMillis()}-${ev.startMs}@most"))
                draft.add(PickSource.Event, PickedFile(path, "text/calendar", name), "file")
            }
            pending = null
        }, onError = { onError(it) }, onDismiss = { pending = null })
        Pending.Emoji -> EmojiPickerDialog(api = api, allowed = emptyList(), onPick = { onInsertText(it) }, onDismiss = { pending = null },
            stickers = if (!canSend) null else StickerSource(api, media,
                onSendItem = { item -> send { api.forward(item.nativeId, it, profileId) } },
                onSendGif = { g ->
                    send { conv ->
                        val path = services.download(g.mp4Url, "giphy-${g.id}.mp4") ?: throw IllegalStateException("The GIF did not download")
                        api.sendMedia(conv, "gif", PickedFile(path, "video/mp4", "giphy-${g.id}.mp4", g.width, g.height), replyTo = replyTo(), profileId = profileId)
                    }
                }))
        null -> {}
    }
}

@Composable
internal fun rememberPickedPreview(file: PickedFile, maxSize: Int) = when {
    file.mime.startsWith("image/") -> rememberContentLoad(file.path, file.mime, maxSize) { decodeImageFile(file.path, maxSize) }.value
    file.mime.startsWith("video/") -> rememberContentLoad(file.path, file.mime, maxSize) { decodeVideoFrame(file.path, maxSize) }.value
    else -> ContentLoad.Unavailable
}

