//go:build goolm && !no_matrix

package networks

import (
	"context"

	"maunium.net/go/mautrix/bridgev2"

	"most/core/networks/matrix"
)

// Matrix is the user's own Matrix accounts on any homeserver (matrix.md). It builds only with the
// goolm tag, which its end-to-end encryption needs.
func init() {
	register(&Network{
		ID:              "matrix",
		DisplayName:     "Matrix",
		New:             newMatrix,
		Wake:            wakeMatrix,
		Reset:           resetMatrix,
		LoginFlows:      []string{matrix.LoginFlowIDPassword, matrix.LoginFlowIDSSO},
		Recommended:     matrix.LoginFlowIDPassword,
		RecommendReason: "Works on most servers",
	})
	matrixEncryption = func(ctx context.Context, login *bridgev2.UserLogin) (any, bool, error) {
		c, ok := login.Client.(*matrix.MatrixClient)
		if !ok {
			return nil, false, nil
		}
		info, err := c.Encryption(ctx)
		return info, true, err
	}
	matrixVerify = func(ctx context.Context, login *bridgev2.UserLogin, key string) (any, bool, error) {
		c, ok := login.Client.(*matrix.MatrixClient)
		if !ok {
			return nil, false, nil
		}
		res, err := c.VerifyRecoveryKey(ctx, key)
		return res, true, err
	}
}

func newMatrix(s *Settings) (bridgev2.NetworkConnector, error) {
	mc := matrix.New(s.DeviceName, s.MatrixPickleKey)
	mc.PrivateReceipts = s.Matrix.PrivateReceipts
	mc.MuteLargeRooms = !s.Matrix.UnmuteLargeRooms
	return mc, nil
}

// wakeMatrix interrupts the waiting long-poll, so the next sync runs at once on the phone's new
// network, and reports whether it was answered (matrix.md "Sync and battery").
func wakeMatrix(ctx context.Context, login *bridgev2.UserLogin) WakeResult {
	c, ok := login.Client.(*matrix.MatrixClient)
	if !ok {
		return WakeResult{}
	}
	checked, unanswered := c.Wake(ctx)
	return WakeResult{Checked: checked, Unanswered: unanswered}
}

func resetMatrix(login *bridgev2.UserLogin) bool {
	c, ok := login.Client.(*matrix.MatrixClient)
	return ok && c.Reset()
}
