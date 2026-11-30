package io.most.app.steam

import `in`.dragonbra.javasteam.enums.EClientPersonaStateFlag
import `in`.dragonbra.javasteam.enums.EFriendRelationship
import `in`.dragonbra.javasteam.enums.EPersonaState
import `in`.dragonbra.javasteam.enums.EResult
import `in`.dragonbra.javasteam.networking.steam3.OkHttpCmConnection
import `in`.dragonbra.javasteam.networking.steam3.ProtocolTypes
import `in`.dragonbra.javasteam.protobufs.steamclient.SteammessagesFriendmessagesSteamclient.CFriendMessages_GetRecentMessages_Request
import `in`.dragonbra.javasteam.protobufs.steamclient.SteammessagesFriendmessagesSteamclient.CFriendMessages_IncomingMessage_Notification
import `in`.dragonbra.javasteam.protobufs.steamclient.SteammessagesFriendmessagesSteamclient.CFriendMessages_SendMessage_Request
import `in`.dragonbra.javasteam.protobufs.steamclient.SteammessagesFriendmessagesSteamclient.CFriendsMessages_GetActiveMessageSessions_Request
import `in`.dragonbra.javasteam.rpc.service.FriendMessages
import `in`.dragonbra.javasteam.rpc.service.FriendMessagesClient
import `in`.dragonbra.javasteam.steam.authentication.AuthSessionDetails
import `in`.dragonbra.javasteam.steam.discovery.ServerRecord
import `in`.dragonbra.javasteam.steam.handlers.steamunifiedmessages.SteamUnifiedMessages
import `in`.dragonbra.javasteam.steam.handlers.steamfriends.SteamFriends
import `in`.dragonbra.javasteam.steam.handlers.steamfriends.callback.FriendsListCallback
import `in`.dragonbra.javasteam.steam.handlers.steamfriends.callback.PersonaStateCallback
import `in`.dragonbra.javasteam.types.SteamID
import `in`.dragonbra.javasteam.steam.handlers.steamuser.ChatMode
import `in`.dragonbra.javasteam.steam.handlers.steamuser.LogOnDetails
import `in`.dragonbra.javasteam.steam.handlers.steamuser.SteamUser
import `in`.dragonbra.javasteam.steam.handlers.steamuser.callback.LoggedOnCallback
import `in`.dragonbra.javasteam.steam.steamclient.SteamClient
import `in`.dragonbra.javasteam.steam.steamclient.callbackmgr.CallbackManager
import `in`.dragonbra.javasteam.steam.steamclient.callbacks.ConnectedCallback
import `in`.dragonbra.javasteam.steam.steamclient.callbacks.DisconnectedCallback
import `in`.dragonbra.javasteam.steam.steamclient.configuration.SteamConfiguration
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.future.await
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import java.io.IOException

internal class SteamCredentials(val accountName: String, val refreshToken: String)

internal data class SteamFriendMessage(
    val peerId: Long,
    val timestampSeconds: Long,
    val ordinal: Long,
    val text: String,
    val outgoing: Boolean,
    val peerName: String? = null,
)

internal data class SteamRosterFriend(val id: Long, val name: String?, val avatarHash: String? = null,
    val status: String? = null, val game: String? = null,
)
internal data class SteamRosterSnapshot(val friends: List<SteamRosterFriend>, val incoming: List<SteamRosterFriend>)
private data class SteamRosterEntry(
    val relationship: EFriendRelationship, val name: String?, val avatarHash: String?,
    val status: EPersonaState? = null, val gameId: Int = 0, val game: String? = null,
)

internal class SteamRequestException(operation: String, val result: EResult) :
    IOException("Steam $operation failed (${result.name})")

/** One CM session. A disconnected session is replaced with a new one by its owner. */
internal class SteamFriendsTransport(
    scope: CoroutineScope,
    machineId: ByteArray,
    onMessage: (SteamFriendMessage) -> Unit,
    private val endpoint: ServerRecord? = null,
) {
    private val machineId = machineId.copyOf()
    private val client = SteamClient(SteamConfiguration.create { config ->
        config.withProtocolTypes(ProtocolTypes.WEB_SOCKET)
            .withDirectoryFetch(endpoint == null)
            .withConnectionFactory { configuration, protocols ->
                if (ProtocolTypes.WEB_SOCKET in protocols) OkHttpCmConnection(configuration.httpClient) else null
            }
    })
    private val manager = CallbackManager(client)
    private val connected = CompletableDeferred<Unit>()
    val disconnected = CompletableDeferred<Boolean>()
    private val loggedOn = CompletableDeferred<LoggedOnCallback>()
    private val personas = requireNotNull(client.getHandler(SteamFriends::class.java))
    private val user = requireNotNull(client.getHandler(SteamUser::class.java))
    private val friends = requireNotNull(client.getHandler(SteamUnifiedMessages::class.java))
        .createService(FriendMessages::class.java)

    private val rosterLock = Any()
    private var roster: MutableMap<Long, SteamRosterEntry>? = null
    private val rosterRevision = MutableStateFlow(0L)
    val rosterChanges = rosterRevision.asStateFlow()

    private val subscriptions = listOf(
        manager.subscribe(ConnectedCallback::class.java) { _: ConnectedCallback -> connected.complete(Unit) },
        manager.subscribe(DisconnectedCallback::class.java) { event: DisconnectedCallback ->
            val error = IOException("Steam connection closed")
            connected.completeExceptionally(error)
            loggedOn.completeExceptionally(error)
            disconnected.complete(event.isUserInitiated)
        },
        manager.subscribe(LoggedOnCallback::class.java) { event: LoggedOnCallback -> loggedOn.complete(event) },
        manager.subscribe(FriendsListCallback::class.java) { event: FriendsListCallback -> acceptRoster(event) },
        manager.subscribe(PersonaStateCallback::class.java) { event: PersonaStateCallback -> acceptPersona(event) },
        manager.subscribeServiceNotification(
            FriendMessagesClient::class.java,
            CFriendMessages_IncomingMessage_Notification.Builder::class.java,
        ) { event ->
            val message = event.body
            if (message.chatEntryType == TEXT_ENTRY && message.steamidFriend != 0L) {
                onMessage(SteamFriendMessage(
                    message.steamidFriend,
                    message.rtime32ServerTimestamp.toUInt().toLong(),
                    message.ordinal.toUInt().toLong(),
                    if (message.hasMessageNoBbcode()) message.messageNoBbcode else message.message,
                    message.localEcho,
                    peerName(message.steamidFriend),
                ))
            }
        },
    )
    private val callbacks = scope.launch(Dispatchers.IO) {
        while (isActive && !disconnected.isCompleted) manager.runWaitCallbacks(100)
    }

    suspend fun connect() = withContext(Dispatchers.IO) {
        if (endpoint == null) client.connect() else client.connect(endpoint)
        withTimeout(REQUEST_TIMEOUT_MS) { connected.await() }
    }

    suspend fun approveQr(onChallenge: (String) -> Unit): SteamCredentials {
        val session = withTimeout(REQUEST_TIMEOUT_MS) {
            client.authentication.beginAuthSessionViaQR(AuthSessionDetails(DEVICE_LABEL)).await()
        }
        session.challengeUrlChanged = `in`.dragonbra.javasteam.steam.authentication.IChallengeUrlChanged { changed ->
            changed?.challengeUrl?.let(onChallenge)
        }
        return try {
            onChallenge(session.challengeUrl)
            val result = withTimeout(QR_TIMEOUT_MS) { session.pollingWaitForResult().await() }
            SteamCredentials(result.accountName, result.refreshToken)
        } finally {
            session.challengeUrlChanged = null
        }
    }

    suspend fun logOn(credentials: SteamCredentials): Long {
        user.logOn(
            LogOnDetails(
                username = credentials.accountName,
                accessToken = credentials.refreshToken,
                shouldRememberPassword = true,
                machineName = DEVICE_LABEL,
                chatMode = ChatMode.NEW_STEAM_CHAT,
            ),
            machineId,
        )
        val result = withTimeout(REQUEST_TIMEOUT_MS) { loggedOn.await() }
        checkResult("logon", result.result)
        return result.clientSteamID?.convertToUInt64()?.takeIf { it != 0L }
            ?: client.steamID?.convertToUInt64()?.takeIf { it != 0L }
            ?: throw IOException("Steam did not return an account ID")
    }

    suspend fun activePeers(): List<Long> {
        val response = withTimeout(REQUEST_TIMEOUT_MS) {
            friends.getActiveMessageSessions(
                CFriendsMessages_GetActiveMessageSessions_Request.newBuilder()
                    .setOnlySessionsWithMessages(true).build(),
            ).await()
        }
        checkResult("conversation list", response.result)
        return response.body.messageSessionsList.map { publicUserId(it.accountidFriend) }.distinct()
    }

    suspend fun recentMessages(ownId: Long, peerId: Long): List<SteamFriendMessage> {
        val response = withTimeout(REQUEST_TIMEOUT_MS) {
            friends.getRecentMessages(
                CFriendMessages_GetRecentMessages_Request.newBuilder()
                    .setSteamid1(ownId).setSteamid2(peerId).setCount(50)
                    .setMostRecentConversation(true).setBbcodeFormat(false).build(),
            ).await()
        }
        checkResult("history", response.result)
        return response.body.messagesList.map { message ->
            SteamFriendMessage(
                peerId, message.timestamp.toUInt().toLong(), message.ordinal.toUInt().toLong(),
                message.message, publicUserId(message.accountid) == ownId, peerName(peerId),
            )
        }.sortedWith(compareBy(SteamFriendMessage::timestampSeconds, SteamFriendMessage::ordinal))
    }

    suspend fun sendText(peerId: Long, text: String, clientMessageId: String): SteamFriendMessage {
        require(peerId != 0L && text.isNotBlank() && clientMessageId.isNotBlank())
        val response = withTimeout(REQUEST_TIMEOUT_MS) {
            friends.sendMessage(
                CFriendMessages_SendMessage_Request.newBuilder()
                    .setSteamid(peerId).setChatEntryType(TEXT_ENTRY).setMessage(text)
                    .setEchoToSender(true).setClientMessageId(clientMessageId).build(),
            ).await()
        }
        checkResult("send", response.result)
        val message = response.body
        if (!message.hasServerTimestamp() || !message.hasOrdinal()) {
            throw IOException("Steam acknowledged the send without a message ID")
        }
        return SteamFriendMessage(
            peerId, message.serverTimestamp.toUInt().toLong(), message.ordinal.toUInt().toLong(),
            if (message.hasMessageWithoutBbCode()) message.messageWithoutBbCode else text, true, peerName(peerId),
        )
    }

    suspend fun close() = withContext(NonCancellable + Dispatchers.IO) {
        try {
            if (!client.isDisconnected) {
                client.disconnect()
                withTimeoutOrNull(REQUEST_TIMEOUT_MS) { disconnected.await() }
            }
        } finally {
            callbacks.cancelAndJoin()
            subscriptions.forEach { it.close() }
        }
    }

    private fun checkResult(operation: String, result: EResult) {
        if (result != EResult.OK) throw SteamRequestException(operation, result)
    }

    fun isConfirmedFriend(peer: Long): Boolean = synchronized(rosterLock) {
        roster?.get(peer)?.relationship == EFriendRelationship.Friend
    }

    fun rosterSnapshot(ownId: Long): SteamRosterSnapshot? = synchronized(rosterLock) {
        val current = roster ?: return@synchronized null
        val friends = mutableListOf<SteamRosterFriend>()
        val incoming = mutableListOf<SteamRosterFriend>()
        for ((id, entry) in current) {
            if (id == ownId) continue
            val person = SteamRosterFriend(id, entry.name, entry.avatarHash, entry.status?.name, entry.game)
            when (entry.relationship) {
                EFriendRelationship.Friend -> friends.add(person)
                EFriendRelationship.RequestRecipient -> incoming.add(person)
                else -> Unit
            }
        }
        SteamRosterSnapshot(friends, incoming)
    }

    private fun acceptRoster(event: FriendsListCallback) = synchronized(rosterLock) {
        val previous = roster
        val next = if (event.isIncremental) previous?.toMutableMap() ?: return@synchronized
        else mutableMapOf()
        for (friend in event.friendList) {
            val id = friend.steamID.convertToUInt64()
            if (id ushr 32 != 0x01100001L || id.toInt() == 0) continue
            if (friend.relationship == EFriendRelationship.Friend || friend.relationship == EFriendRelationship.RequestRecipient) {
                val name = peerName(id)?.takeIf(String::isNotBlank) ?: previous?.get(id)?.name
                val old = previous?.get(id)?.takeIf { it.relationship == friend.relationship }
                next[id] = old?.copy(name = name) ?: SteamRosterEntry(friend.relationship, name, null)
            } else {
                next.remove(id)
            }
        }
        if (next != previous) {
            roster = next
            rosterRevision.value++
        }
    }

    private fun acceptPersona(event: PersonaStateCallback) = synchronized(rosterLock) {
        val id = event.friendId.convertToUInt64()
        val current = roster ?: return@synchronized
        val entry = current[id] ?: return@synchronized
        val name = if (EClientPersonaStateFlag.PlayerName in event.statusFlags) {
            event.playerName.takeIf(String::isNotBlank) ?: entry.name
        } else entry.name
        val bytes = event.avatarHash
        val avatar = if (entry.relationship == EFriendRelationship.Friend &&
            EClientPersonaStateFlag.Presence in event.statusFlags && bytes.size == 20
        ) bytes.toHexString() else entry.avatarHash
        val presence = entry.relationship == EFriendRelationship.Friend && EClientPersonaStateFlag.Presence in event.statusFlags
        val status = if (presence) event.personaState else entry.status
        val gameId = if (presence) event.gamePlayedAppId else entry.gameId
        val game = when {
            status == null || status == EPersonaState.Offline || status == EPersonaState.Invisible || gameId <= 0 -> null
            EClientPersonaStateFlag.GameExtraInfo in event.statusFlags ->
                event.gameName.trim().take(120).takeIf(String::isNotBlank)
            gameId == entry.gameId -> entry.game
            else -> null
        }
        val updated = entry.copy(name = name, avatarHash = avatar, status = status, gameId = gameId, game = game)
        if (updated != entry) {
            current[id] = updated
            rosterRevision.value++
        }
    }

    private fun peerName(peerId: Long): String? = personas.getFriendPersonaName(SteamID(peerId))

    private fun publicUserId(accountId: Int): Long = 76561197960265728L or accountId.toUInt().toLong()

    private companion object {
        const val TEXT_ENTRY = 1
        const val DEVICE_LABEL = "Most"
        const val REQUEST_TIMEOUT_MS = 30_000L
        const val QR_TIMEOUT_MS = 300_000L
    }
}
