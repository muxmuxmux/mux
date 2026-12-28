// Package appserver serves the versioned application protocol to an enrolled client.
package appserver

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

const (
	ProtocolVersion = 1
	Path            = "/api/v1"
	InfoMethod      = "server.info"
	InboxMethod     = "server.inbox"
	MaxInboxLimit   = 50
	DefaultLimit    = 20
	maxBody         = 8 << 10
)

type Info struct {
	ProtocolVersion int      `json:"protocol_version"`
	CoreVersion     string   `json:"core_version"`
	Capabilities    []string `json:"capabilities"`
	DeviceID        string   `json:"device_id,omitempty"`
}

type Conversation struct {
	ID             int64  `json:"id"`
	Kind           string `json:"kind"`
	Title          string `json:"title"`
	LastActivityTS int64  `json:"last_activity_ts"`
	UnreadCount    int    `json:"unread_count"`
}

type ReadInbox func(ctx context.Context, limit int) ([]Conversation, error)

type request struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type response struct {
	OK        bool   `json:"ok"`
	Result    any    `json:"result,omitempty"`
	Error     string `json:"error,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
}

var ErrScopeUnavailable = errors.New("the authorized inbox is unavailable")

// TokenDigest validates a pre-enrolled 256-bit base64url bearer credential. Keep only its digest.
func TokenDigest(token string) ([sha256.Size]byte, error) {
	value, err := base64.RawURLEncoding.Strict().DecodeString(token)
	defer clear(value)
	if err != nil || len(value) != 32 || len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return [sha256.Size]byte{}, errors.New("device credential must be 32 bytes in unpadded base64url")
	}
	return sha256.Sum256([]byte(token)), nil
}

// ReadOnlyHandler binds a credential to a pre-scoped inbox. No method dispatch or scope selection
// reaches the in-process Core router.
func ReadOnlyHandler(digest [sha256.Size]byte, coreVersion, deviceID string, read ReadInbox) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", "application/json")
		if r.TLS == nil || len(r.Header.Values("Origin")) != 0 {
			fail(w, http.StatusForbidden, "transport_denied", "Use the native HTTPS client.")
			return
		}
		if r.URL.Path != Path || r.URL.RawQuery != "" || r.URL.RawPath != "" {
			fail(w, http.StatusNotFound, "protocol_unavailable", "Application protocol v1 is required.")
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			fail(w, http.StatusMethodNotAllowed, "method_not_allowed", "Use POST.")
			return
		}
		values := r.Header.Values("Authorization")
		if len(values) != 1 || !authorized(values[0], digest) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			fail(w, http.StatusUnauthorized, "device_unauthorized", "Device authorization is required.")
			return
		}
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType != "application/json" {
			fail(w, http.StatusUnsupportedMediaType, "invalid_request", "Use a JSON request body.")
			return
		}
		var req request
		if err := decodeOne(http.MaxBytesReader(w, r.Body, maxBody), &req); err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				fail(w, http.StatusRequestEntityTooLarge, "request_too_large", "The request exceeds 8 KiB.")
			} else {
				fail(w, http.StatusBadRequest, "invalid_request", "Invalid application request.")
			}
			return
		}
		params := req.Params
		if len(params) == 0 {
			params = json.RawMessage(`{}`)
		}
		switch req.Method {
		case InfoMethod:
			if err := decodeParams(params, &struct{}{}); err != nil {
				fail(w, http.StatusBadRequest, "invalid_params", "No parameters are supported for server info.")
				return
			}
			write(w, http.StatusOK, response{OK: true, Result: Info{ProtocolVersion: ProtocolVersion, CoreVersion: coreVersion,
				Capabilities: []string{"inbox.read"}, DeviceID: deviceID}})
		case InboxMethod:
			var in struct {
				Limit *int `json:"limit,omitempty"`
			}
			if err := decodeParams(params, &in); err != nil || in.Limit != nil && (*in.Limit < 1 || *in.Limit > MaxInboxLimit) {
				fail(w, http.StatusBadRequest, "invalid_params", "Use an optional limit from 1 to 50.")
				return
			}
			limit := DefaultLimit
			if in.Limit != nil {
				limit = *in.Limit
			}
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			rows, err := read(ctx, limit)
			if errors.Is(err, ErrScopeUnavailable) {
				fail(w, http.StatusForbidden, "scope_unavailable", "The authorized inbox is unavailable.")
				return
			}
			if err != nil {
				fail(w, http.StatusServiceUnavailable, "inbox_unavailable", "The inbox is unavailable. Try again.")
				return
			}
			write(w, http.StatusOK, response{OK: true, Result: rows})
		default:
			fail(w, http.StatusForbidden, "operation_denied", "This server does not offer that operation.")
		}
	})
}

func authorized(header string, digest [sha256.Size]byte) bool {
	token, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return false
	}
	presented := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(presented[:], digest[:]) == 1
}

func decodeParams(data json.RawMessage, v any) error {
	if len(data) == 0 || data[0] != '{' {
		return errors.New("expected a JSON object")
	}
	return decodeOne(strings.NewReader(string(data)), v)
}

func decodeOne(body io.Reader, v any) error {
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("expected one JSON value")
	}
	return nil
}

func fail(w http.ResponseWriter, status int, code, message string) {
	write(w, status, response{Error: message, ErrorCode: code})
}

func write(w http.ResponseWriter, status int, data response) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
