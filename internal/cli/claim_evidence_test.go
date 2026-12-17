package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
)

func TestLocalEvidenceAnswer(t *testing.T) {
	type excerpt struct {
		PaperID, DocumentHash, PassageID, ExactText, Reason string
		Offsets                                             claims.TextOffsets
	}
	type answer struct {
		Supports, Contradicts, Context, PossibleConflicts []excerpt
		Coverage                                          []claims.CoverageRow
	}
	for _, tc := range []string{"primary", "boundary", "recovery"} {
		t.Run(tc, func(t *testing.T) {
			project := t.TempDir()
			for _, dir := range []string{"parsed", "data"} {
				if err := os.Mkdir(filepath.Join(project, dir), 0755); err != nil {
					t.Fatal(err)
				}
			}
			record := claims.Claim{SchemaVersion: "0", ID: "c1", Text: "Shade reduces evaporation."}
			var papers []library.PaperRecord
			docs := map[string]parsing.ParsedDocument{}
			for i, text := range []string{"Shade reduces evaporation.", "Shade does not reduce evaporation.", "Shade never reduces evaporation.", "Shade experiment setup."} {
				id := "10.1/" + string(rune('a'+i))
				papers = append(papers, library.PaperRecord{Title: id, Identifiers: library.Identifiers{DOI: id}})
				doc := parsing.EnrichParsedDocumentModel(parsing.ParsedDocument{PaperID: id, Title: id, ParserName: "fixture", ParserVersion: "1", Sections: []parsing.Section{{Passages: []parsing.Passage{{ID: "p", Text: "Δ: " + text}}}}})
				docs[id] = doc
				writeJSONForCLITest(t, filepath.Join(project, "parsed", filepath.Base(id)+".json"), doc)
				if i != 2 {
					record.Evidence = append(record.Evidence, claims.EvidenceReference{Identifier: claims.Identifier{Scheme: "doi", Value: id}, PassageID: "p", ContentHash: doc.Sections[0].Passages[0].ContentHash, ExactText: text, Relation: []claims.EvidenceRelation{"supports", "contradicts", "", "context"}[i]})
				}
			}
			if tc == "boundary" {
				papers = append(papers, papers[0], library.PaperRecord{Title: "missing", Identifiers: library.Identifiers{DOI: "10.1/missing"}})
				// A unique ledger ID cannot disambiguate a shared parsed DOI.
				papers[0].RecordID = "local-a"
				alias := record.Evidence[0]
				alias.Identifier = claims.Identifier{Scheme: "local", Value: "local-a"}
				record.Evidence = append(record.Evidence, alias)
				record.Evidence[1].ContentHash = "sha256:" + strings.Repeat("0", 64)
				record.Evidence[2].ExactText = "Invented quote"
				for _, id := range []string{"10.1/missing", "10.1/b"} {
					record.Evidence = append(record.Evidence, claims.EvidenceReference{Identifier: claims.Identifier{Scheme: "doi", Value: id}, PassageID: "absent", Relation: "supports"})
				}
			}
			writeJSONForCLITest(t, filepath.Join(project, "data/library.json"), papers)
			if err := claims.Append(project, record); err != nil {
				t.Fatal(err)
			}
			snapshot := func() string {
				var buf bytes.Buffer
				for _, dir := range []string{"parsed", "data"} {
					files, err := os.ReadDir(filepath.Join(project, dir))
					if err != nil {
						t.Fatal(err)
					}
					for _, f := range files {
						b, err := os.ReadFile(filepath.Join(project, dir, f.Name()))
						if err != nil {
							t.Fatal(err)
						}
						buf.WriteString(f.Name())
						buf.Write(b)
					}
				}
				return buf.String()
			}
			run := func() (answer, string) {
				t.Helper()
				var out, stderr bytes.Buffer
				args := []string{"--json", "--project", project, "claim", "evidence", "--question", "Does shade reduce evaporation?"}
				if tc != "primary" {
					args = append(args, "--id", "c1")
				}
				if code := Execute(args, &out, &stderr); code != 0 {
					t.Fatalf("code=%d %s %s", code, &out, &stderr)
				}
				var result struct{ Data answer }
				if err := json.Unmarshal(out.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				return result.Data, out.String()
			}
			before := snapshot()
			a, raw := run()
			switch tc {
			case "primary":
				if len(a.Coverage) != 3 {
					t.Fatal(raw)
				}
				for _, row := range a.Coverage {
					if !row.ExactMatch || row.SourceIdentity != claims.StatePassed || row.ContentIntegrity != claims.StatePassed || row.PassageMatch.State != claims.StatePassed || row.SemanticSupport != "" || row.HumanApproval != "" {
						t.Fatalf("facets: %+v", row)
					}
				}
				for id, group := range map[string][]excerpt{"10.1/a": a.Supports, "10.1/b": a.Contradicts, "10.1/c": a.PossibleConflicts, "10.1/d": a.Context} {
					if len(group) != 1 {
						t.Fatalf("%s: %s", id, raw)
					}
					e := group[0]
					d := docs[id]
					stream := d.Title + "\n\n\n" + d.Sections[0].Passages[0].Text
					if e.PaperID != id || e.PassageID != "p" || e.DocumentHash != d.ContentHash || e.ExactText == "" || stream[e.Offsets.Start:e.Offsets.End] != e.ExactText {
						t.Fatalf("bad attribution: %+v", e)
					}
				}
				if a.PossibleConflicts[0].Reason == "" || a.Supports[0].ExactText != "Shade reduces evaporation." {
					t.Fatal(raw)
				}
			case "boundary":
				if len(a.Supports)+len(a.Contradicts)+len(a.Context) != 0 || len(a.Coverage) != 6 {
					t.Fatal(raw)
				}
				for i, want := range []string{"ambiguous_identifier", "hash_mismatch", "quote_not_found", "ambiguous_identifier", "missing_document", "missing_passage"} {
					if a.Coverage[i].GapReason != want {
						t.Fatal(raw)
					}
				}
				if row := a.Coverage[5]; row.PaperID != "10.1/b" || row.DocumentHash != docs["10.1/b"].ContentHash {
					t.Fatalf("missing passage lost document attribution: %+v", row)
				}
			case "recovery":
				_, again := run()
				rows, err := claims.ProjectCoverage(project)
				if err != nil || !reflect.DeepEqual(rows, a.Coverage) {
					t.Fatalf("coverage: %+v %v", rows, err)
				}
				if raw != again || len(a.Coverage) != 3 || a.Coverage[0].ClaimDigest == "" || before != snapshot() {
					t.Fatalf("unstable answer or changed project: %s / %s", raw, again)
				}
			}
		})
	}
}
