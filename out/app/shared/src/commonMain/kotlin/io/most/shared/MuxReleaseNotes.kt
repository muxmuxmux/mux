package io.most.shared

// Prepend one entry per release. Keep the notes short and give feature names enough context to read on their own.
// Dates come from the recorded package version codes at the cited revisions.
// Archived entries have versioned build notes but no retained delivery evidence used by this catalog.
internal val muxReleaseHistory = ReleaseHistory(listOf(
    release("1.0.157", "2026-12-31", "On Android, try Fast English (FUTO) dictation and keep camera photos in the original chat draft.", "Open Find My device history and actions in merged chats, and share your current or live location where supported.", "Send text to eligible Mux, LocalSend, KDE Connect, private BitChat, and Android Steam chats with Select multiple."),
    release("1.0.156", "2026-12-31", "Resume Google Takeout downloads after verification, including direct download links and Manage pages.", "Copy redacted Google Takeout browser diagnostics when a download stalls."),
    release("1.0.155", "2026-12-31", "See fresh Find My reports from linked family devices on their contacts, with the last saved location kept after expiry.", "Group nearby devices by contact on the map, with a fresh iPhone preferred for the pin.", "Recognize device icons and open each exact device’s details or saved point."),
    release("1.0.154", "2026-12-31", "Resume Google Photos Takeout after verification and see saved Apple Find My locations with device avatars.", "Find group chats by participant and use clearer arrows to jump to unread or latest messages.", "Add optional update-computer enrollment to public Android builds."),
    release("1.0.153", "2026-12-30", "Shake diagonally to open the feedback sheet on Android.", "Accept or decline LocalSend offers from the merged contact chat."),
    release("1.0.152", "2026-12-30", "Check for newer public GitHub updates on official Android developer builds and confirm before installing."),
    release("1.0.151", "2026-12-30", "Choose avatar pins or pinned rows in Pin settings, show pins in Inbox activity, and reorder shortcuts.", "Jump to new or latest messages and see one Inbox entry for paired copies of the same chat.", "Mux AI can use visible messages from the open chat when you send from its floating panel, including merged chats."),
    release("1.0.150", "2026-12-30", "Open Map from a profile to fit that contact’s visible locations above the card, including your own permitted phone location.", "Keep the last saved Find My pin and its report age visible when a check fails.", "See why Find My is waiting. Mux limits its own retry delays to one hour and honors longer waits from Apple."),
    release("1.0.149", "2026-12-29", "Copy verification codes on Mac to a concealed clipboard entry, and retry if the copy fails.", "Close chat actions when media opens, and open linked nearby devices in the same contact or Me chat.", "See online dots, story rings, named Find locations with their age, and your permitted phone location on the Map and your profile."),
    release("1.0.148", "2026-12-29", "Close the chat action menu when you open media on Mac.", "See online dots and story rings, and open linked nearby devices in the same contact or Me chat.", "See named Find device locations with their age and your permitted phone location on the Map and your profile."),
    release("1.0.147", "2026-12-29", "Use one green indicator for online status and live locations. Keep story rings visible.", "See shared and device locations on the Map, including your own location from foreground GPS.", "Find the Map below Connections on contact profiles. Photo locations respect the active profile."),
    release("1.0.146", "2026-12-28", "Request Apple Find My locations on the first eligible check after opening Mux.", "See when Find My last checked for locations and when the next check is due."),
    release("1.0.145", "2026-12-28", "Use one Map filters button, browse all past activity, and see clearer travel endpoints and clusters.", "See online and live locations with a green dot, active stories with a ring, and locations below Connections on profiles.", "Keep private locations out of Mux AI map images and refresh map results when access changes."),
    release("1.0.144", "2026-12-28", "Keep renewed Apple Find My sessions through temporary device-list failures.", "Copy or rule out verification codes from Android message notifications, and use Android SMS Autofill during Apple verification."),
    release("1.0.143", "2026-12-28", "Keep renewed Apple Find My sessions through temporary device-list failures.", "Copy or rule out verification codes from Android message notifications, and use Android SMS Autofill during Apple verification."),
    release("1.0.142", "2026-12-28", "See the latest Find My device positions on contact maps, with Live on fresh reports.", "Try to renew an expired Apple Find My session during refresh before asking you to sign in again.", "Apply received WhatsApp live location updates when they match one original share."),
    release("1.0.141", "2026-12-28", "Expand a network row to see all its accounts. A single account opens directly.", "Remove the Google Find Hub browser shortcut from Accounts."),
    release("1.0.140", "2026-12-27", "Expand grouped accounts and imports as needed, and see alerts on the group headings.", "Use the Search and add icon to find people or select recipients, then choose Group or Blast."),
    release("1.0.139", "2026-12-27", "See Apple Find My family devices, group verified own devices in My profile, and use available actions in device chats.", "See saved addresses, device locations and active live shares in contact maps.", "Start chats, groups and blasts from Search and add. Back restores the search and selected recipients."),
    release("1.0.138", "2026-12-27", "Request an Apple Find My verification prompt on trusted Apple devices when Apple offers it.", "See clearer Apple Find My sign-in errors and open Find My in your browser when needed.", "Open Google Find Hub through Google's account chooser in your browser."),
    release("1.0.137", "2026-12-27", "Choose a trusted phone number to request an Apple Find My verification text."),
    release("1.0.136", "2026-12-27", "Continue to the trusted-device verification code when Apple Find My sign-in requires two-factor authentication."),
    release("1.0.135", "2026-12-27", "Sign in to Apple Find My to check device status while Mux is open and play sounds on supported devices.", "Keep saved Find entries and remove new placeholder account setup.", "Recognize ready Instagram follower and following exports and import deferred LinkedIn browser downloads."),
    release("1.0.130", "2026-12-26", "Save Google Find Hub and Apple Find My devices by entering their details or pasting a selected browser capture.", "See saved status in device chats and show saved positions on the map.", "Open the exact linked paired chat or send a Ping to the linked KDE Connect device."),
    release("1.0.128", "2026-12-26", "Create Matters directly in Mux AI, use instructions from the open conversation, and process incoming messages sooner.", "Warm up Talk before recording, call directly from contacts, and keep the ended-call screen open.", "Select recipients in Search to start a group chat or Blast."),
    release("1.0.127", "2026-12-26", "Recognize approximate archive sizes in Facebook and Instagram exports, and offer file import or an external browser from the guided menu.", "Ask Mux AI to search the public web or read public pages in chats and Matters.", "See matching local contacts as you type while search loads messages and other results."),
    release("1.0.126", "2026-12-25", "Show the network icon on Android notifications, keep it on stacks from one network, and use the Mux icon for mixed stacks."),
    release("1.0.125", "2026-12-25", "Show imported chat messages alongside the control for loading earlier history."),
    release("1.0.124", "2026-12-25", "Open linked Matters from conversations and get alerted when a Matter needs a concrete action.", "Keep chats unread when the Mac window is closed, minimized, or hidden, and replace an existing archive export.", "Import old missed calls as read, finish approved MCP actions after disconnects, and remove sign-ins file transfer."),
    release("1.0.123", "2026-12-25", "Sync Gmail drafts with less background work and keep queued Gmail actions through a restart.", "Keep Calendar events visible while they refresh and prevent duplicate sends for attachments, locations, and events.", "Recover an open email when macOS restarts its web process and release Android’s Wi-Fi multicast lock when the connection stops."),
    release("1.0.122", "2026-12-25", "Keep messages unread while Mux is in the background, and mark chats read when they’re open in a floating window.", "Keep new text in the composer while a scheduled or translated message is sent.", "Keep Search open if a chat can’t load, and load a person’s photos when their photo strip comes into view."),
    release("1.0.121", "2026-12-24", "Open Mux AI over the current Android app and return there when dismissed.", "Show dictated text sooner and refine it as you speak."),
    release("1.0.120", "2026-12-24", "Recognize ready Facebook Friends exports and offer their download."),
    release("1.0.119", "2026-12-24", "Load chat, email, and contact lists with fewer repeated reads.", "Keep Gmail draft edits during export and prevent duplicate Talk sends.", "Use the device time zone for night sync and count sleep in background timers."),
    release("1.0.117", "2026-12-24", "Open Mux AI Talk from your Android system assistant shortcut.", "Keep the shared Browser tab available while you use other parts of Mux."),
    release("1.0.116", "2026-12-24", "Keep Browser tabs and Mux AI below the Android status bar and restore the full page width."),
    release("1.0.115", "2026-12-23", "Keep Browser controls in place during loading and use Mux AI to control a shared tab.", "Open links in Mux Browser by default and use the toolbar to switch to your system browser.", "Keep keypad and rotary controls inside Phone’s floating dialpad."),
    release("1.0.114", "2026-12-23", "Open Browser from the sidebar and share a tab with Mux AI to read or navigate the page.", "Keep Home controls visible until scrolling and align the Mux AI launcher with them."),
    release("1.0.113", "2026-12-22", "Show a countdown to the scheduled start and update the same Calendar notification for each event.", "Save all available photos and videos from an open album.", "See who reacted when the network supplies their identities, and keep composing while text or attachments send."),
    release("1.0.112", "2026-12-22", "Save confirmed Facebook export receipts for accounts that already have a monthly export schedule."),
    release("1.0.111", "2026-12-22", "Resume Facebook exports when a download has several parts.", "Ask Mux AI to open more destinations, or use Talk from its floating chat when recording is available."),
    release("1.0.110", "2026-12-21", "Ask Mux AI to open a chat, a person, or Map in the active profile.", "Tap the floating Mux AI button to start listening when microphone access is available."),
    release("1.0.109", "2026-12-21", "Alert once for a burst of messages in the same Android conversation.", "Keep merge suggestions and their scroll position stable, and sync eligible contact decisions across paired devices.", "See saved Inbox and chat content sooner, and open a person’s chats while other details load."),
    release("1.0.107", "2026-12-21", "Drop files from Finder into a Mac chat draft.", "Fit outgoing chat photos and videos to the selected chat’s media limits."),
    release("1.0.106", "2026-12-20", "Show contact addresses and tracked activities on Map, share the visible map with Mux AI, and sync paired Phone SMS to desktop."),
    release("1.0.104", "2026-12-20", "Reduce background Bluetooth retries and Device Sync work, and pause Graph animation when its layout settles."),
    release("1.0.103", "2026-12-19", "Hide the message author’s own avatar from its read receipts."),
    release("1.0.102", "2026-12-18", "Give the floating Phone keypad even side and bottom spacing on narrow screens."),
    release("1.0.101", "2026-12-18", "Use one editable number field and a centered floating keypad with even spacing on Phone."),
    release("1.0.100", "2026-12-18", "Recover paired-device connections on the same Wi-Fi and sync pinned Global channels.",
        "Restore missing iMessage text that is still on the paired Mac."),
    release("1.0.99", "2026-12-18", "Recover paired-device connections, see incoming reply suggestions refresh, and use saved chat defaults in MCP. Wide Mac windows show Inbox in three panes."),
        release("1.0.98", "2026-12-18", "Open supported channel threads and Telegram topics, and import ready Facebook downloads."),
        release("1.0.97", "2026-12-18", "See release dates and a NEW divider in Changelog."),
    release("1.0.96", "2026-12-18", "See a Matter’s original details and links in its creation status."), // d796b0336
    release("1.0.95", "2026-12-17", "Open Facebook, Instagram, and LinkedIn imports directly in the provider browser.",
        "Follow Facebook export progress in the browser and import the selected LinkedIn download.",
        "Read the changelog for each Mux release."), // af50db1bc
    release("1.0.94", "2026-12-17", "Edit a Matter’s title, details and next action directly in its conversation."), // 4c2c1ad97
    release("1.0.93", "2026-12-17", "Add a local note to a Matter. Sending a message from the Matter still asks for approval."), // 8ab7c1bf6
    release("1.0.92", "2026-12-17", "Open a Matter and continue its conversation in one thread."), // efd39d5ef
    release("1.0.91", "2026-12-16", "Find messages synced from a paired device under their original network in Accounts."), // 37ba49751
    release("1.0.90", "2026-12-16", "Show a suggested reply in its chat and hold it to copy into the composer.",
        "Ask Mux AI to notify you about a Matter. Older conversations stay available when Mux AI summarizes them."), // c35253ebf
    release("1.0.89", "2026-12-16", "Show loading progress when opening a chat with older messages.",
        "Keep personal instructions for each Mux AI profile and see saved contact details in a person’s profile."), // bf40b6224
    release("1.0.88", "2026-12-16", "Load the selected Instagram story automatically, read Facebook export activity, and center the rotary dial."), // 69f2c55e7
    release("1.0.87", "2026-12-16", "Continue Discord QR sign-in on Mac if Discord asks for an additional verification step."), // 4eb32bb3a
    release("1.0.86", "2026-12-15", "See why Mux AI stopped processing a group of incoming messages."), // 0d6f42b64
    release("1.0.85", "2026-12-15", "Keep selected photos and files in the message box before sending.",
        "Keep Android responsive while starting its background service and apply unread changes immediately."), // 3e60a90e9
    release("1.0.84", "2026-12-15", "Mux AI can organize ongoing tasks and updates as Matters, with their own conversations and revision history."), // 9bf167a49
    release("1.0.83", "2026-12-14", "Open the Phone keypad over recent numbers and enter a rotary digit by turning to the stop and releasing."), // 333b12ee3
    release("1.0.82", "2026-12-14", "Find saved contacts by typing a phone number with or without punctuation."), // 69ada692a
    release("1.0.81", "2026-12-14", "Process incoming messages with the selected Mux AI provider. Granite is available as an optional local model."), // 2fce3a232
    archived("1.0.80", "2026-12-14", "Show the keypad on the Phone page and offer expiry in supported Telegram direct chats."), // 3e0694ad2
    archived("1.0.79", "2026-12-14", "Read Mux AI’s processing runs as chat turns and see connection details in Android’s ongoing notification."), // 53efc29e7
    archived("1.0.78", "2026-12-12", "Keep Inbox counts visible when switching pages and retry overdue reminders after Android starts."), // 5e3133d69
    archived("1.0.77", "2026-12-12", "Keep paired-device status current and preserve Android notification channel choices during background checks."), // 7956f7aae
    archived("1.0.76", "2026-12-12", "Review newer tracking details and choose which paired device processes an eligible Discord direct chat."), // ff4ca0e17
    archived("1.0.75", "2026-12-12", "Place the online and network indicators consistently on pinned Inbox avatars."), // 9255e55d5
    archived("1.0.74", "2026-12-12", "See incoming-message processing and its results together in the Mux AI conversation."), // 788df2911
    archived("1.0.73", "2026-12-12", "Review a missing parcel or trip detail that Mux AI finds in a matching message."), // 4c635247f
    archived("1.0.72", "2026-12-12", "Sync eligible Follow-ups across paired devices by default and see their linked tracking items."), // 88d7e1a7f
    archived("1.0.71", "2026-12-11", "See which paired device handles incoming Mux AI work and whether a handoff is in progress."), // 1e1ae02d1
    archived("1.0.70", "2026-12-11", "Sync Follow-ups and review conflicting edits from paired devices."), // 0fb0baf80
    archived("1.0.69", "2026-12-11", "See incoming-message processing controls and save a private example for testing."), // 56d97fc59
    archived("1.0.68", "2026-12-11", "Keep Google Docs notification senders out of contact suggestions and group chats with your own paired devices under Me."), // ba662f5dc
    archived("1.0.67", "2026-12-11", "Sync contact merge and split decisions and view eligible imported message history on a paired device."), // 54f9648be
    archived("1.0.66", "2026-12-11", "Catch up on older iMessages from a paired Mac."), // 153649689
    archived("1.0.65", "2026-12-11", "Show matching contacts first and highlight matching words in search results."), // d0a83a4e8
    archived("1.0.64", "2026-12-11", "Open a LinkedIn contact without sending a message just to create the chat."), // 79ff5537b
    archived("1.0.63", "2026-12-11", "Use one invitation for paired history and direct Mux messages, with progress for both devices."), // 46f844703
    archived("1.0.62", "2026-12-11", "Show message matches while Inbox search continues loading conversations."), // 4621618a5
    release("1.0.61", "2026-12-11", "Rank Inbox search results and show incoming-message processing in Mux AI chat."), // 07c1d17d5
    archived("1.0.60", "2026-12-10", "Connect chats before repairing the search index and keep the Inbox usable during repair."), // ef781ce85
    release("1.0.59", "2026-12-10", "View eligible history from a paired device and send photos, files and messages in a private Mux chat."), // 0e3f74ec7
    archived("1.0.58", "2026-12-10", "Enable Stories separately for each account and reopen Inbox drafts in their original chats."), // 13f42f5b9
    archived("1.0.57", "2026-12-10", "Refresh eligible Instagram stories in the background and play Instagram and Facebook story videos."), // aedbc1b3b
    archived("1.0.56", "2026-12-10", "Keep the floating Mux AI panel inside Mux when switching apps."), // be9d6a69d
    archived("1.0.55", "2026-12-09", "Enable a floating Mux AI button on Android and reopen it while using another app."), // 218ebfa18
    archived("1.0.54", "2026-12-09", "Review confirmed Calendar actions in Mux AI and resume an interrupted archive import at the next file."), // 31a9b463b
    archived("1.0.53", "2026-12-09", "Keep loaded Home pages ready while swiping and show the result of Mux AI’s draft and bulk-message actions."), // 6a0c35e0e
    archived("1.0.52", "2026-12-09", "Let Mux AI create a named calendar on Android when you grant calendar access."), // cb3c27edd
    archived("1.0.51", "2026-12-09", "Review your own profile before importing it from Facebook and keep email history after reporting spam."), // c416af107
    archived("1.0.50", "2026-12-09", "Ask Mux AI from the chat, contact, Calendar or Map page you are viewing."), // aa3f52824
    archived("1.0.49", "2026-12-09", "Process groups of incoming messages and email in the background and show when the device loses its connection."), // a37b9ae96
    archived("1.0.48", "2026-12-09", "Open the sidebar in a narrow window and read Follow-up updates in a conversation."), // 52537f6f4
    archived("1.0.47", "2026-12-09", "Open a Follow-up to see its history and inspect the messages behind a pending Mux AI suggestion."), // 9b4027dd1
    archived("1.0.46", "2026-12-09", "Check which chats Mux AI can process and dismiss unwanted suggestions."), // 56e22f72e
    archived("1.0.45", "2026-12-09", "Keep Facebook and Instagram imports working through browser redirects and Android’s Files app."), // 47f330f0b
    archived("1.0.44", "2026-12-09", "Choose and crop a contact photo and recover if the Android photo picker cannot finish."), // a56b65570
    archived("1.0.43", "2026-12-08", "Find active and past Follow-ups together and see Calendar events in the Inbox when they start."), // 407f805a5
    archived("1.0.42", "2026-12-08", "Create a Follow-up from the Inbox, then close or reopen it with its history intact."), // 6e3007a2a
    release("1.0.41", "2026-12-08", "Keep incomplete Gmail history records out of People search and contact merge suggestions.",
        "Show email delivery status from the outgoing mail server."), // v1.0.41 / 681fd20eb
    archived("1.0.40", "2026-12-08", "Review contact pins and merge decisions when restoring a Mux archive."), // 718ae4e17
    archived("1.0.39", "2026-12-08", "Reduce idle picture checks on battery and reconnect accounts after the screen or network wakes."), // c316871eb
    archived("1.0.38", "2026-12-07", "Show pictures on Calendar events and reminders, and preview pasted photos before sending."), // 9038cba34
    archived("1.0.36", "2026-12-06", "Delete writable calendar events and edit future occurrences of a repeating event."), // 05d4b4cd7
    archived("1.0.35", "2026-12-06", "Save a named contact from the dial pad and use its circular number keys to make a call."), // 80b0d8e5f
    archived("1.0.34", "2026-12-06", "Open a profile from a phone number and save or share media from the chat viewer."), // b8fd52b8c
    archived("1.0.33", "2026-12-06", "Switch between the rotary and regular dial pads without leaving Phone."), // d1bab0a6d
    archived("1.0.32", "2026-12-04", "Set permissions for external Mux tools and keep contact split and merge decisions in backups."), // 218ac014f
    archived("1.0.31", "2026-12-04", "Recover encrypted Messenger history using your secure storage PIN in Accounts."), // caeb0221b
    archived("1.0.30", "2026-12-04", "Export and restore larger encrypted Mux archives."), // 2e06bdda4
    archived("1.0.29", "2026-12-04", "Choose your trained voice and allow images from a specific verified email sender."), // 28b2de66c
    archived("1.0.28", "2026-12-04", "Train a voice from long videos with lower memory usage."), // 29c097a6a
    archived("1.0.27", "2026-12-04", "Use your trained voice in Talk and see progress while importing videos for training."), // 4aa6fd7c4
    archived("1.0.26", "2026-12-04", "Go back through Stories, restore a dismissed merge suggestion with Undo, and keep longer Talk recordings."), // bbd805fd6
    archived("1.0.25", "2026-12-04", "Keep the current story open when the story list refreshes."), // ca9ba51f9
    archived("1.0.24", "2026-12-03", "Open a profile from the dial pad and choose where to save a new phone contact."), // d29ccff17
    archived("1.0.23", "2026-12-03", "Keep voice recordings for retry and load the selected speech model earlier."), // 96725e5e7
    archived("1.0.22", "2026-12-03", "See clearer instructions the first time Android installs an update automatically."), // d7f7600f6
    archived("1.0.21", "2026-12-03", "Merge a suggested contact right away and undo it if needed."), // 83304514e
    archived("1.0.20", "2026-12-03", "See four merge suggestions at a time and install direct Android updates while Mux is idle."), // e7440f260
    archived("1.0.19", "2026-12-03", "Move messages to the mail server’s Junk or Archive folder and return messages marked Not spam to the Inbox."), // 4c73c1d4d
    archived("1.0.18", "2026-12-03", "Protect saved Mac sign-ins with a key stored in the macOS Keychain."), // 5e34bf289
    archived("1.0.17", "2026-12-03", "Save and rename phone contacts from the dial pad, call history and profiles."), // cc5aa8dc8
    archived("1.0.16", "2026-12-03", "Use a rotary dial, see pictures on requests, and share content from Android apps to a Mux chat."), // e7254538a
    archived("1.0.15", "2026-12-03", "Keep an unsent draft when switching away from Mux."), // 406596b64
    archived("1.0.14", "2026-12-03", "Connect with someone from their profile and review merge suggestions for alternate names."), // 504465954
    archived("1.0.13", "2026-12-03", "See shared WhatsApp groups and ask Mux for today’s meetings across calendars."), // 6bda723b0
    archived("1.0.12", "2026-12-03", "See shared address-book labels in Connections and why an action still needs approval."), // 3e78ea0da
    archived("1.0.11", "2026-12-03", "Show places from more sources on the Map and reduce unnecessary phone contact scans."), // 65c3a3e48
    archived("1.0.10", "2026-12-03", "Keep people who share a phone number separate and reconnect idle Telegram accounts less often."), // 76b20f933
    archived("1.0.9", "2026-12-03", "Find source releases and the issue-report form from About."), // 29be06e9a
    archived("1.0.8", "2026-12-03", "Hide Mux from screen sharing and recording through Privacy & security settings."), // a917cd8e2
    archived("1.0.7", "2026-12-03", "Train a voice from videos or files and choose it for Mux replies."), // cf87a426f
    archived("1.0.6", "2026-12-03", "Choose how much Mux can work in the background and pull down to refresh accounts."), // 45f70d404
    archived("1.0.5", "2026-12-03", "Restore old encrypted Messenger chats and get a more deliberate shake gesture for feedback."), // 358676330
    archived("1.0.4", "2026-12-02", "Start chats from multiple selected networks and identify locations guessed from a phone number."), // 7078c65fa
    archived("1.0.3", "2026-12-02", "See reachable networks on merged contacts and share live location in Telegram."), // 74ba845c8
    archived("1.0.2", "2026-12-02", "Download voices for Talk and install updates from inside the direct Android app."), // 77d40ca26
))

private fun release(version: String, date: String?, vararg summaries: String) =
    ReleaseNote(requireNotNull(ReleaseVersion.parse(version)), summaries.toList(), archived = false, date = date)

private fun archived(version: String, date: String?, vararg summaries: String) =
    ReleaseNote(requireNotNull(ReleaseVersion.parse(version)), summaries.toList(), archived = true, date = date)
