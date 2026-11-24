package gmail

import "testing"

func TestAuthResults(t *testing.T) {
	gm := ParseAuthResults("mx.google.com;\r\n       dkim=pass header.i=@example.com header.s=s1;\r\n       spf=pass (google.com: domain of bounce@example.com designates 192.0.2.1 as permitted sender) smtp.mailfrom=bounce@example.com;\r\n       dmarc=pass (p=REJECT sp=REJECT dis=NONE) header.from=example.com")
	if gm.Server != "mx.google.com" || gm.DMARC != "pass" || gm.Domain != "example.com" {
		t.Fatalf("gmail: %+v", gm)
	}
	for _, c := range []struct {
		from string
		want bool
	}{{"orders@example.com", true}, {"news@mail.example.com", true}, {"x@example.net", false}, {"x@badexample.com", false}} {
		if got := gm.Authenticated("gmail", c.from); got != c.want {
			t.Errorf("%s: %v", c.from, got)
		}
	}
	if gm.Authenticated("outlook", "orders@example.com") {
		t.Error("Gmail's header on an Outlook account")
	}
	ms := ParseAuthResults("spf=pass (sender IP is 192.0.2.1) smtp.mailfrom=example.com; dkim=pass (signature was verified) header.d=example.com;dmarc=pass action=none header.from=example.com;compauth=pass reason=100")
	if ms.Server != "" || !ms.Authenticated("outlook", "a@example.com") || ms.Authenticated("gmail", "a@example.com") {
		t.Fatalf("outlook: %+v", ms)
	}
	if f := ParseAuthResults("mx.google.com; dmarc=fail (p=NONE) header.from=example.com"); f.Authenticated("gmail", "a@example.com") {
		t.Error("fail")
	}
	if ParseAuthResults("").Authenticated("gmail", "a@example.com") {
		t.Error("no header")
	}
}
