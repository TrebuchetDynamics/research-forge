package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResearchSnapshotDiff(t *testing.T) {
	const a = `{"Title":"Ocean heat","Identifiers":{"DOI":"10.5555/sea"},"SourceRefs":[{"Source":"crossref","RetrievedAt":"2024"}]}`
	const b = `{"Title":"Dry land","Identifiers":{"PMID":"22"}}`
	const duplicate = `{"Title":"Ocean heat","Identifiers":{"DOI":"https://doi.org/10.5555/SEA","OpenAlexID":"W2"},"SourceRefs":[{"Source":"openalex","RetrievedAt":"2025"}]}`
	write := func(dir, name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	batch := func(t *testing.T, rows ...string) string {
		dir := t.TempDir()
		m := searchBatchManifest{SchemaVersion: "1", CreatedAt: "2025-01-01T00:00:00Z", Queries: []string{"climate"}, Sources: []string{"openalex", "crossref"}, Limit: 10, Results: len(rows)}
		if err := writeJSONFile(filepath.Join(dir, "manifest.json"), m); err != nil {
			t.Fatal(err)
		}
		write(dir, "results.jsonl", strings.Join(rows, "\n")+"\n")
		write(dir, "results-deduped.jsonl", "not an input")
		return dir
	}
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := Execute(args, &out, &stderr); code != 0 {
			t.Fatalf("exit %d: %s %s", code, out.String(), stderr.String())
		}
		return out.String()
	}
	type group struct {
		ID            string
		Before, After json.RawMessage
		Fields        []string
	}
	type report struct {
		Added, Changed, Unchanged, Unobserved, Unresolved []group
		CoverageWarnings                                  []string
	}
	diff := func(t *testing.T, left, right string) report {
		t.Helper()
		var r struct{ Data report }
		text := run(t, "--json", "diff", left, right)
		if err := json.Unmarshal([]byte(text), &r); err != nil {
			t.Fatal(err)
		}
		return r.Data
	}
	t.Run("primary", func(t *testing.T) {
		left := batch(t, a, b)
		right := batch(t, b, duplicate, a)
		if r := diff(t, left, right); len(r.Unchanged) != 2 || len(r.Added)+len(r.Changed)+len(r.Unobserved) != 0 {
			t.Fatalf("duplication: %+v", r)
		}
		write(right, "results.jsonl", strings.Join([]string{b, strings.Replace(a, "Ocean", "Marine", 1), strings.Replace(duplicate, "Ocean", "Marine", 1)}, "\n"))
		r := diff(t, left, right)
		if len(r.Changed) != 1 || r.Changed[0].ID != "doi:10.5555/sea" || !bytes.Contains(r.Changed[0].Before, []byte("Ocean heat")) || !bytes.Contains(r.Changed[0].After, []byte("Marine heat")) {
			t.Fatalf("revision: %+v", r)
		}
		md := run(t, "diff", left, right)
		for _, want := range []string{"Ocean heat", "Marine heat", "exact_doi", "results.jsonl", "manifest.json", "2025-01-01", "climate", "crossref"} {
			if !strings.Contains(md, want) {
				t.Errorf("missing %q: %s", want, md)
			}
		}
	})
	t.Run("metadata", func(t *testing.T) {
		const first = `{"Title":"Ocean heat","Authors":[{"Family":"Lee"}],"Year":2024,"Identifiers":{"DOI":"10.5555/sea"},"SourceRefs":[{"Metadata":{"version":"1","publication_dates":"2024-01-01","content_hash":"abc"}}]}`
		const next = `{"Title":" OCEAN  heat ","Authors":[{"Family":"Li"}],"Year":2025,"Identifiers":{"DOI":"10.5555/sea"},"SourceRefs":[{"Metadata":{"version":"2","publication_dates":"2025-01-01","content_hash":"def"}}]}`
		r := diff(t, batch(t, first), batch(t, next))
		if len(r.Changed) != 1 || strings.Join(r.Changed[0].Fields, ",") != "authors,content_hash,date,version,year" {
			t.Fatalf("comparable fields: %+v", r.Changed)
		}
	})
	t.Run("saved batch", func(t *testing.T) {
		server := openAlexBatchServer(nil, "Ocean")
		defer server.Close()
		t.Setenv("RFORGE_OPENALEX_URL", server.URL)
		dir := t.TempDir()
		run(t, "search", "batch", "--query", "heat", "--sources", "openalex", "--out", dir)
		server.Close()
		r := diff(t, dir, dir)
		if len(r.Unchanged) != 1 || len(r.CoverageWarnings) > 0 {
			t.Fatalf("saved search: %+v", r)
		}
		if md := run(t, "diff", dir, dir); !strings.Contains(md, "Request cap:") || strings.Contains(md, "MaxAPICalls:") {
			t.Errorf("expected readable coverage limits: %s", md)
		}
	})
	t.Run("skipped retry", func(t *testing.T) {
		calls := paperEndpoint(t, true)
		dir := t.TempDir()
		run(t, "--project", t.TempDir(), "search", "batch", "--sources", "wigolo", "--query", "dust", "--out", dir, "--continue-on-error")
		t.Setenv("RFORGE_WIGOLO_URL", "")
		run(t, "search", "resume", "--failures", filepath.Join(dir, "failures.jsonl"), "--out", dir)
		r := diff(t, dir, dir)
		if calls.Load() != 1 || !strings.Contains(strings.Join(r.CoverageWarnings, " "), "provider failures or skips") {
			t.Fatalf("skipped retry coverage: %+v", r)
		}
	})
	t.Run("boundary", func(t *testing.T) {
		const unknown = `{"Title":"Ocean heat"}`
		left := batch(t, a, b, unknown)
		right := batch(t, a, `{"Title":"Ocean heat","Identifiers":{"DOI":"10.5555/edition"},"SourceRefs":[{"Source":"crossref","Metadata":{"relations":"is-version-of:10.5555/sea"}}]}`, unknown)
		write(right, "manifest.json", `{"schemaVersion":"1","createdAt":"2026-01-01T00:00:00Z","queries":["heat"],"sources":["crossref","arxiv"],"results":3,"limit":3,"failures":1}`)
		write(right, "batch-state.json", `{"schemaVersion":"1","queries":["heat"],"sources":["crossref","arxiv"],"limit":3,"result_count":3,"completed":[{"source":"crossref","query":"heat","records":3}],"failures":[{"source":"arxiv","query":"heat","error":"offline"}]}`)
		r := diff(t, left, right)
		if len(r.Added) != 1 || r.Added[0].ID != "doi:10.5555/edition" || len(r.Unchanged) != 1 || len(r.Unobserved) != 1 || len(r.Unresolved) != 2 {
			t.Fatalf("groups: %+v", r)
		}
		for _, want := range []string{"query", "provider", "caps differ", "result cap reached", "failure"} {
			if !strings.Contains(strings.Join(r.CoverageWarnings, " "), want) {
				t.Errorf("missing %q in %v", want, r.CoverageWarnings)
			}
		}
		if md := run(t, "diff", left, right); !strings.Contains(md, "is-version-of:10.5555/sea") || !strings.Contains(md, "Unobserved") {
			t.Fatal(md)
		}
	})
	t.Run("provider aliases", func(t *testing.T) {
		left, right := batch(t, b), batch(t, b)
		for dir, source := range map[string]string{left: "ads", right: "nasa-ads"} {
			write(dir, "manifest.json", fmt.Sprintf(`{"schemaVersion":"1","createdAt":"2026-01-01T00:00:00Z","queries":["heat"],"sources":[%q],"results":1,"limit":3}`, source))
		}
		if r := diff(t, left, right); strings.Contains(strings.Join(r.CoverageWarnings, " "), "provider set differs") {
			t.Fatal(r.CoverageWarnings)
		}
	})
	t.Run("compatibility", func(t *testing.T) {
		left, right := batch(t, a), batch(t, a)
		const state = `{"schemaVersion":"1","queries":["climate"],"sources":["openalex","crossref"],"limit":10,"result_count":1,"completed":[{"source":"crossref","query":"climate","records":1},{"source":"openalex","query":"climate","records":0}]}`
		write(right, "batch-state.json", state)
		text := run(t, "--json", "diff", left, right)
		if !strings.Contains(text, fmt.Sprintf("%x", sha256.Sum256([]byte(a+"\n")))) || run(t, "--json", "diff", left, right) != text {
			t.Fatal("missing digest or non-reproducible JSON")
		}
		write(right, "results.jsonl", a+"\n{torn")
		if run(t, "--json", "diff", left, right) != text {
			t.Fatal("uncommitted tail changed report")
		}
		for _, bad := range []struct{ name, data string }{
			{"results.jsonl", "{"}, {"results.jsonl", ""},
			{"results.jsonl", duplicate},
			{"batch-state.json", strings.Replace(state, `"records":1`, `"records":2`, 1)},
			{"batch-state.json", strings.Replace(state, `,"records":0`, "", 1)},
			{"batch-state.json", strings.Replace(state, `,"result_count":1`, "", 1)},
			{"batch-state.json", strings.Replace(state, `"result_count":1`, `"result_count":1,"coverage":{"unique_records":1}`, 1)},
			{"batch-state.json", "null"}, {"manifest.json", "{}"},
		} {
			write(right, "results.jsonl", a)
			write(right, "batch-state.json", state)
			write(right, bad.name, bad.data)
			var out, stderr bytes.Buffer
			if Execute([]string{"diff", left, right}, &out, &stderr) == 0 || out.Len() != 0 || !strings.Contains(stderr.String(), right) {
				t.Errorf("%v: %s / %s", bad, out.String(), stderr.String())
			}
		}
	})
}
