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
