package watch

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/core"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/fields"
)

type Input struct {
	Name     string
	Source   string
	Query    string
	Interval string
}
type WatchedSearch struct {
	Name     string
	Source   string
	Query    string
	Interval string
}

func NewWatchedSearch(input Input) (WatchedSearch, error) {
	if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.Query) == "" {
		return WatchedSearch{}, fmt.Errorf("watched search name and query are required")
	}
	return WatchedSearch{Name: input.Name, Source: input.Source, Query: input.Query, Interval: input.Interval}, nil
}

func digest(data string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(data))) }

func (w WatchedSearch) Key() string {
	return digest(w.Name + "\x00" + w.Source + "\x00" + digest(w.Query))
}

// Paper is a local snapshot, not a library inclusion or a download request.
type Paper struct {
	ID               string
	Title            string
	Source           string
	SourceID         string
	Identifiers      core.Identifiers
	SourceRefs       []library.SourceRef
	Authors          []string
	Year             int
	VersionRelations []string
	ReviewStatus     string `json:",omitempty"`
}

func Snapshot(record core.SourceRecord, rawRef string) Paper {
	record.Identifiers.DOI = fields.NormalizeDOI(record.Identifiers.DOI)
	p := Paper{
		Source: record.Source, SourceID: strings.TrimSpace(record.SourceID),
		Title: record.Title, Year: record.Year, Identifiers: record.Identifiers,
		SourceRefs: []library.SourceRef{{Source: record.Source, RawPayloadRef: rawRef, Metadata: record.Metadata}},
		Authors:    []string{}, VersionRelations: []string{},
	}
	for _, key := range []string{"authors", "authors_raw"} {
		if value := record.Metadata[key]; value != "" {
			p.Authors = strings.Split(value, "; ")
			break
		}
	}
	if value := record.Metadata["relations"]; value != "" {
		p.VersionRelations = strings.Split(value, "; ")
	}
	if version := record.Metadata["version"]; version != "" {
		p.VersionRelations = append(p.VersionRelations, "version:"+version)
	}
	switch {
	case p.Identifiers.DOI != "":
		p.ID = "doi:" + p.Identifiers.DOI
	case p.SourceID != "":
		p.ID = p.Source + ":" + p.SourceID
	default:
		// Hash the individual payload, not the query, result position or retrieval time.
		payload, _ := json.Marshal(record)
		p.ID = "review:" + p.Source + ":" + digest(string(payload))
		p.ReviewStatus = "needs_review"
	}
	return p
}

func (p Paper) metadataDigest() string {
	// A connector may change its page URL or date window on every request.
	p.SourceRefs = slices.Clone(p.SourceRefs)
	for i := range p.SourceRefs {
		p.SourceRefs[i].RawPayloadRef = ""
		p.SourceRefs[i].RetrievedAt = ""
	}
	data, _ := json.Marshal(p)
	return digest(string(data))
}

type InboxItem struct {
	Paper
	PDFApproved bool
}
type Inbox struct{ items []InboxItem }

func LoadInbox(items []InboxItem) (*Inbox, error) {
	for i, item := range items {
		if strings.TrimSpace(item.ID) == "" {
			return nil, fmt.Errorf("inbox item %d has no ID", i+1)
		}
		if item.Source == "" {
			items[i].ReviewStatus = "legacy_unverified"
		}
	}
	return &Inbox{items: items}, nil
}

func NewInbox() *Inbox             { return &Inbox{} }
func (i *Inbox) Add(p Paper)       { i.items = append(i.items, InboxItem{Paper: p}) }
func (i *Inbox) List() []InboxItem { return append([]InboxItem{}, i.items...) }
func (i *Inbox) ApprovePDF(id string) error {
	for idx := range i.items {
		if i.items[idx].ID == id {
			i.items[idx].PDFApproved = true
			return nil
		}
	}
	return fmt.Errorf("paper not found")
}

type Observation struct {
	RecordKey      string
	Paper          Paper
	MetadataDigest string
	State          string
	InboxAdded     bool
}

type RefreshRun struct {
	SchemaVersion  string
	WatchedName    string
	WatchKey       string
	Source         string
	QueryDigest    string
	RunID          string
	Timestamp      string
	NewCount       int
	FirstSeenCount int
	Records        []Observation
}

type History []RefreshRun

// LastSeen retains the most recent observation even if a paper drops out of a page.
func (history History) LastSeen(search WatchedSearch) (map[string]string, error) {
	seen := map[string]string{}
	ids := map[string]bool{}
	for _, run := range history {
		if run.SchemaVersion != "1" || run.WatchKey != search.Key() ||
			run.WatchedName != search.Name || run.Source != search.Source || run.QueryDigest != digest(search.Query) ||
			run.RunID == "" || ids[run.RunID] || run.Records == nil {
			return nil, fmt.Errorf("invalid watch history for %q", search.Name)
		}
		ids[run.RunID] = true
		for _, obs := range run.Records {
			if obs.RecordKey == "" || obs.RecordKey != obs.Paper.ID || obs.MetadataDigest != obs.Paper.metadataDigest() {
				return nil, fmt.Errorf("invalid observation in %s", run.RunID)
			}
			seen[obs.RecordKey] = obs.MetadataDigest
		}
	}
	return seen, nil
}

func Refresh(search WatchedSearch, papers []Paper, inbox *Inbox) RefreshRun {
	return Compare(search, papers, inbox, nil)
}

func NewRun(search WatchedSearch) RefreshRun {
	return RefreshRun{
		SchemaVersion: "1", WatchedName: search.Name, WatchKey: search.Key(),
		Source: search.Source, QueryDigest: digest(search.Query),
		RunID: "watch_" + rand.Text(), Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Records: []Observation{},
	}
}

func Compare(search WatchedSearch, papers []Paper, inbox *Inbox, last map[string]string) RefreshRun {
	run := NewRun(search)
	index := map[string]int{}
	for i, item := range inbox.items {
		if item.ReviewStatus != "legacy_unverified" {
			index[item.ID] = i
		}
	}
	observed := map[string]bool{}
	for _, p := range papers {
		if observed[p.ID] {
			continue
		}
		observed[p.ID] = true
		obs := Observation{RecordKey: p.ID, Paper: p, MetadataDigest: p.metadataDigest(), State: "new"}
		if previous, ok := last[p.ID]; !ok {
			run.FirstSeenCount++
		} else if previous == obs.MetadataDigest {
			obs.State = "unchanged"
		} else {
			obs.State = "changed"
		}
		if i, ok := index[p.ID]; ok {
			inbox.items[i].Paper = p
		} else {
			inbox.Add(p)
			obs.InboxAdded = true
			run.NewCount++
		}
		run.Records = append(run.Records, obs)
	}
	return run
}

func (r RefreshRun) ProvenanceEvent() provenance.Event {
	return provenance.Event{
		SchemaVersion: "1", ID: "evt_" + r.RunID, RunID: r.RunID, Timestamp: r.Timestamp,
		Actor: "rforge", Action: "watch.refresh", Target: r.WatchedName,
		Inputs:  map[string]any{"watch": r.WatchedName, "watchKey": r.WatchKey, "source": r.Source, "queryDigest": r.QueryDigest},
		Outputs: map[string]any{"newCount": r.NewCount, "firstSeenCount": r.FirstSeenCount}, Warnings: []string{},
	}
}
