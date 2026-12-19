package io.most.shared

import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

class DesktopLoginTest {
    @Test
    fun outlookReturnBindsTheMicrosoftRedirectAndState() {
        val start = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize" +
            "?state=fixture&redirect_uri=https%3A%2F%2Flogin.microsoftonline.com%2Fcommon%2Foauth2%2Fnativeclient"
        val base = "https://login.microsoftonline.com/common/oauth2/nativeclient"
        assertEquals(mapOf("code" to "reply", "state" to "fixture"),
            desktopRedirectFields("outlook", start, "$base?code=reply&state=fixture"))
        assertEquals(mapOf("error" to "access_denied", "state" to "fixture"),
            desktopRedirectFields("outlook", start, "$base?error=access_denied&state=fixture"))
        assertNull(desktopRedirectFields("outlook", start, "$base?code=reply&state=other"))
        assertNull(desktopRedirectFields("outlook", start, "$base?code=reply&state=fixture&state=other"))
        assertNull(desktopRedirectFields("outlook", start, "$base/extra?code=reply&state=fixture"))
        assertNull(desktopRedirectFields("outlook", start, "$base?code=reply&error=denied&state=fixture"))
    }

    @Test
    fun matrixReturnBindsTheExactHomeserverPathAndMarker() {
        val start = "https://matrix.example.com/prefix/_matrix/client/v3/login/sso/redirect?" +
            "redirectUrl=https%3A%2F%2Fmatrix.example.com%2Fprefix%2F_matrix%2Fclient%2Fversions%3Fmux%3D1"
        val base = "https://matrix.example.com/prefix/_matrix/client/versions"
        assertEquals(mapOf("login_token" to "fixture"),
            desktopRedirectFields("matrix", start, "$base?mux=1&loginToken=fixture"))
        assertNull(desktopRedirectFields("matrix", start, "$base?loginToken=fixture"))
        assertNull(desktopRedirectFields("matrix", start, "$base?mux=1&loginToken=one&loginToken=two"))
        assertNull(desktopRedirectFields("matrix", start, "$base?mux=1&loginToken=fixture".replace(".com", ".com.example.org")))
    }

    @Test
    fun discordVerificationPassesOnlyThePinnedChallengeToTheNativeSheet() {
        val challenge = CookiesParams(
            networkId = "discord", stepId = "fi.mau.discord.captcha",
            url = "https://discord.com/company-information", userAgent = "fixture",
            extractJs = "Promise.resolve({captcha_token: 'fixture'})",
            fields = listOf(CookieField("captcha_token", required = true,
                sources = listOf(CookieSource("special", "captcha_token")))),
        )
        val request = desktopProviderRequest(challenge)
        assertEquals(challenge.extractJs, request["discordVerificationScript"]?.jsonPrimitive?.content)
        assertEquals(challenge.userAgent, request["discordVerificationUserAgent"]?.jsonPrimitive?.content)
        assertEquals(challenge.stepId, request["stepId"]?.jsonPrimitive?.content)
        assertEquals("captcha_token", request["fields"]!!.jsonArray.single().jsonObject["id"]?.jsonPrimitive?.content)
        assertFailsWith<IllegalArgumentException> { desktopProviderRequest(challenge.copy(stepId = "fi.mau.discord.cookies")) }
        assertFailsWith<IllegalArgumentException> { desktopProviderRequest(challenge.copy(url = "https://discord.com.example.org/company-information")) }
        assertFailsWith<IllegalArgumentException> { desktopProviderRequest(challenge.copy(fields = challenge.fields + challenge.fields)) }
        assertFailsWith<IllegalArgumentException> { desktopProviderRequest(challenge.copy(extractJs = "")) }
    }
}
