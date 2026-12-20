package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The batch and resume summaries are the first lines a user reads after a
// sweep; they must spell "query" and "queries" as words.
func TestSearchSummariesSpellQueryCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total":1,"offset":0,"data":[{"paperId":"abc","title":"Fractal IFS","year":2020}]}`))
	}))
	defer server.Close()
	t.Setenv("RFORGE_SEMANTIC_SCHOLAR_URL", server.URL)
	t.Setenv("RFORGE_SEMANTIC_SCHOLAR_API_KEY", "")

	for _, tc := range []struct {
		queries, want string
	}{
		{"fractal IFS\n", "searched 1 query across "},
		{"fractal IFS\nchaos attractors\n", "searched 2 queries across "},
	} {
		queries := filepath.Join(t.TempDir(), "queries.txt")
		if err := os.WriteFile(queries, []byte(tc.queries), 0o600); err != nil {
			t.Fatal(err)
		}
		stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
		if code := Execute([]string{"search", "batch", "--queries", queries, "--sources", "semantic-scholar", "--out", t.TempDir()}, stdout, stderr); code != 0 {
			t.Fatalf("batch exit = %d: %s%s", code, stdout, stderr)
		}
		if !strings.Contains(stdout.String(), tc.want) {
			t.Errorf("batch stdout = %q, want %q", stdout.String(), tc.want)
		}
	}

	for _, tc := range []struct {
		failures, want string
	}{
		{`{"source":"semantic-scholar","query":"fractal IFS","error":"rate limited"}` + "\n", "resumed 1 failed query: "},
		{`{"source":"semantic-scholar","query":"fractal IFS","error":"rate limited"}` + "\n" + `{"source":"semantic-scholar","query":"chaos attractors","error":"timeout"}` + "\n", "resumed 2 failed queries: "},
	} {
		prev := t.TempDir()
		writeSearchFailures(t, prev, tc.failures)
		stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
		if code := Execute([]string{"search", "resume", "--failures", filepath.Join(prev, "failures.jsonl"), "--out", t.TempDir()}, stdout, stderr); code != 0 {
			t.Fatalf("resume exit = %d: %s%s", code, stdout, stderr)
		}
		if !strings.Contains(stdout.String(), tc.want) {
			t.Errorf("resume stdout = %q, want %q", stdout.String(), tc.want)
		}
	}
}
