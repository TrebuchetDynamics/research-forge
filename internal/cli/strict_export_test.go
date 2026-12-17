package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/analysis"
	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/evidence"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
	"github.com/TrebuchetDynamics/research-forge/internal/report"
)

func TestStrictEvidenceExport(t *testing.T) {
	for _, name := range []string{"primary", "boundary", "recovery"} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "review")
			if Execute([]string{"project", "create", p, "--title", "Glacier"}, ioDiscard{}, ioDiscard{}) != 0 {
				t.Fatal("create")
			}
			path := func(s string) string { return filepath.Join(p, s) }
			put := func(file, text string) {
				t.Helper()
				if err := os.WriteFile(path(file), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := func(want int, args ...string) string {
				t.Helper()
				var b bytes.Buffer
				code := Execute(append([]string{"--project", p, "--json"}, args...), &b, &b)
				if code != want {
					t.Fatalf("%v: exit %d %s", args, code, &b)
				}
				return b.String()
			}
			const doi = "10.8877/ice"
			const md = "# Ice\nIce melts.\nWater flows.\n"
			put("in.md", md)
			put("out.md", "old")
			put("spans", `[{"claimId":"ice","start":6,"end":16},{"claimId":"water","start":17,"end":29}]`)
			writeJSONForCLITest(t, path("data/library.json"), []library.PaperRecord{{Title: "Ice", Identifiers: library.Identifiers{DOI: doi}}})
			if err := os.MkdirAll(path("parsed"), 0700); err != nil {
				t.Fatal(err)
			}
			passage := func(text string) string {
				doc := parsing.EnrichParsedDocumentModel(parsing.ParsedDocument{PaperID: doi, Title: "Ice", ParserName: "local", ParserVersion: "1", Sections: []parsing.Section{{Passages: []parsing.Passage{{ID: "p", Text: text}}}}})
				writeJSONForCLITest(t, path("parsed/ice.json"), doc)
				return doc.Sections[0].Passages[0].ContentHash
			}
			const quote = "The ice melted and water flowed."
			hash := passage(quote)
			// Unrelated drafts must neither cap coverage nor join the report denominator.
			for i := range 30 {
				if err := claims.Append(p, claims.Claim{SchemaVersion: "0", ID: fmt.Sprintf("draft%d", i), Text: "Draft."}); err != nil {
					t.Fatal(err)
				}
			}
			queue := evidence.CitationLockedSuggestionQueue{SchemaVersion: "1", PaperID: doi}
			for _, id := range []string{"ice", "water"} {
				text := map[string]string{"ice": "Ice melts.", "water": "Water flows."}[id]
				record := claims.Claim{SchemaVersion: "0", ID: id, Text: text, Evidence: []claims.EvidenceReference{{Identifier: claims.Identifier{Scheme: "doi", Value: doi}, Relation: "supports", PassageID: "p", ExactText: quote, ContentHash: hash}}}
				if err := claims.Append(p, record); err != nil {
					t.Fatal(err)
				}
				queue.Suggestions = append(queue.Suggestions, evidence.CitationLockedSuggestion{ID: id, PaperID: doi, SuggestedText: text, Status: evidence.StatusAccepted, CitationLocks: []evidence.CitationLockedSupport{{Ref: "p", ExactText: quote}}})
			}
			writeJSONForCLITest(t, path("queue"), queue)
			writeJSONForCLITest(t, path("run"), analysis.AnalysisRun{InputRows: []analysis.InputRow{{PaperID: doi}}})
			writeJSONForCLITest(t, path("data/evidence.items.json"), []evidence.EvidenceItem{{PaperID: doi, Status: evidence.StatusAccepted, Support: evidence.Support{Kind: evidence.SupportPassage, Ref: "p"}}})
			cmd(0, "report", "trace", "--claims", path("queue"), "--analysis", path("run"), "--out", path("trace"))
			cmd(0, "report", "claim-panel", "--trace", path("trace"), "--out", path("panel"))
			cmd(0, "report", "claim-manifest", "--in", path("in.md"), "--spans", path("spans"), "--out", path("manifest"))
			approve := func(id string) { cmd(0, "claim", "approve", "--id", id, "--reviewer", "Lee") }
			export := func(want int, reason string) {
				t.Helper()
				out := cmd(want, "report", "final-export", "--strict", "--manifest", path("manifest"), "--in", path("in.md"), "--panel", path("panel"), "--out", path("out.md"))
				data, err := os.ReadFile(path("out.md"))
				expected := "old"
				if want == 0 {
					expected = md
				}
				if err != nil || string(data) != expected || !strings.Contains(out, reason) {
					t.Fatalf("want %s, got %s, file %q %v", reason, out, data, err)
				}
			}
			approve("ice")
			export(1, "water: review")
			approve("water")
			switch name {
			case "primary":
				export(0, "2/2")
			case "boundary":
				put("in.md", md+" ")
				export(1, "digest")
				put("in.md", md)
				var panel report.ClaimTraceabilityPanel
				if err := readJSONFile(path("panel"), &panel); err != nil {
					t.Fatal(err)
				}
				put("data/evidence.items.json", "[]")
				export(1, "ice: stale accepted evidence")
				writeJSONForCLITest(t, path("data/evidence.items.json"), panel.Rows[0].Trace.AcceptedEvidence)
				original := panel.Rows[0].Trace.Passages[0]
				panel.Rows[0].Trace.Passages[0].ParserVersion = "stale"
				writeJSONForCLITest(t, path("panel"), panel)
				export(1, "ice: stale")
				panel.Rows[0].Trace.Passages[0] = original
				partial := panel
				partial.Rows = panel.Rows[:1]
				writeJSONForCLITest(t, path("panel"), partial)
				export(1, "water: missing")
				writeJSONForCLITest(t, path("panel"), panel)
				passage("Ice stays frozen.")
				approve("ice")
				export(1, "ice: hash_mismatch")
				passage(quote)
				approve("ice")
				put("data/library.json", "[]")
				export(1, "ice: missing_identifier")
				put("manifest", `{"claims":[]}`)
				export(1, "empty")
			case "recovery":
				put("events.csv", "Record ID,OriginalPaperDOI,RetractionDOI,RetractionNature,RetractionDate\n2,10.8877/ice,10.8877/c,Correction,2025-03-04\n")
				cmd(0, "library", "notices", "--csv", path("events.csv"))
				export(1, "0/2")
				approve("ice")
				export(1, "1/2")
				approve("water")
				export(0, "2/2")
				put("out.md", "old")
				r, err := claims.Show(p, "ice")
				if err != nil {
					t.Fatal(err)
				}
				r.Evidence[0].Relation = "contradicts"
				if err := claims.Append(p, r); err != nil {
					t.Fatal(err)
				}
				export(1, "ice: review")
				approve("ice")
				export(1, "ice: incompatible")
			}
		})
	}
}
