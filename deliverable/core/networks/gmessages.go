//go:build !no_gmessages

package networks

import (
	gmessages "go.mau.fi/mautrix-gmessages/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

func init() {
	register(&Network{ID: "gmessages", DisplayName: "Google Messages", New: newGMessages})
}

func newGMessages(s *Settings) (bridgev2.NetworkConnector, error) {
	connector := &gmessages.GMConnector{}
	cfg, err := loadDefaults[gmessages.Config](connector)
	if err != nil {
		return nil, err
	}
	cfg.DeviceMeta.OS = deviceName(s)
	return connector, nil
}
