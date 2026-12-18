package research_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/research"
)

// Catches unique rows counted as shared, shared-in-two mistaken for in-all,
// and duplicate/no-ID input records leaking into identifiable counts.
func TestCompareSharedCounts(t *testing.T) {
	const (
		shared = `{"title":"Snapshot paper","year":2024,"identifiers":{"DOI":"10.1/snapshot"}}
{"title":"PubMed","identifiers":{"PMID":"42"}}
{"title":"OpenAlex","identifiers":{"OpenAlexID":"W123"}}
{"title":"Semantic","identifiers":{"SemanticScholarID":"S123"}}`
		other = `{"title":"Same","identifiers":{"ADSBibcode":"42"}}
{"title":"Same","identifiers":{"CrossrefID":"lens:ABC"}}
{"title":"Same","identifiers":{"PMID":"42"}}
{"title":"Same","identifiers":{"OpenAlexID":"https://openalex.org/W42"}}`
		ab   = `{"title":"AB","identifiers":{"DOI":"10.1/ab"}}`
		abc  = `{"title":"ABC","identifiers":{"DOI":"10.1/abc"}}`
		a    = `{"title":"A-only","identifiers":{"ArXivID":"2301.00001"}}`
		b    = `{"title":"B-only","identifiers":{"DOI":"10.1/b"}}`
		noID = `{"title":"No identifier"}`
	)
	for _, tc := range []struct {
		name    string
		inputs  []string
		summary string
		papers  []research.ComparisonPaper
	}{
		{
			name: "scholarly IDs", inputs: []string{shared, shared},
			summary: `- **Total unique papers across all dirs:** 4
- **In all directories:** 4
- **Unique to one directory:** 0
- **A:** 4 papers (4 shared, 0 unique)
- **B:** 4 papers (4 shared, 0 unique)`,
			papers: []research.ComparisonPaper{
				{Title: "OpenAlex", ID: "openalex:W123", In: []string{"A", "B"}},
				{Title: "PubMed", ID: "pmid:42", In: []string{"A", "B"}},
				{Title: "Semantic", ID: "semantic_scholar:S123", In: []string{"A", "B"}},
				{Title: "Snapshot paper", ID: "10.1/snapshot", In: []string{"A", "B"}},
			},
		},
		{
			name: "typed ties and aliases", inputs: []string{
				other + `
{"title":"Same","identifiers":{"PMCID":"pmc123"}}
{"title":"Same","identifiers":{"DOI":"10.1234/work","ArXivID":"other"}}
{"title":"Same","identifiers":{"PMID":"42"}}
{"title":"Only A","identifiers":{"SemanticScholarID":"42"}}` + "\n" + noID,
				strings.Replace(other, "https://openalex.org/", "", 1) + `
{"title":"Same","identifiers":{"PMCID":"123","CrossrefID":"lens:other"}}
{"title":"Same","identifiers":{"DOI":" ","CrossrefID":"https://doi.org/10.1234/WORK","PMID":"other"}}` + "\n" + noID,
			},
			summary: `- **Total unique papers across all dirs:** 7
- **In all directories:** 6
- **Unique to one directory:** 1
- **A:** 9 papers (6 shared, 1 unique)
- **B:** 7 papers (6 shared, 0 unique)`,
			papers: []research.ComparisonPaper{
				{Title: "Same", ID: "ads_bibcode:42", In: []string{"A", "B"}},
				{Title: "Same", ID: "crossref:lens:ABC", In: []string{"A", "B"}},
				{Title: "Same", ID: "10.1234/work", In: []string{"A", "B"}},
				{Title: "Same", ID: "openalex:W42", In: []string{"A", "B"}},
				{Title: "Same", ID: "pmcid:PMC123", In: []string{"A", "B"}},
				{Title: "Same", ID: "pmid:42", In: []string{"A", "B"}},
				{Title: "Only A", ID: "semantic_scholar:42", In: []string{"A"}},
			},
		},
		{
			name: "disjoint", inputs: []string{a, b},
			summary: `- **Total unique papers across all dirs:** 2
- **In all directories:** 0
- **Unique to one directory:** 2
- **A:** 1 papers (0 shared, 1 unique)
- **B:** 1 papers (0 shared, 1 unique)`,
			papers: []research.ComparisonPaper{
				{Title: "A-only", ID: "2301.00001", In: []string{"A"}},
				{Title: "B-only", ID: "10.1/b", In: []string{"B"}},
			},
		},
		{
			name: "mixed two-way", inputs: []string{ab + "\n" + a, ab + "\n" + b},
			summary: `- **Total unique papers across all dirs:** 3
- **In all directories:** 1
- **Unique to one directory:** 2
- **A:** 2 papers (1 shared, 1 unique)
- **B:** 2 papers (1 shared, 1 unique)`,
			papers: []research.ComparisonPaper{
				{Title: "AB", ID: "10.1/ab", In: []string{"A", "B"}},
				{Title: "A-only", ID: "2301.00001", In: []string{"A"}},
				{Title: "B-only", ID: "10.1/b", In: []string{"B"}},
			},
		},
		{
			name: "partial three-way", inputs: []string{ab + "\n" + abc + "\n" + a, ab + "\n" + abc, abc},
			summary: `- **Total unique papers across all dirs:** 3
- **In all directories:** 1
- **Unique to one directory:** 1
- **A:** 3 papers (2 shared, 1 unique)
- **B:** 2 papers (2 shared, 0 unique)
- **C:** 1 papers (1 shared, 0 unique)`,
			papers: []research.ComparisonPaper{
				{Title: "ABC", ID: "10.1/abc", In: []string{"A", "B", "C"}},
				{Title: "AB", ID: "10.1/ab", In: []string{"A", "B"}},
				{Title: "A-only", ID: "2301.00001", In: []string{"A"}},
			},
		},
		{
			name: "all-way", inputs: []string{abc, abc, abc},
			summary: `- **Total unique papers across all dirs:** 1
- **In all directories:** 1
- **Unique to one directory:** 0
- **A:** 1 papers (1 shared, 0 unique)
- **B:** 1 papers (1 shared, 0 unique)
- **C:** 1 papers (1 shared, 0 unique)`,
			papers: []research.ComparisonPaper{
				{Title: "ABC", ID: "10.1/abc", In: []string{"A", "B", "C"}},
			},
		},
		{
			name: "empty", inputs: []string{"", ""},
			summary: `- **Total unique papers across all dirs:** 0
- **In all directories:** 0
- **Unique to one directory:** 0
- **A:** 0 papers (0 shared, 0 unique)
- **B:** 0 papers (0 shared, 0 unique)`,
			papers: []research.ComparisonPaper{},
		},
		{
			name: "one empty", inputs: []string{a, ""},
			summary: `- **Total unique papers across all dirs:** 1
- **In all directories:** 0
- **Unique to one directory:** 1
- **A:** 1 papers (0 shared, 1 unique)
- **B:** 0 papers (0 shared, 0 unique)`,
			papers: []research.ComparisonPaper{
				{Title: "A-only", ID: "2301.00001", In: []string{"A"}},
			},
		},
		{
			name: "duplicates and no-ID records",
			inputs: []string{
				strings.Join([]string{ab, ab, a, a, noID}, "\n"),
				strings.Join([]string{ab, noID}, "\n"),
			},
			summary: `- **Total unique papers across all dirs:** 2
- **In all directories:** 1
- **Unique to one directory:** 1
- **A:** 5 papers (1 shared, 1 unique)
- **B:** 2 papers (1 shared, 0 unique)`,
			papers: []research.ComparisonPaper{
				{Title: "AB", ID: "10.1/ab", In: []string{"A", "B"}},
				{Title: "A-only", ID: "2301.00001", In: []string{"A"}},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			labels := []string{"A", "B", "C"}[:len(tc.inputs)]
			var dirs []string
			for i, input := range tc.inputs {
				dirs = append(dirs, session(t, root, labels[i], input))
			}
			got, err := (research.Service{}).Compare(research.CompareOptions{Dirs: dirs, Labels: labels})
			if err != nil {
				t.Fatal(err)
			}
			for _, paper := range tc.papers {
				if len(paper.In) == 2 && len(labels) == 2 && !strings.Contains(got.Markdown, "| "+paper.Title+" | ✓ | ✓ | "+paper.ID+" |") {
					t.Errorf("missing overlap row for %s", paper.ID)
				}
			}
			if tc.name == "typed ties and aliases" && !strings.Contains(got.Markdown, "**Only A missing** from B:") {
				t.Error("missing gap for B")
			}
			_, summary, found := strings.Cut(got.Markdown, "## Summary\n\n")
			summary, _, _ = strings.Cut(summary, "\n\n## Gaps")
			if !found || summary != tc.summary {
				t.Errorf("summary =\n%s\nwant:\n%s", summary, tc.summary)
			}
			if got.Total != len(tc.papers) || !reflect.DeepEqual(got.Labels, labels) || !reflect.DeepEqual(got.Papers, tc.papers) {
				t.Errorf("comparison membership/order = %+v, want %+v", got, tc.papers)
			}
		})
	}
}
