package research

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/evidence"
	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/fields"
)

type litQuestion struct {
	ClaimID  string `json:"claim_id"`
	Reviewer string `json:"reviewer"`
	Question string `json:"question"`
}

type litCitation struct {
	claims.CoverageRow
	CorpusID string `json:"corpus_id,omitempty"`
}

type litPassage struct{ paper, passage string }

// An arXiv-only repeat inherits the unique DOI recorded alongside that ID.
// Two different DOIs for the same arXiv ID remain ambiguous in any topic order.
func litAliases(sessions []litSession) map[string]string {
	aliases := map[string]string{}
	for _, session := range sessions {
		for _, p := range session.Papers {
			id := p.studyID()
			if id == "" {
				continue
			}
			if _, ok := aliases[id]; !ok {
				aliases[id] = id
			}
			alias := litArXivID(p.Identifiers.ArXivID)
			if alias == "" || alias == id {
				continue
			}
			if prev, ok := aliases[alias]; ok && prev != alias && prev != id {
				aliases[alias] = ""
			} else {
				aliases[alias] = id
			}
		}
	}
	return aliases
}

func corpusPaper(row claims.CoverageRow, aliases map[string]string) (string, string) {
	if row.SourceIDs == nil {
		return "", "outside_corpus"
	}
	doi := fields.NormalizeDOI(row.SourceIDs.DOI)
	arxiv := litArXivID(row.SourceIDs.ArXivID)
	match, found := aliases[arxiv]
	if found && match == "" {
		return "", "ambiguous_corpus"
	}
	if doi != "" {
		key := "doi:" + doi
		if match != "" && match != key && (aliases[key] != "" || strings.HasPrefix(match, "doi:")) {
			return "", "ambiguous_corpus"
		}
		if match == "" {
			match = aliases[key]
		}
	}
	if match == "" {
		return "", "outside_corpus"
	}
	return match, ""
}

func renderLitFindings(b *strings.Builder, opts LitOptions, sessions []litSession) ([]litCitation, error) {
	b.WriteString("## Claim evidence\n\n")
	if opts.Project == "" {
		b.WriteString("Evidence unassessed: no project supplied.\n\n")
		return nil, nil
	}
	rows, err := claims.ProjectCoverage(opts.Project)
	if err != nil {
		return nil, err
	}
	var questions []litQuestion
	if opts.Questions != "" {
		data, err := filetxn.ReadRegular(opts.Questions)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &questions); err != nil {
			return nil, fmt.Errorf("%s: %w", opts.Questions, err)
		}
	}
	if len(rows) == 0 {
		b.WriteString("Evidence unassessed: no ledger claims.\n\n")
		return nil, nil
	}
	items, err := evidence.ReadProjectItems(opts.Project)
	if err != nil {
		return nil, err
	}
	values := map[litPassage]map[string]string{}
	for _, item := range items {
		if item.Status != evidence.StatusAccepted || item.Support.Kind != evidence.SupportPassage {
			continue
		}
		key := litPassage{item.PaperID, item.Support.Ref}
		if _, exists := values[key]; exists {
			values[key] = nil
		} else {
			values[key] = item.Values
		}
	}
	aliases := litAliases(sessions)
	var citations []litCitation
	groups := map[string][]litCitation{}
	for _, row := range rows {
		id, gap := corpusPaper(row, aliases)
		if row.GapReason == "" {
			row.GapReason = gap
		}
		c := litCitation{row, id}
		citations = append(citations, c)
		groups[row.ClaimID] = append(groups[row.ClaimID], c)
	}
	b.WriteString("Recorded relations, not judgments of semantic support or approval. Counts are distinct cited corpus papers per relation, not independent studies.\n\n")
	for _, id := range sortedKeys(groups) {
		renderLitClaim(b, groups[id], values, questions)
		b.WriteString("\n")
	}
	return citations, nil
}

func renderLitClaim(b *strings.Builder, rows []litCitation, values map[litPassage]map[string]string, questions []litQuestion) {
	fmt.Fprintf(b, "### %s\n\nClaim digest: `%s`\n\n", rows[0].ClaimID, rows[0].ClaimDigest)
	fields := []string{"population", "method", "outcome"}
	first := map[string]string{}
	differs := map[string]bool{}
	counts := map[claims.EvidenceRelation]int{}
	for _, relation := range []claims.EvidenceRelation{"supports", "contradicts", "context"} {
		papers := map[string]bool{}
		var details strings.Builder
		for _, r := range rows {
			if r.Relation != relation || r.GapReason != "" {
				continue
			}
			papers[r.CorpusID] = true
			fmt.Fprintf(&details, "- %s — paper `%s`, document `%s`, passage `%s`, match: %s", r.CorpusID, r.PaperID, r.DocumentHash, r.PassageID, r.PassageMatch.Method)
			if loc := r.PassageMatch.Offsets; loc != nil {
				fmt.Fprintf(&details, " (bytes %d–%d)", loc.Start, loc.End)
			}
			for _, field := range fields {
				v := strings.TrimSpace(values[litPassage{r.PaperID, r.PassageID}][field])
				if v == "" || strings.EqualFold(v, "unknown") {
					v = "unknown"
				} else if first[field] == "" {
					first[field] = v
				} else if first[field] != v {
					differs[field] = true
				}
				fmt.Fprintf(&details, "; %s: %s", field, v)
			}
			details.WriteString("\n")
		}
		counts[relation] = len(papers)
		fmt.Fprintf(b, "#### %s: %d\n\n", relation, len(papers))
		if details.Len() > 0 {
			b.WriteString(details.String())
			b.WriteString("\n")
		}
	}
	var notes strings.Builder
	if counts["supports"] > 0 && counts["contradicts"] > 0 {
		notes.WriteString("- Unresolved disagreement: both supporting and contradicting references.\n")
	}
	for _, field := range fields {
		if differs[field] {
			fmt.Fprintf(&notes, "- Unresolved difference: recorded %s differs.\n", field)
		}
	}
	for _, r := range rows {
		if r.GapReason != "" {
			fmt.Fprintf(&notes, "- Verification gap: %s (%s %s:%s, document `%s`, passage `%s`)\n", r.GapReason, r.Relation, r.Identifier.Scheme, r.Identifier.Value, r.DocumentHash, r.PassageID)
		}
	}
	for _, q := range questions {
		if q.ClaimID == rows[0].ClaimID && strings.TrimSpace(q.Reviewer) != "" && strings.TrimSpace(q.Question) != "" {
			fmt.Fprintf(&notes, "- Open question (%s): %s\n", q.Reviewer, q.Question)
		}
	}
	if notes.Len() > 0 {
		b.WriteString("#### Review notes\n\n")
		b.WriteString(notes.String())
	}
}
