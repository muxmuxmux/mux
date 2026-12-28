# Find devices

An Apple Find My account signs in to Apple and reads the devices Apple makes available to that
account in Find My, including Family Sharing devices. Device details show the
status and last-seen time the provider reports. A provider position appears on the Map with its
source and time when known. Previously saved entries remain available with their manual source
and their original recorded and last-seen times. They can be viewed, edited and removed.

In **Accounts**, choose **Open Google Find Hub**. Mux shows the Google account addresses it knows
for the active profile, when available. **Choose account in Google** opens Google's account chooser
in the system browser, where you can use an existing browser sign-in or sign in with Google. Google
shows your devices, locations and controls on its own Find Hub page. This action creates no Mux
account and imports no device data.

Devices are keyed within an account. Two devices with the same name stay separate, and a device
visible in two accounts keeps an observation in each, with the sharing relationship for each account.
The account's device list and device channel label confirmed owned and family-shared observations.
If Apple lists the same device more than once in one account with conflicting ownership, Mux
shows it once with ownership unverified. That roster cannot enable Play Sound, group the device
in My profile, or suggest a contact link for it.
Confirmed owned devices with an exact verified match to [My profile](people.md#marking-yourself)
join it automatically. Devices without that match remain independent, and family-shared observations
can still be linked manually. Use Remove in My addresses to stop grouping an exact device automatically.
You can link a device to a contact using Merge from its contact profile. Its channel shows the saved observation
and up to 20 past status changes without generating messages, unread counts or notifications.
Each device opens a chat with the recorded observations in its timeline. The bottom action bar
shows Play Sound, Show on map and the paired device action when available. When a linked action
is unavailable, the chat shows the reason. The **Device chat actions** menu opens the provider,
contact profile, account and paired shortcut setup. **Open Mux chat** opens the exact paired
conversation for sending messages. A Find My device chat has no text composer.
Previous positions are not kept. Linking a device leaves existing
chat routes and their permissions intact.

## Provider access

Apple Find My signs in using the Apple Account and a six-digit code when Apple challenges the
sign-in. If you already have a code from a trusted Apple device, choose that method and enter it.
When Apple offers a trusted-device prompt, choosing that method asks Apple to prompt your
trusted Apple devices. Apple chooses the devices that receive it. A prompt stays open for up to
two minutes while Mux is on screen. Cancelling sign-in or leaving Mux closes it. If Apple
rejects a code, choose from its refreshed verification methods. Restart sign-in if the prompt expires.
If Apple offers SMS, choose a trusted phone number to ask Apple to send one text.
Only masked numbers are shown. Mux permits one text request to the phone you choose and blocks
SMS delivery requests made during initial sign-in. Apple verifies the code.
Mux uses the verification choices already returned by Apple during this sign-in and fetches a
challenge only if one has not been returned. If sign-in stops, the form explains what happened
and offers to open Apple Find My in the external browser. Sign-in diagnostics record the step,
SDK operation, error class and HTTP status when available. Provider replies and account details
are excluded from these diagnostics.
The local encrypted credential store holds the resulting session. The password and code are not
retained. Mux reads Apple Find My Devices using the pinned open-source go-icloud SDK. Apple controls
sign-in and device access. For a security key, legacy two-step verification, or a sign-in with no
supported method, use [Apple Find My](https://www.icloud.com/find) in your browser to access your devices.
Find My network items outside the authorized device list are not queried. Apple controls whether a
shared device's location is included. Mux shows a shared device without a map position when no position is available.
Signing in again from an account's settings requires that same Apple Account and preserves its existing profile memberships.

Provider refreshes run while Mux is on screen. Each account gets one refresh attempt per
15 minutes at most, and provider Retry-After and failure backoff can extend that interval.
If the provider is still loading family devices, Mux allows one additional roster request within that attempt.
Leaving the app cancels provider requests and closes the foreground session. Account removal clears the session, device observations
and channels on this device.

Play Sound in a connected device channel uses the exact authenticated device the provider
advertised as capable. Devices marked as family-shared can be opened in Apple Find My for its available
actions. Mux sends once per explicit tap, at most once per device per minute and six
times per account per rolling hour. Apple accepting the request does not confirm the device made sound. Manual entries can
open the official provider site or use their separately linked device actions.

## Linked device actions

In a device channel, **Add shortcut** lets you choose an existing pairing. A Mux pairing opens
its exact chat. A KDE Connect pairing offers **Send Ping** when the paired device is connected
and supports it. The choice shows what the shortcut does and displays pairing IDs when two
choices otherwise look the same. Choose **Save shortcut** to add it. The Find device's location
and contact grouping stay separate. Saving a shortcut sends nothing. Using it checks the active
profile and current pairing.
When the pairing is removed or its certificate changes, the saved link cannot address the
replacement. Ping uses the usual KDE Connect sending status.

Provider actions require an authenticated account and the exact discovered device. Contact links,
display names and old status cannot resolve a provider device.
