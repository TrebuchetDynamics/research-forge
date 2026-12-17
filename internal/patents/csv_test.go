package patents

import (
	"strings"
	"testing"
)

const fixtureCSV = `search URL: https://patents.google.com/?q=battery

id,title,assignee,inventor/author,priority date,filing/creation date,publication date,grant date,result link,representative figure link
US-10886558-B2,"Battery, module",Example Company,"Doe, Jane; Smith, John",2018-01-19,2019-01-17,2021-01-05,2021-01-05,https://patents.google.com/patent/US10886558B2/en,https://example.org/figure.png
WO-2020123456-A1,"Battery, module",Example Company,Jane Doe,2018-01-19,2019-01-17,2020-06-18,,https://patents.google.com/patent/WO2020123456A1/en,
`

func TestParseGoogleCSV(t *testing.T) {
	records, searchURL, err := ParseGoogleCSV([]byte("\ufeff" + fixtureCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || searchURL != "https://patents.google.com/?q=battery" {
		t.Fatalf("records=%+v searchURL=%q", records, searchURL)
	}
	r := records[0]
	if r.PublicationNumber != "US10886558B2" || r.Title != "Battery, module" || r.Assignee != "Example Company" || r.Inventors != "Doe, Jane; Smith, John" || r.PriorityDate != "2018-01-19" || r.FilingDate != "2019-01-17" || r.PublicationDate != "2021-01-05" || r.GrantDate != "2021-01-05" || r.URL != "https://patents.google.com/patent/US10886558B2/en" {
		t.Fatalf("record=%+v", r)
	}
	if r.Fields["representative figure link"] != "https://example.org/figure.png" {
		t.Fatalf("extra fields lost: %+v", r.Fields)
	}
	if records[1].GrantDate != "" {
		t.Fatal("invented grant date")
	}
}

func TestParseGoogleCSVHeaderOnlyAndMinimal(t *testing.T) {
	for _, input := range []string{"id,title\n", " ID , Title \r\nUS-D123456-S1,Design\r\n", "id,title\nUS-RE12345-E1,Reissue\n"} {
		if _, _, err := ParseGoogleCSV([]byte(input)); err != nil {
			t.Fatalf("%q: %v", input, err)
		}
	}
}

func TestParseGoogleCSVRejectsInvalidInput(t *testing.T) {
	for name, input := range map[string]string{
		"invalid UTF-8": "id,title\nUS123A1,Bat\xffery\n",
		"empty":         "", "wrong header": "doi,title\n10.1/a,Paper\n", "duplicate header": "id,title,Title\nUS1A1,A,B\n",
		"missing id": "id,title\n,Title\n", "invalid id": "id,title\n../../outside,Title\n", "blank title": "id,title\nUS123A1, \n",
		"short row": "id,title,assignee\nUS123A1,Title\n", "broken quote": "id,title\nUS123A1,\"Title\n",
		"bad date": "id,title,publication date\nUS123A1,Title,2024-02-30\n", "unsafe link": "id,title,result link\nUS123A1,Title,javascript:alert(1)\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := ParseGoogleCSV([]byte(input)); err == nil {
				t.Fatal("accepted invalid CSV")
			}
		})
	}
}

func TestSearchURLEncodesQuery(t *testing.T) {
	u, err := SearchURL(`battery & (CPC=H01M) "solid state"`)
	if err != nil || !strings.HasPrefix(u, "https://patents.google.com/?q=") || strings.Contains(u, "&+") {
		t.Fatalf("url=%q error=%v", u, err)
	}
	if _, err := SearchURL(" \n "); err == nil {
		t.Fatal("accepted blank query")
	}
}
