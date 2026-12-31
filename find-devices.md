# Find devices

An Apple Find My account signs in to Apple and reads the devices Apple makes available to that
account in Find My, including Family Sharing devices. Device details show the
status and last-seen time the provider reports. The contact’s Map shows the most recent points
for its visible devices. Apple Find My devices linked to the same contact share a pin when every
pair of points is within 25 metres. The pin prefers a fresh iPhone, then another fresh device,
then the most recent saved report. Device pins use the same circle size and indicators as other
map pins. They show the representative device’s saved picture when available, or an icon based on
its reported type. Tapping a pin shows each device, its name and type, provider, account, report
time, and exact device chat. A newer point updates the Map without keeping a movement trail.
A Find My report with valid coordinates and a provider timestamp less than 15 minutes old
shows a green **Live** indicator unless Apple marks the location old or unfinished. An offline
device can still have a fresh location. The indicator expires 15 minutes after the provider's
report, even if Mux rereads it or receives device status without a new position. The last saved
point stays on the Map with its report age even after a failed check. An undated point stays
visible with its report time unavailable. A check that returns the same report, an
older report, no position, or an incomplete device list does not erase or renew a newer point.
An Apple point already saved without **Live** stays saved-only when the same coordinates and
provider timestamp are returned again. A newer report can supply a new **Live** indicator.
An undated reply does not replace a point with a known report time. If the provider explicitly
disables location access for the device, Mux clears its saved point. Account and profile visibility
still apply. A device for which Mux has no saved position has no Map pin.
Previously saved manual entries keep their manual source and original times. They can be
viewed, edited and removed.

Devices are keyed within an account. Two devices with the same name stay separate, and a device
visible in two accounts keeps an observation in each, with the sharing relationship for each account.
The account's device list and device channel label confirmed owned and family-shared observations.
If Apple lists the same device more than once in one account with conflicting ownership, Mux
shows it once with ownership unverified. That roster cannot enable Play Sound, group the device
in My profile, or suggest a contact link for it. Mux can keep the newest valid point returned
for that exact device in the same account unless a duplicate explicitly disables location.
Confirmed owned devices with an exact verified match to [My profile](people.md#marking-yourself)
join it automatically. Apple identifies family sharing without identifying the matching Mux
contact. Use **Merge** from the device's contact profile to link the exact device to its owner.
The link follows the person's current merge and split choices. Scoped fresh observations then
show the green **Live location** dot on that contact in the Hub, chats, profile and Map. Several
linked devices share the contact's dot and keep their exact device channels and observations.
Use **Remove** in **My addresses** to stop grouping an exact device automatically. Its channel
shows the saved observation and up to 20 past status changes without generating messages, unread
counts or notifications.
For connected accounts, a new check or last-seen time updates the current observation without
adding another status entry.
The device’s exact channel opens a chat with its recorded observations in the timeline. A Hub row
for a contact with linked device identities opens the person’s merged chat, from which each exact
device channel remains available. The merged timeline shows the saved status and status changes from the linked devices visible in the current profile
and chat filters. These rows identify the device and provider, show when the observation was
recorded, and open the exact device channel. They do not change the thread’s read position or
unread count, activity order, or list of text destinations. The bottom action bar
shows Play Sound, Show on map and the paired device action when available. When a linked action
is unavailable, the chat shows the reason. The **Device chat actions** menu opens the provider,
contact profile, account and paired shortcut setup. **Open Mux chat** opens the exact paired
conversation for sending messages. A Find My device chat has no text composer.
Previous positions are not kept. Linking a device leaves existing
chat routes and their permissions intact.

## Find My in a merged chat

**Find My devices** appears above the merged chat timeline when the active profile and chat
filters include linked Apple devices. Open it to choose a device by its name, picture or type,
and account. **Open device chat** opens that exact device’s status history and any linked Mux or
KDE Connect shortcut. A device with a saved position offers **Show on map** for that exact point.
**Play Sound** checks the selected device’s current Apple capability before enabling the action.
For a Family Sharing device, **Open in Apple Find My** leads to Apple’s available actions.
Switching devices does not change the merged chat’s reply route.

## Provider access

Apple Find My signs in using the Apple Account and a six-digit code when Apple challenges the
sign-in. If you already have a code from a trusted Apple device, choose that method and enter it.
When Apple offers a trusted-device prompt, choosing that method asks Apple to prompt your
trusted Apple devices. Apple chooses the devices that receive it. A prompt stays open for up to
two minutes while Mux is on screen. Cancelling sign-in or leaving Mux closes it. If Apple
rejects a code, choose from its refreshed verification methods. Restart sign-in if the prompt expires.
If Apple offers SMS, choose a trusted phone number to ask Apple to send one text.
Only masked numbers are shown. Mux permits one text request to the phone you choose and blocks
SMS delivery requests made during initial sign-in. On Android, the verification field for a
requested text can use the system Autofill service's SMS code suggestion. You can paste or enter
the code yourself, and you still choose **Continue** to have Apple verify it.
Mux uses the verification choices already returned by Apple during this sign-in and fetches a
challenge only if one has not been returned. If sign-in stops, the form explains what happened
and offers to open Apple Find My in the external browser. Sign-in diagnostics record the step,
SDK operation, error class and HTTP status when available. Provider replies and account details
are excluded from these diagnostics.
The local encrypted credential store holds the resulting session and its provider-issued renewal
details. If Apple rejects a Find My session during a foreground refresh, Mux makes one attempt to
resume the saved sign-in. With a saved Apple web sign-in cookie, the SDK asks Apple to validate it
first. A rejected cookie can fall back to Apple’s saved-token renewal in the same attempt.
A provider rate limit or retry time stops either step until the next allowed check. Mux requires
Apple to confirm the same account, a trusted sign-in with no pending verification or terms, and an
Apple HTTPS Find My service. It saves the validated session before reading the device list.
If the list is temporarily unavailable, the next permitted attempt uses that saved renewal.
A temporary failure before renewal leaves the previously saved session available.
If Apple requires verification or rejects the saved credentials, sign in again in account settings.
Mux preserves the saved session when a renewal returning HTTP 421 cannot be verified as a permanent
sign-in failure, and offers to sign in again to the same account. That option waits out any active
provider delay or earlier wait whose origin is unknown.
Mux leaves terms acceptance to Apple’s site. Mux saves valid session updates Apple returns during
successful Find My reads. The password and code are not retained. Mux reads Apple Find My Devices
using the pinned open-source go-icloud SDK. Apple controls sign-in and device access. For a security
key, legacy two-step verification, or a sign-in with no
supported method, use [Apple Find My](https://www.icloud.com/find) in your browser to access your devices.
Find My network items outside the authorized device list are not queried. Apple controls whether a
shared device's location is included. Mux accepts valid coordinates Apple returned for a listed
device when Apple omits the location capability flag. An explicit location disable still clears
the saved point. A shared device with no saved point stays visible in the device list.
Signing in again from an account's settings requires that same Apple Account and preserves its existing profile memberships.

Provider refreshes run while Mux is on screen. Each account gets one refresh attempt per
15 minutes at most. After ordinary failures the waiting periods are 15 minutes, 30 minutes and
then at most one hour. A provider’s explicit retry deadline can require a longer wait, including
a deadline received during Play Sound or just as the app leaves the foreground. Mux honors
an existing saved wait when its origin was not recorded.
A refresh reserves its normal interval when its first provider request is ready to go out.
Leaving before that request does not postpone the next check. When the request may have reached
the provider, the interval still applies.
A failed refresh records its phase, error class and HTTP status when available. A temporary
error reading the encrypted credential store keeps the account connected and follows the same
backoff. A missing saved session requires signing in again.
If Apple supplies a continuation and its device discovery has not already requested locations
during the family readiness check, Mux asks once for current locations in that same attempt.
That request takes the place of further family polling for the fresh session. An existing
session retains its single retry when Apple is still loading family devices.
The account screen shows when the next check can run, why it is waiting, and when a check last
succeeded or whether Mux has recorded no successful check. It also shows any more recent
failure. Each visible device row shows its saved time, the age of its last position when supplied,
or that it has no saved point or the provider has disabled location.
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
