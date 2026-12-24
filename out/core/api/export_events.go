package api

import (
	"regexp"
	"slices"
)

// exportEvent is an Android provider-export diagnostic kept in Core's persistent log. Only fixed
// events, whitelisted field names and enum-shaped values are logged; anything else is dropped.
type exportEvent struct {
	Network string            `json:"network"`
	Event   string            `json:"event"`
	Fields  map[string]string `json:"fields"`
}

var (
	exportEventNetworks = []string{"linkedin", "messenger", "instagram"}
	exportEventNames    = []string{
		"browser_destination_rejected", "file_destination_rejected", "archive_destination",
		"transfer_response", "transfer_body", "transfer_result", "file_selection", "ready_import_stopped",
		"provider_page_detection",
	}
	exportEventFields = []string{
		"scope", "class", "gesture", "redirect", "origin", "host_class", "delivery", "redirect_count",
		"status", "media_class", "set_cookie_presence", "cookie_count", "request_headers", "prefix_class",
		"title_marker", "refresh_marker", "result", "issue", "stage", "error",
	}
	// Enum-shaped values: class names, status codes and comma-joined header names.
	exportEventValue = regexp.MustCompile(`^[A-Za-z0-9_\-,]{1,160}$`)
	exportPageCount  = regexp.MustCompile(`^[0-9]{1,9}$`)
	exportPageFields = map[string][]string{
		"detector": {"Account", "List", "Files", "Create", "Profile", "Destination", "Format", "Dates", "Information", "Review", "Receipt", "Other"},
		"result": {"signed_out", "verifying", "verified", "not_matched", "NoExports", "Processing", "Ready", "Unavailable",
			"Unknown", "Ambiguous", "Incomplete", "Unmatched", "Verified", "Matched", "NeedsReview", "Activated", "Rejected", "Uncertain", "Saved", "SaveFailed"},
		"issue": {"none", "page", "parse", "ambiguous", "changed_account", "changed_card", "confirmation", "conflicting_export",
			"conflicting_empty_state", "duplicate_card_controls", "duplicate_controls", "duplicate_exports", "duplicate_pending_status",
			"observer_error", "observer_issue", "page_limit", "past_activity", "profile_chooser", "scoped_cards_required",
			"receipt_account", "receipt_date", "receipt_scope", "receipt_other_owner", "receipt_status",
			"receipt_schedule", "receipt_core", "receipt_observation",
			"unrecognized_export", "unrecognized_exports", "unrecognized_page", "unscoped_export_control",
			"unsupported_version", "unverified_dialog", "activity_loading"},
		"scope": {"activity_dialog", "other_dialog", "document"},
	}
)

func (c *Core) logExportEvent(e exportEvent) {
	if !slices.Contains(exportEventNetworks, e.Network) || !slices.Contains(exportEventNames, e.Event) {
		return
	}
	event := c.log.Info().Str("stage", "android_"+e.Event).Str("network", e.Network)
	if e.Event == "provider_page_detection" {
		for key, value := range e.Fields {
			if validExportPageField(key, value) {
				event.Str(key, value)
			}
		}
	} else {
		for _, key := range exportEventFields {
			if value, ok := e.Fields[key]; ok && exportEventValue.MatchString(value) {
				event.Str(key, value)
			}
		}
	}
	event.Msg("Provider archive")
}

func validExportPageField(key, value string) bool {
	switch key {
	case "page", "roots", "controls", "cards", "create", "request", "download", "rows", "ready", "processing", "unavailable", "disabled":
		return exportPageCount.MatchString(value)
	case "current_text", "past_text", "empty_text", "form", "dialog", "requestable":
		return value == "true" || value == "false"
	case "current", "past":
		return slices.Contains([]string{"absent", "ambiguous", "selected", "unselected", "unmarked"}, value)
	default:
		return slices.Contains(exportPageFields[key], value)
	}
}
