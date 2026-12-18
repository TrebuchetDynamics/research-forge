package search

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

const RankedResultsFile = "ranked-results.json"

type RankedDiscovery struct {
	SchemaVersion string                 `json:"schemaVersion"`
	Checksums     map[string]string      `json:"checksums"`
	Pairs         []BatchPair            `json:"pairs"`
	Failures      []BatchFailure         `json:"failures,omitempty"`
	Sources       map[string]SourceYield `json:"sources"`
	Groups        []RankedGroup          `json:"groups"`
}

type SourceYield struct {
	Unique  int `json:"unique"`
	Overlap int `json:"overlap"`
}

type RankedGroup struct {
	library.ReviewGroup
	Title     string              `json:"title"`
	Score     float64             `json:"score"`
	Positions []DiscoveryPosition `json:"positions"`
}

type DiscoveryPosition struct {
	Source       string              `json:"source"`
	Query        string              `json:"query"`
	Rank         int                 `json:"rank"`
	Contribution float64             `json:"contribution"`
	Identifiers  library.Identifiers `json:"identifiers"`
	URLs         []string            `json:"urls"`
}

// RankSavedDiscovery validates a single committed snapshot before replacing any output.
func RankSavedDiscovery(dir string) (RankedDiscovery, error) {
	var result RankedDiscovery
	checkpoint, err := os.ReadFile(filepath.Join(dir, BatchStateFile))
	if err != nil {
		return result, err
	}
	// A missing count is not evidence of a zero-yield pair. Keep the legacy
	// checkpoint reader permissive for resume, but require explicit counts here.
	var state struct {
		BatchState
		Completed []struct {
			BatchPair
			Records *int `json:"records"`
		} `json:"completed"`
	}
	if err := json.Unmarshal(checkpoint, &state); err != nil {
		return result, fmt.Errorf("parse %s: %w", BatchStateFile, err)
	}
	if state.SchemaVersion != "1" || state.Interrupted || state.StopReason != sources.StopCompleted || state.ResultCount == nil || *state.ResultCount < 0 {
		return result, fmt.Errorf("%s: need a completed v1 batch with result_count", BatchStateFile)
	}
	const results = "results.jsonl"
	data, err := os.ReadFile(filepath.Join(dir, results))
	if err != nil {
		return result, err
	}
	papers, prefix, err := CheckpointPrefix(results, data, state.ResultCount)
	if err != nil {
		return result, err
	}
	result = RankedDiscovery{
		SchemaVersion: "1",
		Failures:      state.Failures,
		Sources:       map[string]SourceYield{},
		Groups:        []RankedGroup{},
		Checksums:     map[string]string{BatchStateFile: digest(checkpoint), results: digest(prefix)},
	}
	for _, pair := range state.Completed {
		if pair.Records == nil {
			return result, fmt.Errorf("%s: missing records count for %q / %q", BatchStateFile, pair.Source, pair.Query)
		}
		pair.BatchPair.Records = *pair.Records
		result.Pairs = append(result.Pairs, pair.BatchPair)
	}
	return rankSnapshot(dir, result, papers)
}

// ValidateDiscoveryPrefix checks the saved traces before resume can spend more requests.
func ValidateDiscoveryPrefix(dir string, pairs []BatchPair, papers []library.PaperRecord) error {
	result := RankedDiscovery{Pairs: pairs, Sources: map[string]SourceYield{}, Checksums: map[string]string{}}
	_, err := result.assignPositions(dir, papers)
	return err
}

// RankDiscoveryPrefix ranks committed pairs even when the discovery round stopped early.
func RankDiscoveryPrefix(dir string, state BatchState) (RankedDiscovery, error) {
	data, err := os.ReadFile(filepath.Join(dir, "results.jsonl"))
	if err != nil {
		return RankedDiscovery{}, err
	}
	papers, prefix, err := CheckpointPrefix("results.jsonl", data, state.ResultCount)
	if err != nil {
		return RankedDiscovery{}, err
	}
	result := RankedDiscovery{SchemaVersion: "1", Pairs: state.Completed, Failures: state.Failures, Sources: map[string]SourceYield{}, Groups: []RankedGroup{}, Checksums: map[string]string{"results.jsonl": digest(prefix)}}
	return rankSnapshot(dir, result, papers)
}

func rankSnapshot(dir string, result RankedDiscovery, papers []library.PaperRecord) (RankedDiscovery, error) {
	positions, err := result.assignPositions(dir, papers)
	if err != nil {
		return result, err
	}
	result.fuse(papers, positions)
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return result, err
	}
	return result, filetxn.Replace(filepath.Join(dir, RankedResultsFile), append(encoded, '\n'), 0644)
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// CanonicalProvider folds both CLI names for the ADS connector. Keep the saved
// spelling on positions, but compare provenance and count votes by provider.
func CanonicalProvider(source string) string {
	if source == "nasa-ads" {
		return "ads"
	}
	return source
}

// Completed is append order, even if a resume changed the active worklist.
func (r *RankedDiscovery) assignPositions(dir string, papers []library.PaperRecord) ([]DiscoveryPosition, error) {
	positions := make([]DiscoveryPosition, 0, len(papers))
	seen := map[string]bool{}
	for _, pair := range r.Pairs {
		key := PairKey(pair.Source, pair.Query)
		if seen[key] || strings.TrimSpace(pair.Source) == "" || strings.TrimSpace(pair.Query) == "" || pair.Records < 0 || pair.Records > len(papers)-len(positions) {
			return nil, fmt.Errorf("invalid or duplicate completed pair %q / %q (%d records)", pair.Source, pair.Query, pair.Records)
		}
		seen[key] = true
		provider := CanonicalProvider(pair.Source)
		r.Sources[provider] = SourceYield{}
		path := pair.RawFile
		if _, used := r.Checksums[path]; used || path != filepath.Join("raw", filepath.Base(path)) || strings.Contains(filepath.Base(path), `\`) {
			return nil, fmt.Errorf("invalid or repeated raw path %q", path)
		}
		rawDir, err := os.Lstat(filepath.Join(dir, "raw"))
		if err != nil || !rawDir.IsDir() {
			return nil, fmt.Errorf("invalid raw directory for %q", path)
		}
		full := filepath.Join(dir, path)
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("missing or invalid raw path %q", path)
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			return nil, err
		}
		r.Checksums[path] = digest(raw)
		rest := string(raw)
		for rank := 1; rank <= pair.Records; rank++ {
			p := papers[len(positions)]
			line, next, _ := strings.Cut(rest, "\n")
			rest = next
			doi, title, ok := strings.Cut(line, "\t")
			if !ok || title == "" || doi != p.Identifiers.DOI || title != strings.Join(strings.Fields(p.Title), " ") {
				return nil, fmt.Errorf("%s row %d: expected DOI and title matching results.jsonl record %d", path, rank, len(positions)+1)
			}
			if _, err := library.NewPaperRecord(library.PaperRecordInput{Title: p.Title, Identifiers: p.Identifiers}); err != nil {
				return nil, fmt.Errorf("%s row %d: invalid results.jsonl record %d: %w", path, rank, len(positions)+1, err)
			}
			for _, ref := range p.SourceRefs {
				if CanonicalProvider(ref.Source) != provider {
					return nil, fmt.Errorf("%s row %d: source %q does not match %q", path, rank, ref.Source, pair.Source)
				}
			}
			positions = append(positions, DiscoveryPosition{Source: pair.Source, Query: pair.Query, Rank: rank, Identifiers: p.Identifiers, URLs: p.URLs})
		}
		if rest != "" {
			return nil, fmt.Errorf("%s: extra raw rows after %d records", path, pair.Records)
		}
	}
	if len(positions) != len(papers) {
		return nil, fmt.Errorf("%d unassigned results.jsonl records after completed pairs", len(papers)-len(positions))
	}
	return positions, nil
}

func (r *RankedDiscovery) fuse(papers []library.PaperRecord, positions []DiscoveryPosition) {
	for _, group := range library.ReviewGroups(papers) {
		g := RankedGroup{ReviewGroup: group, Title: papers[group.RecordIndexes[0]].Title}
		best := map[string]int{}
		for _, index := range group.RecordIndexes {
			p := positions[index]
			provider := CanonicalProvider(p.Source)
			if prev, ok := best[provider]; !ok || p.Rank < g.Positions[prev].Rank {
				best[provider] = len(g.Positions)
			}
			g.Positions = append(g.Positions, p)
		}
		// Sum in contribution order so equivalent votes tie regardless of map iteration.
		votes := make([]float64, 0, len(best))
		for source, index := range best {
			y := r.Sources[source]
			if len(best) == 1 {
				y.Unique++
			} else {
				y.Overlap++
			}
			r.Sources[source] = y
			p := &g.Positions[index]
			p.Contribution = 1 / (60 + float64(p.Rank))
			votes = append(votes, p.Contribution)
		}
		slices.Sort(votes)
		for _, vote := range votes {
			g.Score += vote
		}
		r.Groups = append(r.Groups, g)
	}
	slices.SortStableFunc(r.Groups, func(a, b RankedGroup) int { return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.ID, b.ID)) })
}
