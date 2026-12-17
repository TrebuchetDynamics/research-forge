package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPublicationNotices(t *testing.T) {
	const header = "Record ID,OriginalPaperDOI,RetractionDOI,RetractionNature,RetractionDate\n"
	const first = "7,https://doi.org/10.5555/A,10.5555/N,Retraction,2/3/2024 12:00:00 AM\n"
	for _, name := range []string{"primary", "boundary", "recovery"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "data"), 0755); err != nil {
				t.Fatal(err)
			}
			write := func(path, body string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			read := func(path string) string {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			papers := filepath.Join(dir, "data/library.json")
			write(papers, `[{"Identifiers":{"DOI":"doi:10.5555/a"}},{"Identifiers":{"DOI":"10.5555/b"}},{"Identifiers":{"DOI":"10.5555/B"}}]`)
			original := read(papers)
			csv := filepath.Join(dir, "watch.csv")
			log := filepath.Join(dir, "data/publication-notices.jsonl")
			prov := filepath.Join(dir, "provenance/events.jsonl")
			write(csv, header+first)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch r.URL.RequestURI() {
				case "/works/10.5555/a":
					fmt.Fprint(w, `{"message":{"DOI":"10.5555/A","updated-by":[{"DOI":"10.5555/n","type":"retraction","source":"publisher","updated":{"date-parts":[[2024,2,3]]}}]}}`)
				case "/works/10.5555/n":
					fmt.Fprint(w, `{"message":{"DOI":"10.5555/n","update-to":[{"DOI":"10.5555/a","type":"retraction","source":"retraction-watch"}]}}`)
				case "/works/10.5555/redirect":
					http.Redirect(w, r, "/works/10.5555/a", http.StatusFound)
				case "/works/10.5555/empty":
					fmt.Fprint(w, `{"message":{"DOI":"10.5555/empty"}}`)
				default:
					w.WriteHeader(503)
				}
			}))
			defer server.Close()
			t.Setenv("RFORGE_CROSSREF_URL", server.URL)
			run := func(want int, args ...string) string {
				t.Helper()
				var out bytes.Buffer
				code := Execute(append([]string{"--json", "--project", dir, "library", "notices"}, args...), &out, &out)
				if code != want || !json.Valid(out.Bytes()) {
					t.Fatalf("%v exit=%d: %s", args, code, out.String())
				}
				return out.String()
			}
			require := func(s string, parts ...string) {
				t.Helper()
				for _, p := range parts {
					if !strings.Contains(s, p) {
						t.Fatalf("missing %q in %s", p, s)
					}
				}
			}
			require(run(0, "--csv", csv), `"coverage":"matched"`)
			before := read(log)
			require(before, `"originalDOI":"10.5555/a"`, `"noticeId":"10.5555/n"`, `"type":"retraction"`, `"date":"2024-02-03"`, `"source":"retraction-watch"`, `"evidenceDigest":"sha256:`)
			switch name {
			case "primary":
				for _, doi := range []string{"10.5555/A", "10.5555/n"} {
					var result struct {
						Data struct {
							Evidence []struct{ EventID, OriginalDOI, NoticeID, Date, Source, EvidenceDigest string }
						}
					}
					if err := json.Unmarshal([]byte(run(0, "--doi", doi)), &result); err != nil {
						t.Fatal(err)
					}
					if len(result.Data.Evidence) != 1 {
						t.Fatal(result)
					}
					e := result.Data.Evidence[0]
					if e.OriginalDOI != "10.5555/a" || e.NoticeID != "10.5555/n" || e.EventID == "" || !strings.Contains(before, e.EventID) || strings.Contains(before, e.EvidenceDigest) || (doi == "10.5555/A" && e.Date != "2024-02-03") {
						t.Fatal(e)
					}
				}
				if calls.Load() != 2 || read(log) != before || strings.Count(before, "\n") != 1 {
					t.Fatal("expected one notice and two explicit calls")
				}
				require(read(prov), "crossref:publisher", "crossref:retraction-watch", "eventId", "evidenceDigest")
			case "boundary":
				write(csv, "\ufeff\"Record ID\",OriginalPaperDOI,RetractionDOI,RetractionNature,RetractionDate\n1,10.5555/other,,Retraction,2025-01-01\n")
				require(run(0, "--csv", csv), `"result":"no_match"`, "unknown")
				write(csv, header+`8,10.5555/a,Unavailable,Reinstatement,2025-01-01
9,10.5555/a,10.5555/c,Correction,2023-01-01
10,10.5555/a,,Expression of concern,2022-01-01
11,10.5555/a,,Oddity,2020-01-01
,10.5555/a,,,2021-01-01
12,10.5555/b,,Correction,2020-01-01
13,,10.5555/d,Correction,2020-01-01
`)
				require(run(0, "--csv", csv), "review", "oddity", "missing", "ambiguous", "retraction-watch:8")
				var report struct {
					Data struct{ Notices []struct{ Type string } }
				}
				if err := json.Unmarshal([]byte(run(0)), &report); err != nil {
					t.Fatal(err)
				}
				if fmt.Sprint(report.Data.Notices) != "[{concern} {correction} {retraction} {reinstatement}]" || !strings.HasPrefix(read(log), before) {
					t.Fatal(report)
				}
				for _, bad := range []string{
					"https://evil.test/10.5555/a", "https://doi.org/http://doi.org/10.5555/a", "https://doi.org/doi:10.5555/a",
					"https://doi.org/ 10.5555/a", "10.5555/../b", "10.5555/%2f", "10.5555/a?x", "10.5555/a#b", "10.5555//b", "10.5555/",
				} {
					run(2, "--doi", bad)
				}
				if calls.Load() != 0 {
					t.Fatal("unexpected egress")
				}
			case "recovery":
				run(0, "--csv", csv)
				write(csv, header+"8,10.5555/a,,Correction,2020-01-01\nbad\n")
				for _, s := range []string{run(1, "--csv", csv), run(1, "--doi", "10.5555/down"), run(1, "--doi", "10.5555/redirect"), run(0, "--doi", "10.5555/empty")} {
					require(s, "incomplete", "unknown", "retraction")
				}
				if calls.Load() != 3 || read(log) != before {
					t.Fatal("lost or duplicated alerts")
				}
				if err := os.Remove(prov); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(prov, 0700); err != nil {
					t.Fatal(err)
				}
				write(csv, header+"8,10.5555/a,,Correction,2020-01-01\n")
				run(1, "--csv", csv)
				if read(log) != before {
					t.Fatal("failed provenance did not roll back")
				}
			}
			if read(papers) != original {
				t.Fatal("library changed")
			}
		})
	}
}
