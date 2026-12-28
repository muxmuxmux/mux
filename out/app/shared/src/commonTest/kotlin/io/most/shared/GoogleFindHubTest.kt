package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class GoogleFindHubTest {
    @Test
    fun usesVerifiedGoogleAddressesThatBelongToTheActiveProfile() {
        val accounts = listOf(
            Account("personal-mail", network = "gmail", loginId = "alice@example.com"),
            Account("personal-chat", network = "googlechat", loginId = "101"),
            Account("work-chat", network = "googlechat", loginId = "102"),
            Account("work-mail", network = "gmail", loginId = "alice+work@example.com"),
        )
        val ownIdentities = listOf(
            SelfAccount("googlechat", accountId = "personal-chat", email = "alice@example.com"),
            SelfAccount("googlechat", accountId = "work-chat", email = "alice.work@example.com"),
            SelfAccount("googlechat", accountId = "removed-login", email = "bob@example.com"),
        )
        val profiles = listOf(Profile("work", members = listOf(
            ProfileMember(mode = "include", accountId = "work-chat"),
            ProfileMember(mode = "include", accountId = "work-mail"),
        )))
        fun addresses(profile: String) = googleFindHubAccountAddresses(accounts, ownIdentities, profile, profiles)

        assertEquals(listOf("alice@example.com"), addresses(GlobalProfileId))
        assertEquals(listOf("alice+work@example.com", "alice.work@example.com"), addresses("work"))
        assertEquals(listOf("alice+work@example.com", "alice.work@example.com", "alice@example.com"), addresses(EverythingProfileId))
        assertEquals(emptyList(), addresses("missing-profile"))
    }

    @Test
    fun ignoresHistoryPlaceholdersInvalidLoginsAndUnverifiedDisplayNames() {
        val accounts = listOf(
            Account("peer-mail", network = "gmail", loginId = "peer@example.com", peerDeviceId = "peer"),
            Account("placeholder", network = "gmail", loginId = "placeholder@example.com", importedPlaceholder = true),
            Account("logged-out", network = "gmail", loginId = "logged-out@example.com", loggedOutLocally = true),
            Account("invalid", network = "gmail", loginId = "invalid@example.com", state = "BAD_CREDENTIALS"),
            Account("chat", network = "googlechat", loginId = "201", remoteName = "display@example.com"),
            Account("other", network = "outlook", loginId = "other@example.com"),
        )
        val identities = listOf(
            SelfAccount("gmessages", accountId = "chat", email = "pairing@example.com"),
        )

        assertEquals(emptyList(), googleFindHubAccountAddresses(accounts, identities, EverythingProfileId, emptyList()))
    }
}
