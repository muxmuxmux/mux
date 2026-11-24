# Sync between devices

Each device fetches every source itself, so items are never synced between devices.

## Read state

Read state syncs through the networks themselves, for example IMAP `\Seen` for email.

## User-curated state (P2)

What should match across the Mac and the phone is the state the user curates:

- manual person merges and splits, and group merges and splits (the `merge_op` log)
- pins, archive, reminders and mute (hub pins, archive and reminders are keyed by a stable thread
  key; see [data-model.md](data-model.md#pins))
- drafts, keyed the same way (see [data-model.md](data-model.md#drafts))
- user labels and the threads that carry them
- profiles: their settings, members, assignments and exclusions (the active profile stays per
  device)

The learned reply bank (see [suggested-replies.md](suggested-replies.md)) never syncs: it stays on
the device that learned it.

In the MVP, user-curated state does not sync. Auto-merges are deterministic from the same contacts,
so both devices mostly agree without it.

At P2, `most` syncs these op logs as encrypted, append-only files through any blob store: iCloud
Drive, a Google Drive app folder, or a self-hosted WebDAV server. Conflicts resolve last-writer-wins
per key.
