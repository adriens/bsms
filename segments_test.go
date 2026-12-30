package main

import (
	"strings"
	"testing"
)

func TestSMSSegments(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		encoding string
		segments int
	}{
		{"gsm 160", strings.Repeat("a", 160), "gsm7", 1},
		{"gsm 161", strings.Repeat("a", 161), "gsm7", 2},
		{"gsm 306", strings.Repeat("a", 306), "gsm7", 2},
		{"gsm 307", strings.Repeat("a", 307), "gsm7", 3},
		{"accents gsm", "café à l'école", "gsm7", 1},
		{"extension counts twice", strings.Repeat("€", 80), "gsm7", 1},
		{"extension over limit", strings.Repeat("{", 81), "gsm7", 2},
		{"crlf counts once", strings.Repeat("a\r\n", 80), "gsm7", 1},
		{"ucs2 70", strings.Repeat("ê", 70), "ucs2", 1},
		{"ucs2 71", strings.Repeat("ê", 71), "ucs2", 2},
		{"emoji is two units", strings.Repeat("😀", 35), "ucs2", 1},
		{"emoji over limit", strings.Repeat("😀", 36), "ucs2", 2},
	}
	for _, tt := range tests {
		enc, n := smsSegments(tt.text)
		if enc != tt.encoding || n != tt.segments {
			t.Errorf("%s: smsSegments = %s, %d; want %s, %d", tt.name, enc, n, tt.encoding, tt.segments)
		}
	}
}
