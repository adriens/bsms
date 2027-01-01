package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestNormalizeNumber(t *testing.T) {
	for in, want := range map[string]string{
		"+687 12.34.56": "+687123456",
		"123456":        "123456",
		"":              "",
		"+":             "",
		"12+34":         "",
		"123\r\nX:1":    "",
	} {
		got, err := normalizeNumber(in)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("normalizeNumber(%q) = %q, %v ; attendu %q", in, got, err, want)
		}
	}
}

func TestNormalizeText(t *testing.T) {
	if got, err := normalizeText("a\nb\r\nc\n"); err != nil || got != "a\r\nb\r\nc" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, in := range []string{"", " \n", "x END:MSG y", "\xff"} {
		if _, err := normalizeText(in); err == nil {
			t.Errorf("normalizeText(%q) aurait dû échouer", in)
		}
	}
}

func TestBMessageLength(t *testing.T) {
	for _, text := range []string{"hello", "déjà vu 🎉", "a\r\nb"} {
		m := bmessage("+687123456", text)
		start := strings.Index(m, "BEGIN:MSG")
		end := strings.Index(m, "END:BBODY")
		if want := fmt.Sprintf("LENGTH:%d\r\n", end-start); !strings.Contains(m, want) {
			t.Errorf("%q : %q absent de\n%s", text, want, m)
		}
	}
}

func TestParseBMessage(t *testing.T) {
	wrap := func(bodies ...string) string {
		s := "BEGIN:BMSG\r\nVERSION:1.0\r\nSTATUS:READ\r\nTYPE:SMS_GSM\r\nFOLDER:telecom/msg/inbox\r\n" +
			"BEGIN:VCARD\r\nVERSION:2.1\r\nTEL:+687000012\r\nEND:VCARD\r\nBEGIN:BENV\r\n"
		for _, b := range bodies {
			s += "BEGIN:BBODY\r\nCHARSET:UTF-8\r\nLENGTH:1\r\nBEGIN:MSG\r\n" + b + "\r\nEND:MSG\r\nEND:BBODY\r\n"
		}
		return s + "END:BENV\r\nEND:BMSG\r\n"
	}
	for _, tc := range []struct {
		name, in, want string
		fail           bool
	}{
		{"accents", wrap("Oui, à demain ! Été"), "Oui, à demain ! Été", false},
		{"emoji", wrap("Bravo 🎉"), "Bravo 🎉", false},
		{"lignes", wrap("ligne 1\r\nligne 2"), "ligne 1\nligne 2", false},
		{"plusieurs corps", wrap("début ", "fin"), "début fin", false},
		{"corps vide", wrap(""), "", false},
		{"sans corps", "BEGIN:BMSG\r\nEND:BMSG\r\n", "", true},
		{"tronqué", "BEGIN:BMSG\r\nBEGIN:MSG\r\nOui", "", true},
	} {
		got, err := parseBMessage([]byte(tc.in))
		if (err != nil) != tc.fail || got != tc.want {
			t.Errorf("%s : %q, %v ; attendu %q (échec %v)", tc.name, got, err, tc.want, tc.fail)
		}
	}
}
