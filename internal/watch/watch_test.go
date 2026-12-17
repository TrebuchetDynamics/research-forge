package watch

import (
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/sources/core"
)

func TestWatchedSearchRefreshCreatesInboxAndRequiresPDFApproval(t *testing.T) {
	watched, err := NewWatchedSearch(Input{Name: "ap", Source: "openalex", Query: "artificial photosynthesis", Interval: "daily"})
	if err != nil {
		t.Fatalf("NewWatchedSearch: %v", err)
	}
	inbox := NewInbox()
	run := Refresh(watched, []Paper{{ID: "p1", Title: "New catalyst"}}, inbox)
	if run.WatchedName != "ap" || run.NewCount != 1 || len(inbox.List()) != 1 {
		t.Fatalf("run=%#v inbox=%#v", run, inbox.List())
	}
	if err := inbox.ApprovePDF("p1"); err != nil {
		t.Fatalf("ApprovePDF: %v", err)
	}
	if !inbox.List()[0].PDFApproved {
		t.Fatalf("approval not stored")
	}
	if event := run.ProvenanceEvent(); event.SchemaVersion != "1" || event.ID == "" || event.Timestamp == "" || event.Actor != "rforge" || event.Action != "watch.refresh" || event.Target != watched.Name || event.Outputs["newCount"] != 1 || event.Warnings == nil {
		t.Fatalf("event=%#v", event)
	}
}

func TestWatchSnapshotIdentityAndMetadata(t *testing.T) {
	record := core.SourceRecord{Source: "archive", SourceID: "17", Title: "Cells", Year: 2024,
		Identifiers: core.Identifiers{DOI: "https://doi.org/10.0000/A"},
		Metadata:    map[string]string{"authors": "A. One; B. Two", "relations": "is-version-of:10.0000/b", "version": "2"}}
	a := Snapshot(record, "page-one")
	record.Identifiers.DOI = "doi:10.0000/a"
	b := Snapshot(record, "page-two")
	if a.ID != "doi:10.0000/a" || a.ID != b.ID || a.metadataDigest() != b.metadataDigest() {
		t.Fatalf("retrieval location changed paper: %+v %+v", a, b)
	}
	if len(a.Authors) != 2 || a.Authors[1] != "B. Two" || len(a.VersionRelations) != 2 || a.VersionRelations[0] != "is-version-of:10.0000/b" || a.SourceRefs[0].RawPayloadRef != "page-one" {
		t.Fatalf("snapshot: %+v", a)
	}
	record.Identifiers.DOI = ""
	c := Snapshot(record, "page-one")
	record.Source = "other"
	if c.ID == Snapshot(record, "page-one").ID {
		t.Fatal("unscoped source ID")
	}
	record.SourceID = ""
	d := Snapshot(record, "page-one")
	record.Abstract = "different payload"
	if d.ID == Snapshot(record, "page-one").ID {
		t.Fatal("different unidentified records collapsed")
	}
}

func TestWatchStablePayload(t *testing.T) {
	r := core.SourceRecord{Source: "doaj", Title: "Solar", Metadata: map[string]string{"api_provenance": "doaj:/api/search/articles/solar"}}
	a := Snapshot(r, "first")
	r.Metadata = map[string]string{"api_provenance": "doaj:/api/search/articles/cells"}
	b := Snapshot(r, "second")
	if a.ID != b.ID || a.metadataDigest() != b.metadataDigest() {
		t.Error("query-specific provenance split one unidentified paper")
	}
	r = core.SourceRecord{Source: "crossref", SourceID: "10.0000/a", Metadata: map[string]string{"relations": "is-version-of:b; has-version:c"}}
	a = Snapshot(r, "first")
	r.Metadata = map[string]string{"relations": "has-version:c; is-version-of:b"}
	if a.metadataDigest() != Snapshot(r, "first").metadataDigest() {
		t.Error("map iteration order changed metadata digest")
	}
}

func TestWatchMalformedIdentity(t *testing.T) {
	p := Snapshot(core.SourceRecord{Source: "openalex", SourceID: "W1"}, "page")
	item := InboxItem{Paper: p, PDFApproved: true}
	if _, err := LoadInbox([]InboxItem{item, item}); err == nil {
		t.Error("accepted duplicate identity")
	}
	item.SourceID = "W2"
	if _, err := LoadInbox([]InboxItem{item}); err == nil {
		t.Error("approved W2 could be replaced by W1")
	}
	saved := WatchedSearch{Name: "solar", Source: "openalex", Query: "cells"}
	run := Refresh(saved, []Paper{p}, NewInbox())
	run.Records[0].State = "unchanged"
	if _, err := (History{run}).LastSeen(saved); err == nil {
		t.Error("accepted invalid initial observation")
	}
}

func TestWatchRevisionsAndConflicts(t *testing.T) {
	for _, kind := range []string{"revision", "conflict"} {
		t.Run(kind, func(t *testing.T) {
			saved := WatchedSearch{Name: "dust", Source: "arxiv", Query: "dust"}
			p := core.SourceRecord{Source: "arxiv", SourceID: "2501.12345", Title: "Dust", Identifiers: core.Identifiers{DOI: "10.5555/a", ArXivID: "2501.12345"}, Metadata: map[string]string{"version": "v1"}}
			inbox := NewInbox()
			first := Snapshot(p, "one")
			Refresh(saved, []Paper{first}, inbox)
			if err := inbox.ApprovePDF(first.ID); err != nil {
				t.Fatal(err)
			}
			if kind == "revision" {
				p.Metadata = map[string]string{"version": "v2"}
			} else {
				p.Identifiers.ArXivID = "2501.55555"
				p.SourceID = p.Identifiers.ArXivID
			}
			for i := 0; i < 2; i++ {
				Refresh(saved, []Paper{Snapshot(p, "two")}, inbox)
				items := inbox.List()
				if len(items) != 2 || !items[0].PDFApproved || items[1].PDFApproved || items[0].ID == items[1].ID {
					t.Fatalf("unsafe inbox: %+v", items)
				}
				if _, err := LoadInbox(items); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestWatchPartialBaseline(t *testing.T) {
	saved := WatchedSearch{Name: "dust", Source: "wigolo", Query: "dust"}
	in := NewInbox()
	paper := func(title, status string) Paper {
		return Snapshot(core.SourceRecord{Source: "wigolo", Title: title, Identifiers: core.Identifiers{DOI: "10.5555/a"}, Metadata: map[string]string{"status": status}}, "")
	}
	h := History{Refresh(saved, []Paper{paper("Dust", "ok")}, in)}
	last, err := h.LastSeen(saved)
	if err != nil {
		t.Fatal(err)
	}
	partial := Compare(saved, []Paper{paper("Dust", "partial")}, in, last)
	if partial.Records[0].State != "unchanged" {
		t.Fatal("engine status is not paper metadata")
	}
	partial = Compare(saved, []Paper{paper("New", "partial")}, in, last)
	partial.Wigolo = &core.WigoloDiagnostics{Status: "partial"}
	last, err = append(h, partial).LastSeen(saved)
	if err != nil {
		t.Fatal(err)
	}
	if Compare(saved, []Paper{paper("New", "ok")}, in, last).Records[0].State != "changed" {
		t.Fatal("partial replaced the good baseline")
	}
}

func TestWatchSeparateVersionAndMetadata(t *testing.T) {
	saved := WatchedSearch{Name: "dust", Source: "arxiv", Query: "dust"}
	paper := func(title, version string) Paper {
		return Snapshot(core.SourceRecord{Source: "arxiv", SourceID: "2501.12345", Title: title, Identifiers: core.Identifiers{ArXivID: "2501.12345"}, Metadata: map[string]string{"version": version}}, "")
	}
	h := History{Refresh(saved, []Paper{paper("Dust", "v1")}, NewInbox())}
	last, err := h.LastSeen(saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Dust", "Dust revised"} {
		current := Compare(saved, []Paper{paper(title, "v2")}, NewInbox(), last)
		got := Project([]History{append(h, current)}, nil, nil)
		want := 1
		if title != "Dust" {
			want = 2
		}
		if len(got.Changes) != want || got.Changes[0].Reason != "version_candidate" || len(got.Impacts) != 0 {
			t.Fatalf("%s: %+v", title, got)
		}
	}
}

func TestWatchDistinctProjectedRevisions(t *testing.T) {
	saved := WatchedSearch{Name: "dust", Source: "wigolo", Query: "dust"}
	in := NewInbox()
	var papers []Paper
	for _, v := range []string{"v1", "v2", "v1"} {
		papers = append(papers, Snapshot(core.SourceRecord{Source: "wigolo", SourceID: "2501.12345", Title: "Dust", Identifiers: core.Identifiers{ArXivID: "2501.12345"}, Metadata: map[string]string{"url": "https://arxiv.org/abs/2501.12345" + v}}, ""))
	}
	h := History{Refresh(saved, papers, in)}
	if len(in.List()) != 2 {
		t.Fatalf("distinct versions collapsed: %+v", in.List())
	}
	last, err := h.LastSeen(saved)
	if err != nil {
		t.Fatal(err)
	}
	if run := Compare(saved, papers, in, last); run.NewCount != 0 || run.FirstSeenCount != 0 || len(run.Records) != 2 {
		t.Fatal(run)
	}
}

func TestWatchProjectedApprovalCannotBridgeRevisions(t *testing.T) {
	saved := WatchedSearch{Name: "dust", Source: "wigolo", Query: "dust"}
	in := NewInbox()
	for i, suffix := range []string{"v1", "", "v2"} {
		p := Snapshot(core.SourceRecord{Source: "wigolo", SourceID: "2501.12345", Identifiers: core.Identifiers{ArXivID: "2501.12345"}, Metadata: map[string]string{"url": "https://arxiv.org/abs/2501.12345" + suffix}}, "")
		Refresh(saved, []Paper{p}, in)
		if i == 0 {
			if err := in.ApprovePDF(p.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	items := in.List()
	if !items[0].PDFApproved || items[0].record().Identifiers.ArXivID != "2501.12345v1" || items[len(items)-1].PDFApproved {
		t.Fatalf("approval moved: %+v", items)
	}
}
