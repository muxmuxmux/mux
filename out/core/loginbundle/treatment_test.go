package loginbundle

import "testing"

func TestEveryTreatmentIsKnown(t *testing.T) {
	for network, tr := range Classified() {
		switch tr {
		case Copy, Link, Reauth, PhoneOnly, Never:
		default:
			t.Errorf("%s has treatment %q", network, tr)
		}
	}
	// Single-identity and rotating sign-ins must never be copied.
	for _, n := range []string{"telegram", "signal", "whatsapp", "messenger", "instagram", "googlechat", "matrix",
		"outlook", "muxai", "steam", "gmessages", "line", "kdeconnect", "localsend", "bitchat"} {
		if tr, _ := TreatmentOf(n); tr == Copy {
			t.Errorf("%s must not be copied", n)
		}
	}
	if tr, known := TreatmentOf("brand-new-network"); known || tr == Copy {
		t.Error("an unclassified network must not be copied")
	}
}
