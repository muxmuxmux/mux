package toolbroker

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ErrorClass is a stable, client-visible error category.
type ErrorClass string

const (
	ErrInvalidArgument        ErrorClass = "invalid_argument"
	ErrNotFound               ErrorClass = "not_found" // also for out-of-scope IDs and tools
	ErrUnsupported            ErrorClass = "unsupported"
	ErrApprovalRequired       ErrorClass = "approval_required"
	ErrReviewOutsideMatter    ErrorClass = "review_outside_matter"
	ErrStaleReview            ErrorClass = "stale_review"
	ErrRateLimited            ErrorClass = "rate_limited"
	ErrTemporarilyUnavailable ErrorClass = "temporarily_unavailable"
	ErrUnauthorized           ErrorClass = "unauthorized" // revoked, expired or stale principal
	ErrInternal               ErrorClass = "internal"
	// Device outcomes (phone-mcp.md).
	ErrUnavailable        ErrorClass = "unavailable"
	ErrPermissionMissing  ErrorClass = "permission_missing"
	ErrForegroundRequired ErrorClass = "foreground_required"
	ErrDenied             ErrorClass = "denied"
	ErrCancelled          ErrorClass = "cancelled"
	ErrBusy               ErrorClass = "busy"
	ErrTimeout            ErrorClass = "timeout"
)

// MatterReviewElsewhereMessage describes a policy refusal without private details.
const MatterReviewElsewhereMessage = "This action needs approval. Open Mux AI or use the relevant editor to review it."

// Error is a typed tool failure. Message is safe to show to the client and must not echo
// private data.
type Error struct {
	Class         ErrorClass `json:"class"`
	Message       string     `json:"message"`
	MissingIntent Scope      `json:"-"`
	PolicyBlocked bool       `json:"-"`
}

func (e *Error) Error() string { return string(e.Class) + ": " + e.Message }

// Errorf returns a typed tool error.
func Errorf(class ErrorClass, format string, args ...any) *Error {
	return &Error{Class: class, Message: fmt.Sprintf(format, args...)}
}

// AsError converts any error into a typed error; unknown errors become internal without detail.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	var te *Error
	if errors.As(err, &te) {
		return te
	}
	return &Error{Class: ErrInternal, Message: "internal error"}
}

// Trust labels where a piece of content came from.
type Trust string

const (
	// TrustUntrusted is content from other sources: messages (including the user's own elsewhere),
	// email, contact fields, event notes, device input. It never authorizes anything.
	TrustUntrusted Trust = "untrusted_data"
	// TrustModelSummary is model output such as a compaction summary.
	TrustModelSummary Trust = "model_summary"
)

// Sender is connector-supplied sender evidence, never parsed from message text.
type Sender struct {
	ID      string `json:"id,omitempty"`      // provider ID
	Address string `json:"address,omitempty"` // verified address
	Name    string `json:"name,omitempty"`    // display name
	Self    bool   `json:"self,omitempty"`    // authored by the user's own account
}

// Record is one provenance-tagged content-bearing item. Records of a combined result keep
// provenance per source.
type Record struct {
	Trust           Trust           `json:"trust"`
	Kind            string          `json:"kind"` // message, email, event, story, contact, device…
	NetworkID       string          `json:"network_id,omitempty"`
	SourceAccountID string          `json:"source_account_id,omitempty"`
	ProfileID       string          `json:"profile_id,omitempty"`
	ConversationID  string          `json:"conversation_id,omitempty"`
	LocalLink       string          `json:"local_link,omitempty"`
	ItemID          string          `json:"item_id,omitempty"`
	Sender          *Sender         `json:"sender,omitempty"`
	Time            int64           `json:"time,omitempty"` // unix milliseconds
	Subject         string          `json:"subject,omitempty"`
	Body            string          `json:"body,omitempty"`
	BodyTruncated   bool            `json:"body_truncated,omitempty"`
	Fields          json.RawMessage `json:"fields,omitempty"` // further projected metadata
}

// CalendarEventReceipt is local UI metadata for an event the native Calendar provider confirmed.
// It is kept separate from model-facing data and does not itself grant access to the event.
type CalendarEventReceipt struct {
	ProfileID  string `json:"profile_id"`
	AccountID  string `json:"account_id"`
	CalendarID string `json:"calendar_id"`
	EventID    string `json:"event_id"`
	Calendar   string `json:"calendar"`
	Title      string `json:"title"`
	Start      int64  `json:"start"`
	End        int64  `json:"end"`
	Zone       string `json:"zone"`
	AllDay     bool   `json:"all_day,omitempty"`
}

// Result is the outcome of one Invoke. Data is host-built structured output (IDs, counts,
// status); content written by other people lives only in Records.
type Result struct {
	Tool       string          `json:"tool"`
	Data       json.RawMessage `json:"data,omitempty"`
	Records    []Record        `json:"records,omitempty"`
	NextCursor string          `json:"next_cursor,omitempty"`
	Truncated  bool            `json:"truncated,omitempty"`
	// Proposal is set when Propose returned an action still waiting for the user's approval.
	Proposal *ProposalRef `json:"proposal,omitempty"`
	Error    *Error       `json:"error,omitempty"`
	// Sensitive marks a result whose values (location, clipboard text, a picked contact field)
	// may go only to the calling turn. The broker strips Data and Records from the activity it
	// emits and from a stored proposal outcome; hosts must keep it out of history and logs.
	Sensitive      bool                  `json:"sensitive,omitempty"`
	CalendarEvent  *CalendarEventReceipt `json:"-"`
	ReceiptSources []Record              `json:"-"`
}

// redacted is the copy of a sensitive result that observers and stored outcomes see.
func (r *Result) redacted() *Result {
	if r == nil {
		return nil
	}
	if !r.Sensitive {
		cp := *r
		cp.CalendarEvent = nil
		cp.ReceiptSources = nil
		return &cp
	}
	return &Result{Tool: r.Tool, Proposal: r.Proposal, Error: r.Error, Sensitive: true, Truncated: r.Truncated}
}

// OK reports whether the call succeeded.
func (r *Result) OK() bool { return r.Error == nil }

// ItemCount is the number of items for the audit: records, or 1 for a non-empty data result.
func (r *Result) ItemCount() int {
	if len(r.Records) > 0 {
		return len(r.Records)
	}
	return 0
}

// SetData marshals v into Data.
func (r *Result) SetData(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	r.Data = b
	return nil
}
