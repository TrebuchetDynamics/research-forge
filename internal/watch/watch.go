package watch

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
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
	if record.Source == "wigolo" {
		record.Metadata = maps.Clone(record.Metadata)
		delete(record.Metadata, "status")
	}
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
		// Crossref flattens a map, so relation order can vary between calls.
		p.VersionRelations = strings.Split(value, "; ")
		slices.Sort(p.VersionRelations)
		record.Metadata = maps.Clone(record.Metadata)
		record.Metadata["relations"] = strings.Join(p.VersionRelations, "; ")
		p.SourceRefs[0].Metadata = record.Metadata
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
		record.Metadata = paperMetadata(record.Metadata)
		payload, _ := json.Marshal(record)
		p.ID = "review:" + p.Source + ":" + digest(string(payload))
		p.ReviewStatus = "needs_review"
	}
	return p
}

// CORE and DOAJ include the request URL in the metadata as well as RawRef.
func paperMetadata(m map[string]string) map[string]string {
	if _, ok := m["api_provenance"]; ok {
		m = maps.Clone(m)
		delete(m, "api_provenance")
	}
	return m
}

func (p Paper) metadataDigest() string {
	// A connector may change its page URL or date window on every request.
	p.SourceRefs = slices.Clone(p.SourceRefs)
	for i := range p.SourceRefs {
		p.SourceRefs[i].RawPayloadRef = ""
		p.SourceRefs[i].RetrievedAt = ""
		p.SourceRefs[i].Metadata = paperMetadata(p.SourceRefs[i].Metadata)
	}
	data, _ := json.Marshal(p)
	return digest(string(data))
}

type InboxItem struct {
	Paper
	PDFApproved bool
	Topics      []string `json:",omitempty"`
}
type Inbox struct{ items []InboxItem }

func (p Paper) validIdentity() bool {
	if p.Source == "" {
		return false
	}
	if p.ReviewStatus == "needs_review" && p.ID == p.conflictID() {
		return true
	}
	if doi := fields.NormalizeDOI(p.Identifiers.DOI); doi != "" {
		return p.ID == "doi:"+doi
	}
	if id := strings.TrimSpace(p.SourceID); id != "" {
		return p.ID == p.Source+":"+id
	}
	key, ok := strings.CutPrefix(p.ID, "review:"+p.Source+":")
	return ok && len(key) == sha256.Size*2 && p.ReviewStatus == "needs_review"
}

func LoadInbox(items []InboxItem) (*Inbox, error) {
	seen := map[string]bool{}
	for i, item := range items {
		if strings.TrimSpace(item.ID) == "" {
			return nil, fmt.Errorf("inbox item %d has no ID", i+1)
		}
		if item.Source == "" {
			items[i].ReviewStatus = "legacy_unverified"
			continue
		}
		if !item.validIdentity() || seen[item.ID] {
			return nil, fmt.Errorf("invalid or duplicate inbox identity at item %d", i+1)
		}
		seen[item.ID] = true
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
	Wigolo         *core.WigoloDiagnostics `json:",omitempty"`
	NoticeCoverage string                  `json:",omitempty"`
	NoticeReview   []string                `json:",omitempty"`
}

type History []RefreshRun

func observationState(last map[string]string, key, digest string) string {
	previous, ok := last[key]
	if !ok {
		return "new"
	}
	if previous == digest {
		return "unchanged"
	}
	return "changed"
}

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
		observed := map[string]bool{}
		first, added := 0, 0
		for _, obs := range run.Records {
			if observed[obs.RecordKey] || !obs.Paper.validIdentity() || obs.RecordKey != obs.Paper.ID ||
				obs.MetadataDigest != obs.Paper.metadataDigest() ||
				obs.State != observationState(seen, obs.RecordKey, obs.MetadataDigest) {
				return nil, fmt.Errorf("invalid observation in %s", run.RunID)
			}
			observed[obs.RecordKey] = true
			if obs.State == "new" {
				first++
			}
			if obs.InboxAdded {
				added++
			}
			if !run.partial() {
				seen[obs.RecordKey] = obs.MetadataDigest
			}
		}
		if first != run.FirstSeenCount || added != run.NewCount {
			return nil, fmt.Errorf("invalid counts in %s", run.RunID)
		}
	}
	return seen, nil
}

func (r RefreshRun) partial() bool { return r.Wigolo != nil && r.Wigolo.Status == "partial" }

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
	papers = slices.Clone(papers)
	matches := inbox.matches(papers)
	observed := map[string]bool{}
	for j, p := range papers {
		if observed[p.ID] {
			continue
		}
		observed[p.ID] = true
		obs := Observation{RecordKey: p.ID, Paper: p, MetadataDigest: p.metadataDigest()}
		obs.State = observationState(last, p.ID, obs.MetadataDigest)
		if obs.State == "new" {
			run.FirstSeenCount++
		}
		if inbox.observe(p, matches[j], search.Name) {
			obs.InboxAdded = true
			run.NewCount++
		}
		run.Records = append(run.Records, obs)
	}
	return run
}

func (r RefreshRun) ProvenanceEvent() provenance.Event {
	outputs := map[string]any{"newCount": r.NewCount, "firstSeenCount": r.FirstSeenCount, "noticeCoverage": r.NoticeCoverage}
	if r.Wigolo != nil {
		outputs["wigolo"] = r.Wigolo
	}
	return provenance.Event{
		SchemaVersion: "1", ID: "evt_" + r.RunID, RunID: r.RunID, Timestamp: r.Timestamp,
		Actor: "rforge", Action: "watch.refresh", Target: r.WatchedName,
		Inputs:  map[string]any{"watch": r.WatchedName, "watchKey": r.WatchKey, "source": r.Source, "queryDigest": r.QueryDigest},
		Outputs: outputs, Warnings: append([]string{}, r.NoticeReview...),
	}
}
