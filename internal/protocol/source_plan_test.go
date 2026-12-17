package protocol

import (
	"strings"
	"testing"
)

func TestCompileSourcePlanIncludesMetaAnalysisSpineSources(t *testing.T) {
	plan, err := CompileQuestion(QuestionInput{Framework: "pico", Question: "Do catalysts improve hydrogen evolution?", Population: "hydrogen evolution", Intervention: "catalysts", Outcome: "efficiency"})
	if err != nil {
		t.Fatalf("CompileQuestion: %v", err)
	}
	sourcePlan := CompileSourcePlan(plan)
	wantSources := []string{"openalex", "semantic-scholar", "crossref", "arxiv", "pubmed", "europepmc", "nasa-ads", "doaj", "core", "unpaywall", "zotero", "jabref", "local"}
	if len(sourcePlan.Sources) != len(wantSources) {
		t.Fatalf("source count = %d, want %d: %#v", len(sourcePlan.Sources), len(wantSources), sourcePlan.Sources)
	}
	for _, source := range wantSources {
		entry, ok := sourcePlan.BySource(source)
		if !ok {
			t.Fatalf("missing source %q in %#v", source, sourcePlan.Sources)
		}
		if entry.ReviewerApprovalRequired != true {
			t.Fatalf("%s should require approval: %#v", source, entry)
		}
		if entry.PrivacyWarning == "" {
			t.Fatalf("%s missing privacy warning: %#v", source, entry)
		}
	}
	if got := sourcePlan.MustSource("nasa-ads").AuthRequirement; got == "" {
		t.Fatalf("nasa-ads auth requirement missing")
	}
	if got := sourcePlan.MustSource("zotero").SourceKind; got != "reference-manager" {
		t.Fatalf("zotero source kind = %q", got)
	}
	if sourcePlan.MustSource("local").DryRunEstimate == "" {
		t.Fatalf("local import dry-run estimate missing")
	}
}

func TestCompileSourcePlanRejectsEmptyPlan(t *testing.T) {
	if _, err := CompileSourcePlanFromQuestion(QuestionInput{}); err == nil {
		t.Fatalf("expected missing question error")
	}
}

func TestDiscoveryVariantsTruncate(t *testing.T) {
	concepts := []SearchConcept{}
	for _, id := range []string{"a", "b", "c", "d"} {
		concepts = append(concepts, SearchConcept{ID: id, Term: id, Expansions: []QueryExpansionSuggestion{{ID: id, SuggestedTerm: id + "1", ReviewerApproved: true, SourceTextLinks: []SourceTextLink{{ID: id, Text: id + "1"}}}}})
	}
	plan, err := CompileDiscoveryPlan("question", concepts)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"crossref", "semantic-scholar", "wigolo"} {
		count := 0
		for _, r := range plan.Rows {
			if r.Source == source {
				count++
				if !strings.Contains(strings.Join(r.Warnings, " "), "truncated") {
					t.Fatal(r)
				}
			}
		}
		if count != 8 {
			t.Fatal(source, count)
		}
	}
}

func TestDiscoveryRejectsNULInQueryArgument(t *testing.T) {
	if _, err := CompileDiscoveryPlan("Rain?", []SearchConcept{{ID: "water", Term: "heavy\x00rain"}}); err == nil {
		t.Fatal("NUL cannot be passed to --query")
	}
}
