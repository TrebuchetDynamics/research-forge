package watch

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
)

// record restores explicit revisions before grouping. Both paper connectors
// strip the arXiv suffix from their normalized identifier.
func (p Paper) record() library.PaperRecord {
	ids := p.Identifiers
	arxiv := ids.ArXivID
	if arxiv != "" {
		arxiv += strings.TrimPrefix(p.version(), "version:")
	}
	return library.PaperRecord{Title: p.Title, Year: p.Year, SourceRefs: p.SourceRefs, Identifiers: library.Identifiers{
		DOI: ids.DOI, ArXivID: arxiv, OpenAlexID: ids.OpenAlexID, PMID: ids.PMID,
		PMCID: ids.PMCID, CrossrefID: ids.CrossrefID, SemanticScholarID: ids.SemanticScholarID, ADSBibcode: ids.ADSBibcode,
	}}
}

// A conflict may share the normal DOI key. Give the separate inbox entry
// a stable identity independent of its title and retrieval time.
func (p Paper) conflictID() string {
	data, _ := json.Marshal([]any{p.Source, p.SourceID, p.record().Identifiers, p.version()})
	return "conflict:" + digest(string(data))
}

func (p Paper) version() string {
	for _, v := range p.VersionRelations {
		if strings.HasPrefix(v, "version:") {
			return v
		}
	}
	// A projected revision is present only in the validated hit URL. Use it
	// for inbox matching too, so an unversioned hit cannot carry approval
	// from one revision to the next.
	if id := p.Identifiers.ArXivID; id != "" {
		for _, ref := range p.SourceRefs {
			if ref.Source != "wigolo" {
				continue
			}
			u, err := url.Parse(ref.Metadata["url"])
			if err == nil {
				if suffix, ok := strings.CutPrefix(u.Path, "/abs/"+id+"v"); ok {
					return "version:v" + suffix
				}
			}
		}
	}
	return ""
}

// Match the entire page together so conflicting bridges cannot be accepted
// just because one provider happened to arrive first.
func (in *Inbox) matches(papers []Paper) []int {
	records := make([]library.PaperRecord, 0, len(in.items)+len(papers))
	existing := map[string]int{}
	for i, item := range in.items {
		records = append(records, item.record())
		if item.ReviewStatus != "legacy_unverified" {
			existing[item.ID] = i
			existing[item.conflictID()] = i
		}
	}
	matches := make([]int, len(papers))
	count := map[string]int{}
	for j, p := range papers {
		count[p.ID]++
		records = append(records, p.record())
		matches[j] = -1
		if i, ok := existing[p.conflictID()]; ok {
			matches[j] = i
		} else if i, ok := existing[p.ID]; ok && in.items[i].version() == p.version() {
			matches[j] = i
		}
	}
	for _, g := range library.ReviewGroups(records) {
		i := g.RecordIndexes[0]
		switch g.MatchKind {
		case "conflict":
			if i >= len(in.items) {
				j := i - len(in.items)
				if count[papers[j].ID] > 1 {
					papers[j].ID = papers[j].conflictID()
					papers[j].ReviewStatus = "needs_review"
				}
				matches[j] = -1
				if prior, ok := existing[papers[j].conflictID()]; ok {
					matches[j] = prior
				}
			}
		case "exact":
			if i >= len(in.items) || g.RecordIndexes[1] < len(in.items) {
				continue
			}
			for _, k := range g.RecordIndexes[1:] {
				j := k - len(in.items)
				if in.items[i].version() == papers[j].version() || records[i].Identifiers.ArXivID == records[k].Identifiers.ArXivID && records[k].Identifiers.ArXivID != "" {
					matches[j] = i
				}
			}
		}
	}
	return matches
}

func (in *Inbox) observe(p Paper, i int, topic string) bool {
	added := i < 0
	if added {
		for _, prior := range in.items {
			if prior.ID == p.ID {
				p.ID = p.conflictID()
				p.ReviewStatus = "needs_review"
				break
			}
		}
		i = len(in.items)
		in.Add(p)
	}
	item := &in.items[i]
	if !slices.Contains(item.Topics, topic) {
		item.Topics = append(item.Topics, topic)
	}
	if added {
		return true
	}
	// Keep the richer direct paper when a projected hit supplies another origin.
	if p.Source == "wigolo" && item.Source != "wigolo" {
		item.SourceRefs = mergeRefs(item.SourceRefs, p.SourceRefs)
		return false
	}
	if strings.HasPrefix(item.ID, "conflict:") {
		p.ID = item.ID
		p.ReviewStatus = "needs_review"
	}
	p.SourceRefs = mergeRefs(item.SourceRefs, p.SourceRefs)
	item.Paper = p
	return false
}

func mergeRefs(old, current []library.SourceRef) []library.SourceRef {
	refs := slices.Clone(old)
	for _, ref := range current {
		i := slices.IndexFunc(refs, func(r library.SourceRef) bool { return r.Source == ref.Source })
		if i < 0 {
			refs = append(refs, ref)
		} else {
			refs[i] = ref
		}
	}
	return refs
}
