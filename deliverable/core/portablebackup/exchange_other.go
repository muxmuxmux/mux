//go:build !linux && !darwin

package portablebackup

import "errors"

func exchangeDirectories(_ int, _, _ string) error {
	return errors.New("atomic directory exchange is not supported on this platform")
}
