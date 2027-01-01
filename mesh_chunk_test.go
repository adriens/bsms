package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func checkChunks(t *testing.T, chunks []string) {
	t.Helper()
	for i, c := range chunks {
		if len(c) > meshMaxPayload {
			t.Fatalf("morceau %d : %d octets", i+1, len(c))
		}
		if !utf8.ValidString(c) {
			t.Fatalf("morceau %d : UTF-8 invalide", i+1)
		}
	}
}

func TestMeshChunksSingle(t *testing.T) {
	chunks, cut := meshChunks("Paul", "bonjour", 3)
	if len(chunks) != 1 || chunks[0] != "Paul : bonjour" || cut != 0 {
		t.Fatalf("%q %d", chunks, cut)
	}
	if chunks, _ := meshChunks("", "test", 3); chunks[0] != "test" {
		t.Fatalf("%q", chunks)
	}
	exact := strings.Repeat("a", meshMaxPayload-len("Paul : "))
	if chunks, _ := meshChunks("Paul", exact, 3); len(chunks) != 1 {
		t.Fatalf("233 octets : %d morceaux", len(chunks))
	}
}

func TestMeshChunksWords(t *testing.T) {
	// 600 characters of words: 3 chunks (SC-006), cut at spaces.
	text := strings.Repeat("bonjour ", 75)[:599] + "!"
	chunks, cut := meshChunks("Paul", text, 3)
	checkChunks(t, chunks)
	if len(chunks) != 3 || cut != 0 {
		t.Fatalf("%d morceaux, %d tronqués", len(chunks), cut)
	}
	if !strings.HasPrefix(chunks[0], "1/3 Paul : bonjour") || !strings.HasPrefix(chunks[1], "2/3 bonjour") ||
		!strings.HasPrefix(chunks[2], "3/3 ") {
		t.Fatalf("%q", chunks)
	}
	if strings.Count(strings.Join(chunks, ""), "Paul : ") != 1 {
		t.Fatal("nom répété")
	}
	for _, c := range chunks[:2] {
		if !strings.HasSuffix(c, "bonjour") {
			t.Fatalf("coupe hors espace : %q", c[len(c)-10:])
		}
	}
	// Nothing lost: the chunks give the text back, spaces at the cuts aside.
	var words []string
	for _, c := range chunks {
		words = append(words, strings.Fields(c[4:])...)
	}
	if got := strings.Join(words, " "); got != "Paul : "+text {
		t.Fatalf("texte perdu : %q", got)
	}
}

func TestMeshChunksNoSpace(t *testing.T) {
	// 160 « é » (320 octets): 2 chunks, no space to cut at.
	chunks, _ := meshChunks("Paul", strings.Repeat("é", 160), 3)
	checkChunks(t, chunks)
	if len(chunks) != 2 {
		t.Fatalf("%d morceaux", len(chunks))
	}
	// A space in the first half is not used.
	text := "ab " + strings.Repeat("x", 400)
	chunks, _ = meshChunks("", text, 3)
	checkChunks(t, chunks)
	if len(chunks[0]) != meshMaxPayload {
		t.Fatalf("coupe à l'espace de la première moitié : %d octets", len(chunks[0]))
	}
}

func TestMeshChunksGraphemes(t *testing.T) {
	family := "👨‍👩‍👧"
	chunks, _ := meshChunks("Paul", strings.Repeat(family, 30), 8)
	checkChunks(t, chunks)
	if len(chunks) < 2 {
		t.Fatalf("%d morceaux", len(chunks))
	}
	for _, c := range chunks {
		body := c[4:]
		body = strings.TrimPrefix(body, "Paul : ")
		if strings.ReplaceAll(body, family, "") != "" {
			t.Fatalf("emoji coupé : %q", body)
		}
	}
}

func TestMeshChunksTruncated(t *testing.T) {
	text := strings.Repeat("mot ", 1000)
	for _, max := range []int{1, 8} {
		chunks, cut := meshChunks("Paul", text, max)
		checkChunks(t, chunks)
		if len(chunks) != max || cut == 0 {
			t.Fatalf("max %d : %d morceaux, %d tronqués", max, len(chunks), cut)
		}
		last := chunks[len(chunks)-1]
		if !strings.HasSuffix(last, meshTruncSuffix(cut)) {
			t.Fatalf("max %d : %q", max, last)
		}
		if max == 1 && strings.HasPrefix(last, "1/1") {
			t.Fatal("numérotation d'un seul morceau")
		}
		kept := 0
		for _, c := range chunks {
			if max > 1 {
				c = c[4:]
			}
			kept += graphemeCount(strings.TrimSuffix(c, meshTruncSuffix(cut)))
		}
		// Every character is either kept or counted (spaces at the cuts aside).
		total := graphemeCount("Paul : " + text)
		if kept+cut > total || kept+cut < total-max {
			t.Fatalf("max %d : %d gardés + %d tronqués ≠ %d", max, kept, cut, total)
		}
	}
}
