package api

import (
	"errors"
	"strings"
)

// Person multi-send is an explicit send to one person. Its transport admission is independent
// of broadcast permission and of whether a network can display a text composer somewhere.
type personMultiTransport int

const (
	personMultiUnsupported personMultiTransport = iota
	personMultiBridge
	personMultiAddress
	personMultiNearby
	personMultiMux
	personMultiBitchat
	personMultiSteam
)

type personMultiTextRule struct {
	transport personMultiTransport
	reason    string
}

var personMultiBridgeRule = personMultiTextRule{personMultiBridge, "Exact account and live bridge DM, or a verified address"}
var personMultiMailRule = personMultiTextRule{personMultiAddress, "Exact address on an account configured to send mail"}

var personMultiTextRoutes = map[string]personMultiTextRule{
	"whatsapp":       personMultiBridgeRule,
	"messenger":      personMultiBridgeRule,
	"instagram":      personMultiBridgeRule,
	"telegram":       personMultiBridgeRule,
	"gmessages":      personMultiBridgeRule,
	"signal":         personMultiBridgeRule,
	"linkedin":       personMultiBridgeRule,
	"slack":          personMultiBridgeRule,
	"reddit":         personMultiBridgeRule,
	"matrix":         personMultiBridgeRule,
	"discord":        personMultiBridgeRule,
	"x":              personMultiBridgeRule,
	"irc":            personMultiBridgeRule,
	"line":           personMultiBridgeRule,
	"googlechat":     personMultiBridgeRule,
	"xmpp":           personMultiBridgeRule,
	"bonjour":        personMultiBridgeRule,
	"gmail":          personMultiMailRule,
	"outlook":        personMultiMailRule,
	"imap":           personMultiMailRule,
	"pop3":           personMultiMailRule,
	"muxchat":        {personMultiMux, "Exact paired device with a current Mux messages grant"},
	"localsend":      {personMultiNearby, "Exact trusted LocalSend DM"},
	"kdeconnect":     {personMultiNearby, "Exact paired KDE Connect DM"},
	"bitchat":        {personMultiBitchat, "Exact private Bitchat DM with one whole text message"},
	"steam":          {personMultiSteam, "Existing confirmed Steam friend DM through the Android transport"},
	"imessage":       {personMultiUnsupported, "Imported Mac messages have no in-app send route"},
	"androidsms":     {personMultiUnsupported, "Phone SMS hands sending off to the Android SMS app"},
	"muxai":          {personMultiUnsupported, "An assistant prompt is not a message to a contact"},
	"quickshare":     {personMultiUnsupported, "Arrivals do not supply a text destination"},
	"applefindmy":    {personMultiUnsupported, "Find My device channels contain observations and device actions"},
	"googlefindhub":  {personMultiUnsupported, "Find Hub device channels contain saved observations"},
	"gphotos":        {personMultiUnsupported, "Photo and person metadata without messaging"},
	"macphotos":      {personMultiUnsupported, "Photo and person metadata without messaging"},
	"github":         {personMultiUnsupported, "GitHub writes are comments in issues and pull requests"},
	"androidcalllog": {personMultiUnsupported, "Phone call history without messaging"},
}

func validatePersonMultiText(network, text string) error {
	switch personMultiTextRoutes[network].transport {
	case personMultiBridge:
		if strings.HasPrefix(text, "!"+network) {
			return errors.New("a multi-send cannot send a bridge command")
		}
	case personMultiBitchat:
		return personMultiBitchatTextError(text)
	}
	return nil
}
