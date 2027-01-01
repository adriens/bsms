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
	for iso := range mccCountries {
		if err := validCountry(dialCodes[mccCountries[iso]]); err != nil {
			t.Errorf("MCC %s : %v", iso, err)
		}
	}
	tab := "# commentaire\nFR\t+4852+00220\tEurope/Paris\nNC\t-2216+16627\tPacific/Noumea\n"
	for zone, want := range map[string]string{"Pacific/Noumea": "NC", "Europe/Paris": "FR", "UTC": "", "": ""} {
		if got := zoneTabCountry(bufio.NewScanner(strings.NewReader(tab)), zone); got != want {
			t.Errorf("%q : %q", zone, got)
		}
	}
}
