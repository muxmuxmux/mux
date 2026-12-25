package bitchat

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplitPrivateKeepsEveryByte(t *testing.T) {
	for name, text := range map[string]string{
		"two-byte runes":  "a" + strings.Repeat("é", 400),
		"four-byte runes": "abc" + strings.Repeat("🙂", 200),
		"not UTF-8":       strings.Repeat("\x80", 1000),
	} {
		t.Run(name, func(t *testing.T) {
			parts := SplitPrivate(text)
			for i, p := range parts {
				if p == "" || len(p) > MaxPrivateContent || utf8.ValidString(p) != utf8.ValidString(text) {
					t.Fatalf("piece %d is %d bytes, valid UTF-8: %v", i, len(p), utf8.ValidString(p))
				}
			}
			if strings.Join(parts, "") != text {
				t.Fatal("the pieces do not make the text")
			}
		})
	}
}
