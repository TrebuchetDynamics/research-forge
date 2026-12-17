package claims

import (
	"fmt"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
)

func TestProjectCoverageCurrentLedger(t *testing.T) {
	project := t.TempDir()
	record := Claim{SchemaVersion: SchemaVersion, ID: "draft", Text: "A draft."}
	digest := func(count int) string {
		t.Helper()
		if err := Append(project, record); err != nil {
			t.Fatal(err)
		}
		rows, err := ProjectCoverage(project)
		if err != nil || len(rows) != count || rows[0].ClaimID != "draft" || rows[0].GapReason == "" || rows[0].ClaimDigest == "" {
			t.Fatalf("coverage: %+v %v", rows, err)
		}
		return rows[0].ClaimDigest
	}
	a := digest(1)
	record.Text = "Edited draft."
	b := digest(1)
	record.Evidence = []EvidenceReference{{Identifier: Identifier{Scheme: "local", Value: "absent"}, Relation: RelationContext}}
	c := digest(1)
	if a == b || b == c {
		t.Fatal("digest must bind text and evidence")
	}
	for i := range 25 {
		record.ID = string(rune('a' + i))
		if digest(i+2) != c {
			t.Fatal("unrelated snapshot changed draft digest")
		}
	}
}

func TestLocalHitsDiversityAndDocumentIntegrity(t *testing.T) {
	var docs []parsing.ParsedDocument
	for _, id := range []string{"long", "short", "stale"} {
		passages := []parsing.Passage{{ID: "p", Text: "Shade reduces evaporation."}}
		if id == "long" {
			for i := range 22 {
				passages = append(passages, parsing.Passage{ID: fmt.Sprint(i), Text: "Shade reduces evaporation."})
			}
		}
		doc := parsing.EnrichParsedDocumentModel(parsing.ParsedDocument{PaperID: id, ParserName: "fixture", ParserVersion: "1", Sections: []parsing.Section{{Passages: passages}}})
		if id == "stale" {
			doc.Title = "Edited after parsing"
		}
		docs = append(docs, doc)
	}
	gaps := locationGaps(docs)
	if gaps[&docs[2].Sections[0].Passages[0]] != "hash_mismatch" {
		t.Fatal("a changed document must be a gap even when its quote is intact")
	}
	hits, err := localHits(docs, []string{"shade"}, gaps, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := diverse(hits)
	if len(got) != 4 || got[0].PaperID != "long" || got[1].PaperID != "short" || got[2].PaperID != "long" {
		t.Fatalf("expected diverse valid excerpts: %+v", got)
	}
}
