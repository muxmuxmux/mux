package io.most.shared

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class PersonHistoryResult(
    val supported: Boolean = false,
    val busy: Boolean = false,
    val failures: Int = 0,
    val more: Boolean = false,
)

internal enum class PersonHistoryMode(val wire: String) {
    Initial("initial"), Earlier("earlier"), Retry("retry"),
}

internal suspend fun Api.pullPersonHistory(
    personId: Long, profileId: String, mode: PersonHistoryMode, oldest: TimelineEntry? = null,
): PersonHistoryResult = client.request("person.history.pull", buildJsonObject {
    put("person_id", personId)
    put("profile_id", profileId)
    put("mode", mode.wire)
    if (mode != PersonHistoryMode.Initial) {
        if (oldest == null) put("empty", true)
        else {
            put("before_ts", oldest.ts)
            put("before_id", oldest.personCursor())
        }
    }
})
