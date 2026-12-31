package main

import (
	"os"
	"strings"
	"testing"
)

func readCards(t *testing.T, path string) []vcard {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cards, err := parseVCards(f)
	if err != nil {
		t.Fatal(err)
	}
	return cards
}

func TestParseVCards(t *testing.T) {
	c21 := readCards(t, "testdata/contacts-21.vcf")
	if len(c21) != 2 || c21[0].FN != "Michèle Dupont" || c21[0].N != "Michèle Dupont" || len(c21[0].Tels) != 2 ||
		c21[0].Tels[1].Number != "+687 000 102" || c21[0].Tels[1].Types[0] != "cell" {
		t.Errorf("2.1 : %+v", c21)
	}
	c30 := readCards(t, "testdata/contacts-30.vcf")
	if len(c30) != 3 || c30[0].FN != "Jean Dupont, fils" || c30[0].Nickname != "jeannot" ||
		c30[0].Tels[1].Number != "+687000201" || c30[0].Tels[0].Types[1] != "voice" {
		t.Errorf("3.0 : %+v", c30)
	}
	c40 := readCards(t, "testdata/contacts-40.vcf")
	if len(c40) != 2 || c40[0].FN != "Zoé Martin" || c40[0].Tels[0].Number != "+687000301" ||
		strings.Join(c40[0].Tels[0].Types, ",") != "cell,voice" || c40[1].Tels[0].Number != "+687000302" {
		t.Errorf("4.0 : %+v", c40)
	}
	f, _ := os.Open("testdata/not-vcard.txt")
	defer f.Close()
	if _, err := parseVCards(f); err == nil {
		t.Error("fichier non vCard accepté")
	}
}

func TestDeriveAlias(t *testing.T) {
	for card, want := range map[*vcard]string{
		{Nickname: "jeannot", FN: "Jean Dupont"}:     "jeannot",
		{Nickname: "J D", FN: "Jean Dupont"}:         "jean-dupont",
		{FN: "  Michèle   O'Brien "}:                 "michèle-o-brien",
		{N: "Paul Martin"}:                           "paul-martin",
		{FN: "2 Fast"}:                               "",
		{FN: ""}:                                     "",
		{FN: strings.Repeat("abcdefghij", 4) + " x"}: "abcdefghijabcdefghijabcdefghijab",
	} {
		if got := deriveAlias(*card); got != want {
			t.Errorf("%+v : %q, attendu %q", *card, got, want)
		}
	}
}

func TestPlanImport(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	if _, _, err := st.addContact(contactInput{Alias: strPtr("paul"), Number: strPtr("+687000999")}, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.addContact(contactInput{Alias: strPtr("lea"), Number: strPtr("+687000201")}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.createGroup("zoé-martin", "", nil); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("é", 120)
	cards := []vcard{
		{FN: "Michèle Dupont", Tels: []vcardTel{{"+687000101", []string{"home"}}, {"+687000102", []string{"cell"}}}},
		{FN: "Paul", Tels: []vcardTel{{"+687000103", nil}}},            // alias of a contact
		{Nickname: "jeannot", Tels: []vcardTel{{"+687 000 201", nil}}}, // number of lea
		{FN: "Zoé Martin", Tels: []vcardTel{{"+687000301", nil}}},      // name of a group
		{FN: "Michèle Dupont", Tels: []vcardTel{{"+687000104", nil}}},  // twice in the file
		{FN: "Sans numéro"}, // no number
		{FN: "2 Fast", Tels: []vcardTel{{"+687000105", nil}}},                   // no alias
		{FN: "x", Nickname: "long", Tels: []vcardTel{{"+687000106", nil}}},      // fine
		{Nickname: "longname", FN: long, Tels: []vcardTel{{"+687000107", nil}}}, // truncated name
		{FN: "Copie", Tels: []vcardTel{{"+687000102", nil}}},                    // number earlier in the file
		{FN: "Faux", Tels: []vcardTel{{"abc", nil}}},                            // invalid number
	}
	plan, err := planImport(st.db, cards, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ action, cause string }{
		{actionAdded, ""}, {actionSkipped, "alias déjà utilisé (contact)"}, {actionSkipped, "numéro déjà présent : lea"},
		{actionSkipped, "alias déjà utilisé (groupe)"}, {actionSkipped, "alias en double dans le fichier"},
		{actionSkipped, "aucun numéro"}, {actionSkipped, "alias impossible à déduire du nom"}, {actionAdded, ""},
		{actionAdded, ""}, {actionSkipped, "numéro déjà présent : michèle-dupont"}, {actionSkipped, "numéro invalide : abc"},
	}
	for i, w := range want {
		if plan[i].Action != w.action || plan[i].Cause != w.cause {
			t.Errorf("fiche %d : %+v, attendu %v", i, plan[i], w)
		}
	}
	if plan[0].Alias != "michèle-dupont" || plan[0].Number != "+687000102" || plan[0].Note != "2 numéros : mobile retenu" {
		t.Errorf("fiche 0 : %+v", plan[0])
	}
	if plan[8].Note != "nom tronqué à 100 caractères" || len([]rune(*plan[8].name)) != 100 {
		t.Errorf("nom long : %+v", plan[8])
	}
	if plan[6].Card != "2 Fast" {
		t.Errorf("fiche sans alias : %+v", plan[6])
	}

	plan, err = planImport(st.db, cards[1:2], true)
	if err != nil || plan[0].Action != actionReplaced {
		t.Errorf("--replace : %+v %v", plan, err)
	}
	plan, err = planImport(st.db, cards[3:4], true)
	if err != nil || plan[0].Action != actionSkipped {
		t.Errorf("--replace sur un groupe : %+v %v", plan, err)
	}
}
