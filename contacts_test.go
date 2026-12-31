package main

import (
	"strings"
	"testing"
)

func TestValidAlias(t *testing.T) {
	for _, s := range []string{"michele", "Élodie", "jean-paul.2", "a", strings.Repeat("a", 32)} {
		if err := validAlias(s, "alias"); err != nil {
			t.Errorf("%q refusé : %v", s, err)
		}
	}
	for _, s := range []string{"0612", "+33612345678", "--queue", "-", strings.Repeat("a", 33), "", "jean paul"} {
		if validAlias(s, "alias") == nil {
			t.Errorf("%q accepté", s)
		}
	}
	if aliasKey("Élodie") != "élodie" {
		t.Error(aliasKey("Élodie"))
	}
}

func TestIsNumberLike(t *testing.T) {
	for s, want := range map[string]bool{"+687000001": true, "0612": true, "(687) 000001": true,
		"michele": false, "Élodie": false, "": false} {
		if isNumberLike(s) != want {
			t.Errorf("%q : %v", s, !want)
		}
	}
}

func TestNormalizeContactNumber(t *testing.T) {
	cases := []struct{ raw, country, want string }{
		{"06 39 98 00 01", "+33", "+33639980001"},
		{"639980001", "+33", "+33639980001"},
		{"0612345678", "+33", "+33612345678"},
		{"0033612345678", "", "+33612345678"},
		{"+687 000 001", "+33", "+687000001"},
	}
	for _, c := range cases {
		got, warning, err := normalizeContactNumber(c.raw, c.country)
		if err != nil || got != c.want || warning != "" {
			t.Errorf("%q, %q : %q %q %v", c.raw, c.country, got, warning, err)
		}
	}
	if got, warning, err := normalizeContactNumber("0639980001", ""); err != nil || got != "0639980001" || warning == "" {
		t.Errorf("local sans indicatif : %q %q %v", got, warning, err)
	}
	for _, raw := range []string{"abc", "12", "+1234567890123456", "000001"} {
		if _, _, err := normalizeContactNumber(raw, "+687"); err == nil {
			t.Errorf("%q accepté", raw)
		}
	}
}

func TestValidCountry(t *testing.T) {
	for _, s := range []string{"+687", "+1", "+33"} {
		if err := validCountry(s); err != nil {
			t.Errorf("%q refusé", s)
		}
	}
	for _, s := range []string{"687", "+0", "+1234", ""} {
		if validCountry(s) == nil {
			t.Errorf("%q accepté", s)
		}
	}
}

func TestSuggest(t *testing.T) {
	names := []string{"michele", "michel-ange", "paul", "famille", "pauline"}
	got := suggest("michel", names)
	if strings.Join(got, ",") != "michele,michel-ange" {
		t.Errorf("michel : %v", got)
	}
	if got := suggest("paol", names); len(got) == 0 || got[0] != "paul" {
		t.Errorf("paol : %v", got)
	}
	if got := suggest("zzz", names); len(got) != 0 {
		t.Errorf("zzz : %v", got)
	}
	if got := suggest("a", []string{"ab", "ac", "ad", "ae"}); len(got) != 3 {
		t.Errorf("max 3 : %v", got)
	}
}

func TestSettings(t *testing.T) {
	st := newTestEnv(t).open()
	if err := st.setSetting("country", "687"); err == nil {
		t.Error("indicatif invalide accepté")
	}
	if err := st.setSetting("pays", "+687"); err == nil {
		t.Error("réglage inconnu accepté")
	}
	if err := st.setSetting("country", "+687"); err != nil {
		t.Fatal(err)
	}
	if v, _ := getSetting(st.db, "country"); v != "+687" {
		t.Errorf("country %q", v)
	}
	st.unsetSetting("country")
	if all, _ := st.settings(); all["country"] != nil {
		t.Error("country toujours défini")
	}
}
