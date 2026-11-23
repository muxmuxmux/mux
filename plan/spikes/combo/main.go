package main

import (
	"fmt"

	"maunium.net/go/mautrix/bridgev2"
	gm "go.mau.fi/mautrix-gmessages/pkg/connector"
	meta "go.mau.fi/mautrix-meta/pkg/connector"
	tg "go.mau.fi/mautrix-telegram/pkg/connector"
	wa "go.mau.fi/mautrix-whatsapp/pkg/connector"
)

func main() {
	conns := []bridgev2.NetworkConnector{&wa.WhatsAppConnector{}, &tg.TelegramConnector{}, &meta.MetaConnector{}, &gm.GMConnector{}}
	for _, c := range conns {
		fmt.Println(c.GetName().DisplayName)
	}
}
