package otp

import (
	"bufio"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

type corpusCase struct {
	Name          string `json:"name"`
	Network       string `json:"network"`
	Title         string `json:"title"`
	Sender        string `json:"sender"`
	SenderName    string `json:"sender_name"`
	Subject       string `json:"subject"`
	Text          string `json:"text"`
	Code          string `json:"code"`
	Issuer        string `json:"issuer"`
	Display       string `json:"display"`
	ExpiresIn     int    `json:"expires_in"`
	Confidence    string `json:"confidence"`
	TelegramLogin bool   `json:"telegram_login"`
}

// TestCorpus runs every case of testdata/corpus.jsonl: real phrasing in several languages and the
// false positives (amounts, dates, phones, order and tracking numbers) that must find nothing.
func TestCorpus(t *testing.T) {
	f, err := os.Open("testdata/corpus.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	n := 0
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var c corpusCase
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatalf("line %d: %v", n+1, err)
		}
		n++
		t.Run(c.Name, func(t *testing.T) {
			got := Detect(Input{Text: c.Text, Subject: c.Subject, Sender: c.Sender, SenderName: c.SenderName,
				Network: c.Network, Title: c.Title})
			if c.Code == "" {
				if got != nil {
					t.Fatalf("want no code, got %q (%s)", got.Value, got.Confidence)
				}
				return
			}
			if got == nil {
				t.Fatalf("want %q, got none", c.Code)
			}
			if got.Value != c.Code {
				t.Fatalf("code: want %q, got %q", c.Code, got.Value)
			}
			if c.Issuer != "" && got.Issuer != c.Issuer {
				t.Errorf("issuer: want %q, got %q", c.Issuer, got.Issuer)
			}
			if c.Display != "" && got.Display != c.Display {
				t.Errorf("display: want %q, got %q", c.Display, got.Display)
			}
			if c.ExpiresIn != 0 && got.ExpiresIn != c.ExpiresIn {
				t.Errorf("expires_in: want %d, got %d", c.ExpiresIn, got.ExpiresIn)
			}
			if c.Confidence != "" && got.Confidence != c.Confidence {
				t.Errorf("confidence: want %s, got %s", c.Confidence, got.Confidence)
			}
			if got.TelegramLogin != c.TelegramLogin {
				t.Errorf("telegram_login: want %v, got %v", c.TelegramLogin, got.TelegramLogin)
			}
		})
	}
	if n < 30 {
		t.Fatalf("corpus has only %d cases", n)
	}
}

func TestEmpty(t *testing.T) {
	if Detect(Input{}) != nil || Detect(Input{Text: "hello"}) != nil {
		t.Fatal("found a code in nothing")
	}
}

func TestNormalize(t *testing.T) {
	got := Detect(Input{Network: "gmessages", Title: "Bank", Text: "Your code: 123–456​"})
	if got == nil || got.Value != "123456" {
		t.Fatalf("got %+v", got)
	}
}

// plainNearestKeyword is nearestKeyword as its comment words it: every keyword's distance and
// line, the nearer one kept, and of two equally near ones the one on the candidate's line.
func plainNearestKeyword(c span, keywords []span, orig []rune) (int, bool, span) {
	best, same, at := 1<<30, false, span{}
	for _, k := range keywords {
		var d, from, to int
		switch {
		case k.end <= c.start:
			d, from, to = c.start-k.end, k.end, c.start
		case k.start >= c.end:
			d, from, to = k.start-c.end, c.end, k.start
		default:
			continue
		}
		sl := !strings.ContainsRune(string(orig[from:to]), '\n')
		if d < best || d == best && sl {
			best, same, at = d, sl, k
		}
	}
	return best, same, at
}

// TestNearestKeywordMatchesPlainScan: reading only the nearest keywords' gaps picks the same
// keyword, distance and line as reading every keyword's gap.
func TestNearestKeywordMatchesPlainScan(t *testing.T) {
	for _, text := range []string{
		"code 123456",
		"123456 is your code",
		"code\n123456\ncode",
		"code 123456\ncode",
		"code\n123456 code",
		"your passcode\n123456\nis the code, the code",
		"code code\n\n123456\n\ncode code",
		"Your Example verification code is 482913. Never share this code.\nCode 7731 is for the other device.",
		"no keyword here 123456",
	} {
		orig := []rune(normalize(text))
		folded := foldRunes(orig)
		keywords := findKeywords(folded)
		// The same keywords in another order must still give the plain scan's answer.
		reversed := append([]span(nil), keywords...)
		slices.Reverse(reversed)
		for _, c := range candidates(string(orig), orig, folded) {
			for _, ks := range [][]span{keywords, reversed, nil} {
				d, same, at := nearestKeyword(c.span, ks, orig)
				wd, wsame, wat := plainNearestKeyword(c.span, ks, orig)
				if d != wd || same != wsame || at != wat {
					t.Errorf("%q, candidate %q: got %d %v %v, want %d %v %v", text, c.value, d, same, at, wd, wsame, wat)
				}
			}
		}
	}
}

// TestLongRepetitiveMessageIsScoredQuickly: a chat message that repeats a code word and a number
// hundreds of times is scored in time that grows with its length, not with its cube.
func TestLongRepetitiveMessageIsScoredQuickly(t *testing.T) {
	text := strings.Repeat("code 123456\n", 800)
	start := time.Now()
	got := Score(Input{Network: "whatsapp", Sender: "16135550101", Text: text})
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("scoring %d characters took %v", len(text), took)
	}
	if got == nil || got.Value != "123456" {
		t.Fatalf("got %+v", got)
	}
}

// TestLongLineIsScoredQuickly: a message of tens of thousands of numbers on one line is scored in
// time that grows with its length: no number has the text before it, or its whole line, read again.
func TestLongLineIsScoredQuickly(t *testing.T) {
	text := "váš kód 482913 " + strings.Repeat("žltá 731904 ", 50000)
	start := time.Now()
	got := Score(Input{Network: "whatsapp", Sender: "16135550101", Text: text})
	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("scoring %d characters took %v", len(text), took)
	}
	if got == nil || got.Value != "482913" {
		t.Fatalf("got %+v", got)
	}
}

// TestSpansInAccentedText: keywords and candidates after multi-byte letters, and repeated ones, are
// placed where the message has them.
func TestSpansInAccentedText(t *testing.T) {
	orig := []rune(normalize("Žiadosť: váš kód je 482913, náš kód 7731 – „kódom“ 48-29. Bestätigungscode 551204, überKód 9 ÄKT44"))
	folded := foldRunes(orig)
	var got []string
	for _, k := range findKeywords(folded) {
		got = append(got, string(folded[k.start:k.end]))
	}
	if want := []string{"code", "kod", "kod", "kodom"}; !slices.Equal(got, want) {
		t.Errorf("keywords = %q, want %q", got, want)
	}
	got = nil
	for _, c := range candidates(string(orig), orig, folded) {
		if text := string(orig[c.span.start:c.span.end]); text != c.value {
			t.Errorf("span of %q holds %q", c.value, text)
		}
		got = append(got, c.value)
	}
	if want := []string{"482913", "7731", "551204"}; !slices.Equal(got, want) {
		t.Errorf("candidates = %q, want %q", got, want)
	}
}

// TestAloneOrBold: a code counts as alone when its line holds nothing else but spaces, dots,
// colons and asterisks.
func TestAloneOrBold(t *testing.T) {
	for text, want := range map[string]bool{
		"482913":                     true,
		"Your code:\n 482913. \nBob": true,
		"Your code *482913* is":      true,
		" .:* 482913 *:. ":           true,
		"code 482913":                false,
		"482913 is it":               false,
		"a : 482913":                 false,
		"482913 . b\n":               false,
		"-482913":                    false,
	} {
		orig := []rune(text)
		cs := candidates(text, orig, foldRunes(orig))
		if len(cs) != 1 {
			t.Fatalf("%q: %d candidates", text, len(cs))
		}
		if got := aloneOrBold(cs[0].span, orig); got != want {
			t.Errorf("aloneOrBold in %q = %v, want %v", text, got, want)
		}
	}
}

// TestNumbersInOneTokenShareItsVerdict: every number of a link is part of the link, and a number
// after it is not.
func TestNumbersInOneTokenShareItsVerdict(t *testing.T) {
	orig := []rune("code https://example.com/4829;7731;5512 code 4829;7731 code 551 204")
	folded := foldRunes(orig)
	var tok token
	var got []bool
	for _, c := range candidates(string(orig), orig, folded) {
		got = append(got, tok.around(c.span.start, c.span.end, orig, folded).link)
	}
	if want := []bool{true, true, true, false, false, false}; !slices.Equal(got, want) {
		t.Fatalf("links = %v, want %v", got, want)
	}
}

// TestIssuerFromInternationalDomain: a sender domain that starts with a non-ASCII letter names the
// issuer with that letter capitalised, not with half of it.
func TestIssuerFromInternationalDomain(t *testing.T) {
	for sender, want := range map[string]string{
		"no-reply@šport.example":        "Šport",
		"no-reply@mail.élan.example":    "Élan",
		"no-reply@accounts.example.com": "Example",
	} {
		got := Detect(Input{Network: "gmail", Sender: sender, Subject: "Sign in", Text: "Your code is 482913. Do not share it."})
		if got == nil || got.Issuer != want {
			t.Errorf("%s: got %+v, want issuer %q", sender, got, want)
		}
	}
}
