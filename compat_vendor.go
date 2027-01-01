package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// compatBrands are the Bluetooth company identifiers proper to a phone
// brand of COMPATIBILITE.md (research R2). Google (the AOSP default) and the
// chip makers are left out: they do not tell the brand.
var compatBrands = map[uint16]string{
	0x0075: "Samsung",
	0x004C: "Apple",
	0x038F: "Xiaomi",
	0x027D: "Huawei",
	0x09C6: "Honor",
	0x072F: "OnePlus",
	0x079A: "Oppo",
	0x08A4: "Realme",
	0x0837: "Vivo",
	0x012D: "Sony",
	0x0008: "Motorola",
	0x0001: "Nokia",
	0x0CC3: "HMD",
}

var modaliasRe = regexp.MustCompile(`^bluetooth:v([0-9A-Fa-f]{4})`)

// vendorFromModalias returns the company identifier of a BlueZ Modalias,
// only when its source is Bluetooth (usb: is another numbering).
func vendorFromModalias(modalias string) (uint16, bool) {
	m := modaliasRe.FindStringSubmatch(modalias)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseUint(m[1], 16, 16)
	if err != nil {
		return 0, false
	}
	return uint16(v), true
}

// brandOf is the brand of a company identifier, or "" if it does not tell.
func brandOf(vendor uint16) string { return compatBrands[vendor] }

// deviceType names the class of device of a phone (research R3).
func deviceType(class uint32) string {
	if class == 0 {
		return ""
	}
	if (class>>8)&0x1f == 0x02 {
		switch (class >> 2) & 0x3f {
		case 1:
			return "téléphone cellulaire"
		case 2:
			return "téléphone sans fil"
		case 3:
			return "smartphone"
		case 4:
			return "modem"
		}
		return "téléphone"
	}
	return fmt.Sprintf("0x%06x", class)
}

// compatProfiles names the profiles worth reporting, in display order.
var compatProfiles = []struct {
	uuids []uint16
	name  string
}{
	{[]uint16{0x1132}, "MAP"},
	{[]uint16{0x1133}, "MAP notifications"},
	{[]uint16{0x112F}, "PBAP"},
	{[]uint16{0x111F}, "HFP"},
	{[]uint16{0x1112}, "HSP"},
	{[]uint16{0x110A}, "A2DP"},
	{[]uint16{0x110C, 0x110E}, "AVRCP"},
	{[]uint16{0x1105}, "OPP"},
	{[]uint16{0x1116}, "PAN"},
	{[]uint16{0x1200}, "PnP/DID"},
}

const bluetoothBaseUUID = "-0000-1000-8000-00805f9b34fb"

// profileNames names the known profiles among uuids, then counts the others.
func profileNames(uuids []string) []string {
	short := map[uint16]bool{}
	others := 0
	for _, u := range uuids {
		u = strings.ToLower(u)
		if len(u) == 36 && strings.HasPrefix(u, "0000") && strings.HasSuffix(u, bluetoothBaseUUID) {
			if v, err := strconv.ParseUint(u[4:8], 16, 16); err == nil {
				short[uint16(v)] = true
				continue
			}
		}
		others++
	}
	names := []string{}
	for _, p := range compatProfiles {
		found := false
		for _, id := range p.uuids {
			if short[id] {
				found = true
				delete(short, id)
			}
		}
		if found {
			names = append(names, p.name)
		}
	}
	others += len(short)
	if others > 0 {
		names = append(names, fmt.Sprintf("+%d autres", others))
	}
	return names
}

var dbusMacRe = regexp.MustCompile(`(?i)dev_[0-9a-f]{2}(_[0-9a-f]{2}){5}`)

// scrubAddresses removes the Bluetooth addresses from a message, also in
// D-Bus object paths (research R4), and masks the phone numbers.
func scrubAddresses(msg string) string {
	msg = dbusMacRe.ReplaceAllString(msg, "dev_XX")
	msg = macRe.ReplaceAllString(msg, "XX:XX:XX:XX:XX:XX")
	return scrubNumbers(msg)
}
