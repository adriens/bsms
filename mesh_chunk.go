package main

import (
	"fmt"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// meshChunks splits a message for the mesh (research.md R9): at most
// meshMaxPayload UTF-8 bytes per chunk, never inside a grapheme, at the last
// space when it falls in the second half of the chunk. The first chunk starts
// with "name : " (none when name is empty); with several chunks, each starts
// with "k/n ", counted in the limit. Beyond maxParts, the last chunk ends with
// "… [tronqué, N car. restants]"; truncated is N, 0 when nothing is cut.
func meshChunks(name, text string, maxParts int) (chunks []string, truncated int) {
	if maxParts < 1 {
		maxParts = 1
	}
	full := text
	if name != "" {
		full = name + " : " + text
	}
	if len(full) <= meshMaxPayload {
		return []string{full}, 0
	}
	budget := meshMaxPayload
	if maxParts > 1 {
		budget -= len("1/2 ") // maxParts ≤ 8: k and n take one digit
	}
	rest := full
	var parts []string
	for rest != "" && len(parts) < maxParts-1 {
		p, r := meshCut(rest, budget)
		parts, rest = append(parts, p), r
	}
	if rest != "" {
		if len(rest) <= budget {
			parts, rest = append(parts, rest), ""
		} else {
			// The suffix is sized for every grapheme left: the real count is
			// smaller, so its suffix is never longer.
			suffixLen := len(meshTruncSuffix(graphemeCount(rest)))
			p, r := meshCut(rest, budget-suffixLen)
			truncated = graphemeCount(r)
			parts = append(parts, p+meshTruncSuffix(truncated))
		}
	}
	if len(parts) == 1 {
		return parts, truncated
	}
	for i, p := range parts {
		parts[i] = fmt.Sprintf("%d/%d %s", i+1, len(parts), p)
	}
	return parts, truncated
}

func meshTruncSuffix(n int) string {
	return fmt.Sprintf("… [tronqué, %d car. restants]", n)
}

func graphemeCount(s string) int {
	n := 0
	for it := graphemes.FromString(s); it.Next(); {
		n++
	}
	return n
}

// meshCut takes from s the longest head of at most limit bytes made of whole
// graphemes, or up to the last space when it falls in the second half; the
// space itself is dropped. rest is what remains.
func meshCut(s string, limit int) (head, rest string) {
	if len(s) <= limit {
		return s, ""
	}
	end, space := 0, -1
	for it := graphemes.FromString(s); it.Next(); {
		if it.End() > limit {
			break
		}
		if r, _ := utf8.DecodeRuneInString(it.Value()); unicode.IsSpace(r) && it.Start() > 0 {
			space = it.Start()
		}
		end = it.End()
	}
	if end == 0 { // a single grapheme longer than the limit: cut its runes
		for i := range s {
			if i > limit {
				break
			}
			end = i
		}
	}
	if r, size := utf8.DecodeRuneInString(s[end:]); unicode.IsSpace(r) {
		return s[:end], s[end+size:] // the cut falls on a space
	}
	if space > 0 && space >= end/2 {
		_, size := utf8.DecodeRuneInString(s[space:])
		return s[:space], s[space+size:]
	}
	return s[:end], s[end:]
}
