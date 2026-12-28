package finder

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type appleRosterKey struct{}

type appleRosterFlags struct {
	duplicate   bool
	conflicting bool
}

// The SDK folds rows into a device cache. Observe ownership evidence before that fold,
// only for the roster calls in this authenticated session's open or refresh operation.
type appleRosterCapture struct {
	host string
	seen map[string]appleRosterFlags
}

func (capture *appleRosterCapture) observeResponse(request *http.Request, response *http.Response) error {
	u := request.URL
	if request.Method != http.MethodPost || u.Scheme != "https" || u.Port() != "" && u.Port() != "443" ||
		!strings.EqualFold(u.Hostname(), capture.host) ||
		response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil
	}
	switch u.EscapedPath() {
	case "/fmipservice/client/web/initClient", "/fmipservice/client/web/refreshClient":
	default:
		return nil
	}
	// appleTransport has already installed its read limit and cancellation on Body.
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		return err
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	var roster struct {
		Content []struct {
			ID          string `json:"id"`
			FamilyShare *bool  `json:"fmlyShare"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &roster); err != nil {
		return nil // The SDK still receives the original response and handles invalid data.
	}
	if capture.seen == nil {
		capture.seen = make(map[string]appleRosterFlags)
	}
	firstShare := make(map[string]*bool, len(roster.Content))
	for _, row := range roster.Content {
		if row.ID == "" || len(row.ID) > 1024 {
			continue
		}
		flags := capture.seen[row.ID]
		if first, repeated := firstShare[row.ID]; repeated {
			flags.duplicate = true
			differentShare := (first == nil) != (row.FamilyShare == nil) ||
				first != nil && row.FamilyShare != nil && *first != *row.FamilyShare
			flags.conflicting = flags.conflicting || differentShare
		} else {
			firstShare[row.ID] = row.FamilyShare
		}
		capture.seen[row.ID] = flags
	}
	return nil
}

func (s *appleSession) updateRosterEvidence(capture *appleRosterCapture, refreshComplete bool) {
	s.rosterMu.Lock()
	defer s.rosterMu.Unlock()
	for id, flags := range capture.seen {
		if !flags.duplicate {
			if refreshComplete {
				delete(s.duplicates, id)
			}
			continue
		}
		if s.duplicates == nil {
			s.duplicates = make(map[string]bool)
		}
		s.duplicates[id] = flags.conflicting || s.duplicates[id]
	}
	// The SDK ties the open context to its lifetime. Keep only duplicate flags in the wrapper.
	capture.seen = nil
}

func (s *appleSession) duplicateEvidence(id string) (duplicate, conflicting bool) {
	s.rosterMu.Lock()
	defer s.rosterMu.Unlock()
	conflicting, duplicate = s.duplicates[id]
	return duplicate, conflicting
}
