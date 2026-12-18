package main

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	b "github.com/TrebuchetDynamics/research-forge/internal/benchmarks"
	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
)

const citationScorer = "agent-v2"
const citationMetric = "citation-v1"

var digestRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

type citationLock struct {
	Corpus    string `json:"corpus_sha256"`
	Evaluator string `json:"evaluator_sha256"`
	Timestamp string `json:"evaluated_at"`
}

func (p Protocol) validScorer() bool {
	if p.Version == 4 {
		if !slices.Equal(p.RequiredArtifacts, []string{"answer", "provenance"}) {
			return false
		}
	} else if p.RequiredArtifacts != nil {
		return false
	}
	return p.Version == 2 && p.ScorerVersion == scorerVersion && p.CitationVersion == "not_implemented" && p.Citation == nil ||
		(p.Version == 3 || p.Version == 4) && p.ScorerVersion == citationScorer && p.CitationVersion == citationMetric && p.Citation.valid()
}
func (l *citationLock) valid() bool {
	if l == nil {
		return false
	}
	at, err := time.Parse(time.RFC3339, l.Timestamp)
	return err == nil && !at.IsZero() && digestRE.MatchString(l.Corpus) && digestRE.MatchString(l.Evaluator)
}
func evaluatorDigest() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return hashBytes(data), nil
}

type reference struct {
	Index       *int         `json:"bibliography_index,omitempty"`
	Identifier  b.Identifier `json:"identifier,omitempty"`
	Title       string       `json:"expected_title,omitempty"`
	Year        int          `json:"expected_year,omitempty"`
	ContentHash string       `json:"content_hash,omitempty"`
	PassageID   string       `json:"passage_id,omitempty"`
	Quote       string       `json:"exact_quote,omitempty"`
}
type corpusPaper struct {
	Identifier b.Identifier    `json:"identifier"`
	Title      string          `json:"title"`
	Year       int             `json:"year"`
	Passages   []corpusPassage `json:"passages"`
}
type corpusPassage struct {
	ID          string `json:"id"`
	Text        string `json:"text"`
	ContentHash string `json:"content_hash"`
}

func (l *citationLock) load(path string) (claims.CheckInput, error) {
	var input claims.CheckInput
	if l == nil && path == "" {
		return input, nil
	}
	if !l.valid() || path == "" {
		return input, fmt.Errorf("protocol_violation: v3 requires --corpus and citation lock")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return input, err
	}
	binary, err := evaluatorDigest()
	if err != nil {
		return input, err
	}
	if hashBytes(data) != l.Corpus || binary != l.Evaluator {
		return input, fmt.Errorf("checksum_mismatch: use registered corpus and evaluator binary")
	}
	var papers []corpusPaper
	if err = b.DecodeAgentArtifact(data, &papers); err != nil {
		return input, err
	}
	if len(papers) == 0 {
		return input, fmt.Errorf("protocol_violation: empty corpus")
	}
	input.Timestamp, _ = time.Parse(time.RFC3339, l.Timestamp)
	// Scope local keys to this corpus, using exactly the rank scorer's aliases.
	for _, paper := range papers {
		key := b.AgentIdentifier(paper.Identifier)
		if key == "" {
			return input, fmt.Errorf("protocol_violation: invalid corpus identifier")
		}
		input.LibraryRecords = append(input.LibraryRecords, library.PaperRecord{RecordID: key, Title: paper.Title, Year: paper.Year})
		var section parsing.Section
		for _, p := range paper.Passages {
			section.Passages = append(section.Passages, parsing.Passage{ID: p.ID, Text: p.Text, ContentHash: p.ContentHash})
		}
		input.ParsedDocuments = append(input.ParsedDocuments, parsing.ParsedDocument{PaperID: key, Sections: []parsing.Section{section}})
	}
	return input, nil
}

type citationFacet struct {
	Counts b.CitationFacetCounts `json:"counts"`
	Ratio  b.CitationRatio       `json:"ratio"`
}
type citationRow struct {
	Missing       b.CitationRatio `json:"missing"`
	Inconclusive  b.CitationRatio `json:"inconclusive"`
	UncitedClaims int             `json:"uncited_claims"`
	Correctness   b.CitationRatio `json:"citation_correctness"`
	Identity      citationFacet   `json:"source_identity"`
	Integrity     citationFacet   `json:"content_integrity"`
	Passage       citationFacet   `json:"passage_match"`
}
type citationScores struct {
	Version string                 `json:"citation_metric_version"`
	Rows    map[string]citationRow `json:"rows"`
}

func scoreCitations(a Answer, input claims.CheckInput, row *b.Run) (citationRow, error) {
	var out citationRow
	var records []claims.Claim
	for i, c := range a.Claims {
		if len(c.References) == 0 {
			out.UncitedClaims++
			continue
		}
		record := claims.Claim{SchemaVersion: claims.SchemaVersion, ID: fmt.Sprint(i), Text: c.Text}
		for _, r := range c.References {
			key := b.AgentIdentifier(r.Identifier)
			if r.Index != nil && (*r.Index < 0 || *r.Index >= len(a.Bibliography)) {
				return out, fmt.Errorf("protocol_violation: invalid bibliography index")
			}
			matches := func(id b.Identifier) bool { return b.AgentIdentifier(id) == key }
			if r.Identifier != (b.Identifier{}) && (key == "" || r.Index == nil || !slices.ContainsFunc(a.Bibliography[*r.Index].Identifiers, matches)) {
				return out, fmt.Errorf("protocol_violation: citation does not match bibliography")
			}
			record.Evidence = append(record.Evidence, claims.EvidenceReference{
				Identifier: claims.Identifier{Scheme: "local", Value: key}, Relation: claims.RelationContext,
				SourceMetadata: &claims.SourceMetadata{Title: r.Title, Year: r.Year},
				ContentHash:    r.ContentHash, PassageID: r.PassageID, ExactText: r.Quote,
			})
		}
		records = append(records, record)
	}
	score, err := b.ScoreCitations(records, input)
	if err != nil {
		return out, err
	}
	out.Correctness = score.Correctness
	n, d := int64(score.Correctness.Numerator), int64(score.Correctness.Denominator)
	row.CitationStatus = score.Status
	row.CitationCorrectness = b.Ratio{Numerator: &n, Denominator: &d, Value: score.Correctness.Value}
	// Missing fields and inconclusive checks can overlap. Count each occurrence
	// once in each group, even when multiple facets are unavailable.
	missing, inconclusive := 0, 0
	for _, audit := range score.Audit {
		ref := audit.Check.Claim.Evidence[0]
		if ref.Identifier.Value == "" || ref.ContentHash == "" || strings.TrimSpace(ref.PassageID) == "" || strings.TrimSpace(ref.ExactText) == "" {
			missing++
		}
		f := audit.Check.Claim.Facets
		if f.SourceIdentity.State == claims.StateInconclusive || f.ContentIntegrity.State == claims.StateInconclusive || f.PassageMatch.State == claims.StateInconclusive {
			inconclusive++
		}
	}
	occurrenceRatio := func(count int) b.CitationRatio {
		ratio := b.CitationRatio{Numerator: count, Denominator: score.Correctness.Denominator}
		if d > 0 {
			v := float64(count) / float64(d)
			ratio.Value = &v
		}
		return ratio
	}
	out.Missing, out.Inconclusive = occurrenceRatio(missing), occurrenceRatio(inconclusive)
	facet := func(counts b.CitationFacetCounts) citationFacet {
		return citationFacet{counts, occurrenceRatio(counts.Passed)}
	}
	out.Identity, out.Integrity, out.Passage = facet(score.SourceIdentity), facet(score.ContentIntegrity), facet(score.PassageMatch)
	return out, nil
}
