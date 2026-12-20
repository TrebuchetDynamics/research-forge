package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
)

// `rforge brief` sends users to `search resume --failures` after a rate limit.
// That recovery must leave the topic directory as consistent as a clean batch:
// every derived file reflects the recovered records and a current engine
// receipt covers them.
func TestSearchResumeRefreshesDerivedOutputsAndReceipt(t *testing.T) {
	var limited atomic.Bool
	limited.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query().Get("query")
		if strings.Contains(query, "chaos") && limited.Load() {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(query, "chaos") {
			_, _ = w.Write([]byte(`{"data":[{"paperId":"s2-chaos","title":"Recovered chaos paper","year":2021,"externalIds":{"DOI":"10.1/chaos"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"paperId":"s2-fractal","title":"First fractal paper","year":2020,"externalIds":{"DOI":"10.1/fractal"}}]}`))
	}))
	defer server.Close()
	t.Setenv("RFORGE_SEMANTIC_SCHOLAR_URL", server.URL)
	t.Setenv("RFORGE_SEMANTIC_SCHOLAR_API_KEY", "")

	out := t.TempDir()
	queries := filepath.Join(t.TempDir(), "queries.txt")
	if err := os.WriteFile(queries, []byte("fractal IFS\nchaos attractors\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	if code := Execute([]string{"search", "batch", "--queries", queries, "--sources", "semantic-scholar", "--out", out, "--continue-on-error", "--stats"}, stdout, stderr); code != 0 {
		t.Fatalf("batch exit = %d: %s%s", code, stdout, stderr)
	}
	read := func(name string) string {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	if strings.Contains(read("results-deduped.jsonl"), "Recovered chaos paper") || !strings.Contains(read("failures.jsonl"), "chaos attractors") {
		t.Fatalf("fixture did not produce one failed pair: %s", read("failures.jsonl"))
	}

	limited.Store(false)
	stdout.Reset()
	stderr.Reset()
	if code := Execute([]string{"search", "resume", "--failures", filepath.Join(out, "failures.jsonl"), "--out", out}, stdout, stderr); code != 0 {
		t.Fatalf("resume exit = %d: %s%s", code, stdout, stderr)
	}

	for _, name := range []string{"results.jsonl", "results-deduped.jsonl", "results.md"} {
		body := read(name)
		if !strings.Contains(body, "First fractal paper") || !strings.Contains(body, "Recovered chaos paper") {
			t.Errorf("%s does not hold both the prior and the recovered record:\n%s", name, body)
		}
	}
	if md := read("results.md"); !strings.Contains(md, "Deduped records: 2") || strings.Contains(md, "## Failures") {
		t.Errorf("results.md still describes the pre-resume state:\n%s", md)
	}
	if stats := read("search-stats.txt"); !strings.Contains(stats, "Records: 2\n") || !strings.Contains(stats, "Deduped records: 2\n") || !strings.Contains(stats, "Failures: 0\n") {
		t.Errorf("search-stats.txt still describes the pre-resume state:\n%s", stats)
	}

	validation, outputs, err := provenance.LatestRunOutputs(out, "search.batch")
	if err != nil {
		t.Fatalf("no current engine receipt after resume: %v", err)
	}
	if validation.Level != provenance.EngineVerified {
		t.Errorf("level = %q, want engine_verified", validation.Level)
	}
	covered := map[string]bool{}
	for _, output := range outputs {
		covered[output.Path] = true
	}
	for _, name := range []string{"results.jsonl", "results-deduped.jsonl", "results.md", "failures.jsonl", "manifest.json", "batch-state.json", "search-stats.txt"} {
		if !covered[name] {
			t.Errorf("receipt does not cover %s (covers %v)", name, covered)
		}
	}
}

// A resume into a directory that never held a batch has no stats file to
// refresh and must not invent one.
func TestSearchResumeIntoNewDirDoesNotInventStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"paperId":"abc","title":"Fractal IFS","year":2020}]}`))
	}))
	defer server.Close()
	t.Setenv("RFORGE_SEMANTIC_SCHOLAR_URL", server.URL)

	prev, out := t.TempDir(), t.TempDir()
	writeSearchFailures(t, prev, `{"source":"semantic-scholar","query":"fractal IFS","error":"rate limited"}`+"\n")
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	if code := Execute([]string{"search", "resume", "--failures", filepath.Join(prev, "failures.jsonl"), "--out", out}, stdout, stderr); code != 0 {
		t.Fatalf("resume exit = %d: %s%s", code, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "search-stats.txt")); !os.IsNotExist(err) {
		t.Errorf("search-stats.txt created without a prior stats file: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(out, "results-deduped.jsonl"))
	if err != nil || !strings.Contains(string(body), "Fractal IFS") {
		t.Errorf("results-deduped.jsonl = %q, %v", body, err)
	}
}

// A failures file can hold only a source-level entry with no query. The
// receipt still needs a question, so the resume must not fail after it has
// replaced the outputs.
func TestSearchResumeSucceedsWhenFailuresNameNoQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()
	t.Setenv("RFORGE_SEMANTIC_SCHOLAR_URL", server.URL)

	prev, out := t.TempDir(), t.TempDir()
	writeSearchFailures(t, prev, `{"source":"semantic-scholar","query":"","error":"rate limited; skipped 2 queries","skipped":true}`+"\n")
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	if code := Execute([]string{"search", "resume", "--failures", filepath.Join(prev, "failures.jsonl"), "--out", out}, stdout, stderr); code != 0 {
		t.Fatalf("resume exit = %d: %s%s", code, stdout, stderr)
	}
	if _, _, err := provenance.LatestRunOutputs(out, "search.batch"); err != nil {
		t.Errorf("no engine receipt after resume: %v", err)
	}
}

// A receipt that cannot be written must not leave new outputs in place under
// a stale receipt: the directory goes back to its state before the resume.
func TestSearchResumeRollsBackOutputsWhenReceiptFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"paperId":"abc","title":"Fractal IFS","year":2020}]}`))
	}))
	defer server.Close()
	t.Setenv("RFORGE_SEMANTIC_SCHOLAR_URL", server.URL)

	prev, out := t.TempDir(), t.TempDir()
	writeSearchFailures(t, prev, `{"source":"semantic-scholar","query":"fractal IFS","error":"rate limited"}`+"\n")
	// A regular file where the receipt directory belongs makes the receipt fail.
	if err := os.WriteFile(filepath.Join(out, "provenance"), []byte("not a directory\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	code := Execute([]string{"search", "resume", "--failures", filepath.Join(prev, "failures.jsonl"), "--out", out}, stdout, stderr)
	if code == 0 {
		t.Fatalf("resume exit = 0, want a provenance failure: %s%s", stdout, stderr)
	}
	for _, name := range []string{"results.jsonl", "results-deduped.jsonl", "results.md", "failures.jsonl"} {
		if _, err := os.Stat(filepath.Join(out, name)); !os.IsNotExist(err) {
			t.Errorf("%s was left in place after the receipt failed: %v", name, err)
		}
	}
}
