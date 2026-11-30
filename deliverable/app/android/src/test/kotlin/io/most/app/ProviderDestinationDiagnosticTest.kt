package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Test

class ProviderDestinationDiagnosticTest {
    private val policy = ExportBrowserPolicy(setOf("example.com"), "example.com", Regex("/exports"), "Account")

    @Test fun fixedClassesDoNotExposeDestinationComponents() {
        val cases = mapOf(
            "about:blank" to ProviderDestinationDiagnostic.AboutBlank,
            "about:other" to ProviderDestinationDiagnostic.About,
            "blob:https://example.com/private-value" to ProviderDestinationDiagnostic.Blob,
            "data:text/plain,private-value" to ProviderDestinationDiagnostic.Data,
            "intent://private-value" to ProviderDestinationDiagnostic.Intent,
            "http://example.com/private-value" to ProviderDestinationDiagnostic.NonHttps,
            "https://private-value@example.com/" to ProviderDestinationDiagnostic.HttpsUserInfo,
            "https://example.com:8443/private-value" to ProviderDestinationDiagnostic.HttpsPort,
            "https://other.example/private-value" to ProviderDestinationDiagnostic.HttpsOrigin,
            "https://example.com/private-value" to ProviderDestinationDiagnostic.Allowed,
            "not a url private-value" to ProviderDestinationDiagnostic.Malformed,
        )
        cases.forEach { (input, expected) -> assertEquals(expected, providerDestinationDiagnostic(input, policy)) }
    }

    @Test fun rejectedNavigationFormatHasOnlyFixedClassesAndBooleans() {
        val allowed = Regex("browser destination rejected scope=(Root|Confirmation|Other) class=(" +
            ProviderDestinationDiagnostic.entries.joinToString("|") { it.name } + ") gesture=(true|false) redirect=(true|false)")
        for (scope in ProviderNavigationDiagnosticScope.entries) {
            for (destination in ProviderDestinationDiagnostic.entries) {
                for (gesture in listOf(false, true)) for (redirect in listOf(false, true)) {
                    val message = providerRejectedNavigationDiagnostic(scope, destination, gesture, redirect)
                    org.junit.Assert.assertTrue(allowed.matches(message))
                    org.junit.Assert.assertFalse(message.contains("://"))
                }
            }
        }
        assertEquals("browser destination rejected scope=Confirmation class=AboutBlank gesture=true redirect=false",
            providerRejectedNavigationDiagnostic(ProviderNavigationDiagnosticScope.Confirmation,
                ProviderDestinationDiagnostic.AboutBlank, true, false))
    }
}
