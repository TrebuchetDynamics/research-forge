package research

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
)

// SnapshotDiff describes observations, not changes to the publication record.
type SnapshotDiff struct {
	Before           snapshot   `json:"before"`
	After            snapshot   `json:"after"`
	CoverageWarnings []string   `json:"coverageWarnings"`
	Added            []workDiff `json:"added"`
	Changed          []workDiff `json:"changed"`
	Unchanged        []workDiff `json:"unchanged"`
	Unobserved       []workDiff `json:"unobserved"`
	Unresolved       []workDiff `json:"unresolved"`
}

type workDiff struct {
	ID         string                    `json:"id"`
	MatchKind  string                    `json:"matchKind"`
	Reasons    []string                  `json:"reasons"`
	Candidates []library.ReviewCandidate `json:"candidates,omitempty"`
	Before     observations              `json:"before"`
	After      observations              `json:"after"`
	Fields     []string                  `json:"fields,omitempty"`
}

type observations struct {
	Records []int               `json:"records"`
	Sources []string            `json:"sources"`
	Values  map[string][]string `json:"values"`
}

// Diff reads both batches before producing any output. ReviewGroups indexes the
// concatenation; retain every row and translate positions back to each file.
func Diff(before, after string) (SnapshotDiff, error) {
	a, err := readSnapshot(before)
	if err != nil {
		return SnapshotDiff{}, fmt.Errorf("before %q: %w", before, err)
	}
	b, err := readSnapshot(after)
	if err != nil {
		return SnapshotDiff{}, fmt.Errorf("after %q: %w", after, err)
	}
	d := SnapshotDiff{
		Before: a, After: b, CoverageWarnings: coverageWarnings(a, b),
		Added: []workDiff{}, Changed: []workDiff{}, Unchanged: []workDiff{},
		Unobserved: []workDiff{}, Unresolved: []workDiff{},
	}
	papers := slices.Concat(a.papers, b.papers)
	groups := library.ReviewGroups(papers)
	slices.SortStableFunc(groups, func(x, y library.ReviewGroup) int { return cmp.Compare(x.ID, y.ID) })
	for _, g := range groups {
		w := workDiff{ID: g.ID, MatchKind: g.MatchKind, Reasons: g.Reasons, Candidates: g.Candidates}
		for _, i := range g.RecordIndexes {
			if i < len(a.papers) {
				w.Before.add(i+1, papers[i])
			} else {
				w.After.add(i-len(a.papers)+1, papers[i])
			}
		}
		// A provider that omitted a field is not evidence that its value changed.
		for _, key := range sortedKeys(w.Before.Values) {
			if other := w.After.Values[key]; len(other) > 0 && !slices.Equal(w.Before.comparable(key), w.After.comparable(key)) {
				w.Fields = append(w.Fields, key)
			}
		}
		switch {
		case g.MatchKind == "conflict" || strings.HasPrefix(g.ID, "record:") || strings.HasPrefix(g.ID, "source:") || strings.HasPrefix(g.ID, "fingerprint:"):
			d.Unresolved = append(d.Unresolved, w)
		case len(w.Before.Records) == 0:
			d.Added = append(d.Added, w)
		case len(w.After.Records) == 0:
			d.Unobserved = append(d.Unobserved, w)
		case len(w.Fields) > 0:
			d.Changed = append(d.Changed, w)
		default:
			d.Unchanged = append(d.Unchanged, w)
		}
	}
	return d, nil
}

func distinct(values []string) []string {
	slices.Sort(values)
	return slices.Compact(values)
}

// Preserve the recorded spelling for display, not for title or name equality.
func (o observations) comparable(key string) []string {
	values := o.Values[key]
	if key != "title" && key != "authors" {
		return values
	}
	folded := make([]string, len(values))
	for i, v := range values {
		folded[i] = strings.ToLower(v)
	}
	return distinct(folded)
}

func (o *observations) add(row int, p library.PaperRecord) {
	o.Records = append(o.Records, row)
	if o.Values == nil {
		o.Values = map[string][]string{}
	}
	put := func(k, v string) {
		if v = normalizeWhitespace(v); v != "" {
			o.Values[k] = distinct(append(o.Values[k], v))
		}
	}
	ids := p.Identifiers.Normalized()
	put("doi", ids.DOI)
	put("doi", ids.CrossrefID)
	put("arxiv", ids.ArXivID)
	put("pmid", ids.PMID)
	put("pmcid", ids.PMCID)
	put("openalex", ids.OpenAlexID)
	put("semantic_scholar", ids.SemanticScholarID)
	put("ads_bibcode", ids.ADSBibcode)
	put("zotero", ids.ZoteroItemKey)
	put("title", p.Title)
	if p.Year != 0 {
		put("year", strconv.Itoa(p.Year))
	}
	var names []string
	for _, a := range p.Authors {
		names = append(names, normalizeWhitespace(a.Given+" "+a.Family))
		put("orcid", strings.TrimPrefix(a.ORCID, "https://orcid.org/"))
	}
	put("authors", strings.Join(names, "; "))
	for _, ref := range p.SourceRefs {
		if ref.Source != "" {
			o.Sources = distinct(append(o.Sources, ref.Source))
		}
		m := ref.Metadata
		if len(names) == 0 {
			put("authors", cmp.Or(m["authors"], m["authors_raw"]))
		}
		for _, date := range strings.Split(cmp.Or(m["publication_dates"], m["publication_date"], m["published_date"], m["date"]), ";") {
			put("date", date)
		}
		put("version", m["version"])
		put("content_hash", strings.ToLower(cmp.Or(m["content_hash"], m["content_sha256"], m["sha256"])))
	}
}

func coverageWarnings(a, b snapshot) []string {
	warnings := []string{}
	same := func(x, y []string) bool { return slices.Equal(distinct(slices.Clone(x)), distinct(slices.Clone(y))) }
	if !same(a.Queries, b.Queries) {
		warnings = append(warnings, "query set differs")
	}
	providers := func(s snapshot) []string {
		names := slices.Clone(s.Sources)
		for i, name := range names {
			names[i] = search.CanonicalProvider(name)
		}
		return distinct(names)
	}
	if !slices.Equal(providers(a), providers(b)) {
		warnings = append(warnings, "provider set differs")
	}
	if a.Limit != b.Limit || a.Budget != b.Budget {
		warnings = append(warnings, "search caps differ")
	}
	for i, s := range []snapshot{a, b} {
		label := []string{"before", "after"}[i]
		if s.Checksums[search.BatchStateFile] == "" {
			warnings = append(warnings, label+": no checkpoint; pair coverage unknown")
		}
		for _, pair := range s.Completed {
			if pair.Records >= s.Limit {
				warnings = append(warnings, label+": result cap reached; additional results may be missing")
				break
			}
		}
		if s.Failures+s.Skipped > 0 {
			warnings = append(warnings, label+": provider failures or skips")
		}
		if s.Pending > 0 || s.Interrupted || s.StopReason != "" && s.StopReason != "completed" {
			warnings = append(warnings, label+": incomplete search coverage")
		}
	}
	return warnings
}
