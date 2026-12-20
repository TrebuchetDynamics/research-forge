package cli

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/research"
)

// ── types ─────────────────────────────────────────────────────────────────────

type screenDirEntry struct {
	DOI       string `json:"doi"`
	ArXivID   string `json:"arxiv_id"`
	ID        string `json:"id,omitempty"`
	Decision  string `json:"decision"`
	Stage     string `json:"stage"`
	Reviewer  string `json:"reviewer"`
	Reason    string `json:"reason"`
	Timestamp string `json:"timestamp"`
}

// ── queue ─────────────────────────────────────────────────────────────────────

func executeScreenDirQueue(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	dir, outFile := "", ""
	for i := 0; i < len(args)-1; i++ {
		switch args[i] {
		case "--dir":
			dir = args[i+1]
			i++
		case "--out":
			outFile = args[i+1]
			i++
		}
	}
	if dir == "" || outFile == "" {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: rforge screen queue --dir <dir> --out <queue.csv>")
	}

	records, err := readResultsWithIdentifierPolicy(filepath.Join(dir, "results.jsonl"), false)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "results_read_failed", fmt.Sprintf("read results.jsonl: %v", err))
	}

	entries, err := screenDirLoadEntries(dir)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "screening_read_failed", err.Error())
	}

	mode := os.FileMode(0o644)
	if info, err := os.Lstat(outFile); err == nil {
		if !info.Mode().IsRegular() {
			return writeError(stdout, stderr, opts, 1, "csv_create_failed", fmt.Sprintf("queue output is not a regular file: %s", outFile))
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return writeError(stdout, stderr, opts, 1, "csv_create_failed", err.Error())
	}
	var payload bytes.Buffer
	w := csv.NewWriter(&payload)

	if err := w.Write([]string{"doi", "arxiv_id", "id", "title", "authors", "year", "abstract", "source", "decision", "reason"}); err != nil {
		return writeError(stdout, stderr, opts, 1, "csv_write_failed", err.Error())
	}

	// One paper is saved once per source hit, and sources differ in what they
	// return. Rows stay one per saved record, but each shows the fullest
	// metadata any hit for the same paper carries.
	fullest := map[string]library.PaperRecord{}
	for _, rec := range records {
		key := screenDirRecordKey(rec)
		if key == "" {
			continue
		}
		if known, ok := fullest[key]; ok {
			fullest[key] = library.MergeDuplicate(known, rec)
		} else {
			fullest[key] = rec
		}
	}

	pending := 0
	for _, rec := range records {
		doi := strings.TrimSpace(rec.Identifiers.DOI)
		arxivID := strings.TrimSpace(rec.Identifiers.ArXivID)
		key := screenDirRecordKey(rec)
		if key == "" || entries[key].Decision != "" {
			continue
		}
		id := ""
		if doi == "" && arxivID == "" {
			id = key
		}
		source := ""
		if len(rec.SourceRefs) > 0 {
			source = rec.SourceRefs[0].Source
		}
		described := library.MergeDuplicate(rec, fullest[key])
		year := ""
		if described.Year > 0 {
			year = fmt.Sprintf("%d", described.Year)
		}
		if err := w.Write([]string{doi, arxivID, id, rec.Title, screenDirFormatAuthors(described), year, described.Abstract, source, "", ""}); err != nil {
			return writeError(stdout, stderr, opts, 1, "csv_write_failed", err.Error())
		}
		pending++
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return writeError(stdout, stderr, opts, 1, "csv_flush_failed", err.Error())
	}
	if err := filetxn.Replace(outFile, payload.Bytes(), mode); err != nil {
		return writeError(stdout, stderr, opts, 1, "csv_replace_failed", err.Error())
	}

	fmt.Fprintf(stdout, "wrote %s (%d pending records)\n", outFile, pending)
	return 0
}

// ── import ────────────────────────────────────────────────────────────────────

func executeScreenDirImport(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	dir, csvPath, reviewer := "", "", ""
	for i := 0; i < len(args)-1; i++ {
		switch args[i] {
		case "--dir":
			dir = args[i+1]
			i++
		case "--csv":
			csvPath = args[i+1]
			i++
		case "--reviewer":
			reviewer = args[i+1]
			i++
		}
	}
	if dir == "" || csvPath == "" {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: rforge screen import --dir <dir> --csv <queue.csv> [--reviewer <name>]")
	}

	body, err := os.ReadFile(csvPath)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "csv_open_failed", err.Error())
	}
	// Spreadsheet exports (Excel/Numbers, CSV UTF-8) prefix the file with a BOM.
	// Left in place it becomes part of the first header cell, so the doi column is
	// never found and DOI decisions are silently dropped on import.
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	rows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "csv_parse_failed", err.Error())
	}
	if len(rows) < 2 {
		fmt.Fprintln(stdout, "imported 0 decisions from 0 rows")
		return 0
	}

	header := rows[0]
	colIdx := func(col string) int {
		for i, h := range header {
			// Tolerate stray whitespace/BOM on header cells from spreadsheet edits.
			if strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")) == col {
				return i
			}
		}
		return -1
	}
	doiIdx := colIdx("doi")
	arxivIdx := colIdx("arxiv_id")
	idIdx := colIdx("id")
	decIdx := colIdx("decision")
	reasonIdx := colIdx("reason")

	// Load existing entries then overwrite per-identifier (last-write-wins).
	byKey, err := screenDirLoadEntries(dir)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "screening_read_failed", err.Error())
	}
	imported := map[string]bool{}
	now := time.Now().UTC().Format(time.RFC3339)
	for rowIndex, row := range rows[1:] {
		if decIdx < 0 || decIdx >= len(row) {
			continue
		}
		decision := strings.TrimSpace(row[decIdx])
		if decision == "" {
			continue
		}
		// Reject unknown decisions instead of persisting them: progress would
		// never count them while queue would treat the paper as decided, so the
		// paper would silently leave the review queue for good.
		canonical, ok := canonicalScreenDirDecision(decision)
		if !ok {
			return writeError(stdout, stderr, opts, 1, "csv_invalid_decision",
				fmt.Sprintf("csv row %d: unknown decision %q (want include, exclude, or uncertain)", rowIndex+2, decision))
		}
		decision = canonical
		doi, arxivID := "", ""
		if doiIdx >= 0 && doiIdx < len(row) {
			doi = strings.TrimSpace(row[doiIdx])
		}
		if arxivIdx >= 0 && arxivIdx < len(row) {
			arxivID = strings.TrimSpace(row[arxivIdx])
		}
		id := ""
		if doi == "" && arxivID == "" && idIdx >= 0 && idIdx < len(row) {
			id = strings.TrimSpace(row[idIdx])
		}
		key := cmp.Or(doi, arxivID, id)
		if key == "" {
			continue
		}
		reason := ""
		if reasonIdx >= 0 && reasonIdx < len(row) {
			reason = strings.TrimSpace(row[reasonIdx])
		}
		byKey[key] = screenDirEntry{
			DOI:       doi,
			ArXivID:   arxivID,
			ID:        id,
			Decision:  decision,
			Stage:     "title_abstract",
			Reviewer:  reviewer,
			Reason:    reason,
			Timestamp: now,
		}
		imported[key] = true
	}

	if err := screenDirWriteEntries(dir, byKey); err != nil {
		return writeError(stdout, stderr, opts, 1, "screening_write_failed", err.Error())
	}
	fmt.Fprintf(stdout, "imported %d decisions from %d rows into %s\n", len(imported), len(rows)-1, filepath.Join(dir, "screening.jsonl"))
	return 0
}

// ── progress ──────────────────────────────────────────────────────────────────

func executeScreenDirProgress(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	dir := ""
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--dir" {
			dir = args[i+1]
			i++
		}
	}
	if dir == "" {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: rforge screen progress --dir <dir>")
	}

	records, err := readResultsWithIdentifierPolicy(filepath.Join(dir, "results.jsonl"), false)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "results_read_failed", fmt.Sprintf("read results.jsonl: %v", err))
	}

	entries, err := screenDirLoadEntries(dir)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "screening_read_failed", err.Error())
	}
	papers := map[string]bool{}
	queuePending, missingIdentifier := 0, 0
	for _, rec := range records {
		key := screenDirRecordKey(rec)
		if key == "" {
			missingIdentifier++
			continue
		}
		papers[key] = true
		if entries[key].Decision == "" {
			queuePending++
		}
	}
	included, excluded, uncertain, unmatched := 0, 0, 0, 0
	for key, e := range entries {
		decision, ok := canonicalScreenDirDecision(e.Decision)
		if !ok {
			continue
		}
		if !papers[key] {
			unmatched++
			continue
		}
		switch decision {
		case "include":
			included++
		case "exclude":
			excluded++
		case "uncertain":
			uncertain++
		}
	}
	decided := included + excluded + uncertain
	pending := len(papers) - decided

	if opts.JSON {
		return writeJSON(stdout, 0, map[string]any{
			"total":               len(papers),
			"decided":             decided,
			"included":            included,
			"excluded":            excluded,
			"uncertain":           uncertain,
			"pending":             pending,
			"records":             len(records),
			"unmatched_decisions": unmatched,
			"queue_pending":       queuePending,
			"missing_identifier":  missingIdentifier,
		})
	}
	fmt.Fprintf(stdout, "total: %d  decided: %d  pending: %d\n", len(papers), decided, pending)
	fmt.Fprintf(stdout, "  include: %d  exclude: %d  uncertain: %d\n", included, excluded, uncertain)
	fmt.Fprintf(stdout, "  records: %d  queue_pending: %d  missing_identifier: %d  unmatched_decisions: %d\n", len(records), queuePending, missingIdentifier, unmatched)
	return 0
}

// ── helpers ───────────────────────────────────────────────────────────────────

func screenDirLoadEntries(dir string) (map[string]screenDirEntry, error) {
	path := filepath.Join(dir, "screening.jsonl")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return map[string]screenDirEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("screening log is not a regular file: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	entries := map[string]screenDirEntry{}
	for index, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e screenDirEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, fmt.Errorf("decode screening log line %d: %w", index+1, err)
		}
		key := cmp.Or(strings.TrimSpace(e.DOI), strings.TrimSpace(e.ArXivID), strings.TrimSpace(e.ID))
		if key == "" {
			return nil, fmt.Errorf("decode screening log line %d: DOI, arXiv ID or id is required", index+1)
		}
		entries[key] = e
	}
	return entries, nil
}

// canonicalScreenDirDecision reports whether value is a decision this workflow
// understands and returns its canonical lowercase form.
func canonicalScreenDirDecision(value string) (string, bool) {
	switch lowered := strings.ToLower(strings.TrimSpace(value)); lowered {
	case "include", "exclude", "uncertain":
		return lowered, true
	}
	return "", false
}

func screenDirRecordKey(rec library.PaperRecord) string {
	ids := rec.Identifiers
	if key := cmp.Or(strings.TrimSpace(ids.DOI), strings.TrimSpace(ids.ArXivID)); key != "" {
		return key
	}
	return research.TypedIdentifier(ids)
}

func screenDirWriteEntries(dir string, byKey map[string]screenDirEntry) error {
	path := filepath.Join(dir, "screening.jsonl")
	mode := os.FileMode(0o644)
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("screening log is not a regular file: %s", path)
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	var payload bytes.Buffer
	enc := json.NewEncoder(&payload)
	keys := make([]string, 0, len(byKey))
	for key := range byKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := enc.Encode(byKey[key]); err != nil {
			return err
		}
	}
	return filetxn.Replace(path, payload.Bytes(), mode)
}

func screenDirFormatAuthors(rec library.PaperRecord) string {
	names := make([]string, 0, len(rec.Authors))
	for _, a := range rec.Authors {
		if a.Family != "" {
			init := ""
			if len([]rune(a.Given)) > 0 {
				init = string([]rune(a.Given)[0]) + ". "
			}
			names = append(names, init+a.Family)
		} else if a.Given != "" {
			names = append(names, a.Given)
		}
	}
	return strings.Join(names, ", ")
}

// screenDirHasFlag reports whether flag appears in args.
func screenDirHasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}
