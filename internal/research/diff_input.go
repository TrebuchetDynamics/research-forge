package research

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
)

type snapshotManifest struct {
	SchemaVersion string   `json:"schemaVersion"`
	CreatedAt     string   `json:"createdAt"`
	Queries       []string `json:"queries"`
	Sources       []string `json:"sources"`
	Limit         int      `json:"limit"`
	Results       *int     `json:"results"`
	Failures      int      `json:"failures"`
	Skipped       int      `json:"skipped"`
	Pending       int      `json:"pending"`
	Interrupted   bool     `json:"interrupted"`
	search.BatchProgress
}

type snapshot struct {
	snapshotManifest
	Checksums   map[string]string     `json:"checksums"`
	Completed   []search.BatchPair    `json:"completed,omitempty"`
	FailedPairs []search.BatchFailure `json:"failedPairs,omitempty"`
	papers      []library.PaperRecord
}

func readSnapshot(dir string) (snapshot, error) {
	var s snapshot
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s.snapshotManifest); err != nil {
		return s, fmt.Errorf("manifest.json: %w", err)
	}
	_, err = time.Parse(time.RFC3339, s.CreatedAt)
	if err != nil || s.SchemaVersion != "1" || len(s.Queries) == 0 || len(s.Sources) == 0 ||
		s.Results == nil || *s.Results < 0 || s.Limit <= 0 || s.Failures < 0 || s.Skipped < 0 || s.Pending < 0 ||
		s.RequestsUsed < 0 || (s.StopReason != "" && knownStop(s.StopReason) == "unknown") {
		return s, fmt.Errorf("manifest.json: expected v1 batch with createdAt, queries, sources, limit and valid counts")
	}
	for _, list := range [][]string{s.Queries, s.Sources} {
		for _, v := range list {
			if strings.TrimSpace(v) == "" {
				return s, fmt.Errorf("manifest.json: empty query or source")
			}
		}
	}
	s.Checksums = map[string]string{"manifest.json": fmt.Sprintf("%x", sha256.Sum256(data))}
	var count *int
	checkpoint, err := os.ReadFile(filepath.Join(dir, search.BatchStateFile))
	if err == nil {
		if err := s.checkState(checkpoint); err != nil {
			return s, fmt.Errorf("%s: %w", search.BatchStateFile, err)
		}
		count = s.Results
		s.Checksums[search.BatchStateFile] = fmt.Sprintf("%x", sha256.Sum256(checkpoint))
	} else if !os.IsNotExist(err) {
		return s, err
	}
	data, err = os.ReadFile(filepath.Join(dir, "results.jsonl"))
	if err != nil {
		return s, err
	}
	papers, prefix, err := search.CheckpointPrefix("results.jsonl", data, count)
	if err != nil {
		return s, err
	}
	if len(papers) != *s.Results {
		return s, fmt.Errorf("results.jsonl: got %d records, manifest.json requires %d", len(papers), *s.Results)
	}
	for i, p := range papers {
		if strings.TrimSpace(p.Title) == "" {
			return s, fmt.Errorf("results.jsonl: missing title in record %d", i+1)
		}
	}
	// Completed pairs are in append order, including earlier queries on resume.
	row := 0
	for _, pair := range s.Completed {
		for range pair.Records {
			for _, ref := range papers[row].SourceRefs {
				if search.CanonicalProvider(ref.Source) != search.CanonicalProvider(pair.Source) {
					return s, fmt.Errorf("results.jsonl record %d: source %q disagrees with checkpoint provider %q", row+1, ref.Source, pair.Source)
				}
			}
			row++
		}
	}
	s.Checksums["results.jsonl"] = fmt.Sprintf("%x", sha256.Sum256(prefix))
	s.papers = papers
	return s, nil
}

func (s *snapshot) checkState(data []byte) error {
	// A missing pair count must not silently become a successful zero-result search.
	var state struct {
		search.BatchState
		Completed []struct {
			search.BatchPair
			Records *int `json:"records"`
		} `json:"completed"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return err
	}
	if state.SchemaVersion != "1" || state.ResultCount == nil || *state.ResultCount != *s.Results {
		return fmt.Errorf("expected v1 checkpoint with result_count matching manifest.json")
	}
	if state.Limit != s.Limit || !slices.Equal(state.Queries, s.Queries) || !slices.Equal(state.Sources, s.Sources) ||
		state.Interrupted != s.Interrupted || !reflect.DeepEqual(state.BatchProgress, s.BatchProgress) {
		return fmt.Errorf("batch plan or progress disagrees with manifest.json")
	}
	seen := map[string]bool{}
	remaining := *state.ResultCount
	for _, p := range state.Completed {
		key := search.PairKey(p.Source, p.Query)
		if seen[key] || p.Source == "" || p.Query == "" || p.Records == nil || *p.Records < 0 || *p.Records > remaining {
			return fmt.Errorf("invalid completed pair or records count for %q / %q", p.Source, p.Query)
		}
		seen[key] = true
		remaining -= *p.Records
		p.BatchPair.Records = *p.Records
		s.Completed = append(s.Completed, p.BatchPair)
	}
	if remaining != 0 {
		return fmt.Errorf("completed records do not cover result_count")
	}
	skipped := 0
	unavailable := map[string]string{}
	for _, f := range state.Failures {
		key := search.PairKey(f.Source, f.Query)
		if seen[key] || f.Source == "" || (!f.Skipped && f.Query == "") || f.Error == "" {
			return fmt.Errorf("invalid failure for %q / %q", f.Source, f.Query)
		}
		seen[key] = true
		if f.Skipped && (!state.RetriedOutsideJob || f.Query == "") {
			skipped++
			unavailable[f.Source] = f.Error
		}
		f.Error = safeText(f.Error)
		s.FailedPairs = append(s.FailedPairs, f)
	}
	// search resume counts every remaining failure (including skips) and
	// computes pending pairs without excluding unconfigured providers.
	failures := len(state.Failures) - skipped
	if state.RetriedOutsideJob {
		failures = len(state.Failures)
		unavailable = nil
	}
	if skipped != s.Skipped || failures != s.Failures {
		return fmt.Errorf("failure counts disagree with manifest.json")
	}
	state.BatchState.Completed = s.Completed
	if search.PendingPairs(&state.BatchState, s.Queries, s.Sources, unavailable) != s.Pending {
		return fmt.Errorf("incomplete pair evidence: pending count disagrees with manifest.json")
	}
	return nil
}
