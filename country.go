package main

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nyaruka/phonenumbers"
)

// mccCountries maps the mobile country codes (ITU E.212) to the ISO 3166
// country: bsms setup offers the country setting from the network of the
// phone. Codes shared by several territories keep the main one.
var mccCountries = map[string]string{
	"202": "GR", "204": "NL", "206": "BE", "208": "FR", "212": "MC", "213": "AD", "214": "ES",
	"216": "HU", "218": "BA", "219": "HR", "220": "RS", "221": "XK", "222": "IT", "225": "VA",
	"226": "RO", "228": "CH", "230": "CZ", "231": "SK", "232": "AT", "234": "GB", "235": "GB",
	"238": "DK", "240": "SE", "242": "NO", "244": "FI", "246": "LT", "247": "LV", "248": "EE",
	"250": "RU", "255": "UA", "257": "BY", "259": "MD", "260": "PL", "262": "DE", "266": "GI",
	"268": "PT", "270": "LU", "272": "IE", "274": "IS", "276": "AL", "278": "MT", "280": "CY",
	"282": "GE", "283": "AM", "284": "BG", "286": "TR", "288": "FO", "290": "GL", "292": "SM",
	"293": "SI", "294": "MK", "295": "LI", "297": "ME",
	"302": "CA", "308": "PM", "310": "US", "311": "US", "312": "US", "313": "US", "314": "US",
	"315": "US", "316": "US", "330": "PR", "332": "VI", "334": "MX", "338": "JM", "340": "GP",
	"342": "BB", "344": "AG", "346": "KY", "348": "VG", "350": "BM", "352": "GD", "354": "MS",
	"356": "KN", "358": "LC", "360": "VC", "362": "CW", "363": "AW", "364": "BS", "365": "AI",
	"366": "DM", "368": "CU", "370": "DO", "372": "HT", "374": "TT", "376": "TC",
	"400": "AZ", "401": "KZ", "402": "BT", "404": "IN", "405": "IN", "406": "IN", "410": "PK",
	"412": "AF", "413": "LK", "414": "MM", "415": "LB", "416": "JO", "417": "SY", "418": "IQ",
	"419": "KW", "420": "SA", "421": "YE", "422": "OM", "424": "AE", "425": "IL", "426": "BH",
	"427": "QA", "428": "MN", "429": "NP", "430": "AE", "431": "AE", "432": "IR", "434": "UZ",
	"436": "TJ", "437": "KG", "438": "TM", "440": "JP", "441": "JP", "450": "KR", "452": "VN",
	"454": "HK", "455": "MO", "456": "KH", "457": "LA", "460": "CN", "461": "CN", "466": "TW",
	"467": "KP", "470": "BD", "472": "MV",
	"502": "MY", "505": "AU", "510": "ID", "514": "TL", "515": "PH", "520": "TH", "525": "SG",
	"528": "BN", "530": "NZ", "536": "NR", "537": "PG", "539": "TO", "540": "SB", "541": "VU",
	"542": "FJ", "543": "WF", "544": "AS", "545": "KI", "546": "NC", "547": "PF", "548": "CK",
	"549": "WS", "550": "FM", "551": "MH", "552": "PW", "553": "TV", "554": "TK", "555": "NU",
	"602": "EG", "603": "DZ", "604": "MA", "605": "TN", "606": "LY", "607": "GM", "608": "SN",
	"609": "MR", "610": "ML", "611": "GN", "612": "CI", "613": "BF", "614": "NE", "615": "TG",
	"616": "BJ", "617": "MU", "618": "LR", "619": "SL", "620": "GH", "621": "NG", "622": "TD",
	"623": "CF", "624": "CM", "625": "CV", "626": "ST", "627": "GQ", "628": "GA", "629": "CG",
	"630": "CD", "631": "AO", "632": "GW", "633": "SC", "634": "SD", "635": "RW", "636": "ET",
	"637": "SO", "638": "DJ", "639": "KE", "640": "TZ", "641": "UG", "642": "BI", "643": "MZ",
	"645": "ZM", "646": "MG", "647": "RE", "648": "ZW", "649": "NA", "650": "MW", "651": "LS",
	"652": "BW", "653": "SZ", "654": "KM", "655": "ZA", "657": "ER", "659": "SS",
	"702": "BZ", "704": "GT", "706": "SV", "708": "HN", "710": "NI", "712": "CR", "714": "PA",
	"716": "PE", "722": "AR", "724": "BR", "730": "CL", "732": "CO", "734": "VE", "736": "BO",
	"738": "GY", "740": "EC", "742": "GF", "744": "PY", "746": "SR", "748": "UY", "750": "FK",
}

// dialCode gives the calling code of an ISO 3166-1 alpha-2 country, "" if
// unknown.
func dialCode(iso2 string) string {
	if iso2 == "" {
		return ""
	}
	if cc := phonenumbers.GetCountryCodeForRegion(iso2); cc != 0 {
		return "+" + strconv.Itoa(cc)
	}
	return ""
}

// countryOfMCC gives the calling code of a mobile country code, "" if unknown.
func countryOfMCC(mcc string) string { return dialCode(mccCountries[mcc]) }

// localZone gives the IANA name of the local time zone, "" if unknown: TZ,
// then /etc/localtime, then /etc/timezone.
func localZone() string {
	zone := strings.TrimPrefix(os.Getenv("TZ"), ":")
	if zone == "" {
		if target, err := os.Readlink("/etc/localtime"); err == nil {
			zone = target
		}
	}
	if zone == "" {
		if b, err := os.ReadFile("/etc/timezone"); err == nil {
			zone = strings.TrimSpace(string(b))
		}
	}
	if _, after, ok := strings.Cut(zone, "zoneinfo/"); ok {
		zone = after
	}
	return zone
}

// zoneCountry gives the ISO country of the local time zone, "" if unknown
// (UTC, no zone.tab).
func zoneCountry() string {
	zone := localZone()
	dir := cmpOr(os.Getenv("ZONEINFO"), "/usr/share/zoneinfo")
	f, err := os.Open(filepath.Join(dir, "zone.tab"))
	if err != nil {
		return ""
	}
	defer f.Close()
	return zoneTabCountry(bufio.NewScanner(f), zone)
}

// zoneTabCountry finds zone in zone.tab: country, coordinates, zone.
func zoneTabCountry(sc *bufio.Scanner, zone string) string {
	if zone == "" {
		return ""
	}
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) >= 3 && !strings.HasPrefix(f[0], "#") && f[2] == zone {
			return f[0]
		}
	}
	return ""
}

// iso3 maps the ISO 3166-1 alpha-2 countries to their alpha-3 code.
var iso3 = map[string]string{
	"AD": "AND", "AE": "ARE", "AF": "AFG", "AG": "ATG", "AI": "AIA", "AL": "ALB", "AM": "ARM", "AO": "AGO",
	"AR": "ARG", "AS": "ASM", "AT": "AUT", "AU": "AUS", "AW": "ABW", "AX": "ALA", "AZ": "AZE", "BA": "BIH",
	"BB": "BRB", "BD": "BGD", "BE": "BEL", "BF": "BFA", "BG": "BGR", "BH": "BHR", "BI": "BDI", "BJ": "BEN",
	"BL": "BLM", "BM": "BMU", "BN": "BRN", "BO": "BOL", "BQ": "BES", "BR": "BRA", "BS": "BHS", "BT": "BTN",
	"BW": "BWA", "BY": "BLR", "BZ": "BLZ", "CA": "CAN", "CC": "CCK", "CD": "COD", "CF": "CAF", "CG": "COG",
	"CH": "CHE", "CI": "CIV", "CK": "COK", "CL": "CHL", "CM": "CMR", "CN": "CHN", "CO": "COL", "CR": "CRI",
	"CU": "CUB", "CV": "CPV", "CW": "CUW", "CX": "CXR", "CY": "CYP", "CZ": "CZE", "DE": "DEU", "DJ": "DJI",
	"DK": "DNK", "DM": "DMA", "DO": "DOM", "DZ": "DZA", "EC": "ECU", "EE": "EST", "EG": "EGY", "EH": "ESH",
	"ER": "ERI", "ES": "ESP", "ET": "ETH", "FI": "FIN", "FJ": "FJI", "FK": "FLK", "FM": "FSM", "FO": "FRO",
	"FR": "FRA", "GA": "GAB", "GB": "GBR", "GD": "GRD", "GE": "GEO", "GF": "GUF", "GG": "GGY", "GH": "GHA",
	"GI": "GIB", "GL": "GRL", "GM": "GMB", "GN": "GIN", "GP": "GLP", "GQ": "GNQ", "GR": "GRC", "GT": "GTM",
	"GU": "GUM", "GW": "GNB", "GY": "GUY", "HK": "HKG", "HN": "HND", "HR": "HRV", "HT": "HTI", "HU": "HUN",
	"ID": "IDN", "IE": "IRL", "IL": "ISR", "IM": "IMN", "IN": "IND", "IO": "IOT", "IQ": "IRQ", "IR": "IRN",
	"IS": "ISL", "IT": "ITA", "JE": "JEY", "JM": "JAM", "JO": "JOR", "JP": "JPN", "KE": "KEN", "KG": "KGZ",
	"KH": "KHM", "KI": "KIR", "KM": "COM", "KN": "KNA", "KP": "PRK", "KR": "KOR", "KW": "KWT", "KY": "CYM",
	"KZ": "KAZ", "LA": "LAO", "LB": "LBN", "LC": "LCA", "LI": "LIE", "LK": "LKA", "LR": "LBR", "LS": "LSO",
	"LT": "LTU", "LU": "LUX", "LV": "LVA", "LY": "LBY", "MA": "MAR", "MC": "MCO", "MD": "MDA", "ME": "MNE",
	"MF": "MAF", "MG": "MDG", "MH": "MHL", "MK": "MKD", "ML": "MLI", "MM": "MMR", "MN": "MNG", "MO": "MAC",
	"MP": "MNP", "MQ": "MTQ", "MR": "MRT", "MS": "MSR", "MT": "MLT", "MU": "MUS", "MV": "MDV", "MW": "MWI",
	"MX": "MEX", "MY": "MYS", "MZ": "MOZ", "NA": "NAM", "NC": "NCL", "NE": "NER", "NF": "NFK", "NG": "NGA",
	"NI": "NIC", "NL": "NLD", "NO": "NOR", "NP": "NPL", "NR": "NRU", "NU": "NIU", "NZ": "NZL", "OM": "OMN",
	"PA": "PAN", "PE": "PER", "PF": "PYF", "PG": "PNG", "PH": "PHL", "PK": "PAK", "PL": "POL", "PM": "SPM",
	"PN": "PCN", "PR": "PRI", "PS": "PSE", "PT": "PRT", "PW": "PLW", "PY": "PRY", "QA": "QAT", "RE": "REU",
	"RO": "ROU", "RS": "SRB", "RU": "RUS", "RW": "RWA", "SA": "SAU", "SB": "SLB", "SC": "SYC", "SD": "SDN",
	"SE": "SWE", "SG": "SGP", "SH": "SHN", "SI": "SVN", "SJ": "SJM", "SK": "SVK", "SL": "SLE", "SM": "SMR",
	"SN": "SEN", "SO": "SOM", "SR": "SUR", "SS": "SSD", "ST": "STP", "SV": "SLV", "SX": "SXM", "SY": "SYR",
	"SZ": "SWZ", "TC": "TCA", "TD": "TCD", "TG": "TGO", "TH": "THA", "TJ": "TJK", "TK": "TKL", "TL": "TLS",
	"TM": "TKM", "TN": "TUN", "TO": "TON", "TR": "TUR", "TT": "TTO", "TV": "TUV", "TW": "TWN", "TZ": "TZA",
	"UA": "UKR", "UG": "UGA", "UM": "UMI", "US": "USA", "UY": "URY", "UZ": "UZB", "VA": "VAT", "VC": "VCT",
	"VE": "VEN", "VG": "VGB", "VI": "VIR", "VN": "VNM", "VU": "VUT", "WF": "WLF", "WS": "WSM", "YE": "YEM",
	"YT": "MYT", "ZA": "ZAF", "ZM": "ZMB", "ZW": "ZWE",
}

// numberCountry gives the ISO 3166-1 alpha-3 country of a calling code. A
// code shared by several countries (+1, +7, +44…) takes the country of the
// time zone (zone, alpha-2) when it shares it, else the main one.
func numberCountry(code, zone string) string {
	cc, err := strconv.Atoi(strings.TrimPrefix(code, "+"))
	if err != nil {
		return ""
	}
	if slices.Contains(phonenumbers.GetRegionCodesForCountryCode(cc), zone) {
		return iso3[zone]
	}
	return iso3[phonenumbers.GetRegionCodeForCountryCode(cc)]
}

// formatNumber shows an international number in the format of its country
// (ITU E.123, libphonenumber): "+687 84.12.34", "+33 6 12 34 56 78". It
// gives the calling code and the alpha-3 country too; ok is false when the
// number cannot be parsed.
func formatNumber(number string) (shown, code, country string, ok bool) {
	n, err := phonenumbers.Parse(number, "")
	if err != nil {
		return "", "", "", false
	}
	code = "+" + strconv.Itoa(int(n.GetCountryCode()))
	return phonenumbers.Format(n, phonenumbers.INTERNATIONAL), code, iso3[phonenumbers.GetRegionCodeForNumber(n)], true
}

// maskFormatted keeps the calling code and the first two digits after it of
// a formatted number, its separators too: "+687 84.••.••".
func maskFormatted(shown, code string) string {
	rest, ok := strings.CutPrefix(shown, code)
	if !ok {
		return ""
	}
	digits := 0
	for _, r := range rest {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if digits < 4 {
		return code + " " + maskDigits
	}
	var b strings.Builder
	b.WriteString(code)
	kept := 0
	for _, r := range rest {
		if r >= '0' && r <= '9' {
			if kept == 2 {
				r = '•'
			} else {
				kept++
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}
