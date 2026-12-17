// Package patents supports browser-assisted patent discovery and offline CSV import.
package patents

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
)

// Record is a patent publication, not a paper or an entire patent family.
// Inventors and assignees stay as exported text: commas can be part of a name.
type Record struct {
	PublicationNumber string              `json:"publication_number"`
	Title             string              `json:"title"`
	Assignee          string              `json:"assignee"`
	Inventors         string              `json:"inventors"`
	PriorityDate      string              `json:"priority_date"`
	FilingDate        string              `json:"filing_date"`
	PublicationDate   string              `json:"publication_date"`
	GrantDate         string              `json:"grant_date"`
	URL               string              `json:"url"`
	Fields            map[string]string   `json:"fields"`
	SourceRefs        []library.SourceRef `json:"source_refs"`
}

// SearchURL builds a browser URL without contacting Google.
func SearchURL(query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("patent query is required")
	}
	return "https://patents.google.com/?" + url.Values{"q": {query}}.Encode(), nil
}

var publicationPattern = regexp.MustCompile(`^[A-Z]{2}[A-Z]{0,2}[0-9]+[A-Z][0-9]?$`)

func normalizePublication(value string) string {
	return strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(value)), "-", "")
}

// ParseGoogleCSV accepts a Google Patents results export, with an optional
// search URL preamble. It retains every column, including unrecognized fields.
// One malformed record rejects the entire import rather than losing evidence.
func ParseGoogleCSV(data []byte) ([]Record, string, error) {
	if !utf8.Valid(data) {
		return nil, "", fmt.Errorf("patent CSV must be UTF-8")
	}
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, "", fmt.Errorf("read patent CSV header: %w", err)
	}
	searchURL := ""
	if len(header) == 1 && strings.HasPrefix(strings.ToLower(strings.TrimSpace(header[0])), "search url:") {
		searchURL = strings.TrimSpace(strings.TrimSpace(header[0])[len("search url:"):])
		header, err = reader.Read()
		if err != nil {
			return nil, "", fmt.Errorf("read patent CSV header: %w", err)
		}
	}
	columns := map[string]bool{}
	for i, name := range header {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" || columns[name] {
			return nil, "", fmt.Errorf("empty or duplicate patent CSV column %q", name)
		}
		columns[name], header[i] = true, name
	}
	for _, name := range []string{"id", "title"} {
		if !columns[name] {
			return nil, "", fmt.Errorf("patent CSV requires column %q", name)
		}
	}
	reader.FieldsPerRecord = len(header)
	records := []Record{}
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, "", fmt.Errorf("read patent CSV: %w", err)
		}
		fields := map[string]string{}
		for i, name := range header {
			fields[name] = strings.TrimSpace(row[i])
		}
		record := Record{
			PublicationNumber: normalizePublication(fields["id"]), Title: fields["title"],
			Assignee: fields["assignee"], Inventors: fields["inventor/author"],
			PriorityDate: fields["priority date"], FilingDate: fields["filing/creation date"],
			PublicationDate: fields["publication date"], GrantDate: fields["grant date"],
			URL: fields["result link"], Fields: fields,
		}
		if err := validateRecord(record); err != nil {
			return nil, "", fmt.Errorf("patent CSV record %d: %w", len(records)+1, err)
		}
		if record.URL == "" {
			record.URL = "https://patents.google.com/patent/" + record.PublicationNumber + "/en"
		}
		records = append(records, record)
	}
	return records, searchURL, nil
}

func validateRecord(r Record) error {
	if !publicationPattern.MatchString(r.PublicationNumber) {
		return fmt.Errorf("invalid patent publication number %q", r.PublicationNumber)
	}
	if strings.TrimSpace(r.Title) == "" {
		return fmt.Errorf("patent title is required")
	}
	for _, date := range []string{r.PriorityDate, r.FilingDate, r.PublicationDate, r.GrantDate} {
		if date != "" {
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return fmt.Errorf("invalid patent date %q", date)
			}
		}
	}
	if r.URL != "" {
		u, err := url.Parse(r.URL)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
			return fmt.Errorf("invalid patent result link")
		}
	}
	return nil
}
