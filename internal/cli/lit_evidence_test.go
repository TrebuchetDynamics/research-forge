package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/evidence"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
)

func TestLitEvidenceGroups(t *testing.T) {
	for _, tc := range []string{"primary", "boundary", "compatibility"} {
		t.Run(tc, func(t *testing.T) {
			root, project := t.TempDir(), t.TempDir()
			for _, d := range []string{"parsed", "data"} {
				if err := os.Mkdir(filepath.Join(project, d), 0755); err != nil {
					t.Fatal(err)
				}
			}
			claim := claims.Claim{SchemaVersion: "0", ID: "shade", Text: "Shade cools roofs."}
			var papers []library.PaperRecord
			var corpus []map[string]any
			var items []evidence.EvidenceItem
			for i, relation := range []claims.EvidenceRelation{"supports", "supports", "contradicts", "context", "supports"} {
				id := "10.1000/" + string(rune('a'+i))
				paper := library.PaperRecord{Title: "Roof " + id, Identifiers: library.Identifiers{DOI: id}}
				papers = append(papers, paper)
				if i < 4 {
					corpus = append(corpus, map[string]any{"title": paper.Title, "identifiers": paper.Identifiers})
				}
				doc := parsing.EnrichParsedDocumentModel(parsing.ParsedDocument{
					PaperID: id, Title: paper.Title, ParserName: "fixture", ParserVersion: "1",
					Sections: []parsing.Section{{Passages: []parsing.Passage{{ID: "site", Text: "Restricted observation"}}}},
				})
				writeJSONForCLITest(t, filepath.Join(project, "parsed", filepath.Base(id)+".json"), doc)
				claim.Evidence = append(claim.Evidence, claims.EvidenceReference{
					Identifier: claims.Identifier{Scheme: "doi", Value: id}, Relation: relation, PassageID: "site",
					ExactText: "Restricted observation", ContentHash: doc.Sections[0].Passages[0].ContentHash,
				})
				items = append(items, evidence.EvidenceItem{
					PaperID: id, Status: evidence.StatusAccepted, Support: evidence.Support{Kind: evidence.SupportPassage, Ref: "site"},
					Values: map[string]string{"method": []string{"sensor", "ambiguous-value", "survey", "draft-value", "outside-value"}[i]},
				})
			}
			items[0].Values["population"] = "city roofs"
			items[0].Values["outcome"] = "temperature"
			items[2].Values["population"] = "unknown"
			items[3].Status = evidence.StatusSuggested
			items = append(items, items[1])
			writeFixtureSearchDir(t, filepath.Join(root, "one"), "one", corpus)
			writeFixtureSearchDir(t, filepath.Join(root, "two"), "two", corpus[:1])
			args := []string{"lit", "--research-dir", root}
			read := func(name string) string {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(root, name))
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			run := func(want ...string) string {
				t.Helper()
				var out bytes.Buffer
				if code := Execute(args, &out, &out); code != 0 {
					t.Fatal(out.String())
				}
				md := read("LIT.md")
				for _, s := range want {
					if !strings.Contains(md, s) {
						t.Errorf("missing %q: %s", s, md)
					}
				}
				return md
			}
			if tc == "compatibility" {
				run("## Recurring Terms", "unassessed")
			}
			args = append(args, "--project", project)
			if tc == "compatibility" {
				run("## Coverage gaps", "unassessed")
				old, receipt := read("LIT.md"), read("LIT.provenance.json")
				screening := filepath.Join(root, "two", "screening.jsonl")
				for _, bad := range []struct{ path, data string }{
					{filepath.Join(project, claims.RelativePath), "{broken\n"},
					{screening, "{broken\n"},
					{screening, `{"doi":"10.1000/a","decision":"typo"}`},
					{filepath.Join(root, "two", "results-deduped.jsonl"), "{broken\n"},
				} {
					path := bad.path
					if err := os.WriteFile(path, []byte(bad.data), 0644); err != nil {
						t.Fatal(err)
					}
					var out bytes.Buffer
					if Execute(args, &out, &out) == 0 || out.Len() == 0 || read("LIT.md") != old || read("LIT.provenance.json") != receipt {
						t.Fatalf("unsafe failure %s: %s", path, &out)
					}
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				return
			}
			if tc == "boundary" {
				papers = append(papers, papers[0])
				// This arXiv alias points at two corpus DOIs, even though the library is unique.
				papers[3].Identifiers.ArXivID = "2401.12345"
				writeFixtureSearchDir(t, filepath.Join(root, "aliases"), "aliases", []map[string]any{
					{"title": "First", "identifiers": library.Identifiers{DOI: "10.1000/d", ArXivID: "2401.12345v1"}},
					{"title": "Second", "identifiers": library.Identifiers{DOI: "10.1000/f", ArXivID: "2401.12345v2"}},
				})
				claim.Evidence[1].ContentHash = "sha256:" + strings.Repeat("0", 64)
				claim.Evidence[2].PassageID = "absent"
			}
			writeJSONForCLITest(t, filepath.Join(project, "data/library.json"), papers)
			if err := claims.Append(project, claim); err != nil {
				t.Fatal(err)
			}
			if err := evidence.ExportJSON(evidenceItemsPath(project), items); err != nil {
				t.Fatal(err)
			}
			if tc == "boundary" {
				run("context: 0", "ambiguous_corpus", "supports: 0", "contradicts: 0", "hash_mismatch", "ambiguous_identifier", "missing_passage", "outside_corpus")
				return
			}
			questions := filepath.Join(project, "questions.json")
			writeJSONForCLITest(t, questions, []map[string]string{
				{"claim_id": "shade", "reviewer": "Ada", "question": "Which seasons?"},
				{"claim_id": "shade", "question": "anonymous?"},
				{"claim_id": "other", "reviewer": "Bo", "question": "unlinked?"},
			})
			args = append(args, "--questions", questions)
			md := run("shade", claim.Digest(), "supports: 2", "contradicts: 1", "context: 1", "10.1000/c", "site",
				"method: sensor", "method: survey", "method: unknown", "population: city roofs", "outcome: temperature",
				"#### Review notes", "Unresolved", "method differs", "Ada", "Which seasons?", "| roof | 4 | 4 |")
			for _, bad := range []string{"Restricted observation", "draft-value", "ambiguous-value", "outside-value", "anonymous?", "unlinked?", "population differs", "outcome differs"} {
				if strings.Contains(md, bad) {
					t.Errorf("leaked %s", bad)
				}
			}
			if receipt := read("LIT.provenance.json"); !strings.Contains(receipt, claim.Digest()) || strings.Contains(receipt, "Restricted observation") {
				t.Error("missing or unsafe claim provenance")
			}
			// Repeating the opposing paper without its DOI cannot erase its citation.
			papers[2].Identifiers.ArXivID = "2401.12345"
			writeJSONForCLITest(t, filepath.Join(project, "data/library.json"), papers)
			writeFixtureSearchDir(t, filepath.Join(root, "aliases"), "aliases", []map[string]any{
				{"title": papers[2].Title, "identifiers": library.Identifiers{ArXivID: "2401.12345v1"}},
				{"title": papers[2].Title, "identifiers": papers[2].Identifiers},
			})
			md = run("contradicts: 1", "method: survey")
			if err := os.WriteFile(questions, []byte("["), 0644); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if Execute(args, &out, &out) == 0 || !strings.Contains(out.String(), "questions.json") || read("LIT.md") != md {
				t.Fatalf("unsafe questions failure: %s", &out)
			}
		})
	}
}
