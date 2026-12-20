package research_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/research"
)

const briefRows = `{"title":"Older","year":2000}
{"title":"Newest","year":2025}
`

func briefMarkdown(t *testing.T, dir string) string {
	t.Helper()
	result, err := (research.Service{}).Brief(research.BriefOptions{SearchDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return result.Markdown
}

func TestBriefOrdersPapersByCurrentRanking(t *testing.T) {
	dir := session(t, t.TempDir(), "search", briefRows)
	// Group indexes refer to raw results, not the two deduplicated rows.
	raw := `{"title":"Newest","year":2025}` + "\n" + briefRows
	rank := fmt.Sprintf(`{"schemaVersion":"1","checksums":{"results.jsonl":"%x"},"groups":[{"title":"Older","recordIndexes":[1]},{"title":"Newest","recordIndexes":[0,2]}]}`, sha256.Sum256([]byte(raw)))
	for name, data := range map[string]string{"results.jsonl": raw, "ranked-results.json": rank} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	got := briefMarkdown(t, dir)
	if !strings.Contains(got, "## Top Ranked Papers\n") || !strings.Contains(got, "| 1 | Older | 2000 |") || !strings.Contains(got, "| 2 | Newest | 2025 |") || strings.Contains(got, "| 3 |") {
		t.Fatal(got)
	}
}

func TestBriefLabelsRecencyWhenRankingAbsentOrStale(t *testing.T) {
	stale := fmt.Sprintf(`{"checksums":{"results.jsonl":"%x"},"groups":[{"recordIndexes":[0]},{"recordIndexes":[1]}]}`, sha256.Sum256([]byte(strings.TrimSpace(briefRows))))
	for name, rank := range map[string]string{"absent": "", "unreadable": "{", "stale": stale} {
		t.Run(name, func(t *testing.T) {
			dir := session(t, t.TempDir(), "search", briefRows)
			if err := os.WriteFile(filepath.Join(dir, "results.jsonl"), []byte(briefRows), 0644); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "ranked-results.json")
			if rank != "" {
				if err := os.WriteFile(path, []byte(rank), 0644); err != nil {
					t.Fatal(err)
				}
			}
			got := briefMarkdown(t, dir)
			if !strings.Contains(got, "## Most Recent Papers\n") || !strings.Contains(got, "| 1 | Newest | 2025 |") || !strings.Contains(got, "rforge search rank-results --dir "+dir) {
				t.Fatal(got)
			}
			after, err := os.ReadFile(path)
			if string(after) != rank || (rank == "" && !os.IsNotExist(err)) {
				t.Fatal("brief changed ranking")
			}
		})
	}
}

func TestBriefTitleCountsQueries(t *testing.T) {
	dir := session(t, t.TempDir(), "search", briefRows)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"queries":["first","second","third"]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if got := briefMarkdown(t, dir); !strings.HasPrefix(got, "# Research Brief: first (+2 other queries)\n") {
		t.Fatal(got)
	}
}
