package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

func TestRankSavedDiscovery(t *testing.T) {
	run := func(t *testing.T, dir string) search.RankedDiscovery {
		t.Helper()
		var out, msg bytes.Buffer
		if code := Execute([]string{"--json", "search", "rank-results", "--dir", dir}, &out, &msg); code != 0 {
			t.Fatal(code, out.String(), msg.String())
		}
		var envelope struct{ Data search.RankedDiscovery }
		if err := json.Unmarshal(out.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Data
	}
	fixture := func(t *testing.T) string {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "raw"), 0755); err != nil {
			t.Fatal(err)
		}
		state := searchBatchState{SchemaVersion: "1", Queries: []string{"first", "later"}, Sources: []string{"openalex", "crossref", "wigolo"}}
		state.StopReason = sources.StopCompleted
		var papers []library.PaperRecord
		add := func(source, query string, ids ...string) {
			pair := searchBatchStatePair{Source: source, Query: query, Records: len(ids), RawFile: "raw/" + source + "-" + query + ".txt"}
			if source == "wigolo" {
				pair.Wigolo = &sources.WigoloDiagnostics{Status: "ok", EffectiveLimit: 5}
			}
			start := len(papers)
			for _, id := range ids {
				p := library.PaperRecord{Title: "Shared  title", SourceRefs: []library.SourceRef{{Source: source}}, URLs: []string{"https://example.org/" + id}}
				if strings.HasPrefix(id, "W") {
					p.Identifiers.OpenAlexID = id
				} else {
					p.Identifiers.DOI = "10.1234/" + id
				}
				papers = append(papers, p)
			}
			if err := writeSearchBatchRaw(filepath.Join(dir, pair.RawFile), papers[start:]); err != nil {
				t.Fatal(err)
			}
			state.RecordCompleted(pair)
		}
		// An earlier gap was retried last; checkpoint order, not the worklist, owns rows.
		add("crossref", "first", "a", "c")
		add("wigolo", "first", "a", "b")
		add("openalex", "later", "d", "a")
		add("openalex", "first", "a", "d", "W1", "W2")
		count := len(papers)
		state.ResultCount = &count
		if err := writeSearchBatchState(dir, state); err != nil {
			t.Fatal(err)
		}
		if err := writeSearchBatchJSONL(filepath.Join(dir, "results.jsonl"), papers); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	t.Run("primary", func(t *testing.T) {
		got := run(t, fixture(t))
		if got.SchemaVersion != "1" || len(got.Groups) != 6 {
			t.Fatal(got)
		}
		for i, id := range []string{"a", "d", "b", "c"} {
			g := got.Groups[i]
			want := []float64{3.0 / 61, 1.0 / 61, 1.0 / 62, 1.0 / 62}[i]
			if g.ID != "doi:10.1234/"+id || math.Abs(g.Score-want) > 1e-15 {
				t.Fatal(g)
			}
		}
		p := got.Groups[0].Positions
		if len(p) != 4 || p[1].Source != "wigolo" || p[1].URLs[0] != "https://example.org/a" || p[1].Identifiers.DOI != "10.1234/a" || p[2].Rank != 2 || p[3].Rank != 1 || p[3].Query != "first" {
			t.Fatal(p)
		}
		if p[2].Contribution != 0 || p[3].Contribution != 1.0/61 || p[1].Contribution != 1.0/61 {
			t.Fatal(p)
		}
		if got.Sources["wigolo"].Unique != 1 || got.Sources["wigolo"].Overlap != 1 || got.Sources["openalex"].Unique != 3 {
			t.Fatal(got.Sources)
		}
	})
	t.Run("provider aliases", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `{"response":{"docs":[{"bibcode":"2025Test","title":["Dust spectrum"]}]}}`)
		}))
		defer server.Close()
		t.Setenv("RFORGE_ADS_URL", server.URL)
		t.Setenv("RFORGE_ADS_TOKEN", "local")
		dir := t.TempDir()
		if code, _, msg := runSearchBatch(t, "--sources", "nasa-ads,ads", "--query", "dust", "--out", dir); code != 0 {
			t.Fatal(msg)
		}
		got := run(t, dir)
		if len(got.Groups) != 1 || len(got.Groups[0].Positions) != 2 || got.Groups[0].Positions[0].Source != "nasa-ads" || got.Groups[0].Score != 1.0/61 || got.Sources["ads"].Unique != 1 {
			t.Fatal(got)
		}
	})
	t.Run("boundary", func(t *testing.T) {
		calls := paperEndpoint(t, false)
		dir := t.TempDir()
		if code, _, msg := runSearchBatch(t, "--sources", "wigolo", "--query", "dust?", "--query", "dust.", "--out", dir); code != 0 {
			t.Fatal(msg)
		}
		got := run(t, dir)
		if len(got.Groups) != 2 || len(got.Pairs) != 2 || got.Pairs[0].Records != 0 || got.Pairs[0].Wigolo.Discarded != 2 || got.Pairs[1].Wigolo.Status != "partial" || got.Sources["wigolo"].Unique != 2 || calls.Load() != 2 {
			t.Fatal(got)
		}
		var out, msg bytes.Buffer
		if Execute([]string{"search", "rank-results", "--dir", dir}, &out, &msg) != 0 || !strings.Contains(out.String(), "wigolo: 2 unique, 0 overlapping") || !strings.Contains(msg.String(), `wigolo "dust?": partial`) {
			t.Error(out.String(), msg.String())
		}
		path := filepath.Join(dir, "batch-state.json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, bytes.Replace(data, []byte(`"records": 0`), []byte(`"records": null`), 1), 0644); err != nil {
			t.Fatal(err)
		}
		msg.Reset()
		if Execute([]string{"search", "rank-results", "--dir", dir}, &out, &msg) == 0 || !strings.Contains(msg.String(), "records") {
			t.Fatal("missing count treated as zero", msg.String())
		}

	})
	t.Run("recovery", func(t *testing.T) {
		dir := fixture(t)
		read := func(name string) []byte {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		write := func(name string, b []byte) {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0644); err != nil {
				t.Fatal(err)
			}
		}
		got := run(t, dir)
		saved := read("ranked-results.json")
		for _, name := range []string{"batch-state.json", "results.jsonl", "raw/openalex-first.txt"} {
			if got.Checksums[name] != fmt.Sprintf("%x", sha256.Sum256(read(name))) {
				t.Fatal(name, got.Checksums)
			}
		}
		write("results.jsonl", append(read("results.jsonl"), `{"torn`...))
		run(t, dir)
		if !bytes.Equal(saved, read("ranked-results.json")) {
			t.Fatal("rerank changed bytes")
		}
		state := readBatchState(t, dir)
		bad := func(want string) {
			t.Helper()
			var out, msg bytes.Buffer
			if Execute([]string{"search", "rank-results", "--dir", dir}, &out, &msg) == 0 || !strings.Contains(msg.String(), want) || !bytes.Equal(saved, read("ranked-results.json")) {
				t.Fatal(msg.String())
			}
		}
		results := read("results.jsonl")
		write("results.jsonl", bytes.Replace(results, []byte(`"W1"`), []byte(`""`), 1))
		bad("identifier")
		write("results.jsonl", results)
		name := state.Completed[0].RawFile
		raw := read(name)
		for _, text := range []string{"10.1234/a\tShared title\textra\n", strings.Replace(string(raw), "/a", "/b", 1)} {
			write(name, []byte(text))
			bad(name)
		}
		write(name, raw)
		state.Completed[0].RawFile = "raw/../results.jsonl"
		if err := writeSearchBatchState(dir, state); err != nil {
			t.Fatal(err)
		}
		bad("raw path")
		state.Completed[0].RawFile = name
		state.Completed = state.Completed[:3]
		if err := writeSearchBatchState(dir, state); err != nil {
			t.Fatal(err)
		}
		bad("unassigned")
	})
}
