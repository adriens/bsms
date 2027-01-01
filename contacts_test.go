package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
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

func TestAddressBookPerformance(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	err := st.inTx(func(tx *sql.Tx) error {
		for i := range 1000 {
			alias := fmt.Sprintf("contact%04d", i)
			if _, err := tx.Exec(`INSERT INTO contact (alias, key, number, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
				alias, alias, fmt.Sprintf("+687%06d", i), ts(e.clock.now()), ts(e.clock.now())); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	list, err := st.listContacts("tact00")
	if err != nil || len(list) != 100 {
		t.Fatalf("%d %v", len(list), err)
	}
	if _, _, _, err := st.resolve("contat0001", false); err == nil {
		t.Fatal("alias inconnu résolu")
	}
	if c, err := completions(st.db, "contact09", true, true); err != nil || len(c) != 100 {
		t.Fatalf("%d %v", len(c), err)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("%v pour 1 000 contacts", d)
	}
}

// The display name: display_name, else « Prénom Nom », else the alias; a
// recipient carries no name when it would only repeat the alias.
func TestContactLabel(t *testing.T) {
	s := func(v string) *string { return &v }
	for _, c := range []struct {
		c    contact
		want string
	}{
		{contact{Alias: "j", DisplayName: s("Jeanne F."), FirstName: s("Jeanne")}, "Jeanne F."},
		{contact{Alias: "j", FirstName: s("Jeanne"), LastName: s("Fictive")}, "Jeanne Fictive"},
		{contact{Alias: "j", LastName: s("Fictive")}, "Fictive"},
		{contact{Alias: "j"}, "j"},
	} {
		if got := c.c.label(); got != c.want {
			t.Errorf("%+v : %q, attendu %q", c.c, got, c.want)
		}
	}
	if r := contactRecipient(contact{Alias: "j", Number: "+687000001"}); r.Name != nil {
		t.Errorf("nom réduit à l'alias : %+v", r)
	}
}

// 026 US1: a number or an e-mail belongs to one contact at most; the
// database refuses it too.
func TestUniqueNumberEmail(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	add := func(alias, number, email string) error {
		in := contactInput{Alias: strPtr(alias), Number: strPtr(number)}
		if email != "" {
			in.Email = strPtr(email)
		}
		_, _, err := st.addContact(in, nil)
		return err
	}
	if err := add("maman", "+687000001", "maman@exemple.nc"); err != nil {
		t.Fatal(err)
	}
	if err := add("papa", "+687000002", ""); err != nil {
		t.Fatal(err)
	}
	if err := add("tonton", "+687000003", ""); err != nil {
		t.Fatal("deux contacts sans e-mail refusés :", err)
	}
	taken := func(name string, err error, field string) {
		t.Helper()
		var te takenError
		if !errors.As(err, &te) || te.Field != field || te.Owner != "maman" || exitCode(err) != 2 {
			t.Errorf("%s : %v", name, err)
		}
	}
	taken("numéro", add("claire", "+687000001", ""), "number")
	taken("e-mail", add("claire", "+687000009", "Maman@EXEMPLE.nc"), "email")
	_, _, err := st.updateContact("papa", contactInput{Number: strPtr("+687000001")})
	taken("edit numéro", err, "number")
	_, _, err = st.updateContact("papa", contactInput{Email: strPtr("MAMAN@exemple.nc")})
	taken("edit e-mail", err, "email")
	if _, _, err := st.updateContact("maman", contactInput{Number: strPtr("+687000001"), Email: strPtr("maman@exemple.nc")}); err != nil {
		t.Errorf("garder ses propres valeurs : %v", err)
	}
	if _, err := st.getContact("claire"); err == nil {
		t.Error("claire créée")
	}

	// The database itself refuses, whatever the path.
	now := ts(e.clock.now())
	for _, q := range []string{
		`INSERT INTO contact (alias, key, number, created_at, updated_at) VALUES ('x', 'x', '+687000001', ?, ?)`,
		`INSERT INTO contact (alias, key, number, email, created_at, updated_at) VALUES ('y', 'y', '+687000008', 'MAMAN@exemple.nc', ?, ?)`,
	} {
		_, err := st.db.Exec(q, now, now)
		if err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
			t.Errorf("DDL : %v", err)
		}
		taken("traduction", takenOr(st.db, err, "+687000001", nil, 0), "number")
	}
	if err := takenOr(st.db, errors.New("autre"), "+687000001", nil, 0); err.Error() != "autre" {
		t.Errorf("erreur non traduite attendue : %v", err)
	}
}
