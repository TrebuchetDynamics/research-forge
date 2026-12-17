package protocol

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

type SuggestionAssistant string

const (
	AssistantKeyBERT  SuggestionAssistant = "keybert"
	AssistantSciSpaCy SuggestionAssistant = "scispacy"
	AssistantLLM      SuggestionAssistant = "llm"
)

type SourceTextLink struct {
	ID         string `json:"id"`
	PaperID    string `json:"paperId,omitempty"`
	PassageRef string `json:"passageRef,omitempty"`
	Text       string `json:"text,omitempty"`
}

type QueryExpansionInput struct {
	Question    string           `json:"question"`
	SourceTexts []SourceTextLink `json:"sourceTexts"`
}

type QueryExpansionSuggestion struct {
	DocumentCount            int                 `json:"documentCount,omitempty"`
	ID                       string              `json:"id"`
	Assistant                SuggestionAssistant `json:"assistant"`
	SuggestedTerm            string              `json:"suggestedTerm"`
	Rationale                string              `json:"rationale"`
	SourceTextLinks          []SourceTextLink    `json:"sourceTextLinks"`
	Score                    float64             `json:"score"`
	DiversityScore           float64             `json:"diversityScore"`
	ExtractionMethod         string              `json:"extractionMethod"`
	ProvenanceTag            string              `json:"provenanceTag"`
	ReviewerApprovalRequired bool                `json:"reviewerApprovalRequired"`
	ReviewerApproved         bool                `json:"reviewerApproved"`
}

type QueryExpansionProvenance struct {
	ConceptID     string `json:"conceptId,omitempty"`
	PassageRef    string `json:"passageRef,omitempty"`
	SuggestionID  string `json:"suggestionId"`
	Term          string `json:"term"`
	BeforeQuery   string `json:"beforeQuery,omitempty"`
	AfterQuery    string `json:"afterQuery,omitempty"`
	SourceTextID  string `json:"sourceTextId"`
	ProvenanceTag string `json:"provenanceTag"`
}

func DraftQueryExpansionSuggestions(input QueryExpansionInput) ([]QueryExpansionSuggestion, error) {
	question := strings.TrimSpace(input.Question)
	if question == "" {
		return nil, fmt.Errorf("question is required")
	}
	links := validSourceTextLinks(input.SourceTexts)
	if len(links) == 0 {
		return nil, fmt.Errorf("at least one source text link is required")
	}
	if len(input.SourceTexts) > 1 {
		return RepeatedSeedTerms(links), nil
	}
	terms := candidateExpansionTerms(links[0].Text)
	// Preserve the legacy assistant slots, not claims of model execution.
	assistants := []SuggestionAssistant{AssistantKeyBERT, AssistantSciSpaCy, AssistantLLM}
	records := make([]QueryExpansionSuggestion, 0, len(assistants))
	for i, term := range terms[:min(len(terms), len(assistants))] {
		records = append(records, QueryExpansionSuggestion{
			ID:                       fmt.Sprintf("qe-%02d", i+1),
			Assistant:                assistants[i],
			DocumentCount:            1,
			SuggestedTerm:            term,
			Rationale:                "Local keyword heuristic on linked text; no model was called.",
			SourceTextLinks:          []SourceTextLink{links[0]},
			Score:                    keywordScore(term, links[0].Text),
			DiversityScore:           diversityScore(term, records),
			ExtractionMethod:         "keyword-frequency",
			ProvenanceTag:            "protocol.query_expansion.suggested",
			ReviewerApprovalRequired: true,
			ReviewerApproved:         false,
		})
	}
	return records, nil
}

func ApplyApprovedQueryExpansions(plan SourcePlan, suggestions []QueryExpansionSuggestion) (SourcePlan, error) {
	updated := plan
	updated.Sources = append([]SourcePlanEntry{}, plan.Sources...)
	updated.QueryExpansionProvenance = append([]QueryExpansionProvenance{}, plan.QueryExpansionProvenance...)
	for i := range updated.Sources {
		entry := &updated.Sources[i]
		if entry.SourceKind != "scholarly-source" && entry.SourceKind != "open-access-discovery" {
			continue
		}
		for _, s := range suggestions {
			term := strings.TrimSpace(s.SuggestedTerm)
			if term == "" {
				continue
			}
			links := validSourceTextLinks(s.SourceTextLinks)
			if len(links) == 0 {
				return SourcePlan{}, fmt.Errorf("query expansion %s missing source text link", s.ID)
			}
			if !s.ReviewerApproved {
				return SourcePlan{}, fmt.Errorf("query expansion %s requires reviewer approval before source plan changes", s.ID)
			}
			quoted := quoteTerm(term)
			if entry.Query == "" || slices.Contains(strings.Split(entry.Query, " AND "), quoted) {
				continue
			}
			before := entry.Query
			entry.Query += " AND " + quoted
			entry.CLICommand = "rforge search --source " + entry.Source + " --query " + shellQuote(entry.Query)
			updated.QueryExpansionProvenance = append(updated.QueryExpansionProvenance, QueryExpansionProvenance{
				SuggestionID: s.ID, Term: term, BeforeQuery: before, AfterQuery: entry.Query,
				SourceTextID: links[0].ID, PassageRef: links[0].PassageRef, ProvenanceTag: "protocol.query_expansion.applied",
			})
		}
	}
	if len(updated.QueryExpansionProvenance) > len(plan.QueryExpansionProvenance) {
		updated.Warnings = append(append([]string{}, plan.Warnings...), "Source plan includes reviewer-approved query expansion terms; preserve suggestion provenance.")
	}
	return updated, nil
}

// RepeatedSeedTerms counts distinct papers, retaining the passages that
// supplied each candidate. Input order breaks ties deterministically.
func RepeatedSeedTerms(seeds []SourceTextLink) []QueryExpansionSuggestion {
	type candidate struct {
		docs  map[string]bool
		links []SourceTextLink
	}
	byTerm := map[string]*candidate{}
	var order []string
	for _, link := range validSourceTextLinks(seeds) {
		doc := strings.TrimSpace(link.PaperID)
		if doc == "" {
			doc = link.ID
		}
		seen := map[string]bool{}
		for _, term := range strings.FieldsFunc(strings.ToLower(link.Text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
			if len(term) < 3 || seen[term] {
				continue
			}
			seen[term] = true
			c := byTerm[term]
			if c == nil {
				c = &candidate{docs: map[string]bool{}}
				byTerm[term] = c
				order = append(order, term)
			}
			c.docs[doc] = true
			c.links = append(c.links, link)
		}
	}
	out := []QueryExpansionSuggestion{}
	for _, term := range order {
		c := byTerm[term]
		if len(c.docs) < 2 {
			continue
		}
		out = append(out, QueryExpansionSuggestion{
			ID: "seed-" + term, Assistant: "heuristic", ExtractionMethod: "document-frequency",
			SuggestedTerm: term, DocumentCount: len(c.docs), SourceTextLinks: c.links,
			ReviewerApprovalRequired: true, ProvenanceTag: "protocol.query_expansion.suggested",
			Rationale: "Repeated across distinct seed documents",
		})
	}
	return out
}

func validSourceTextLinks(links []SourceTextLink) []SourceTextLink {
	valid := []SourceTextLink{}
	for _, link := range links {
		if strings.TrimSpace(link.ID) != "" && strings.TrimSpace(link.Text) != "" {
			valid = append(valid, link)
		}
	}
	return valid
}

func candidateExpansionTerms(text string) []string {
	terms := []string{}
	seen := map[string]bool{}
	for _, token := range splitQuestionTerms(text) {
		token = strings.Trim(strings.ToLower(token), `.,;:()[]{}"'`)
		if len(token) < 5 || seen[token] {
			continue
		}
		seen[token] = true
		terms = append(terms, token)
	}
	return terms
}

func keywordScore(term, text string) float64 {
	if term == "" {
		return 0
	}
	score := 0.5 + float64(strings.Count(strings.ToLower(text), strings.ToLower(term)))*0.2
	if score > 1 {
		return 1
	}
	return score
}

func diversityScore(term string, existing []QueryExpansionSuggestion) float64 {
	for _, suggestion := range existing {
		if suggestion.SuggestedTerm == term || strings.Contains(suggestion.SuggestedTerm, term) || strings.Contains(term, suggestion.SuggestedTerm) {
			return 0.25
		}
	}
	return 1
}
