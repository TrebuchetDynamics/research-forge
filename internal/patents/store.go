package patents

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
)

const storePath = "data/patents.json"

// ImportSummary reports publication-level deduplication, not patent-family counts.
type ImportSummary struct {
	Imported   int    `json:"imported"`
	Duplicates int    `json:"duplicates"`
	Total      int    `json:"total"`
	RawRef     string `json:"raw_ref"`
}

// List reads patents without creating a store or modifying the paper library.
func List(projectPath string) ([]Record, error) {
	data, err := filetxn.ReadRegular(filepath.Join(projectPath, storePath))
	if os.IsNotExist(err) {
		return []Record{}, nil
	}
	if err != nil {
		return nil, err
	}
	var records []Record
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&records); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing patent store data")
	}
	if records == nil {
		return nil, fmt.Errorf("patent store must be an array")
	}
	seen := map[string]bool{}
	for _, record := range records {
		if err := validateRecord(record); err != nil {
			return nil, err
		}
		if seen[record.PublicationNumber] {
			return nil, fmt.Errorf("duplicate publication in patent store: %s", record.PublicationNumber)
		}
		seen[record.PublicationNumber] = true
	}
	return records, nil
}

// Import saves the exact CSV, normalized patents, and an import event. File
// changes roll back if the provenance append fails. Existing metadata wins on
// repeat publications; additional source refs preserve each imported variant.
func Import(projectPath, csvPath, query, version string) (ImportSummary, error) {
	summary := ImportSummary{}
	query = strings.TrimSpace(query)
	if _, err := SearchURL(query); err != nil {
		return summary, err
	}
	data, err := filetxn.ReadRegular(csvPath)
	if err != nil {
		return summary, err
	}
	incoming, exportURL, err := ParseGoogleCSV(data)
	if err != nil {
		return summary, err
	}
	records, err := List(projectPath)
	if err != nil {
		return summary, fmt.Errorf("read patent store: %w", err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	summary.RawRef = "raw/patents-" + hash + ".csv"
	rawPath := filepath.Join(projectPath, summary.RawRef)
	existingRaw, err := filetxn.ReadRegular(rawPath)
	if err == nil && !bytes.Equal(existingRaw, data) {
		return summary, fmt.Errorf("saved patent CSV does not match its checksum: %s", rawPath)
	}
	if err != nil && !os.IsNotExist(err) {
		return summary, err
	}
	now := time.Now().UTC()
	index := map[string]int{}
	for i, record := range records {
		index[record.PublicationNumber] = i
	}
	for i, record := range incoming {
		ref := library.SourceRef{
			Source: "google-patents", RawPayloadRef: summary.RawRef,
			Metadata: map[string]string{"sha256": hash, "query": query, "record": strconv.Itoa(i + 1), "imported_at": now.Format(time.RFC3339Nano), "export_search_url": exportURL},
		}
		if j, exists := index[record.PublicationNumber]; exists {
			summary.Duplicates++
			found := false
			for _, old := range records[j].SourceRefs {
				if old.Source == ref.Source && old.RawPayloadRef == ref.RawPayloadRef && old.Metadata["record"] == ref.Metadata["record"] && old.Metadata["query"] == query {
					found = true
					break
				}
			}
			if !found {
				records[j].SourceRefs = append(records[j].SourceRefs, ref)
			}
		} else {
			record.SourceRefs = []library.SourceRef{ref}
			index[record.PublicationNumber] = len(records)
			records = append(records, record)
			summary.Imported++
		}
	}
	summary.Total = len(records)
	payload, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return summary, err
	}
	for _, dir := range []string{"data", "raw"} {
		if err := os.MkdirAll(filepath.Join(projectPath, dir), 0755); err != nil {
			return summary, err
		}
	}
	outputs := []filetxn.Output{
		{Path: filepath.Join(projectPath, storePath), Data: append(payload, '\n'), Mode: 0600},
		{Path: rawPath, Data: data, Mode: 0600},
	}
	err = filetxn.ReplaceAllThen(outputs, func() error {
		return provenance.Append(projectPath, provenance.Event{
			SchemaVersion: "1", ID: fmt.Sprintf("evt_%d_patents_import", now.UnixNano()), Timestamp: now.Format(time.RFC3339Nano),
			Actor: "rforge", Action: "patents.import", Target: storePath,
			Inputs:   map[string]any{"source": "google-patents", "file": csvPath, "query": query, "sha256": hash, "export_search_url": exportURL, "rforge_version": version},
			Outputs:  map[string]any{"imported": summary.Imported, "duplicates": summary.Duplicates, "total": summary.Total, "raw_ref": summary.RawRef},
			Warnings: []string{"Browser-assisted CSV import; no claim of exhaustive coverage, patent validity, or current legal status."},
		})
	})
	return summary, err
}
