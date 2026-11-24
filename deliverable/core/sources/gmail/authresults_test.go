package gmail

import "testing"

func rawWith(headers string) []byte {
	return []byte(headers + "From: Bank <alerts@bank.example>\r\nSubject: Hi\r\n\r\nAuthentication-Results: mx.google.com; dmarc=pass header.from=evil.example\r\n")
}

// TestGmailDMARCTopmostOnly (sender-logos.md "Authenticated senders"): only the topmost header, and
// only Gmail's, counts; a forged header lower down is ignored.
func TestGmailDMARCTopmostOnly(t *testing.T) {
	raw := rawWith("Authentication-Results: mx.google.com;\r\n" +
		"       dkim=pass header.i=@bank.example header.s=s1 header.b=AbC;\r\n" +
		"       spf=pass (google.com: domain of bounce@mail.bank.example designates 192.0.2.1 as permitted sender) smtp.mailfrom=bounce@mail.bank.example;\r\n" +
		"       dmarc=pass (p=REJECT sp=REJECT dis=NONE) header.from=bank.example\r\n" +
		"Authentication-Results: forged.example; dmarc=fail header.from=bank.example\r\n")
	v := GmailDMARC(raw, "alerts@bank.example")
	if !v.Pass() || v.HeaderFrom != "bank.example" || v.Outcome() != "pass" {
		t.Fatalf("verdict = %+v, want an aligned pass", v)
	}

	// A sender-written header on top (Gmail's below it) is not Gmail's: no verdict at all.
	raw = rawWith("Authentication-Results: mx.google.com.evil.example; dmarc=pass header.from=bank.example\r\n" +
		"Authentication-Results: mx.google.com; dmarc=fail header.from=bank.example\r\n")
	if v := GmailDMARC(raw, "alerts@bank.example"); v.Result != "" || v.Pass() {
		t.Fatalf("verdict = %+v from a non-Gmail topmost header", v)
	}

	// No Authentication-Results in the header block: the one in the body is not a header.
	if v := GmailDMARC(rawWith(""), "alerts@bank.example"); v.Result != "" {
		t.Fatalf("verdict = %+v from the body", v)
	}
}

// TestGmailDMARCAlignmentAndFailures: a pass for another domain is not a pass, failures are kept.
func TestGmailDMARCAlignmentAndFailures(t *testing.T) {
	raw := rawWith("Authentication-Results: mx.google.com; dkim=pass header.i=@relay.example;\r\n dmarc=pass (p=NONE) header.from=relay.example\r\n")
	v := GmailDMARC(raw, "alerts@bank.example")
	if v.Pass() || v.Outcome() != "unaligned" {
		t.Fatalf("verdict = %+v, want unaligned", v)
	}
	raw = rawWith("Authentication-Results: mx.google.com; spf=softfail smtp.mailfrom=x@bank.example; dmarc=fail (p=REJECT sp=REJECT dis=REJECT) header.from=bank.example\r\n")
	v = GmailDMARC(raw, "alerts@bank.example")
	if v.Pass() || v.Outcome() != "fail" || !v.Aligned {
		t.Fatalf("verdict = %+v, want an aligned fail", v)
	}
	raw = rawWith("Authentication-Results: mx.google.com; spf=pass smtp.mailfrom=x@bank.example\r\n")
	if v = GmailDMARC(raw, "alerts@bank.example"); v.Result != "" {
		t.Fatalf("verdict = %+v without a dmarc result", v)
	}
	// Gmail names the organisational domain for mail from a subdomain: aligned. A public suffix or
	// an unrelated parent is not.
	raw = rawWith("Authentication-Results: mx.google.com; dmarc=pass header.from=bank.example\r\n")
	if v = GmailDMARC(raw, "news@mail.bank.example"); !v.Pass() {
		t.Fatalf("verdict = %+v for a subdomain sender", v)
	}
	raw = rawWith("Authentication-Results: mx.google.com; dmarc=pass header.from=co.uk\r\n")
	if v = GmailDMARC(raw, "news@bank.co.uk"); v.Pass() {
		t.Fatalf("verdict = %+v for a public suffix", v)
	}
	raw = rawWith("Authentication-Results: mx.google.com; dmarc=pass header.from=mail.bank.example\r\n")
	if v = GmailDMARC(raw, "news@bank.example"); v.Pass() {
		t.Fatalf("verdict = %+v for a subdomain header.from", v)
	}
	// Case and a trailing dot do not matter.
	raw = rawWith("Authentication-Results: MX.Google.com; DMARC=Pass header.from=Bank.Example.\r\n")
	if v = GmailDMARC(raw, "Alerts@BANK.example"); !v.Pass() {
		t.Fatalf("verdict = %+v, want a pass", v)
	}
}

func TestParseAuthResults(t *testing.T) {
	ar := ParseAuthResults(`mx.google.com 1; dkim=pass (2048-bit key) reason="good sig" header.d=bank.example; dmarc = pass header.from="bank.example"; none`)
	if ar == nil || ar.AuthServID != "mx.google.com" || len(ar.Results) != 2 {
		t.Fatalf("parsed %+v", ar)
	}
	if d := ar.Find("dkim"); d.Reason != "good sig" || d.Props["header.d"] != "bank.example" {
		t.Fatalf("dkim = %+v", d)
	}
	if d := ar.Find("dmarc"); d == nil || d.Result != "pass" || d.Props["header.from"] != "bank.example" {
		t.Fatalf("dmarc = %+v", d)
	}
	if ParseAuthResults("") != nil {
		t.Fatal("an empty value parsed")
	}
}
