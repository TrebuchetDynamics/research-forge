package library

import (
	"slices"
	"testing"
)

func TestResolveIdentityClustersMatchesAcrossAllSupportedIdentifiers(t *testing.T) {
	records := []PaperRecord{
		{Title: "Seed DOI", Identifiers: Identifiers{DOI: "10.1000/Shared", ZoteroItemKey: "ZOT-1"}},
		{Title: "Crossref same DOI", Identifiers: Identifiers{CrossrefID: "https://doi.org/10.1000/shared"}},
		{Title: "arXiv seed", Identifiers: Identifiers{ArXivID: "arXiv:2401.12345v2", SemanticScholarID: "S2-1", OpenAlexID: "W1"}},
		{Title: "Semantic Scholar same work", Identifiers: Identifiers{SemanticScholarID: "S2-1", OpenAlexID: "W1"}},
		{Title: "PubMed seed", Identifiers: Identifiers{PMID: "123", PMCID: "456"}},
		{Title: "PMC same work", Identifiers: Identifiers{PMCID: "PMC456"}},
		{Title: "ADS seed", Identifiers: Identifiers{ADSBibcode: "2024ApJ...123A..45S"}},
		{Title: "ADS same bibcode", Identifiers: Identifiers{ADSBibcode: "2024ApJ...123A..45S"}},
	}
	report := ResolveIdentityClusters(records)
	if report.SchemaVersion != "1" {
		t.Fatalf("schema = %q", report.SchemaVersion)
	}
	for _, want := range []string{"doi", "arxiv", "pmid", "pmcid", "openalex", "semantic_scholar", "crossref", "zotero", "ads_bibcode"} {
		if !report.SupportedIdentifiers[want] {
			t.Fatalf("supported identifiers missing %s: %#v", want, report.SupportedIdentifiers)
		}
	}
	if len(report.Clusters) != 4 {
		t.Fatalf("clusters = %#v, want 4", report.Clusters)
	}
	if !hasIdentityRule(report, "exact_doi_crossref") {
		t.Fatalf("missing DOI/Crossref explainable rule: %#v", report.Clusters)
	}
	if !hasIdentityRule(report, "exact_semantic_scholar") || !hasIdentityRule(report, "exact_openalex") {
		t.Fatalf("missing graph identifier rules: %#v", report.Clusters)
	}
	if !hasIdentityRule(report, "exact_pmcid") {
		t.Fatalf("missing PMCID rule: %#v", report.Clusters)
	}
	if !hasIdentityRule(report, "exact_ads_bibcode") {
		t.Fatalf("missing ADS bibcode rule: %#v", report.Clusters)
	}
}

func TestMergeDuplicatePreservesZoteroAndADSIdentifiers(t *testing.T) {
	left := PaperRecord{Title: "Left", Identifiers: Identifiers{DOI: "10.1000/a", ZoteroItemKey: "ZOT-1"}}
	right := PaperRecord{Title: "Right", Identifiers: Identifiers{ADSBibcode: "2024ApJ...123A..45S"}}
	merged := MergeDuplicate(left, right)
	if merged.Identifiers.ZoteroItemKey != "ZOT-1" || merged.Identifiers.ADSBibcode != "2024ApJ...123A..45S" {
		t.Fatalf("merged identifiers = %#v", merged.Identifiers)
	}
}

func hasIdentityRule(report IdentityResolutionReport, rule string) bool {
	for _, cluster := range report.Clusters {
		for _, match := range cluster.Matches {
			if match.Rule == rule {
				return true
			}
		}
	}
	return false
}

func TestReviewGroupsConservativeLinks(t *testing.T) {
	pre := PaperRecord{Title: "Fog over cold rivers", Year: 2025, Authors: []Author{{Family: "Lee", Given: "Mae"}}, Identifiers: Identifiers{ArXivID: "2501.12345v1"}}
	pub := pre
	pub.Identifiers = Identifiers{DOI: "10.1000/pub"}
	other := pub
	other.Identifiers = Identifiers{}
	other.Authors = []Author{{Family: "Lee", Given: "Tom"}}
	below := other
	below.Authors = pre.Authors
	below.Title += " long report"
	missing := below
	missing.Title = pre.Title
	missing.Year = 0
	groups := ReviewGroups([]PaperRecord{pre, pub, other, below, missing})
	if len(groups) != 5 || len(groups[0].Candidates) != 1 || groups[0].Candidates[0].MatchKind != "related" || groups[0].Candidates[0].RelatedID != groups[1].ID || len(groups[1].Candidates) != 1 {
		t.Fatalf("version and blockers: %+v", groups)
	}
	pre.SourceRefs = []SourceRef{{Metadata: map[string]string{"relations": "is-preprint-of:10.1000/pub"}}}
	pub.Identifiers.ArXivID = "2501.12345v2"
	groups = ReviewGroups([]PaperRecord{pre, pub})
	if len(groups) != 2 || len(groups[0].Candidates) != 1 || groups[0].Candidates[0].Reason != "is-preprint-of:10.1000/pub" {
		t.Fatalf("relation overrides shared ID: %+v", groups)
	}
}

func TestReviewGroupsStableFallback(t *testing.T) {
	a := PaperRecord{Title: "Rain", SourceRefs: []SourceRef{{Source: "local", RawPayloadRef: "raw/1"}}}
	b := a
	b.Title = "Corrected"
	if ReviewGroups([]PaperRecord{a})[0].ID != ReviewGroups([]PaperRecord{b})[0].ID {
		t.Fatal("source identity changed")
	}
	a.SourceRefs = nil
	b.SourceRefs = nil
	g := ReviewGroups([]PaperRecord{a, b})
	r := ReviewGroups([]PaperRecord{b, a})
	if g[0].ID == g[1].ID || g[0].ID != r[1].ID {
		t.Fatalf("fingerprints: %+v %+v", g, r)
	}
}

func TestReviewGroupsSharedDOIAndBridgeOrder(t *testing.T) {
	a := PaperRecord{Title: "Ice melt", Year: 2020, Authors: []Author{{Family: "Moon"}}, Identifiers: Identifiers{DOI: "10.1000/ice", ArXivID: "2001.12345"}}
	b := a
	b.Identifiers = Identifiers{CrossrefID: "doi:10.1000/ICE", PMID: "2"}
	if g := ReviewGroups([]PaperRecord{a, b}); len(g) != 1 || g[0].MatchKind != "exact" {
		t.Fatalf("same DOI, not separate publications: %+v", g)
	}
	c := PaperRecord{Identifiers: Identifiers{DOI: "10.1000/snow", PMID: "2"}}
	g, r := ReviewGroups([]PaperRecord{a, b, c}), ReviewGroups([]PaperRecord{c, b, a})
	if len(g) != 3 || len(r) != 3 {
		t.Fatalf("bridge: %+v %+v", g, r)
	}
	for i, row := range g {
		other := r[2-i]
		if row.ID != other.ID || row.MatchKind != "conflict" || !slices.Equal(row.Reasons, other.Reasons) {
			t.Fatalf("conflict: %+v %+v", row, other)
		}
	}
}

func TestReviewGroupsDistinctArXivVersions(t *testing.T) {
	v1 := PaperRecord{Identifiers: Identifiers{ArXivID: "arXiv:2501.12345v1"}}
	v2 := PaperRecord{Identifiers: Identifiers{ArXivID: "2501.12345v2"}}
	base := PaperRecord{Identifiers: Identifiers{ArXivID: "2501.12345"}}
	g := ReviewGroups([]PaperRecord{v1, base, v2})
	if len(g) != 3 || len(g[0].Candidates) != 1 || g[0].Candidates[0].MatchKind != "related" || g[0].Candidates[0].RelatedID != g[2].ID {
		t.Fatalf("version bridge: %+v", g)
	}
}

func TestReviewGroupsPublishedWithArXivAlias(t *testing.T) {
	pre := PaperRecord{Title: "Wind at sea", Year: 2025, Authors: []Author{{Family: "Lee"}}, Identifiers: Identifiers{ArXivID: "2501.12345"}}
	pub := pre
	pub.Identifiers.DOI = "10.1000/wind"
	pub.SourceRefs = []SourceRef{{Source: "crossref", Metadata: map[string]string{"type": "journal-article"}}}
	g := ReviewGroups([]PaperRecord{pre, pub})
	if len(g) != 2 || len(g[0].Candidates) != 1 || g[0].Candidates[0].MatchKind != "related" {
		t.Fatalf("published version with arXiv alias: %+v", g)
	}
}
