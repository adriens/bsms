package main

import (
	"bufio"
	"strings"
	"testing"
)

func TestCountryGuess(t *testing.T) {
	for mcc, want := range map[string]string{"546": "+687", "208": "+33", "310": "+1", "505": "+61", "999": ""} {
		if got := countryOfMCC(mcc); got != want {
			t.Errorf("MCC %s : %q", mcc, got)
		}
	}
	for mcc, iso2 := range mccCountries {
		if err := validCountry(dialCode(iso2)); err != nil || iso3[iso2] == "" && iso2 != "XK" {
			t.Errorf("MCC %s (%s) : %v", mcc, iso2, err)
		}
	}
	tab := "# commentaire\nFR\t+4852+00220\tEurope/Paris\nNC\t-2216+16627\tPacific/Noumea\n"
	for zone, want := range map[string]string{"Pacific/Noumea": "NC", "Europe/Paris": "FR", "UTC": "", "": ""} {
		if got := zoneTabCountry(bufio.NewScanner(strings.NewReader(tab)), zone); got != want {
			t.Errorf("%q : %q", zone, got)
		}
	}
}

// The number is shown in the format of its country, masked after its first
// two digits; a shared calling code takes the country of the time zone.
func TestNumberFormat(t *testing.T) {
	for _, c := range []struct{ number, masked, code, iso string }{
		{"+687000042", "+687 00.••.••", "+687", "NCL"},
		{"+33639980042", "+33 6 3• •• •• ••", "+33", "FRA"},
		{"+14155550123", "+1 41•-•••-••••", "+1", "USA"},
		{"+16135550123", "+1 61•-•••-••••", "+1", "CAN"},
		{"+687123", "+687 ••••", "+687", "NCL"},
	} {
		shown, code, iso, ok := formatNumber(c.number)
		if !ok || maskFormatted(shown, code) != c.masked || code != c.code || iso != c.iso {
			t.Errorf("%s : %q %q %q %v", c.number, maskFormatted(shown, code), code, iso, ok)
		}
	}
	if _, _, _, ok := formatNumber("0612345678"); ok {
		t.Error("numéro local accepté")
	}
	for _, c := range []struct{ code, zone, want string }{
		{"+687", "", "NCL"}, {"+1", "CA", "CAN"}, {"+1", "FR", "USA"}, {"+7", "KZ", "KAZ"}, {"+44", "", "GBR"}, {"x", "", ""},
	} {
		if got := numberCountry(c.code, c.zone); got != c.want {
			t.Errorf("%s/%s : %q", c.code, c.zone, got)
		}
	}
}
