//go:build !no_messenger

package networks

import (
	meta "go.mau.fi/mautrix-meta/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

func init() {
	register(&Network{ID: "messenger", DisplayName: "Messenger", New: newMessenger})
}

func newMessenger(s *Settings) (bridgev2.NetworkConnector, error) {
	connector := &meta.MetaConnector{}
	cfg, err := loadDefaults[meta.Config](connector)
	if err != nil {
		return nil, err
	}
	if err = cfg.PostProcess(); err != nil {
		return nil, err
	}
	return connector, nil
}
