// Package loginbundle classifies how a second device gets each network's sign-in. The sign-in
// checklist uses it (core-api.md). Mux copies no sign-in itself: data-exports.md "Export and keys".
package loginbundle

// Treatment is how a second device gets one account type's sign-in.
type Treatment string

const (
	// Copy: the credential may be used by both devices at once.
	Copy Treatment = "copy"
	// Link: the other device signs in as a new device or session.
	Link Treatment = "link"
	// Reauth: the credential rotates or is bound to one session; the other device signs in again.
	Reauth Treatment = "reauth"
	// PhoneOnly: the account cannot run on a second device beside the phone, or is a phone source.
	PhoneOnly Treatment = "phone_only"
	// Never: a device identity or local key; never shown or moved.
	Never Treatment = "never"
)

// Other is one account another device still has to link or sign in to. It holds no secret.
type Other struct {
	Network   string    `json:"network"`
	Account   string    `json:"account,omitempty"`
	Label     string    `json:"label,omitempty"`
	Treatment Treatment `json:"treatment"`
}

// networkTreatment classifies each account network. Every network the core registers and every
// native account network must appear here; the tests enforce it.
var networkTreatment = map[string]Treatment{
	// Static passwords and tokens.
	"gmail":  Copy,
	"imap":   Copy,
	"pop3":   Copy,
	"github": Copy,
	// A Slack browser session (token and d cookie) is used by many clients at once.
	"slack": Copy,
	// A second session of its own: E2EE device identities, MTProto auth keys, browser cookies.
	"telegram":   Link,
	"signal":     Link,
	"whatsapp":   Link,
	"messenger":  Link,
	"instagram":  Link,
	"googlechat": Link,
	"discord":    Link,
	"twitter":    Link,
	"x":          Link,
	"linkedin":   Link,
	"reddit":     Link,
	"matrix":     Link,
	"xmpp":       Link,
	"irc":        Link,
	// Rotating or session-bound refresh tokens.
	"outlook": Reauth,
	"muxai":   Reauth,
	"steam":   Reauth,
	"zoom":    Reauth,
	// One active session, or a phone system source.
	"gmessages":      PhoneOnly,
	"line":           PhoneOnly,
	"androidsms":     PhoneOnly,
	"androidcalllog": PhoneOnly,
	"devicecontacts": PhoneOnly,
	"devicecalendar": PhoneOnly,
	// Device identities, local data and provider browser sessions.
	"kdeconnect":   Never,
	"localsend":    Never,
	"bitchat":      Never,
	"quickshare":   Never,
	"bonjour":      Never,
	"gphotos":      Never,
	"fbexport":     Never,
	"igexport":     Never,
	"tracking":     Never,
	"calendarfeed": Never,
	"imessage":     Never,
}

// TreatmentOf returns how network's sign-ins are handled. An unknown network is never copied.
func TreatmentOf(network string) (Treatment, bool) {
	t, ok := networkTreatment[network]
	if !ok {
		return Link, false
	}
	return t, true
}

// Classified lists every network the table covers.
func Classified() map[string]Treatment {
	out := make(map[string]Treatment, len(networkTreatment))
	for k, v := range networkTreatment {
		out[k] = v
	}
	return out
}
