package mailtext

import (
	"testing"

	"most/core/people"
)

func fieldsOf(t *testing.T, body string, from Sender) map[string][]Field {
	t.Helper()
	people.SetDefaultRegion("CA")
	sig := detectPlain(t, body, from, nil)
	if sig == nil {
		t.Fatalf("no signature in %q", body)
	}
	out := map[string][]Field{}
	for _, f := range Extract(sig, from) {
		out[f.Type] = append(out[f.Type], f)
	}
	return out
}

func one(t *testing.T, fs map[string][]Field, typ, value string) Field {
	t.Helper()
	for _, f := range fs[typ] {
		if f.Value == value {
			return f
		}
	}
	t.Errorf("no %s %q in %+v", typ, value, fs[typ])
	return Field{}
}

func TestExtractEnglishSignature(t *testing.T) {
	fs := fieldsOf(t, "See attached.\n\nBest regards,\nBob Builder\nSite Manager | Example Builders Inc.\n"+
		"T: +1 613 555 0142 | M: (613) 555-0143 | F: 613.555.0144\n"+
		"bob.b@example.org\nwww.example.com | linkedin.com/in/bob-builder | https://x.com/bobbuilds | github.com/bobbuilds\n"+
		"123 Main Street, Ottawa, ON K1A 0B1\n", bob)
	one(t, fs, FieldName, "Bob Builder")
	one(t, fs, FieldTitle, "Site Manager")
	one(t, fs, FieldCompany, "Example Builders Inc.")
	if f := one(t, fs, FieldPhone, "+16135550142"); f.Label != PhoneWork && f.Label != PhoneOther {
		t.Errorf("T: label %q", f.Label)
	}
	if f := one(t, fs, FieldPhone, "+16135550143"); f.Label != PhoneMobile {
		t.Errorf("M: label %q", f.Label)
	}
	if f := one(t, fs, FieldPhone, "+16135550144"); f.Label != PhoneFax {
		t.Errorf("F: label %q", f.Label)
	}
	one(t, fs, FieldEmail, "bob.b@example.org")
	one(t, fs, FieldWebsite, "example.com")
	one(t, fs, FieldLinkedIn, "linkedin.com/in/bob-builder")
	one(t, fs, FieldX, "@bobbuilds")
	one(t, fs, FieldGitHub, "bobbuilds")
	if f := one(t, fs, FieldLocation, "123 Main Street, Ottawa, ON K1A 0B1"); f.Label != PrecisionAddress {
		t.Errorf("location precision %q", f.Label)
	}
}

func TestExtractSenderAddressIsNotAnotherEmail(t *testing.T) {
	fs := fieldsOf(t, "Ok.\n\n-- \nBob Builder\nbob@example.com\n+1 613 555 0142\n", bob)
	if len(fs[FieldEmail]) != 0 {
		t.Errorf("sender's own address returned: %+v", fs[FieldEmail])
	}
}

func TestExtractSlovakAndGermanSignatures(t *testing.T) {
	sk := Sender{Name: "Alica Príkladová", Addr: "alice@example.com"}
	fs := fieldsOf(t, "Posielam podklady.\n\nS pozdravom\nAlica Príkladová\nkonateľka\nPríklad s.r.o.\nHlavná 12\n811 01 Bratislava\n"+
		"mobil: 0912 123 456\nIČO: 12345678\n", sk)
	one(t, fs, FieldTitle, "konateľka")
	one(t, fs, FieldCompany, "Príklad s.r.o.")
	if f := one(t, fs, FieldPhone, "+421912123456"); f.Label != PhoneMobile {
		t.Errorf("mobil label %q", f.Label)
	}
	for _, f := range fs[FieldPhone] {
		if f.Value == "+42112345678" || f.Value == "+112345678" {
			t.Errorf("company ID read as a phone: %+v", f)
		}
	}
	if f := one(t, fs, FieldLocation, "Hlavná 12, 811 01 Bratislava"); f.Label != PrecisionAddress {
		t.Errorf("precision %q", f.Label)
	}

	de := Sender{Name: "Bernd Beispiel", Addr: "bob@example.com"}
	fs = fieldsOf(t, "Anbei die Unterlagen.\n\nMit freundlichen Grüßen\nBernd Beispiel\nGeschäftsführer\nBeispiel GmbH\n"+
		"Berlin, Germany\nTel.: 030 123456\nHandy: 0151 23456789\nwww.beispiel.de\n", de)
	one(t, fs, FieldTitle, "Geschäftsführer")
	one(t, fs, FieldCompany, "Beispiel GmbH")
	one(t, fs, FieldPhone, "+4930123456")
	if f := one(t, fs, FieldPhone, "+4915123456789"); f.Label != PhoneMobile {
		t.Errorf("Handy label %q", f.Label)
	}
	one(t, fs, FieldWebsite, "beispiel.de")
}

func TestExtractTitleAtCompanyAndCityCountry(t *testing.T) {
	carol := Sender{Name: "Carol Example", Addr: "carol@example.net"}
	fs := fieldsOf(t, "Thanks for the intro.\n\nCheers,\nCarol Example\nHead of Design at Example Studio\nLisbon, Portugal\n", carol)
	one(t, fs, FieldTitle, "Head of Design")
	one(t, fs, FieldCompany, "Example Studio")
	if f := one(t, fs, FieldLocation, "Lisbon, Portugal"); f.Label != PrecisionCity {
		t.Errorf("precision %q", f.Label)
	}
	// "VP, Product" is one title, not a title and a company.
	fs = fieldsOf(t, "Noted.\n\n--\nCarol Example\nVP, Product\nExample Labs\n", carol)
	one(t, fs, FieldTitle, "VP, Product")
	for _, f := range fs[FieldCompany] {
		if f.Value == "Product" {
			t.Errorf("department read as company")
		}
	}
}

func TestExtractNoPhoneFromDatesAndShortNumbers(t *testing.T) {
	fs := fieldsOf(t, "See you.\n\n--\nBob Builder\nOffice hours 9-17, 2026-03-02\nRef 12345\n", bob)
	if len(fs[FieldPhone]) != 0 {
		t.Errorf("phones from dates or references: %+v", fs[FieldPhone])
	}
}

func TestFieldConfidenceRises(t *testing.T) {
	if !(FieldConfidence(0.6, 1) < FieldConfidence(0.6, 3) && FieldConfidence(0.6, 3) < FieldConfidence(0.6, 7)) {
		t.Error("confidence does not rise with repetitions")
	}
	if FieldConfidence(0.6, 1) != 0.6 {
		t.Errorf("one sighting %v", FieldConfidence(0.6, 1))
	}
}

func TestAutomatedAddress(t *testing.T) {
	for _, a := range []string{"noreply@example.com", "no-reply@example.com", "notifications@example.com", "info@example.com", "support+x@example.com"} {
		if !AutomatedAddress(a) {
			t.Errorf("%s not automated", a)
		}
	}
	if AutomatedAddress("bob.builder@example.com") {
		t.Error("a person's address read as automated")
	}
}

// TestExtractTitlesWithAccentedEdges: role words that start or end with an accented letter
// (email.md "Signature fields" names konateľ and ředitel) are titles like any other.
func TestExtractTitlesWithAccentedEdges(t *testing.T) {
	for title, sender := range map[string]Sender{
		"konateľ":          {Name: "Ján Príklad", Addr: "jan@example.com"},
		"riaditeľ":         {Name: "Ján Príklad", Addr: "jan@example.com"},
		"ředitel":          {Name: "Jan Příklad", Addr: "jan@example.com"},
		"ředitelka":        {Name: "Jana Příkladová", Addr: "jana@example.com"},
		"místoředitel":     {Name: "Jan Příklad", Addr: "jan@example.com"},
		"vedoucí":          {Name: "Jana Příkladová", Addr: "jana@example.com"},
		"Obchodný manažér": {Name: "Ján Príklad", Addr: "jan@example.com"},
		"Obchodník":        {Name: "Ján Príklad", Addr: "jan@example.com"},
		"účtovník":         {Name: "Ján Príklad", Addr: "jan@example.com"},
	} {
		fs := fieldsOf(t, "Posielam podklady.\n\nS pozdravom\n"+sender.Name+"\n"+title+"\nPríklad s.r.o.\n", sender)
		one(t, fs, FieldTitle, title)
		one(t, fs, FieldCompany, "Príklad s.r.o.")
	}
	// A longer word that only contains a role word is not a title: "agentúra" is an agency.
	fs := fieldsOf(t, "Posielam podklady.\n\nS pozdravom\nJán Príklad\nReklamná agentúra\nPríklad s.r.o.\n",
		Sender{Name: "Ján Príklad", Addr: "jan@example.com"})
	if len(fs[FieldTitle]) != 0 {
		t.Errorf("part of a word read as a title: %+v", fs[FieldTitle])
	}
}

// TestExtractNoPhoneFromTaxAndAccountLines: a line with a tax ID, a register file number or a bank
// account gives no number (email.md "Signature fields"), also when its label ends or starts with an
// accented letter or is an inflected word ("Spisová").
func TestExtractNoPhoneFromTaxAndAccountLines(t *testing.T) {
	sender := Sender{Name: "Alica Príkladová", Addr: "alice@example.com"}
	for _, line := range []string{"DIČ: 6135550142", "Účet: 6135550142", "Reg. č. 6135550142", "Spisová značka: 6135550142"} {
		fs := fieldsOf(t, "Posielam podklady.\n\nS pozdravom\nAlica Príkladová\nPríklad s.r.o.\n"+line+"\n", sender)
		if len(fs[FieldPhone]) != 0 {
			t.Errorf("%q read as a phone: %+v", line, fs[FieldPhone])
		}
	}
	// A word that only starts like a tax label does not hide the number next to it.
	fs := fieldsOf(t, "Posielam podklady.\n\nS pozdravom\nAlica Príkladová\nPríklad s.r.o.\nTaxík: +1 613 555 0142\n", sender)
	one(t, fs, FieldPhone, "+16135550142")
}

// TestExtractImageLinkIsNotAWebsite: a link to an image or a document names no website (email.md
// "Signature fields").
func TestExtractImageLinkIsNotAWebsite(t *testing.T) {
	fs := fieldsOf(t, "Ok.\n\n-- \nBob Builder\nhttps://cdn.example.net/signatures/bob.PNG\nhttps://docs.example.org/card.pdf\nwww.example.com\n", bob)
	if len(fs[FieldWebsite]) != 1 {
		t.Errorf("websites: %+v", fs[FieldWebsite])
	}
	one(t, fs, FieldWebsite, "example.com")
}

// TestExtractWebsiteReadsTheWholeSuffix: an address ends where its suffix does, not after the start
// of a longer one, and an address with a suffix the reader does not know names no website.
func TestExtractWebsiteReadsTheWholeSuffix(t *testing.T) {
	for line, want := range map[string]string{
		"www.example.dev":                "example.dev",
		"https://bob.example.design":     "bob.example.design",
		"example.company":                "example.company",
		"example.consulting/team":        "example.consulting",
		"www.example.co.uk":              "example.co.uk",
		"Example Builders | example.com": "example.com",
	} {
		one(t, fieldsOf(t, "Ok.\n\n-- \nBob Builder\n"+line+"\n", bob), FieldWebsite, want)
	}
	for _, line := range []string{"www.example.community", "www.example.berlin", "www.example.network"} {
		if got := fieldsOf(t, "Ok.\n\n-- \nBob Builder\n"+line+"\n", bob)[FieldWebsite]; len(got) != 0 {
			t.Errorf("%s: websites %+v", line, got)
		}
	}
}
