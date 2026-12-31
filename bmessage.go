package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	separators = strings.NewReplacer(" ", "", ".", "", "-", "", "(", "", ")", "")
	validPhone = regexp.MustCompile(`^\+?[0-9]{3,15}$`)
)

// normalizeNumber removes the usual visual separators and validates the result.
func normalizeNumber(s string) (string, error) {
	n := separators.Replace(strings.TrimSpace(s))
	if !validPhone.MatchString(n) {
		return "", fmt.Errorf("numéro invalide : %q", s)
	}
	return n, nil
}

// normalizeText validates the text and converts line endings to CRLF.
func normalizeText(s string) (string, error) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	switch {
	case strings.TrimSpace(s) == "":
		return "", errors.New("texte vide")
	case !utf8.ValidString(s):
		return "", errors.New("le texte n'est pas de l'UTF-8 valide")
	case strings.Contains(s, "END:MSG"):
		return "", errors.New("le texte ne peut pas contenir END:MSG")
	}
	return strings.ReplaceAll(s, "\n", "\r\n"), nil
}

// bmessage builds the bMessage object defined by the Bluetooth MAP profile.
// number and text must already be normalized.
func bmessage(number, text string) string {
	// LENGTH counts bytes from BEGIN:MSG through the CRLF following END:MSG.
	msg := "BEGIN:MSG\r\n" + text + "\r\nEND:MSG\r\n"
	return "BEGIN:BMSG\r\nVERSION:1.0\r\nSTATUS:UNREAD\r\nTYPE:SMS_GSM\r\n" +
		"FOLDER:telecom/msg/outbox\r\n" +
		"BEGIN:BENV\r\n" +
		"BEGIN:VCARD\r\nVERSION:2.1\r\nN:\r\nTEL:" + number + "\r\nEND:VCARD\r\n" +
		"BEGIN:BBODY\r\nCHARSET:UTF-8\r\n" +
		fmt.Sprintf("LENGTH:%d\r\n", len(msg)) + msg +
		"END:BBODY\r\nEND:BENV\r\nEND:BMSG\r\n"
}

// parseBMessage returns the text of a received bMessage: the content of
// each BEGIN:MSG … END:MSG block, joined, without the final CRLF (research
// R2). It fails when the bMessage has no body.
func parseBMessage(b []byte) (string, error) {
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	var parts []string
	for {
		start := strings.Index(s, "BEGIN:MSG\n")
		if start < 0 {
			break
		}
		s = s[start+len("BEGIN:MSG\n"):]
		end := strings.Index(s, "\nEND:MSG")
		if end < 0 {
			if strings.HasPrefix(s, "END:MSG") {
				parts = append(parts, "")
				s = s[len("END:MSG"):]
				continue
			}
			return "", errors.New("bMessage tronqué")
		}
		parts = append(parts, s[:end])
		s = s[end+len("\nEND:MSG"):]
	}
	if len(parts) == 0 {
		return "", errors.New("bMessage sans corps")
	}
	text := strings.Join(parts, "")
	if !utf8.ValidString(text) {
		return "", errors.New("bMessage : texte non UTF-8")
	}
	return text, nil
}
