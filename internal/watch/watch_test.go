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
