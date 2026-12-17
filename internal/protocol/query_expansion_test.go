package protocol

import "testing"

func TestDraftQueryExpansionSuggestionsRequireSourceTextAndReview(t *testing.T) {
	records, err := DraftQueryExpansionSuggestions(QueryExpansionInput{
		Question:    "Do high entropy alloy catalysts improve hydrogen evolution?",
		SourceTexts: []SourceTextLink{{ID: "abstract-1", PaperID: "paper-1", PassageRef: "abstract:0-128", Text: "High entropy alloy catalysts accelerate the hydrogen evolution reaction."}},
	})
	if err != nil {
		t.Fatalf("DraftQueryExpansionSuggestions: %v", err)
	}
	if len(records) < 3 {
		t.Fatalf("expected suggestions from KeyBERT/SciSpaCy/LLM assistants: %#v", records)
	}
	seen := map[SuggestionAssistant]bool{}
	for _, record := range records {
		seen[record.Assistant] = true
		if len(record.SourceTextLinks) == 0 {
			t.Fatalf("suggestion missing source text links: %#v", record)
		}
		if record.ReviewerApprovalRequired != true || record.ReviewerApproved != false {
			t.Fatalf("suggestion must be gated by reviewer approval: %#v", record)
		}
		if record.ProvenanceTag == "" || record.SuggestedTerm == "" || record.Score <= 0 || record.DiversityScore <= 0 || record.ExtractionMethod == "" {
			t.Fatalf("suggestion missing provenance/term/scoring: %#v", record)
		}
	}
	for _, assistant := range []SuggestionAssistant{AssistantKeyBERT, AssistantSciSpaCy, AssistantLLM} {
		if !seen[assistant] {
			t.Fatalf("missing assistant %s in %#v", assistant, records)
		}
	}
}

func TestQueryExpansionCannotChangeSourcePlanWithoutApproval(t *testing.T) {
	plan, err := CompileSourcePlanFromQuestion(QuestionInput{Question: "Do catalysts improve hydrogen evolution?"})
	if err != nil {
		t.Fatalf("CompileSourcePlanFromQuestion: %v", err)
	}
	unapproved := QueryExpansionSuggestion{ID: "qe-1", Assistant: AssistantKeyBERT, SuggestedTerm: "hydrogen evolution reaction", SourceTextLinks: []SourceTextLink{{ID: "abstract-1", Text: "hydrogen evolution reaction"}}, ReviewerApprovalRequired: true, ReviewerApproved: false}
	if _, err := ApplyApprovedQueryExpansions(plan, []QueryExpansionSuggestion{unapproved}); err == nil {
		t.Fatalf("expected unapproved suggestion to be rejected")
	}
	approved := unapproved
	approved.ReviewerApproved = true
	updated, err := ApplyApprovedQueryExpansions(plan, []QueryExpansionSuggestion{approved})
	if err != nil {
		t.Fatalf("ApplyApprovedQueryExpansions approved suggestion: %v", err)
	}
	if updated.MustSource("openalex").Query == plan.MustSource("openalex").Query {
		t.Fatalf("approved suggestion did not change query")
	}
	if !contains(updated.MustSource("openalex").Query, "hydrogen evolution reaction") {
		t.Fatalf("expanded query missing approved term: %s", updated.MustSource("openalex").Query)
	}
	if len(updated.QueryExpansionProvenance) == 0 || updated.QueryExpansionProvenance[0].BeforeQuery == "" || updated.QueryExpansionProvenance[0].AfterQuery == "" || updated.QueryExpansionProvenance[0].SuggestionID != "qe-1" {
		t.Fatalf("missing before/after search-plan provenance: %#v", updated.QueryExpansionProvenance)
	}
}

func TestQueryExpansionRejectsUnsupportedSuggestion(t *testing.T) {
	plan, err := CompileSourcePlanFromQuestion(QuestionInput{Question: "Do catalysts improve hydrogen evolution?"})
	if err != nil {
		t.Fatalf("CompileSourcePlanFromQuestion: %v", err)
	}
	unsupported := QueryExpansionSuggestion{ID: "qe-2", Assistant: AssistantLLM, SuggestedTerm: "unsupported", ReviewerApprovalRequired: true, ReviewerApproved: true}
	if _, err := ApplyApprovedQueryExpansions(plan, []QueryExpansionSuggestion{unsupported}); err == nil {
		t.Fatalf("expected missing source text link rejection")
	}
}

func TestExpansionGatesAndHistory(t *testing.T) {
	p, _ := CompileSourcePlanFromQuestion(QuestionInput{Question: "Rain?"})
	a := QueryExpansionSuggestion{ID: "a", SuggestedTerm: "storm", SourceTextLinks: []SourceTextLink{{ID: "p", Text: "storm"}}}
	if _, err := ApplyApprovedQueryExpansions(p, []QueryExpansionSuggestion{a}); err == nil {
		t.Fatal("missing approval")
	}
	a.ReviewerApproved = true
	b := QueryExpansionSuggestion{ID: "b", SuggestedTerm: "deluge", ReviewerApproved: true, SourceTextLinks: []SourceTextLink{{ID: "q", Text: "deluge"}}}
	updated, err := ApplyApprovedQueryExpansions(p, []QueryExpansionSuggestion{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if updated.MustSource("unpaywall").Query != p.MustSource("unpaywall").Query || updated.QueryExpansionProvenance[1].SuggestionID != "b" || updated.QueryExpansionProvenance[1].SourceTextID != "q" {
		t.Fatal(updated)
	}
}

func TestSeedDocumentFrequency(t *testing.T) {
	seeds := []SourceTextLink{
		{ID: "p1", PaperID: "one", PassageRef: "abstract", Text: "alpha bravo charlie delta echo foxtrot rainfall"},
		{ID: "p2", PaperID: "one", PassageRef: "body", Text: "alpha rainfall"},
		{ID: "p3", PaperID: "two", PassageRef: "title", Text: "Rainfall, rainfall"},
	}
	got, err := DraftQueryExpansionSuggestions(QueryExpansionInput{Question: "Question?", SourceTexts: seeds})
	if err != nil || len(got) != 1 || got[0].SuggestedTerm != "rainfall" || got[0].Assistant != "heuristic" || got[0].DocumentCount != 2 || len(got[0].SourceTextLinks) != 3 || got[0].ReviewerApproved {
		t.Fatalf("%+v %v", got, err)
	}
	single, err := DraftQueryExpansionSuggestions(QueryExpansionInput{Question: "Question?", SourceTexts: seeds[2:]})
	if err != nil || len(single) != 1 || single[0].SuggestedTerm != "rainfall" || single[0].ExtractionMethod != "keyword-frequency" {
		t.Fatalf("%+v %v", single, err)
	}
}

func TestOverlappingExpansionTermsKeepProvenance(t *testing.T) {
	p, _ := CompileSourcePlanFromQuestion(QuestionInput{Question: "Weather?"})
	var approved []QueryExpansionSuggestion
	for _, term := range []string{"rainfall", "rain"} {
		approved = append(approved, QueryExpansionSuggestion{ID: term, SuggestedTerm: term, ReviewerApproved: true, SourceTextLinks: []SourceTextLink{{ID: term, Text: term}}})
	}
	got, err := ApplyApprovedQueryExpansions(p, approved)
	if err != nil || len(got.QueryExpansionProvenance) < 2 || got.QueryExpansionProvenance[1].SuggestionID != "rain" {
		t.Fatalf("missing separate provenance for rain: %v", err)
	}
}
