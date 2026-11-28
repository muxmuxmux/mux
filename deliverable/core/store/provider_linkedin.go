package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const (
	LinkedInConnectionCollection = "linkedin.archive.connections"
	LinkedInMessageCollection    = "linkedin.archive.messages"
	LinkedInInvitationCollection = "linkedin.archive.invitations"
	linkedInArchiveSchema        = 1
)

func recordLinkedInConnections(ctx context.Context, tx *sql.Tx, owner string, entries []DirectoryEntry, ids []int64) error {
	records := make([]ProviderRecord, 0, len(entries))
	for i, entry := range entries {
		record := ProviderRecord{NativeKey: entry.NativeID, Kind: "identity", IdentityID: &ids[i]}
		record.addFact("contact.name", entry.Name)
		record.addFact("contact.profile_url", entry.Extra["export_url"])
		record.addFact("employment.company", entry.Extra["export_company"])
		record.addFact("employment.title", entry.Extra["export_position"])
		record.addFact("connection.date", entry.Extra["export_date"])
		record.addFact("relationship.kind", entry.Relation)
		for _, key := range entry.Keys {
			if key[0] == "email" {
				record.addFact("contact.email", key[1])
			}
		}
		records = append(records, record)
	}
	return applyProviderBatch(ctx, tx, providerBatch{accountID: owner, collection: LinkedInConnectionCollection,
		schemaVersion: linkedInArchiveSchema, coverage: providerSnapshot, records: records})
}

func recordLinkedInHistory(ctx context.Context, tx *sql.Tx, owner string, sections map[string][]LinkedInArchiveEntry) error {
	for _, section := range []struct{ kind, collection string }{
		{LinkedInArchiveMessage, LinkedInMessageCollection},
		{LinkedInArchiveInvitation, LinkedInInvitationCollection},
	} {
		rows, present := sections[section.kind]
		if !present {
			continue
		}
		records := make([]ProviderRecord, 0, len(rows))
		for ordinal, entry := range rows {
			// The export lacks stable per-message and per-invitation IDs. These keys address an
			// exact row within the committed section revision and are never used to merge chats.
			record := ProviderRecord{NativeKey: fmt.Sprintf("%016x", ordinal), Kind: section.kind, ArchiveOrdinal: &ordinal}
			if entry.Timestamp != 0 {
				record.addFact("history.occurred_at", providerInstant(entry.Timestamp))
			}
			if LinkedInProfileSlug(entry.FromURL) != "" {
				record.addFact("history.from_url", entry.FromURL)
			}
			if LinkedInProfileSlug(entry.ToURL) != "" {
				record.addFact("history.to_url", entry.ToURL)
			}
			if section.kind == LinkedInArchiveMessage {
				record.addFact("message.conversation", entry.Conversation)
			} else {
				record.addFact("request.direction", strings.ToLower(entry.Direction))
				record.addFact("request.actionability", "historical")
			}
			records = append(records, record)
		}
		if err := applyProviderBatch(ctx, tx, providerBatch{accountID: owner, collection: section.collection,
			schemaVersion: linkedInArchiveSchema, coverage: providerSnapshot, records: records}); err != nil {
			return err
		}
	}
	return nil
}

func forgetLinkedInProviderStreams(ctx context.Context, tx *sql.Tx, owner string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM most_provider_stream WHERE account_id=? AND collection IN (?,?,?)`,
		owner, LinkedInConnectionCollection, LinkedInMessageCollection, LinkedInInvitationCollection)
	return err
}
