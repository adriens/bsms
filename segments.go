package main

import (
	"strings"
	"unicode/utf16"
)

const (
	gsmBasic = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?" +
		"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	gsmExtension = "\f^{}\\[~]|€"
	maxSegments  = 3
)

// smsSegments estimates how the phone will encode and split text: GSM 03.38
// (7 bits, extension characters count twice) if possible, UCS-2 otherwise.
func smsSegments(text string) (encoding string, n int) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	units := 0
	for _, r := range text {
		switch {
		case strings.ContainsRune(gsmBasic, r):
			units++
		case strings.ContainsRune(gsmExtension, r):
			units += 2
		default:
			return "ucs2", count(len(utf16.Encode([]rune(text))), 70, 67)
		}
	}
	return "gsm7", count(units, 160, 153)
}

func count(units, single, multi int) int {
	if units <= single {
		return 1
	}
	return (units + multi - 1) / multi
}
