# Find devices

Accounts can keep separate Google Find Hub and Apple Find My device entries. Each entry has a name
and may have a saved status, position and last-seen time. A saved position appears on the Map with
its source. The time Mux saved the entry and the last-seen time are separate. When the last-seen time
is unknown, the position is still a saved position of unknown age.

Devices are keyed within an account. Two devices with the same name stay separate. A device can
be linked to a contact using the usual manual merge. Its channel shows the saved observation
and up to 20 past status changes without generating messages, unread counts or notifications.
Previous positions are not kept. Linking a device leaves existing
chat routes and their permissions intact.

## Provider access

Mux's saved entries are entered by the user. Mux has no connected session or automatic query for
the consumer Find Hub and Find My accounts. Each device channel can open the provider's site.
Choose the device there to see the latest status or play a sound where the provider offers it.
Removing an account here clears its saved observations and device channels.

## Linked device actions

In a device channel, choose a device that is already paired in Mux. A Messages pairing opens
the exact Mux chat. A KDE Connect pairing offers Ping when that device is connected and supports
it. Select a route explicitly even if the device and its paired endpoint already belong to the
same contact. The pairing ID helps distinguish devices with the same name. Linking sends
nothing. The action checks the active profile and current pairing.
When the pairing is removed or its certificate changes, the saved link cannot address the
replacement. Ping uses the usual KDE Connect sending status and [rate limit](kdeconnect.md#what-the-user-sees).

Provider reads, if supported, run only while Mux is on screen, within the authenticated account's
provider limits. They require a verified account and stable identifiers for devices. A control such
as Play Sound requires an explicit tap and an authenticated, exact-device action. Contact links,
display names and old status are insufficient to target a device.
