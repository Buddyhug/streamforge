package api

import (
	"regexp"
	"testing"
)

func TestRegionalIncludeRegexMatching(t *testing.T) {
	tristate, ok := regionByID["tristate"]
	if !ok {
		t.Fatal("missing tristate region")
	}
	reTri := regexp.MustCompile(tristate.IncludeRegex)

	shouldMatch := []string{
		"NY | New York | ABC 7 WABC",
		"NY |  New York | PBS WLIW",
		"NJ | New Jersey | PBS WNJT",
		"CT | Hartford–New Haven | CBS 3 WFSB",
		"NY | Secaucus, NJ | MY 9 WWOR",
		"USA: SPECTRUM NEWS - (NEW YORK) ROCHESTER",
	}
	for _, s := range shouldMatch {
		if !reTri.MatchString(s) {
			t.Errorf("expected Tri-State regex to match %q", s)
		}
	}

	shouldNotMatch := []string{
		"GA | Albany | ABC 10 WALB",
		"CA | Los Angeles | NBC 4 KNBC",
		"FL | Miami | CBS 4 WFOR",
		"TX | Austin | FOX 7 KTBC",
	}
	for _, s := range shouldNotMatch {
		if reTri.MatchString(s) {
			t.Errorf("expected Tri-State regex NOT to match %q", s)
		}
	}

	// Single state check: Florida
	fl, ok := regionByID["state_fl"]
	if !ok {
		t.Fatal("missing state_fl")
	}
	reFL := regexp.MustCompile(fl.IncludeRegex)
	if !reFL.MatchString("FL | Miami | CBS 4 WFOR") || !reFL.MatchString("AL | Mobile-Pensacola, FL | FOX 10 WALA") {
		t.Errorf("expected Florida regex to match FL stations")
	}
	if reFL.MatchString("NY | New York | ABC 7 WABC") {
		t.Errorf("expected Florida regex NOT to match NY station")
	}
}
