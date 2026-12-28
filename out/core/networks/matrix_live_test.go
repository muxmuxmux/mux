//go:build goolm && !no_matrix

package networks

import (
	"context"
	"errors"
	"net"
	"net/url"
	"testing"

	"maunium.net/go/mautrix"
)

// A stop the homeserver answered with an error is a refusal; one that did not reach it is not.
func TestMatrixLiveStopResult(t *testing.T) {
	offline := &url.Error{Op: "Put", URL: "https://example.com", Err: &net.OpError{Op: "dial", Err: errors.New("network is unreachable")}}
	for _, tc := range []struct {
		err     error
		refused bool
	}{
		{nil, false},
		{context.DeadlineExceeded, false},
		{mautrix.HTTPError{Message: "request error", WrappedError: offline}, false},
		{mautrix.HTTPError{RespError: &mautrix.RespError{ErrCode: "M_LIMIT_EXCEEDED"}}, true},
		{errors.New("this live location is not running here"), true},
	} {
		got := matrixLiveStopResult(tc.err)
		var refusal LiveRefusedError
		if errors.As(got, &refusal) != tc.refused || tc.err == nil && got != nil {
			t.Errorf("%#v became %#v, refused should be %v", tc.err, got, tc.refused)
		}
	}
}
