package store

import (
	"strings"

	"github.com/google/uuid"
	"maunium.net/go/mautrix/id"
)

// DeviceSyncHistoryFor verifies a presentation association using the paired source's
// existing account key. It grants no provider, message or sync permissions.
func (a *Account) DeviceSyncHistoryFor(local *Account) bool {
	return canonicalDeviceSyncLogin(local) && a.deviceSyncHistoryForAccountID(local.Network, local.ID)
}

// DeviceSyncHistoryForImportedSetup groups a peer source with an archived setup descriptor
// in Accounts. An exact hash match only identifies the recorded source, without a local login.
func (a *Account) DeviceSyncHistoryForImportedSetup(archive ArchiveAccount) bool {
	if archive.ProfileID != GlobalProfile || archive.Kind != "chat" ||
		archive.sourceAccountID != archive.Network+":"+archive.providerID {
		return false
	}
	switch archive.Network {
	case "googlechat", "instagram", "linkedin":
		return validDeviceSyncPrincipal(archive.Network, archive.providerID) &&
			a.deviceSyncHistoryForAccountID(archive.Network, archive.sourceAccountID)
	default:
		return false
	}
}

func (a *Account) deviceSyncHistoryForAccountID(network, accountID string) bool {
	if a == nil || a.Network != network || !deviceSyncHex(a.PeerDeviceID, 64) || !deviceSyncHex(a.peerGeneration, 32) {
		return false
	}
	key := deviceSyncAccountKey(a.peerGeneration, accountID)
	return a.ID == deviceSyncProjectedAccountID(a.PeerDeviceID, a.peerGeneration, key)
}

func canonicalDeviceSyncLogin(account *Account) bool {
	if account == nil || account.Kind != "chat" || account.PeerDeviceID != "" ||
		account.BridgeID != account.Network || account.LoginID == "" ||
		account.ID != account.BridgeID+":"+account.LoginID {
		return false
	}
	return validDeviceSyncPrincipal(account.Network, account.LoginID)
}

func validDeviceSyncPrincipal(network, principal string) bool {
	if principal == "" {
		return false
	}
	switch network {
	case "matrix":
		// Matrix login IDs retain the full authenticated server-scoped MXID.
		_, _, err := id.UserID(principal).ParseAndValidateRelaxed()
		return err == nil
	case "discord", "telegram", "messenger", "instagram", "whatsapp", "googlechat", "x":
		// These connectors obtain the account principal from the authenticated
		// provider. A contact number or user-supplied label is not used here.
		return len(principal) <= 32 && principal[0] != '0' &&
			strings.IndexFunc(principal, func(r rune) bool { return r < '0' || r > '9' }) == -1
	case "signal":
		// Signal's linked-device provisioning supplies the account ACI as a UUID.
		aci, err := uuid.Parse(principal)
		return err == nil && aci != uuid.Nil && aci.String() == principal
	case "slack":
		// Both Slack login flows bind the exact authenticated workspace and user.
		team, user, ok := strings.Cut(principal, "-")
		return ok && slackDeviceSyncID(team, "T") && slackDeviceSyncID(user, "UW")
	case "linkedin":
		// LinkedIn uses the member ID of the authenticated MiniProfile URN.
		return len(principal) <= 128 && strings.IndexFunc(principal, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
		}) == -1
	default:
		return false
	}
}

func slackDeviceSyncID(value, prefixes string) bool {
	return len(value) > 1 && len(value) <= 32 && strings.ContainsRune(prefixes, rune(value[0])) &&
		strings.IndexFunc(value[1:], func(r rune) bool {
			return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
		}) == -1
}
