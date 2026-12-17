package watch

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/fields"
)

type Change struct {
	Source  string `json:"source"`
	EventID string `json:"eventId"`
	Reason  string `json:"reason"`
	Prior   string `json:"priorEvidenceDigest"`
	Current string `json:"currentEvidenceDigest"`
}

type Impact struct {
	ClaimID     string `json:"claimId"`
	ClaimDigest string `json:"claimDigest"`
	PassageID   string `json:"passageId,omitempty"`
	Change
}

type Report struct {
	Changes []Change `json:"changes"`
	Impacts []Impact `json:"impacts"`
}

func change(source, reason, prior, current string) Change {
	data, _ := json.Marshal([]string{source, reason, prior, current})
	return Change{Source: source, EventID: "watch:" + digest(string(data)), Reason: reason, Prior: prior, Current: current}
}

// Project compares only the latest page of each watch to its last complete
// observations. Notices and local discrepancies remain visible independently.
func Project(histories []History, notices []library.PublicationNotice, rows []claims.CoverageRow) Report {
	report := Report{Changes: []Change{}, Impacts: []Impact{}}
	seen := map[Impact]bool{}
	add := func(row claims.CoverageRow, c Change) {
		impact := Impact{ClaimID: row.ClaimID, ClaimDigest: row.ClaimDigest, PassageID: row.PassageID, Change: c}
		if !seen[impact] {
			report.Impacts = append(report.Impacts, impact)
			seen[impact] = true
		}
	}
	// Index each resolved source once, retaining every claim/passage binding.
	var records []library.PaperRecord
	bindings := map[library.Identifiers][]claims.CoverageRow{}
	byDOI := map[string][]claims.CoverageRow{}
	for _, row := range rows {
		if row.Identifier.Value == "" || row.GapReason == "ambiguous_identifier" {
			continue
		}
		ids := sourceIDs(row)
		if bindings[ids] == nil {
			records = append(records, library.PaperRecord{Identifiers: ids})
		}
		bindings[ids] = append(bindings[ids], row)
		for _, doi := range []string{ids.DOI, ids.CrossrefID} {
			if key := fields.NormalizeDOI(doi); key != "" {
				byDOI[key] = append(byDOI[key], row)
			}
		}
		if row.CitedHash != "" && row.ActualHash != "" && row.CitedHash != row.ActualHash {
			add(row, change(row.PaperID+"#"+row.PassageID, "content_changed", row.CitedHash, row.ActualHash))
		}
	}
	for _, n := range notices {
		for _, row := range byDOI[n.OriginalDOI] {
			add(row, Change{Source: "doi:" + n.OriginalDOI, EventID: n.EventID, Reason: n.Type, Prior: row.CitedHash, Current: n.EvidenceDigest})
		}
	}
	for _, h := range histories {
		if len(h) > 0 {
			report.projectPage(h, records, bindings, add)
		}
	}
	return report
}

func sourceIDs(row claims.CoverageRow) library.Identifiers {
	if row.SourceIDs != nil {
		return *row.SourceIDs
	}
	var ids library.Identifiers
	switch strings.ToLower(row.Identifier.Scheme) {
	case "doi", "crossref":
		ids.DOI = fields.NormalizeDOI(row.Identifier.Value)
	case "arxiv":
		ids.ArXivID = row.Identifier.Value
	case "openalex":
		ids.OpenAlexID = row.Identifier.Value
	case "pmid":
		ids.PMID = row.Identifier.Value
	case "pmcid":
		ids.PMCID = row.Identifier.Value
	case "semantic-scholar":
		ids.SemanticScholarID = row.Identifier.Value
	case "ads":
		ids.ADSBibcode = row.Identifier.Value
	}
	return ids
}

func (report *Report) projectPage(history History, records []library.PaperRecord, bindings map[library.Identifiers][]claims.CoverageRow, add func(claims.CoverageRow, Change)) {
	last := map[string]Observation{}
	for _, run := range history[:len(history)-1] {
		if !run.partial() {
			for _, o := range run.Records {
				last[o.RecordKey] = o
			}
		}
	}
	current := history[len(history)-1]
	page := slices.Clone(records)
	for _, o := range current.Records {
		page = append(page, o.Paper.record())
	}
	groups := library.ReviewGroups(page)
	linked := map[string][]claims.CoverageRow{}
	for _, g := range groups {
		for _, i := range g.RecordIndexes {
			if i < len(records) {
				linked[g.ID] = append(linked[g.ID], bindings[records[i].Identifiers]...)
			}
		}
	}
	for _, g := range groups {
		for _, i := range g.RecordIndexes {
			if i < len(records) {
				continue
			}
			o := current.Records[i-len(records)]
			for _, c := range o.changes(last[o.RecordKey]) {
				report.Changes = append(report.Changes, c)
				for _, row := range linked[g.ID] {
					add(row, c)
				}
			}
			for _, candidate := range g.Candidates {
				if candidate.MatchKind != "related" {
					continue
				}
				for _, row := range linked[candidate.RelatedID] {
					add(row, change(o.RecordKey, "version_candidate", row.CitedHash, o.MetadataDigest))
				}
			}
		}
	}
}

func (o Observation) changes(prev Observation) []Change {
	if o.State != "changed" {
		return nil
	}
	var changes []Change
	if !slices.Equal(prev.Paper.VersionRelations, o.Paper.VersionRelations) || prev.Paper.record().Identifiers.ArXivID != o.Paper.record().Identifiers.ArXivID {
		changes = append(changes, change(o.RecordKey, "version_candidate", prev.MetadataDigest, o.MetadataDigest))
	}
	if len(changes) == 0 || prev.Paper.withoutVersion() != o.Paper.withoutVersion() {
		changes = append(changes, change(o.RecordKey, "metadata_changed", prev.MetadataDigest, o.MetadataDigest))
	}
	return changes
}

// Do not label a version-only change as a second metadata edit.
func (p Paper) withoutVersion() string {
	p.VersionRelations = nil
	p.SourceRefs = slices.Clone(p.SourceRefs)
	for i, ref := range p.SourceRefs {
		m := maps.Clone(ref.Metadata)
		delete(m, "relations")
		delete(m, "version")
		if p.Source == "wigolo" && p.Identifiers.ArXivID != "" {
			delete(m, "url")
		}
		p.SourceRefs[i].Metadata = m
	}
	return p.metadataDigest()
}
