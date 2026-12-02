package io.most.baselineprofile

import androidx.benchmark.macro.junit4.BaselineProfileRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.uiautomator.By
import androidx.test.uiautomator.Until
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The journeys behind the app's Baseline Profile. They need no account and no data: a fresh
 * install of io.most.app.benchmark sets up an empty library, then opens the hub and Settings.
 * Nothing is sent, and no real account exists on the device.
 */
@RunWith(AndroidJUnit4::class)
class BaselineProfileGenerator {
    @get:Rule
    val rule = BaselineProfileRule()

    private val target: String =
        InstrumentationRegistry.getArguments().getString("targetAppId") ?: "io.most.app.benchmark"

    @Test
    fun generate() = rule.collect(packageName = target, includeInStartupProfile = true) {
        // The setup screen's notification prompt would cover the hub: grant it up front.
        device.executeShellCommand("pm grant $target android.permission.POST_NOTIFICATIONS")
        pressHome()
        startActivityAndWait()
        // A fresh install asks how to set up; an empty library is enough.
        device.wait(Until.findObject(By.text("Set up without restoring")), 5_000)?.click()
        // The hub's top bar: its overflow menu leads to Settings.
        device.wait(Until.findObject(By.descStartsWith("More")), 20_000)?.click()
        device.wait(Until.findObject(By.text("Settings")), 5_000)?.click()
        device.wait(Until.findObject(By.text("Developer")), 5_000)?.let { developer ->
            developer.click()
            device.wait(Until.findObject(By.text("Performance & battery")), 5_000)?.click()
            device.waitForIdle()
            device.pressBack()
        }
        device.pressBack()
        device.pressBack()
        device.waitForIdle()
    }
}
