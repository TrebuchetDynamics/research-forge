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

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/jobs"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
)

func TestWatchClaimImpact(t *testing.T) {
	for _, name := range []string{"primary", "boundary", "recovery"} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			var body atomic.Value
			body.Store(`{"message":{"items":[{"DOI":"10.8877/drift","title":["Drift"]}]}}`)
			var checks atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/works":
					fmt.Fprint(w, body.Load())
				case "/works/10.8877/drift":
					checks.Add(1)
					fmt.Fprint(w, `{"message":{"DOI":"10.8877/drift"}}`)
				default:
					t.Errorf("unexpected %s", r.URL)
				}
			}))
			defer server.Close()
			t.Setenv("RFORGE_CROSSREF_URL", server.URL)
			cmd := func(want int, args ...string) string {
				t.Helper()
				var b bytes.Buffer
				code := Execute(append([]string{"--json", "--project", project}, args...), &b, &b)
				if code != want || !json.Valid(b.Bytes()) {
					t.Fatalf("%v exit=%d %s", args, code, &b)
				}
				return b.String()
			}
			require := func(out string, values ...string) {
				t.Helper()
				for _, s := range values {
					if !strings.Contains(out, s) {
						t.Fatalf("missing %s in %s", s, out)
					}
				}
			}
			cmd(0, "watch", "add", "dust", "--source", "crossref", "--query", "drift")
			writeJSONForCLITest(t, filepath.Join(project, "data/library.json"), []library.PaperRecord{{Title: "Drift", Identifiers: library.Identifiers{DOI: "10.8877/drift"}}})
			if err := os.Mkdir(filepath.Join(project, "parsed"), 0700); err != nil {
				t.Fatal(err)
			}
			passage := func(text string) string {
				d := parsing.EnrichParsedDocumentModel(parsing.ParsedDocument{PaperID: "10.8877/drift", Title: "Drift", ParserName: "fixture", ParserVersion: "1", Sections: []parsing.Section{{Passages: []parsing.Passage{{ID: "p", Text: text}}}}})
				writeJSONForCLITest(t, filepath.Join(project, "parsed/d.json"), d)
				return d.Sections[0].Passages[0].ContentHash
			}
			old := passage("Dust moves.")
			for i := 0; i < 30; i++ {
				id, doi := fmt.Sprintf("other%d", i), "10.8877/other"
				if i == 29 {
					id, doi = "linked", "https://doi.org/10.8877/DRIFT"
				}
				if err := claims.Append(project, claims.Claim{SchemaVersion: "0", ID: id, Text: "Dust moves.", Evidence: []claims.EvidenceReference{{Identifier: claims.Identifier{Scheme: "doi", Value: doi}, PassageID: "p", ContentHash: old, ExactText: "Dust moves.", Relation: "supports"}}}); err != nil {
					t.Fatal(err)
				}
			}
			csv := filepath.Join(project, "events.csv")
			if err := os.WriteFile(csv, []byte("Record ID,OriginalPaperDOI,RetractionDOI,RetractionNature,RetractionDate\n8,10.8877/drift,10.8877/r,Retraction,2025-03-04\n"), 0600); err != nil {
				t.Fatal(err)
			}
			require(cmd(0, "watch", "run", "dust"), `"NoticeCoverage":"unknown"`, `"impacts":[]`)
			switch name {
			case "primary":
				current := passage("Dust stays.")
				body.Store(`{"message":{"items":[{"DOI":"10.8877/drift","title":["Revised"]},{"DOI":"10.8877/new","title":["Version two"],"relation":{"is-new-version-of":[{"id":"10.8877/drift"}]}}]}}`)
				for _, out := range []string{cmd(0, "watch", "run", "dust", "--notice-csv", csv), cmd(0, "inbox")} {
					require(out, `"claimId":"linked"`, `"claimDigest":"sha256:`, `"eventId":`, "retraction", "content_changed", "metadata_changed", "version_candidate", old, current)
					if strings.Contains(out, `"claimId":"other`) {
						t.Fatal(out)
					}
				}
			case "boundary":
				paperEndpoint(t, false)
				cmd(0, "watch", "add", "web", "--source", "wigolo", "--query", "dust")
				require(cmd(0, "watch", "run", "web"), "some_engines_failed", `"Discarded":2`)
				body.Store(`{`)
				cmd(1, "watch", "run", "dust")
				out := cmd(0, "inbox")
				require(out, "crossref", "wigolo", "some_engines_failed", "Dust")
				var inbox struct {
					Data struct {
						Items []struct{ SourceRefs []library.SourceRef }
					}
				}
				if err := json.Unmarshal([]byte(out), &inbox); err != nil || len(inbox.Data.Items) != 2 || len(inbox.Data.Items[0].SourceRefs) != 2 {
					t.Fatalf("grouped origins: %s, %v", out, err)
				}
				if strings.Count(out, `"ID":"doi:10.8877/drift"`) != 1 || strings.Contains(out, "withdrawn") {
					t.Fatal(out)
				}
			case "recovery":
				inbox, err := readInbox(project)
				if err != nil {
					t.Fatal(err)
				}
				if err := inbox.ApprovePDF("doi:10.8877/drift"); err != nil {
					t.Fatal(err)
				}
				writeJSONForCLITest(t, filepath.Join(project, "data/inbox.json"), inbox.List())
				body.Store(`{"message":{"items":[{"DOI":"10.8877/extra","title":["Unrelated"]}]}}`)
				args := []string{"watch", "run", "dust", "--notice-csv", csv}
				lease, err := jobs.NewStore(project).Acquire()
				if err != nil {
					t.Fatal(err)
				}
				require(cmd(1, args...), "watch_busy")
				lease.Close()
				cmd(0, args...)
				cmd(0, args...)
				out := cmd(0, "inbox")
				require(out, `"PDFApproved":true`, "Unrelated", `"Topics":["dust"]`, "retraction")
				if strings.Count(out, `"claimId":`) != 1 {
					t.Fatal(out)
				}
				over := []string{"watch", "run", "dust"}
				for i := 0; i < 11; i++ {
					over = append(over, "--notice-doi", "10.8877/drift")
				}
				require(cmd(2, over...), "max 10")
				require(cmd(1, "watch", "run", "dust", "--notice-csv", csv+".missing"), "coverage incomplete")
				require(cmd(0, "watch", "run", "dust", "--notice-doi", "10.8877/drift", "--notice-doi", "doi:10.8877/DRIFT"), "incomplete", "retraction")
				if checks.Load() != 1 {
					t.Fatal(checks.Load())
				}
			}
		})
	}
}

func TestWatchQuoteWithoutPassageHash(t *testing.T) {
	project := t.TempDir()
	for _, dir := range []string{"parsed", "data"} {
		if err := os.Mkdir(filepath.Join(project, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	const doi = "10.8877/drift"
	writeJSONForCLITest(t, filepath.Join(project, "data/library.json"), []library.PaperRecord{{Title: "Drift", Identifiers: library.Identifiers{DOI: doi}}})
	if err := claims.Append(project, claims.Claim{SchemaVersion: "0", ID: "quote", Text: "Dust moves.", Evidence: []claims.EvidenceReference{{Identifier: claims.Identifier{Scheme: "doi", Value: doi}, PassageID: "p", ExactText: "Dust moves.", Relation: "supports"}}}); err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"Dust moves. More text.", "Dust stays."} {
		d := parsing.EnrichParsedDocumentModel(parsing.ParsedDocument{PaperID: doi, Title: "Drift", ParserName: "fixture", ParserVersion: "1", Sections: []parsing.Section{{Passages: []parsing.Passage{{ID: "p", Text: text}}}}})
		writeJSONForCLITest(t, filepath.Join(project, "parsed/d.json"), d)
		report, err := watchReport(project, nil)
		if err != nil || len(report.Impacts) != i || i == 1 && (report.Impacts[0].Prior == "" || report.Impacts[0].Current != d.Sections[0].Passages[0].ContentHash) {
			t.Fatalf("%+v %v", report, err)
		}
	}
}
