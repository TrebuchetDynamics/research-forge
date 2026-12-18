package research

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
	"github.com/TrebuchetDynamics/research-forge/internal/security"
)

type ClaimReference struct {
	claims.CoverageRow
	Candidates   []DiscoveryCandidate `json:"candidates"`
	DiscoveryGap string               `json:"discoveryGap,omitempty"`
	Repair       string               `json:"repair,omitempty"`
}

type DiscoveryCandidate struct {
	Batch     string `json:"batch"`
	JobID     string `json:"job_id,omitempty"`
	RawSHA256 string `json:"rawSha256,omitempty"`
	Source    string `json:"source"`
	Query     string `json:"query"`
	Result    int    `json:"result"`
	provenance.Validation
}

// ClaimTrail reads only explicitly selected local topics, in lexical order.
// A candidate proves neither import lineage nor the truth of a claim.
func ClaimTrail(rows []claims.CoverageRow, dir string) ([]ClaimReference, []string, error) {
	refs := make([]ClaimReference, len(rows))
	for i, row := range rows {
		refs[i] = ClaimReference{CoverageRow: row, Candidates: []DiscoveryCandidate{}, DiscoveryGap: "no matching committed batch result"}
		if dir == "" {
			refs[i].DiscoveryGap = "supply --research-dir to check local search batches"
		}
		if row.GapReason != "" {
			refs[i].Repair = "check the library and restore the cited parsed document or review the reference"
		}
	}
	if dir == "" {
		return refs, nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	dirs := []string{dir}
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, filepath.Join(dir, entry.Name()))
		}
	}
	var gaps []string
	for _, topic := range dirs {
		if _, err := os.Lstat(filepath.Join(topic, search.BatchStateFile)); os.IsNotExist(err) {
			continue
		}
		if err := matchBatch(refs, topic); err != nil {
			gaps = append(gaps, fmt.Sprintf("%s: %v; restore matching batch-state.json and results.jsonl", safeText(filepath.Base(topic)), err))
		}
	}
	return refs, gaps, nil
}

func matchBatch(refs []ClaimReference, dir string) error {
	for _, name := range []string{search.BatchStateFile, "results.jsonl"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("missing or unsafe %s", name)
		}
	}
	state, ok, err := search.ReadBatchState(dir)
	if err != nil || !ok {
		return fmt.Errorf("unreadable checkpoint")
	}
	papers, err := search.LoadCheckpointResults(filepath.Join(dir, "results.jsonl"), state.ResultCount)
	if err != nil {
		return fmt.Errorf("invalid committed results")
	}
	// Batch writes results in completion order. Retry/legacy data with an
	// unexplained prefix cannot safely be attributed to a particular query.
	remaining := len(papers)
	for _, p := range state.Completed {
		if p.Records < 0 || p.Records > remaining {
			return fmt.Errorf("invalid pair count")
		}
		remaining -= p.Records
	}
	if remaining != 0 {
		return fmt.Errorf("incomplete pair mapping")
	}
	validation, outputs, err := provenance.LatestRunOutputs(dir, "search.batch")
	covered := map[string]string{}
	for _, o := range outputs {
		covered[o.Path] = o.SHA256
	}
	pos := 0
	for _, pair := range state.Completed {
		v := validation
		raw := covered[pair.RawFile]
		if err != nil || covered[search.BatchStateFile] == "" || covered["results.jsonl"] == "" || raw == "" || filepath.Dir(pair.RawFile) != "raw" {
			raw = ""
			v = provenance.Validation{Level: provenance.Unverified, Warnings: []string{"missing or changed batch receipt or outputs; restore the matching receipt, event and batch files"}}
		}
		query := safeText(pair.Query)
		if _, leak := security.DetectShareabilityLeak(pair.Query); leak {
			query = "[redacted]"
		}
		for i, ref := range refs {
			index := slices.IndexFunc(papers[pos:pos+pair.Records], ref.MatchesResult)
			if index < 0 {
				continue
			}
			refs[i].DiscoveryGap = ""
			refs[i].Candidates = append(ref.Candidates, DiscoveryCandidate{
				Batch: safeText(filepath.Base(dir)), JobID: safeText(state.JobID), RawSHA256: raw,
				Source: safeText(pair.Source), Query: query, Result: pos + index + 1, Validation: v,
			})
		}
		pos += pair.Records
	}
	return nil
}
