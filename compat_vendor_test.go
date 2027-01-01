package main

import (
	"slices"
	"testing"
)

func TestCompatBrand(t *testing.T) {
	for _, c := range []struct {
		modalias, brand string
		ok              bool
	}{
		{"bluetooth:v0075p0100d0200", "Samsung", true},
		{"bluetooth:v000Fp1200d1436", "", true}, // Broadcom: the chip, not the brand
		{"bluetooth:v00E0p1200d1436", "", true}, // Google: the AOSP default
		{"usb:v0075p0100d0200", "", false},      // another numbering
		{"", "", false},
	} {
		v, ok := vendorFromModalias(c.modalias)
		if ok != c.ok || brandOf(v) != c.brand && ok {
			t.Errorf("%q : %#04x %v, marque %q", c.modalias, v, ok, brandOf(v))
		}
	}
}

func TestCompatDeviceType(t *testing.T) {
	for class, want := range map[uint32]string{0x5a020c: "smartphone", 0x200404: "0x200404", 0: "", 0x000204: "téléphone cellulaire"} {
		if got := deviceType(class); got != want {
			t.Errorf("%#x : %q, attendu %q", class, got, want)
		}
	}
}

func TestCompatProfiles(t *testing.T) {
	got := profileNames([]string{
		"0000110e-0000-1000-8000-00805f9b34fb", "00001132-0000-1000-8000-00805F9B34FB",
		"0000110c-0000-1000-8000-00805f9b34fb", "0000112f-0000-1000-8000-00805f9b34fb",
		"00001800-0000-1000-8000-00805f9b34fb", "a82efa21-ae5c-3dde-9bbc-f16da7b16c5a",
	})
	want := []string{"MAP", "PBAP", "AVRCP", "+2 autres"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, attendu %q", got, want)
	}
	if got := profileNames(nil); len(got) != 0 {
		t.Errorf("aucun UUID : %q", got)
	}
}

func TestScrubAddresses(t *testing.T) {
	got := scrubAddresses("échec sur AA:BB:CC:00:11:22 (/org/bluez/hci0/dev_AA_BB_CC_00_11_22)")
	if got != "échec sur XX:XX:XX:XX:XX:XX (/org/bluez/hci0/dev_XX)" {
		t.Errorf("%q", got)
	}
}
