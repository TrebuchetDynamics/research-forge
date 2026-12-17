package library

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

type IdentityResolutionReport struct {
	SchemaVersion        string            `json:"schemaVersion"`
	SupportedIdentifiers map[string]bool   `json:"supportedIdentifiers"`
	Clusters             []IdentityCluster `json:"clusters"`
}

type IdentityCluster struct {
	ID            string            `json:"id"`
	RecordIndexes []int             `json:"recordIndexes"`
	Identifiers   map[string]string `json:"identifiers"`
	Matches       []IdentityMatch   `json:"matches"`
}

type IdentityMatch struct {
	LeftIndex   int     `json:"leftIndex"`
	RightIndex  int     `json:"rightIndex"`
	Rule        string  `json:"rule"`
	Identifier  string  `json:"identifier"`
	Value       string  `json:"value"`
	Confidence  float64 `json:"confidence"`
	Explanation string  `json:"explanation"`
}

func ResolveIdentityClusters(records []PaperRecord) IdentityResolutionReport {
	dsu := newIdentityDSU(len(records))
	matches := []IdentityMatch{}
	byIdentifier := map[string]int{}
	for i, record := range records {
		for _, candidate := range identityCandidates(record) {
			key := candidate.identifier + ":" + candidate.value
			if first, ok := byIdentifier[key]; ok {
				dsu.union(first, i)
				matches = append(matches, IdentityMatch{LeftIndex: first, RightIndex: i, Rule: candidate.rule, Identifier: candidate.identifier, Value: candidate.value, Confidence: candidate.confidence, Explanation: candidate.explanation})
			} else {
				byIdentifier[key] = i
			}
		}
	}
	clustersByRoot := map[int]*IdentityCluster{}
	for i, record := range records {
		root := dsu.find(i)
		cluster, ok := clustersByRoot[root]
		if !ok {
			cluster = &IdentityCluster{ID: "identity-cluster-" + intString(len(clustersByRoot)+1), Identifiers: map[string]string{}}
			clustersByRoot[root] = cluster
		}
		cluster.RecordIndexes = append(cluster.RecordIndexes, i)
		for _, candidate := range identityCandidates(record) {
			if cluster.Identifiers[candidate.identifier] == "" {
				cluster.Identifiers[candidate.identifier] = candidate.value
			}
		}
	}
	for _, match := range matches {
		root := dsu.find(match.LeftIndex)
		clustersByRoot[root].Matches = append(clustersByRoot[root].Matches, match)
	}
	clusters := []IdentityCluster{}
	for _, cluster := range clustersByRoot {
		if len(cluster.RecordIndexes) > 1 {
			clusters = append(clusters, *cluster)
		}
	}
	return IdentityResolutionReport{SchemaVersion: "1", SupportedIdentifiers: supportedIdentityIdentifiers(), Clusters: clusters}
}

func supportedIdentityIdentifiers() map[string]bool {
	return map[string]bool{"doi": true, "arxiv": true, "pmid": true, "pmcid": true, "openalex": true, "semantic_scholar": true, "crossref": true, "zotero": true, "ads_bibcode": true}
}

type identityCandidate struct {
	identifier, value, rule, explanation string
	confidence                           float64
}

func identityCandidates(record PaperRecord) []identityCandidate {
	ids := normalizeIdentifiers(record.Identifiers)
	out := []identityCandidate{}
	add := func(identifier, value, rule, explanation string, confidence float64) {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, identityCandidate{identifier: identifier, value: value, rule: rule, explanation: explanation, confidence: confidence})
		}
	}
	add("doi", ids.DOI, "exact_doi", "normalized DOI values are identical", 1)
	add("doi", ids.CrossrefID, "exact_doi_crossref", "Crossref work ID normalizes to the same DOI namespace", 1)
	add("crossref", ids.CrossrefID, "exact_crossref", "Crossref work IDs are identical", 1)
	add("arxiv", normalizeArXivDuplicateID(ids.ArXivID), "exact_arxiv", "arXiv IDs match after version suffix removal", .95)
	add("pmid", ids.PMID, "exact_pmid", "PMID values are identical", .98)
	add("pmcid", ids.PMCID, "exact_pmcid", "PMCID values are identical after PMC prefix normalization", .98)
	add("openalex", ids.OpenAlexID, "exact_openalex", "OpenAlex work IDs are identical", .98)
	add("semantic_scholar", ids.SemanticScholarID, "exact_semantic_scholar", "Semantic Scholar paper IDs are identical", .98)
	add("zotero", ids.ZoteroItemKey, "exact_zotero", "Zotero item keys are identical", .9)
	add("ads_bibcode", ids.ADSBibcode, "exact_ads_bibcode", "NASA ADS bibcodes are identical", .98)
	for _, ref := range record.SourceRefs {
		if ref.Metadata == nil {
			continue
		}
		add("zotero", firstNonEmpty(ref.Metadata["zotero_item_key"], ref.Metadata["zotero_rdf_id"], ref.Metadata["csl_id"]), "exact_zotero", "Zotero source metadata keys are identical", .9)
		add("ads_bibcode", firstNonEmpty(ref.Metadata["ads_bibcode"], ref.Metadata["bibcode"]), "exact_ads_bibcode", "ADS bibcode source metadata is identical", .98)
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

type identityDSU struct{ parent []int }

func newIdentityDSU(n int) *identityDSU {
	p := make([]int, n)
	for i := range p {
		p[i] = i
	}
	return &identityDSU{parent: p}
}
func (d *identityDSU) find(x int) int {
	if d.parent[x] != x {
		d.parent[x] = d.find(d.parent[x])
	}
	return d.parent[x]
}
func (d *identityDSU) union(a, b int) {
	ra, rb := d.find(a), d.find(b)
	if ra != rb {
		d.parent[rb] = ra
	}
}

func intString(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// ReviewGroup retains input positions and provenance, including repeated refs.
type ReviewGroup struct {
	ID            string            `json:"id"`
	RecordIndexes []int             `json:"recordIndexes"`
	SourceRefs    []SourceRef       `json:"sourceRefs"`
	MatchKind     string            `json:"matchKind"`
	Reasons       []string          `json:"reasons"`
	Candidates    []ReviewCandidate `json:"candidates,omitempty"`
}

// ReviewCandidate describes a link, never an instruction to merge.
type ReviewCandidate struct {
	priority      int
	RelatedID     string  `json:"relatedId"`
	MatchKind     string  `json:"matchKind"`
	Reason        string  `json:"reason"`
	TitleJaccard  float64 `json:"titleJaccard"`
	AuthorOverlap float64 `json:"authorOverlap"`
}

type reviewPair struct{ left, right int }

// ReviewGroups validates whole connected components before accepting any exact
// match. Rejecting only the last edge of a conflicting bridge is order-dependent.
func ReviewGroups(records []PaperRecord) []ReviewGroup {
	dsu := newIdentityDSU(len(records))
	byKey := map[string][]int{}
	keys := make([][]string, len(records))
	for i, p := range records {
		for _, id := range identityCandidates(p) {
			key := id.identifier + ":" + id.value
			prior := byKey[key]
			if len(prior) > 0 {
				if prior[len(prior)-1] == i {
					continue
				}
				dsu.union(prior[0], i)
			}
			byKey[key] = append(prior, i)
			keys[i] = append(keys[i], key)
		}
	}
	components := map[int][]int{}
	for i := range records {
		root := dsu.find(i)
		components[root] = append(components[root], i)
	}
	links := reviewLinks(records, byKey)
	versions := map[int]bool{}
	for pair, c := range links {
		if c.MatchKind == "related" && dsu.find(pair.left) == dsu.find(pair.right) {
			versions[dsu.find(pair.left)] = true
		}
	}
	groups := []ReviewGroup{}
	for root, members := range components {
		reasons, conflict := reviewReasons(members, keys, byKey)
		if versions[root] {
			reasons = append(reasons, "distinct publication versions")
		}
		if conflict || versions[root] {
			for _, i := range members {
				groups = append(groups, ReviewGroup{RecordIndexes: []int{i}, MatchKind: "conflict", Reasons: reasons})
			}
		} else if len(members) > 1 {
			groups = append(groups, ReviewGroup{RecordIndexes: members, MatchKind: "exact", Reasons: reasons})
		} else {
			groups = append(groups, ReviewGroup{RecordIndexes: members, MatchKind: "single", Reasons: []string{"no shared strong identifier"}})
		}
	}
	slices.SortFunc(groups, func(a, b ReviewGroup) int { return cmp.Compare(a.RecordIndexes[0], b.RecordIndexes[0]) })
	groupOf := make([]int, len(records))
	used := map[string][]int{}
	for i := range groups {
		g := &groups[i]
		var doi string
		for _, j := range g.RecordIndexes {
			groupOf[j] = i
			for _, key := range keys[j] {
				if g.ID == "" || key < g.ID {
					g.ID = key
				}
				if strings.HasPrefix(key, "doi:") && (doi == "" || key < doi) {
					doi = key
				}
			}
			g.SourceRefs = append(g.SourceRefs, records[j].SourceRefs...)
		}
		// Prefer the common DOI namespace over provider-specific aliases.
		if doi != "" {
			g.ID = doi
		}
		if g.ID == "" {
			g.ID = reviewFallback(records[g.RecordIndexes[0]])
		}
		used[g.ID] = append(used[g.ID], i)
	}
	// A raw response can contain several records, and conflicting rows can
	// share an identifier. Disambiguate with content, not the row number.
	for _, indexes := range used {
		if len(indexes) > 1 {
			for _, i := range indexes {
				groups[i].ID += ":" + recordFingerprint(records[groups[i].RecordIndexes[0]])
			}
		}
	}
	for pair, c := range links {
		a, b := groupOf[pair.left], groupOf[pair.right]
		if a == b {
			continue
		}
		c.RelatedID = groups[b].ID
		groups[a].Candidates = append(groups[a].Candidates, c)
		c.RelatedID = groups[a].ID
		groups[b].Candidates = append(groups[b].Candidates, c)
	}
	for i := range groups {
		cs := groups[i].Candidates
		slices.SortFunc(cs, func(a, b ReviewCandidate) int {
			// Prefer explicit relations over inferred versions and title matches.
			return cmp.Or(
				cmp.Compare(a.RelatedID, b.RelatedID), cmp.Compare(b.priority, a.priority),
				cmp.Compare(b.TitleJaccard, a.TitleJaccard), cmp.Compare(b.AuthorOverlap, a.AuthorOverlap),
				cmp.Compare(a.Reason, b.Reason),
			)
		})
		groups[i].Candidates = slices.CompactFunc(cs, func(a, b ReviewCandidate) bool { return a.RelatedID == b.RelatedID })
	}
	return groups
}

func reviewReasons(members []int, keys [][]string, byKey map[string][]int) ([]string, bool) {
	seen := map[string]string{}
	var reasons []string
	conflict := false
	for _, i := range members {
		for _, key := range keys[i] {
			name, value, _ := strings.Cut(key, ":")
			if prev := seen[name]; prev != "" && prev != value {
				conflict = true
				reasons = append(reasons, "conflicting "+name)
			}
			seen[name] = value
			if len(byKey[key]) > 1 {
				reasons = append(reasons, "exact_"+name+": "+value)
			}
		}
	}
	slices.Sort(reasons)
	return slices.Compact(reasons), conflict
}

func recordFingerprint(p PaperRecord) string {
	data, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func reviewFallback(p PaperRecord) string {
	if p.RecordID != "" {
		return "record:" + p.RecordID
	}
	var refs []string
	for _, ref := range p.SourceRefs {
		if id := firstNonEmpty(ref.Metadata["source_id"], ref.RawPayloadRef); id != "" {
			refs = append(refs, ref.Source+":"+id)
		}
	}
	if len(refs) > 0 {
		return "source:" + slices.Min(refs)
	}
	return "fingerprint:" + recordFingerprint(p)
}

func reviewLinks(records []PaperRecord, byKey map[string][]int) map[reviewPair]ReviewCandidate {
	links := map[reviewPair]ReviewCandidate{}
	type block struct {
		year   int
		family string
	}
	blocks := map[block][]int{}
	for i, p := range records {
		key := block{p.Year, firstAuthorFamily(p)}
		if key.year <= 0 || key.family == "" {
			continue
		}
		for _, j := range blocks[key] {
			q := records[j]
			c := reviewScores(p, q)
			if c.TitleJaccard < .8 || c.AuthorOverlap == 0 {
				continue
			}
			c.MatchKind = "review"
			c.Reason = "same year and first author; title Jaccard >= 0.8 and shared author"
			pDOI, qDOI := reviewDOI(p), reviewDOI(q)
			if pDOI != qDOI && isPreprint(p) != isPreprint(q) {
				published := pDOI
				if isPreprint(p) {
					published = qDOI
				}
				if published != "" {
					c.priority = 1
					c.MatchKind = "related"
					c.Reason = "possible preprint and publication: " + c.Reason
				}
			}
			links[reviewPair{j, i}] = c
		}
		blocks[key] = append(blocks[key], i)
	}
	// The legacy exact key strips arXiv suffixes. Two explicit revisions
	// are related, not equivalent, even through an unversioned bridge.
	for key, members := range byKey {
		base, ok := strings.CutPrefix(key, "arxiv:")
		if !ok || len(members) < 2 {
			continue
		}
		versions := map[string][]int{}
		for _, i := range members {
			id := normalizeIdentifiers(records[i].Identifiers).ArXivID
			if id == base {
				continue
			}
			for other, prior := range versions {
				if other == id {
					continue
				}
				for _, j := range prior {
					c := reviewScores(records[i], records[j])
					c.MatchKind = "related"
					c.priority = 1
					c.Reason = "distinct arXiv revisions: " + min(id, other) + " and " + max(id, other)
					links[reviewPair{j, i}] = c
				}
			}
			versions[id] = append(versions[id], i)
		}
	}
	// Crossref relations are stronger evidence than inferred similarity and
	// don't require matching titles, years or author lists.
	for i, p := range records {
		for _, ref := range p.SourceRefs {
			for _, rel := range strings.Split(ref.Metadata["relations"], ";") {
				name, target, _ := strings.Cut(strings.TrimSpace(rel), ":")
				switch name {
				case "is-preprint-of", "has-preprint", "is-version-of", "has-version", "is-new-version-of", "is-previous-version-of":
				default:
					continue
				}
				doi := normalizeDOI(target)
				for _, j := range byKey["doi:"+doi] {
					if i == j {
						continue
					}
					pair := reviewPair{min(i, j), max(i, j)}
					reason := name + ":" + doi
					if old := links[pair]; old.priority == 2 && old.Reason < reason {
						continue
					}
					c := reviewScores(p, records[j])
					c.MatchKind = "related"
					c.priority = 2
					c.Reason = reason
					links[pair] = c
				}
			}
		}
	}
	return links
}

func reviewDOI(p PaperRecord) string {
	return normalizeDOI(firstNonEmpty(p.Identifiers.DOI, p.Identifiers.CrossrefID))
}

func isPreprint(p PaperRecord) bool {
	// Published records can carry an arXiv alias as well as a DOI.
	preprint := strings.TrimSpace(p.Identifiers.ArXivID) != ""
	for _, r := range p.SourceRefs {
		switch strings.ToLower(r.Source) {
		case "arxiv", "biorxiv", "medrxiv":
			preprint = true
		}
		switch r.Metadata["type"] {
		case "posted-content", "preprint":
			preprint = true
		case "journal-article", "proceedings-article":
			return false
		}
	}
	return preprint
}

func reviewScores(a, b PaperRecord) ReviewCandidate {
	tokens := func(title string) map[string]bool {
		set := map[string]bool{}
		for _, s := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			set[s] = true
		}
		return set
	}
	authors := func(p PaperRecord) map[string]bool {
		set := map[string]bool{}
		for _, a := range p.Authors {
			name := strings.ToLower(strings.Join(strings.Fields(a.Given+" "+a.Family), " "))
			if name != "" {
				set[name] = true
			}
		}
		return set
	}
	overlap := func(x, y map[string]bool) float64 {
		n := 0
		for k := range x {
			if y[k] {
				n++
			}
		}
		if n == 0 {
			return 0
		}
		return float64(n) / float64(len(x)+len(y)-n)
	}
	return ReviewCandidate{TitleJaccard: overlap(tokens(a.Title), tokens(b.Title)), AuthorOverlap: overlap(authors(a), authors(b))}
}
