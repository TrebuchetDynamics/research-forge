package claims

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
	"github.com/TrebuchetDynamics/research-forge/internal/retrieval"
)

type Excerpt struct {
	ClaimID      string           `json:"claimId,omitempty"`
	Relation     EvidenceRelation `json:"relation,omitempty"`
	PaperID      string           `json:"paperId"`
	DocumentHash string           `json:"documentHash"`
	PassageID    string           `json:"passageId"`
	ContentHash  string           `json:"contentHash"`
	ExactText    string           `json:"exactText"`
	Offsets      TextOffsets      `json:"offsets"`
	Reason       string           `json:"reason,omitempty"`
}

type EvidenceAnswer struct {
	Question          string        `json:"question"`
	Supports          []Excerpt     `json:"supports"`
	Contradicts       []Excerpt     `json:"contradicts"`
	Context           []Excerpt     `json:"context"`
	PossibleConflicts []Excerpt     `json:"possibleConflicts"`
	Unlabelled        []Excerpt     `json:"unlabelled"`
	Coverage          []CoverageRow `json:"coverage"`
	GapReason         string        `json:"gapReason,omitempty"`
}

func questionTerms(text string) []string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	terms := []string{}
	for _, word := range words {
		switch word {
		case "a", "an", "the", "what", "which", "how", "why", "when", "where", "is", "are", "did", "do", "does", "can", "in", "of", "to", "and", "or", "for", "on", "it", "no", "not":
			continue
		}
		terms = append(terms, word)
	}
	return terms
}

var negation = regexp.MustCompile(`(?i)\b(no|not|never|none|neither|without|cannot|failed to|fails to|lack(s|ed|ing)?|absence of)\b|n['’]t\b`)

// AnswerEvidence joins ledger references independently of FTS rank, so an
// explicit contradiction cannot disappear behind higher-ranked keyword hits.
func AnswerEvidence(project, question, id string) (EvidenceAnswer, error) {
	out := EvidenceAnswer{Question: question}
	terms := questionTerms(question)
	records, err := List(project)
	if err != nil {
		return out, err
	}
	selected := []Claim{}
	for _, record := range records {
		if id != "" {
			if record.ID == id {
				selected = append(selected, record)
			}
			continue
		}
		words := " " + strings.Join(questionTerms(record.Text), " ") + " "
		for _, term := range terms {
			if strings.Contains(words, " "+term+" ") {
				selected = append(selected, record)
				break
			}
		}
	}
	if id != "" && len(selected) == 0 {
		return out, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	input, err := projectCheckInput(project, false)
	if err != nil {
		return out, err
	}
	gaps := locationGaps(input.ParsedDocuments)
	rows, linked := coverage(selected, input, gaps)
	out.Coverage = rows
	for _, e := range linked {
		switch e.Relation {
		case RelationSupports:
			out.Supports = append(out.Supports, e)
		case RelationContradicts:
			out.Contradicts = append(out.Contradicts, e)
		case RelationContext:
			out.Context = append(out.Context, e)
		}
	}
	hits, err := localHits(input.ParsedDocuments, terms, gaps, rows)
	if err != nil {
		return out, err
	}
	for _, hit := range hits {
		if negation.MatchString(hit.ExactText) {
			hit.Reason = "negation in a matching passage; review against the claim"
			out.PossibleConflicts = append(out.PossibleConflicts, hit)
		} else {
			out.Unlabelled = append(out.Unlabelled, hit)
		}
	}
	if len(linked)+len(hits) == 0 {
		out.GapReason = "no_passage"
	}
	out.Supports = diverse(out.Supports)
	out.Contradicts = diverse(out.Contradicts)
	out.Context = diverse(out.Context)
	out.PossibleConflicts = diverse(out.PossibleConflicts)
	out.Unlabelled = diverse(out.Unlabelled)
	return out, nil
}

func diverse(items []Excerpt) []Excerpt {
	const limit = 4
	seen := map[string]bool{}
	first, rest := []Excerpt{}, []Excerpt{}
	for _, item := range items {
		if !seen[item.PaperID] {
			first = append(first, item)
			seen[item.PaperID] = true
		} else {
			rest = append(rest, item)
		}
	}
	return append(first, rest...)[:min(len(items), limit)]
}

func localHits(docs []parsing.ParsedDocument, terms []string, gaps map[*parsing.Passage]string, rows []CoverageRow) ([]Excerpt, error) {
	if len(terms) == 0 || len(docs) == 0 {
		return nil, nil
	}
	idx, err := retrieval.OpenSQLiteIndex(":memory:")
	if err != nil {
		return nil, err
	}
	defer idx.Close()
	// Only literal tokens enter FTS, never user-supplied query syntax.
	query := `"` + strings.Join(terms, `" OR "`) + `"`
	type key struct{ paper, passage string }
	excluded := map[key]bool{}
	for _, row := range rows {
		excluded[key{row.PaperID, row.PassageID}] = true
	}
	var hits []Excerpt
	// Retrieve per document: the SQLite hit limit must not let one long
	// paper hide all other papers. Only index valid, unlinked passages.
	for _, doc := range docs {
		var section parsing.Section
		byID := map[string]parsing.Passage{}
		for _, s := range doc.Sections {
			for i, p := range s.Passages {
				if gaps[&s.Passages[i]] != "" || excluded[key{doc.PaperID, p.ID}] || p.PaperID != "" && p.PaperID != doc.PaperID {
					continue
				}
				if _, duplicate := byID[p.ID]; duplicate {
					excluded[key{doc.PaperID, p.ID}] = true
					continue
				}
				byID[p.ID] = p
				section.Passages = append(section.Passages, p)
			}
		}
		if len(section.Passages) == 0 {
			continue
		}
		if err := idx.Rebuild([]parsing.ParsedDocument{{Sections: []parsing.Section{section}}}); err != nil {
			return nil, err
		}
		results, err := idx.Retrieve(query)
		if err != nil {
			return nil, err
		}
		for _, result := range results {
			k := key{doc.PaperID, result.PassageID}
			if excluded[k] {
				continue
			}
			excluded[k] = true
			p := byID[result.PassageID]
			hits = append(hits, Excerpt{
				PaperID: doc.PaperID, DocumentHash: doc.ContentHash, PassageID: p.ID,
				ContentHash: p.ContentHash, ExactText: p.Text,
				Offsets: TextOffsets{Start: p.Offset.Start, End: p.Offset.End, ParserName: doc.ParserName, ParserVersion: doc.ParserVersion},
			})
		}
	}
	return hits, nil
}
