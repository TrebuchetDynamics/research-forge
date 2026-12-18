package claims

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
)

// CoverageRow describes one current ledger reference, or a claim without references.
// The last two states are stored claim-wide assessments, not retrieval judgments.
type CoverageRow struct {
	SourceIDs    *library.Identifiers `json:"sourceIds,omitempty"`
	CitedHash    string               `json:"citedHash,omitempty"`
	ActualHash   string               `json:"actualHash,omitempty"`
	ClaimID      string               `json:"claimId"`
	ClaimDigest  string               `json:"claimDigest"`
	Identifier   Identifier           `json:"identifier"`
	Relation     EvidenceRelation     `json:"relation"`
	PaperID      string               `json:"paperId"`
	DocumentHash string               `json:"documentHash"`
	PassageID    string               `json:"passageId"`
	ExactMatch   bool                 `json:"exactMatch"`
	EvidenceCheck
	SemanticSupport State  `json:"semanticSupport,omitempty"`
	HumanApproval   State  `json:"humanApproval,omitempty"`
	GapReason       string `json:"gapReason,omitempty"`
}

// ProjectCoverage checks every current claim in ledger order without writing a snapshot.
func ProjectCoverage(project string) ([]CoverageRow, error) {
	records, err := List(project)
	if err != nil {
		return nil, err
	}
	input, err := projectCheckInput(project, false)
	if err != nil {
		return nil, err
	}
	rows, _ := coverage(records, input, locationGaps(input.ParsedDocuments))
	return rows, nil
}

// Recompute the parser stream on a detached copy: enrichment must not repair
// stale hashes or offsets in the evidence being checked.
func locationGaps(docs []parsing.ParsedDocument) map[*parsing.Passage]string {
	gaps := map[*parsing.Passage]string{}
	for _, doc := range docs {
		copyDoc := doc
		copyDoc.Sections = slices.Clone(doc.Sections)
		copyDoc.References = slices.Clone(doc.References)
		for i, s := range doc.Sections {
			copyDoc.Sections[i].Passages = slices.Clone(s.Passages)
			for j := range s.Passages {
				p := &copyDoc.Sections[i].Passages[j]
				p.LayeredAnnotations = nil
				p.CitationSpans = nil
			}
		}
		actual := parsing.EnrichParsedDocumentModel(copyDoc)
		for i, s := range doc.Sections {
			for j := range s.Passages {
				p := &s.Passages[j]
				want := actual.Sections[i].Passages[j]
				switch {
				case doc.ContentHash == "" || p.ContentHash == "":
					gaps[p] = "missing_hash"
				case doc.ContentHash != actual.ContentHash || p.ContentHash != want.ContentHash:
					gaps[p] = "hash_mismatch"
				case p.Offset != want.Offset || doc.ParserName == "" || doc.ParserVersion == "":
					gaps[p] = "invalid_offsets"
				case doc.PaperID == "" || p.ID == "":
					gaps[p] = "missing_identifier"
				}
			}
		}
	}
	return gaps
}

func coverage(records []Claim, input CheckInput, gaps map[*parsing.Passage]string) ([]CoverageRow, []Excerpt) {
	rows := []CoverageRow{}
	var excerpts []Excerpt
	for _, record := range records {
		base := CoverageRow{ClaimID: record.ID, ClaimDigest: record.Digest()}
		if a := record.Facets.SemanticSupport; a != nil {
			base.SemanticSupport = a.Assessment().State
		}
		if a := record.Facets.HumanApproval; a != nil {
			base.HumanApproval = a.Assessment().State
		}
		if len(record.Evidence) == 0 {
			base.GapReason = "no_evidence"
			base.SourceIdentity, base.ContentIntegrity, base.PassageMatch.State = StateInconclusive, StateInconclusive, StateInconclusive
			rows = append(rows, base)
		}
		for i, checked := range checkReferences(record, input) {
			ref := record.Evidence[i]
			row := base
			row.Identifier, row.Relation, row.PassageID = ref.Identifier, ref.Relation, ref.PassageID
			if checked.source != nil {
				row.SourceIDs = &checked.source.Identifiers
			}
			row.CitedHash, row.ActualHash = ref.ContentHash, checked.actualHash
			// Older references may bind only a quotation. Its digest is
			// evidence of a change only when the quote no longer matches,
			// not merely because the passage contains additional text.
			if row.CitedHash == "" && checked.PassageMatch.State == StateFailed && checked.PassageMatch.Method == "" {
				row.CitedHash = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(ref.ExactText)))
			}
			row.EvidenceCheck = checked.EvidenceCheck
			row.GapReason = checked.gap
			if checked.doc != nil {
				row.PaperID, row.DocumentHash = checked.doc.PaperID, checked.doc.ContentHash
			}
			if checked.passage != nil {
				m := checked.PassageMatch
				row.ExactMatch = m.Method == "exact" && m.State == StatePassed
				switch {
				case gaps[checked.passage] != "":
					row.GapReason = gaps[checked.passage]
				case checked.ContentIntegrity == StateFailed:
					row.GapReason = "hash_mismatch"
				case checked.ContentIntegrity != StatePassed:
					row.GapReason = "missing_hash"
				case m.Method == "":
					row.GapReason = "quote_not_found"
				case m.State != StatePassed || m.Offsets == nil:
					row.GapReason = "invalid_offsets"
				case checked.SourceIdentity != StatePassed:
					row.GapReason = "identity_unverified"
				default:
					excerpts = append(excerpts, Excerpt{
						ClaimID: record.ID, Relation: ref.Relation, PaperID: row.PaperID,
						DocumentHash: row.DocumentHash, PassageID: ref.PassageID, ContentHash: ref.ContentHash,
						ExactText: checked.passage.Text[m.Start:m.End], Offsets: *m.Offsets,
					})
				}
			}
			rows = append(rows, row)
		}
	}
	return rows, excerpts
}

// Digest binds the text and ordered evidence, independently of assessments.
func (record Claim) Digest() string {
	data, _ := json.Marshal(struct {
		Text     string              `json:"text"`
		Evidence []EvidenceReference `json:"evidence"`
	}{record.Text, record.Evidence})
	return fmt.Sprintf("sha256:%x", sha256.Sum256(data))
}

// MatchesResult uses the checker's scheme-specific normalization. Local IDs
// cannot cross projects; resolve them through the library's public identifiers.
func (row CoverageRow) MatchesResult(paper library.PaperRecord) bool {
	if row.GapReason == "ambiguous_identifier" {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(row.Identifier.Scheme), "local") {
		return identifierMatches(paper, row.Identifier)
	}
	ids := row.SourceIDs
	if ids == nil {
		return false
	}
	for _, id := range []Identifier{{"doi", ids.DOI}, {"doi", ids.CrossrefID}, {"arxiv", ids.ArXivID}, {"pmid", ids.PMID}, {"pmcid", ids.PMCID}, {"openalex", ids.OpenAlexID}, {"semantic-scholar", ids.SemanticScholarID}, {"ads", ids.ADSBibcode}} {
		if identifierMatches(paper, id) {
			return true
		}
	}
	return false
}
