package library

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
)

// PublicationNotice is one directed update, not the paper's current status.
type PublicationNotice struct {
	SchemaVersion  string `json:"schemaVersion"`
	EventID        string `json:"eventId"`
	OriginalDOI    string `json:"originalDOI"`
	NoticeID       string `json:"noticeId"`
	Type           string `json:"type"`
	Date           string `json:"date"`
	Source         string `json:"source"`
	EvidenceDigest string `json:"evidenceDigest"`
}

var noticeDOI = regexp.MustCompile(`^(?:https?://doi\.org/|doi: *)?(10\.[0-9]{4,9}/[-a-z0-9._;():/]+)$`)

// NoticeDOI accepts DOI resolver forms but never URL syntax or traversal in the path.
func NoticeDOI(raw string) string {
	match := noticeDOI.FindStringSubmatch(strings.ToLower(strings.TrimSpace(raw)))
	if match == nil {
		return ""
	}
	doi := match[1]
	for part := range strings.SplitSeq(doi, "/") {
		if part == "" || part == "." || part == ".." {
			return ""
		}
	}
	return doi
}

func NoticeDigest(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

func noticeDate(raw string) string {
	for _, layout := range []string{time.DateOnly, "1/2/2006", "1/2/2006 3:04:05 PM", "1/2/2006 15:04:05", "2006-01-02 15:04:05", time.RFC3339, "2006-01", "2006"} {
		if d, err := time.Parse(layout, raw); err == nil {
			if layout == "2006" || layout == "2006-01" {
				return raw
			}
			return d.Format(time.DateOnly)
		}
	}
	return ""
}

// ReadRetractionWatch hashes each parsed row with its header, without retaining provider text.
func ReadRetractionWatch(path string) ([]PublicationNotice, error) {
	f, err := filetxn.OpenRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	input := bufio.NewReader(f)
	if bom, _ := input.Peek(3); string(bom) == "\ufeff" {
		_, _ = input.Discard(3)
	}
	r := csv.NewReader(input)
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("Retraction Watch CSV header: %w", err)
	}
	cols := map[string]int{}
	for i, h := range header {
		key := strings.ToLower(strings.TrimSpace(h))
		if _, ok := cols[key]; ok {
			return nil, fmt.Errorf("duplicate CSV column %q", h)
		}
		cols[key] = i
	}
	for _, key := range []string{"record id", "originalpaperdoi", "retractiondoi", "retractionnature", "retractiondate"} {
		if _, ok := cols[key]; !ok {
			return nil, fmt.Errorf("missing Retraction Watch CSV column %s", key)
		}
	}
	var rows []PublicationNotice
	for {
		row, err := r.Read()
		if err == io.EOF {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		get := func(key string) string { return strings.TrimSpace(row[cols[key]]) }
		id := get("retractiondoi")
		if id == "" || strings.EqualFold(id, "unavailable") {
			id = ""
			if record := get("record id"); record != "" && !strings.EqualFold(record, "unavailable") {
				id = "retraction-watch:" + record
			}
		}
		evidence, _ := json.Marshal([][]string{header, row})
		rows = append(rows, PublicationNotice{
			OriginalDOI: get("originalpaperdoi"), NoticeID: id,
			Type: get("retractionnature"), Date: get("retractiondate"),
			Source: "retraction-watch", EvidenceDigest: NoticeDigest(evidence),
		})
	}
}

// MatchPublicationNotices keeps every supporting observation, even for known events.
func MatchPublicationNotices(papers []PaperRecord, rows []PublicationNotice) ([]PublicationNotice, []string) {
	counts := map[string]int{}
	for _, p := range papers {
		counts[NoticeDOI(firstNonEmpty(p.Identifiers.DOI, p.Identifiers.CrossrefID))]++
	}
	matched := []PublicationNotice{}
	review := []string{}
	for _, n := range rows {
		n.Type = strings.ToLower(strings.TrimSpace(n.Type))
		label := fmt.Sprintf("%s original=%q notice=%q type=%q", n.Source, n.OriginalDOI, n.NoticeID, n.Type)
		n.OriginalDOI = NoticeDOI(n.OriginalDOI)
		if n.Source != "retraction-watch" || !strings.HasPrefix(n.NoticeID, "retraction-watch:") {
			n.NoticeID = NoticeDOI(n.NoticeID)
		}
		switch {
		case n.OriginalDOI == "" || n.NoticeID == "":
			review = append(review, label+": missing or invalid ID")
			continue
		case counts[n.OriginalDOI] == 0:
			if n.Source != "retraction-watch" {
				review = append(review, label+": original not in library")
			}
			continue
		case counts[n.OriginalDOI] > 1 || n.OriginalDOI == n.NoticeID:
			review = append(review, label+": ambiguous match")
			continue
		}
		switch n.Type {
		case "expression of concern", "expression-of-concern", "expression_of_concern":
			n.Type = "concern"
		case "correction", "concern", "retraction", "reinstatement":
		default:
			review = append(review, label+": unknown type")
			continue
		}
		if date := noticeDate(n.Date); date != "" {
			n.Date = date
		} else if n.Date != "" {
			review = append(review, label+": invalid date "+n.Date)
			n.Date = ""
		}
		n.SchemaVersion = "1"
		n.EventID = NoticeDigest([]byte(n.OriginalDOI + "\x00" + n.NoticeID + "\x00" + n.Type))
		matched = append(matched, n)
	}
	return matched, review
}

// PublicationHistory preserves the ledger prefix verbatim. Only the view is sorted.
func PublicationHistory(path string, observations []PublicationNotice, commit func() error) ([]PublicationNotice, error) {
	data, err := filetxn.ReadRegular(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	history := []PublicationNotice{}
	seen := map[string]bool{}
	for line := range bytes.Lines(data) {
		var n PublicationNotice
		if err := json.Unmarshal(line, &n); err != nil || n.SchemaVersion != "1" || n.EventID == "" {
			return nil, fmt.Errorf("invalid publication notice at line %d", len(history)+1)
		}
		history = append(history, n)
		seen[n.EventID] = true
	}
	if commit != nil {
		var outputs []filetxn.Output
		var added bytes.Buffer
		for _, n := range observations {
			if seen[n.EventID] {
				continue
			}
			seen[n.EventID] = true
			history = append(history, n)
			if err := json.NewEncoder(&added).Encode(n); err != nil {
				return nil, err
			}
		}
		if added.Len() > 0 {
			if len(data) > 0 && data[len(data)-1] != '\n' {
				data = append(data, '\n')
			}
			outputs = append(outputs, filetxn.Output{Path: path, Data: append(data, added.Bytes()...), Mode: 0600})
		}
		if err := filetxn.ReplaceAllThen(outputs, commit); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(history, func(a, b PublicationNotice) int { return strings.Compare(a.Date, b.Date) })
	return history, nil
}
