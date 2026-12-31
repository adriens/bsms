package main

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Masked display (014): rules applied to what a human sees when --mask or
// BSMS_MASK is set. The data, the sends, the JSON output, the API and the
// logs are never masked (data-model.md).

const (
	maskDot    = "•"
	maskHidden = "•••"
	maskDigits = "••••"
	maskRunes  = 20
)

// twoDigitCodes are the ITU country calling codes of two digits; 1 and 7
// have one digit, all the others three. The codes are prefix-free.
var twoDigitCodes = map[string]bool{
	"20": true, "27": true,
	"30": true, "31": true, "32": true, "33": true, "34": true, "36": true, "39": true,
	"40": true, "41": true, "43": true, "44": true, "45": true, "46": true, "47": true, "48": true, "49": true,
	"51": true, "52": true, "53": true, "54": true, "55": true, "56": true, "57": true, "58": true,
	"60": true, "61": true, "62": true, "63": true, "64": true, "65": true, "66": true,
	"81": true, "82": true, "84": true, "86": true,
	"90": true, "91": true, "92": true, "93": true, "94": true, "95": true, "98": true,
}

// countryCodeLen is the length of the calling code at the start of digits.
func countryCodeLen(digits string) int {
	switch {
	case digits == "":
		return 0
	case digits[0] == '1' || digits[0] == '7':
		return 1
	case len(digits) >= 2 && twoDigitCodes[digits[:2]]:
		return 2
	}
	return min(3, len(digits))
}

// maskNumber keeps the country code of an international number and its last
// two digits, with a fixed number of dots: "+687 •••• 12", "•••• 12".
func maskNumber(s string) string {
	if s == "" {
		return ""
	}
	var digits strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	prefix := ""
	if strings.HasPrefix(strings.TrimSpace(s), "+") {
		n := countryCodeLen(d)
		prefix, d = "+"+d[:n]+" ", d[n:]
	}
	if len(d) < 3 {
		return prefix + maskDigits
	}
	return prefix + maskDigits + " " + d[len(d)-2:]
}

// maskLabel keeps the first word of a name and the initials of the others:
// "Marie Dupont" → "Marie D.". A label equal to the alias stays readable.
func maskLabel(label, alias string) string {
	if label == "" || label == alias {
		return label
	}
	words := strings.Fields(label)
	for i := 1; i < len(words); i++ {
		words[i] = initial(words[i], false)
	}
	return strings.Join(words, " ")
}

var particles = map[string]bool{"de": true, "du": true, "des": true, "la": true, "le": true,
	"les": true, "van": true, "von": true, "der": true, "den": true, "di": true, "da": true}

// maskLastName keeps the initial of the main word of a last name, skipping
// the particles: "de la Fontaine" → "F.", "Martin-Dubois" → "M.".
func maskLastName(s string) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return ""
	}
	for _, w := range words {
		w = trimElision(w)
		if w != "" && !particles[strings.ToLower(w)] {
			return initial(w, true)
		}
	}
	return initial(trimElision(words[0]), true)
}

// trimElision drops "d'" or "l'" in front of a word: "d'Artagnan" → "Artagnan".
func trimElision(w string) string {
	lw := strings.ToLower(w)
	for _, p := range []string{"d'", "l'", "d’", "l’"} {
		if strings.HasPrefix(lw, p) {
			return w[len(p):]
		}
	}
	return w
}

func initial(w string, upper bool) string {
	r, _ := utf8.DecodeRuneInString(w)
	if r == utf8.RuneError {
		return maskDot
	}
	if upper {
		r = unicode.ToUpper(r)
	}
	return string(r) + "."
}

// maskEmail keeps the first letter and the domain extension:
// "marie@example.nc" → "m•••@•••.nc".
func maskEmail(s string) string {
	if s == "" {
		return ""
	}
	at := strings.LastIndex(s, "@")
	if at < 1 {
		return maskHidden
	}
	r, _ := utf8.DecodeRuneInString(s)
	ext := ""
	if dot := strings.LastIndex(s[at:], "."); dot > 0 {
		ext = s[at+dot:]
	}
	return string(r) + maskHidden + "@" + maskHidden + ext
}

// maskSecret hides a whole field.
func maskSecret(s string) string {
	if s == "" {
		return ""
	}
	return maskHidden
}

// maskMAC keeps the first half of a Bluetooth address.
func maskMAC(s string) string {
	parts := strings.Split(s, ":")
	if len(parts) != 6 {
		return maskSecret(s)
	}
	return strings.Join(parts[:3], ":") + ":••:••:••"
}

// maskText keeps the first 20 characters of an SMS text, cutting between
// runes.
func maskText(s string) string {
	if utf8.RuneCountInString(s) <= maskRunes {
		return s
	}
	return string([]rune(s)[:maskRunes]) + "…"
}

var (
	numberRe = regexp.MustCompile(`\+?[0-9](?:[ .]?[0-9]){5,}`)
	macRe    = regexp.MustCompile(`[0-9A-Fa-f]{2}(?::[0-9A-Fa-f]{2}){5}`)
)

// scrubNumbers masks the phone numbers (6 digits or more) and Bluetooth
// addresses found in a free text, such as an error message. Dates, times and
// "#id" references are left alone.
func scrubNumbers(s string) string {
	s = macRe.ReplaceAllStringFunc(s, maskMAC)
	var b strings.Builder
	last := 0
	for _, m := range numberRe.FindAllStringIndex(s, -1) {
		if m[0] > 0 && (s[m[0]-1] == '#' || isWordByte(s[m[0]-1])) {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(maskNumber(s[m[0]:m[1]]))
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func isWordByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-' || c == '_'
}

// parseMask reads BSMS_MASK: empty means off.
func parseMask(s string) (bool, error) {
	if s == "" {
		return false, nil
	}
	on, err := strconv.ParseBool(s)
	if err != nil {
		return false, usagef("BSMS_MASK invalide : %q (1, true, 0 ou false)", s)
	}
	return on, nil
}

// display applies the masking rules when masked is set, and returns every
// value unchanged otherwise (FR-015).
type display struct{ masked bool }

func (d display) label(label, alias string) string {
	if !d.masked {
		return label
	}
	return maskLabel(label, alias)
}

func (d display) lastName(s string) string { return d.apply(s, maskLastName) }
func (d display) number(s string) string   { return d.apply(s, maskNumber) }
func (d display) email(s string) string    { return d.apply(s, maskEmail) }
func (d display) secret(s string) string   { return d.apply(s, maskSecret) }
func (d display) mac(s string) string      { return d.apply(s, maskMAC) }
func (d display) text(s string) string     { return d.apply(s, maskText) }
func (d display) scrub(s string) string    { return d.apply(s, scrubNumbers) }

func (d display) apply(s string, rule func(string) string) string {
	if !d.masked {
		return s
	}
	return rule(s)
}

// recipient shows a recipient as recipient.label does, masked.
func (d display) recipient(r recipient) string {
	if !d.masked {
		return r.label()
	}
	r.Number = maskNumber(r.Number)
	if r.Name != nil {
		n := maskLabel(*r.Name, r.Alias)
		r.Name = &n
	}
	return r.label()
}
