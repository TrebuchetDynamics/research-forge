package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
)

// Store persists PaperRecords for local library workflows.
type Store struct {
	path string
}

// OpenStore opens a local JSON-backed PaperRecord store.
func OpenStore(path string) (Store, error) {
	if strings.TrimSpace(path) == "" {
		return Store{}, fmt.Errorf("library store path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Store{}, err
	}
	if info, err := os.Lstat(path); os.IsNotExist(err) {
		if err := writeStoreFile(path, []byte("[]\n"), 0o644); err != nil {
			return Store{}, err
		}
	} else if err != nil {
		return Store{}, err
	} else if !info.Mode().IsRegular() {
		return Store{}, fmt.Errorf("library store is not a regular file: %s", path)
	}
	return Store{path: path}, nil
}

// Create inserts a new PaperRecord.
func (s Store) Create(record PaperRecord) error {
	records, err := s.List()
	if err != nil {
		return err
	}
	key := recordKey(record)
	if key == "" {
		return fmt.Errorf("paper record identifier is required")
	}
	if strings.TrimSpace(record.RecordID) == "" {
		record.RecordID = newRecordID(key)
	}
	for _, existing := range records {
		if recordKey(existing) == key {
			return fmt.Errorf("paper record already exists")
		}
	}
	records = append(records, record)
	return s.write(records)
}

// ImportSummary reports the outcome of a resilient batch import.
type ImportSummary struct {
	Imported            int
	SkippedDuplicate    []string
	SkippedNoIdentifier int
}

// ImportRecords adds records to the store, skipping records that have no
// identifier or whose identity key already exists in the store or earlier in
// the same batch. It returns an error only on a storage failure, never on a
// duplicate or identifier-less record, so a single bad record cannot abort an
// import or leave the library in a partial state.
func (s Store) ImportRecords(records []PaperRecord) (ImportSummary, error) {
	return s.importRecords(records, nil)
}

// ImportRecordsThen imports records, runs commit with the import summary, and
// restores the prior store if commit fails.
func (s Store) ImportRecordsThen(records []PaperRecord, commit func(ImportSummary) error) (ImportSummary, error) {
	if commit == nil {
		return ImportSummary{}, fmt.Errorf("library import commit callback is required")
	}
	return s.importRecords(records, commit)
}

func (s Store) importRecords(records []PaperRecord, commit func(ImportSummary) error) (ImportSummary, error) {
	existing, err := s.List()
	if err != nil {
		return ImportSummary{}, err
	}
	seen := make(map[string]int, len(existing))
	for i, record := range existing {
		if key := recordKey(record); key != "" {
			seen[key] = i
		}
	}
	summary := ImportSummary{}
	merged := existing
	for _, record := range records {
		key := recordKey(record)
		if key == "" {
			summary.SkippedNoIdentifier++
			continue
		}
		if existingIndex, ok := seen[key]; ok {
			merged[existingIndex] = MergeDuplicate(merged[existingIndex], record)
			summary.SkippedDuplicate = append(summary.SkippedDuplicate, identifierFromKey(key))
			continue
		}
		seen[key] = len(merged)
		merged = append(merged, record)
		summary.Imported++
	}
	if commit != nil {
		err = s.ReplaceAllThen(merged, func() error { return commit(summary) })
	} else {
		err = s.ReplaceAll(merged)
	}
	if err != nil {
		return ImportSummary{}, err
	}
	return summary, nil
}

// identifierFromKey strips the "type:" prefix from a record identity key so the
// bare identifier (e.g. a DOI) can be reported to users.
func identifierFromKey(key string) string {
	if idx := strings.Index(key, ":"); idx >= 0 {
		return key[idx+1:]
	}
	return key
}

// Update replaces an existing PaperRecord by identifier.
func (s Store) Update(record PaperRecord) error {
	records, err := s.List()
	if err != nil {
		return err
	}
	key := recordKey(record)
	for i, existing := range records {
		if recordKey(existing) == key {
			if strings.TrimSpace(record.RecordID) == "" {
				record.RecordID = existing.RecordID
			}
			records[i] = record
			return s.write(records)
		}
	}
	return fmt.Errorf("paper record not found")
}

// ReplaceAll atomically replaces the store contents with the provided records.
func (s Store) ReplaceAll(records []PaperRecord) error {
	return s.write(records)
}

// ReplaceAllThen replaces the store contents, runs commit, and restores the
// prior store if commit fails.
func (s Store) ReplaceAllThen(records []PaperRecord, commit func() error) error {
	data, err := marshalStoreRecords(records)
	if err != nil {
		return err
	}
	return filetxn.ReplaceAllThen([]filetxn.Output{{Path: s.path, Data: data, Mode: 0o644}}, commit)
}

// ExistingStore selects an existing library without initializing a missing file.
// Snapshot and writes perform their own regular-file checks.
func ExistingStore(path string) Store { return Store{path: path} }

// List returns all PaperRecords sorted by title.
func (s Store) List() ([]PaperRecord, error) {
	return s.list(true)
}

// Snapshot reads the stored identities without migrating or repairing them.
func (s Store) Snapshot() ([]PaperRecord, error) { return s.list(false) }

// ReadScreeningPapers reads without creating a library or repairing ambiguous
// identities before screening can detect them. Legacy rows may lack RecordID.
func ReadScreeningPapers(path string) ([]PaperRecord, error) {
	papers, err := (Store{path: path}).Snapshot()
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(papers))
	for _, paper := range papers {
		id := strings.TrimSpace(paper.RecordID)
		if id != "" && seen[id] {
			return nil, fmt.Errorf("duplicate library record ID %q; resolve library identities before screening", id)
		}
		seen[id] = true
	}
	return papers, nil
}

func (s Store) list(migrate bool) ([]PaperRecord, error) {
	info, err := os.Lstat(s.path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("library store is not a regular file: %s", s.path)
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil, err
	}
	var records []PaperRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, err
	}
	if migrate && ensureRecordIDs(records) {
		if err := s.write(records); err != nil {
			return nil, err
		}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Title < records[j].Title })
	return records, nil
}

// GetByRecordID returns one stored paper by its stable opaque identity.
func (s Store) GetByRecordID(recordID string) (PaperRecord, bool, error) {
	recordID = strings.TrimSpace(recordID)
	if recordID == "" {
		return PaperRecord{}, false, nil
	}
	records, err := s.List()
	if err != nil {
		return PaperRecord{}, false, err
	}
	for _, record := range records {
		if record.RecordID == recordID {
			return record, true, nil
		}
	}
	return PaperRecord{}, false, nil
}

// Search returns PaperRecords whose title or abstract contains query.
func (s Store) Search(query string) ([]PaperRecord, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil, fmt.Errorf("library search query is required")
	}
	records, err := s.List()
	if err != nil {
		return nil, err
	}
	results := []PaperRecord{}
	for _, record := range records {
		text := strings.ToLower(record.Title + "\n" + record.Abstract)
		if strings.Contains(text, query) {
			results = append(results, record)
		}
	}
	return results, nil
}

func (s Store) write(records []PaperRecord) error {
	data, err := marshalStoreRecords(records)
	if err != nil {
		return err
	}
	return writeStoreFile(s.path, data, 0o644)
}

func marshalStoreRecords(records []PaperRecord) ([]byte, error) {
	ensureRecordIDs(records)
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	return data, nil
}

func writeStoreFile(path string, data []byte, mode os.FileMode) error {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("library store is not a regular file: %s", path)
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	return filetxn.Replace(path, data, mode)
}

func ensureRecordIDs(records []PaperRecord) bool {
	seen := make(map[string]bool, len(records))
	changed := false
	for i := range records {
		id := strings.TrimSpace(records[i].RecordID)
		if id != "" && !seen[id] {
			seen[id] = true
			continue
		}
		seed := recordKey(records[i])
		if seed == "" {
			seed = "title:" + strings.ToLower(strings.TrimSpace(records[i].Title))
		}
		for attempt := 0; ; attempt++ {
			candidateSeed := seed
			if attempt > 0 {
				candidateSeed = fmt.Sprintf("%s#%d", seed, attempt)
			}
			generated := newRecordID(candidateSeed)
			if !seen[generated] {
				records[i].RecordID = generated
				seen[generated] = true
				changed = true
				break
			}
		}
	}
	return changed
}

func newRecordID(seed string) string {
	sum := sha256.Sum256([]byte("researchforge-paper-record-v1\x00" + seed))
	return "rec_" + hex.EncodeToString(sum[:16])
}

func recordKey(record PaperRecord) string {
	ids := record.Identifiers
	switch {
	case ids.DOI != "":
		return "doi:" + ids.DOI
	case ids.OpenAlexID != "":
		return "openalex:" + ids.OpenAlexID
	case ids.ArXivID != "":
		return "arxiv:" + ids.ArXivID
	case ids.PMID != "":
		return "pmid:" + ids.PMID
	case ids.PMCID != "":
		return "pmcid:" + ids.PMCID
	case ids.CrossrefID != "":
		return "crossref:" + ids.CrossrefID
	case ids.SemanticScholarID != "":
		return "s2:" + ids.SemanticScholarID
	case ids.ZoteroItemKey != "":
		return "zotero:" + ids.ZoteroItemKey
	case ids.ADSBibcode != "":
		return "ads:" + ids.ADSBibcode
	default:
		return ""
	}
}
