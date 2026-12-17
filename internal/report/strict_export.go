package report

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/evidence"
)

type ClaimSpan struct {
	ClaimID     string `json:"claimId"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
	ClaimDigest string `json:"claimDigest,omitempty"`
}

func (s ClaimSpan) matches(data []byte, text string) bool {
	return s.Start >= 0 && s.Start < s.End && s.End <= len(data) && string(data[s.Start:s.End]) == text
}

type ClaimManifest struct {
	ReportDigest string      `json:"reportDigest"`
	Claims       []ClaimSpan `json:"claims"`
}

func digestBytes(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

// BindClaims checks reviewed byte ranges, not the semantics of unmarked prose.
func BindClaims(data []byte, spans []ClaimSpan, records []claims.Claim) (ClaimManifest, error) {
	if len(spans) == 0 {
		return ClaimManifest{}, fmt.Errorf("empty claim manifest")
	}
	ledger := map[string]claims.Claim{}
	for _, c := range records {
		ledger[c.ID] = c
	}
	m := ClaimManifest{ReportDigest: digestBytes(data)}
	for _, span := range spans {
		c, ok := ledger[span.ClaimID]
		if !ok {
			return ClaimManifest{}, fmt.Errorf("%s: missing or duplicate claim", span.ClaimID)
		}
		delete(ledger, span.ClaimID)
		if !span.matches(data, c.Text) {
			return ClaimManifest{}, fmt.Errorf("%s: report span does not match claim text", c.ID)
		}
		span.ClaimDigest = c.Digest()
		m.Claims = append(m.Claims, span)
	}
	return m, nil
}

// StrictCoverage reports workflow readiness, never a combined verification facet.
func StrictCoverage(data []byte, m ClaimManifest, panel ClaimTraceabilityPanel, records []claims.Claim, rows []claims.CoverageRow, events map[string][]claims.ReviewEvent, items []evidence.EvidenceItem) (string, error) {
	total := len(m.Claims)
	if total == 0 {
		return "", fmt.Errorf("0/0: empty claim manifest")
	}
	if m.ReportDigest != digestBytes(data) {
		return "", fmt.Errorf("0/%d: report digest changed", total)
	}
	ledger := map[string]claims.Claim{}
	for _, c := range records {
		ledger[c.ID] = c
	}
	coverage := map[string][]claims.CoverageRow{}
	for _, r := range rows {
		coverage[r.ClaimID] = append(coverage[r.ClaimID], r)
	}
	members := map[string][]ClaimTracePanelRow{}
	for _, r := range panel.Rows {
		members[r.ClaimID] = append(members[r.ClaimID], r)
	}
	var blockers []string
	ready := 0
	seen := map[string]bool{}
	for _, span := range m.Claims {
		id := span.ClaimID
		c, ok := ledger[id]
		before := len(blockers)
		block := func(reason string) { blockers = append(blockers, id+": "+reason) }
		if seen[id] {
			block("duplicate manifest claim")
		}
		seen[id] = true
		if !ok {
			block("missing ledger claim")
			continue
		}
		if !span.matches(data, c.Text) {
			block("report span does not match claim text")
		}
		if span.ClaimDigest != c.Digest() {
			block("stale manifest claim digest")
		}
		if !c.ReviewCurrent(events[id]) {
			block("review missing or stale; reassess with claim approve")
		}
		if reason := facetBlocker(ClaimTraceView{Facets: c.Facets}); reason != "" {
			block(reason)
		}
		refs := coverage[id]
		if len(refs) == 0 {
			block("missing evidence")
		}
		for _, r := range refs {
			if r.GapReason != "" {
				block(r.GapReason + " " + r.PassageID)
			}
		}
		if len(members[id]) != 1 {
			block("missing or duplicate panel row")
		} else if reason := strictTrace(members[id][0], c, refs, items); reason != "" {
			block(reason)
		}
		if len(blockers) == before {
			ready++
		}
	}
	for _, row := range panel.Rows {
		if !seen[row.ClaimID] {
			blockers = append(blockers, row.ClaimID+": not in manifest")
		}
	}
	if panel.BlockFinalExport || len(panel.Blockers) > 0 {
		blockers = append(blockers, "panel blocks final export")
	}
	count := fmt.Sprintf("%d/%d", ready, total)
	if len(blockers) > 0 {
		return count, fmt.Errorf("%s: %s", count, strings.Join(blockers, "; "))
	}
	return count, nil
}

func strictTrace(row ClaimTracePanelRow, c claims.Claim, refs []claims.CoverageRow, items []evidence.EvidenceItem) string {
	t := row.Trace
	if err := GuardFinalReportExport(ClaimTraceabilityPanel{Rows: []ClaimTracePanelRow{row}}); err != nil {
		return err.Error()
	}
	rebuilt := BuildClaimTraceabilityPanel(CitationEvidenceTraceView{Claims: []ClaimTraceView{t}})
	if rebuilt.BlockFinalExport {
		return rebuilt.Rows[0].Reason
	}
	if t.ClaimID != c.ID || t.ClaimText != c.Text || t.PaperID != row.PaperID || t.ClaimDigest != c.Digest() || len(t.CitationMatches) != len(refs) {
		return "incompatible or stale trace; rebuild trace and panel"
	}
	if !reflect.DeepEqual(t.AcceptedEvidence, acceptedForPaper(items, t.PaperID)) {
		return "stale accepted evidence; rebuild trace and panel"
	}
	for _, effect := range t.EffectSizeRows {
		if effect.PaperID != t.PaperID {
			return "unrelated effect row"
		}
	}
	used := make([]bool, len(refs))
	for _, r := range refs {
		if r.ClaimDigest != t.ClaimDigest || r.Relation != claims.RelationSupports || r.PaperID != t.PaperID {
			return "incompatible evidence: trace requires supporting citations from one paper"
		}
		found := false
		for i, lock := range t.CitationMatches {
			if !used[i] && strings.TrimPrefix(lock.Ref, t.PaperID+":") == r.PassageID && reflect.DeepEqual(lock.Match, r.PassageMatch) {
				used[i] = true
				found = true
				break
			}
		}
		if !found {
			return "unresolved citation " + r.PassageID
		}
		found = false
		for _, p := range t.Passages {
			m := r.PassageMatch
			if p.PassageID == r.PassageID && digestBytes([]byte(p.Text)) == r.ActualHash && m.Offsets != nil &&
				p.ParserName == m.Offsets.ParserName && p.ParserVersion == m.Offsets.ParserVersion &&
				p.Offset.Start == m.Offsets.Start-m.Start && p.Offset.End == p.Offset.Start+len(p.Text) {
				found = true
				break
			}
		}
		if !found {
			return "stale or missing passage " + r.PassageID
		}
	}
	return ""
}
