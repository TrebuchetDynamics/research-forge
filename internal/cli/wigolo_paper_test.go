package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

func paperEndpoint(t *testing.T, failFirst bool) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || r.RequestURI != "/v1/search" || body["category"] != "papers" || body["read"] != 0.0 || len(body) != 5 {
			t.Errorf("unexpected request %s %v", r.URL, body)
		}
		limit := 20.0
		if body["query"] == "dust!" {
			limit = 4
		}
		if body["max_results"] != limit {
			t.Errorf("%v", body)
		}
		if failFirst && n == 1 {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, `{"status":"partial","reason":"some_engines_failed","results":[`)
		if body["query"] != "dust?" {
			fmt.Fprint(w, `{"title":"Drift","url":"https://doi.org/10.8877/drift"},{"title":"Dust","url":"https://arxiv.org/abs/2501.01234"},`)
		}
		fmt.Fprint(w, `{"title":"Mirror","url":"https://doi.org.fake.test/10.8877/drift"},{"title":"Notes","url":"https://notes.test/blog"}]}`)
	}))
	t.Cleanup(server.Close)
	t.Setenv("RFORGE_WIGOLO_URL", server.URL)
	t.Setenv("RFORGE_WIGOLO_TOKEN", "")
	return &calls
}

func TestWigoloPaperSearch(t *testing.T) {
	calls := paperEndpoint(t, false)
	for _, q := range []string{"dust!", "dust?"} {
		var out, stderr bytes.Buffer
		args := []string{"--json", "search", "--source", "wigolo", "--query", q}
		limit, count := 20, 0
		if q == "dust!" {
			args = append(args, "--limit", "4")
			limit, count = 4, 2
		}
		var reply struct {
			Data struct {
				Papers []library.PaperRecord
				Wigolo sources.WigoloDiagnostics
			}
		}
		if Execute(args, &out, &stderr) != 0 || json.Unmarshal(out.Bytes(), &reply) != nil || len(reply.Data.Papers) != count || reply.Data.Wigolo != (sources.WigoloDiagnostics{Status: "partial", Reason: "some_engines_failed", EffectiveLimit: limit, Discarded: 2}) {
			t.Fatalf("%s %s", &out, &stderr)
		}
		if count > 0 {
			p := reply.Data.Papers
			if p[0].Identifiers != (library.Identifiers{DOI: "10.8877/drift"}) || p[1].Identifiers != (library.Identifiers{ArXivID: "2501.01234"}) || p[0].Abstract != "" || p[1].Abstract != "" {
				t.Fatal(p)
			}
		}
	}
	var text, warning bytes.Buffer
	if Execute([]string{"search", "--source", "wigolo", "--query", "dust"}, &text, &warning) != 0 || !strings.Contains(text.String(), "2501.01234\tDust") || !strings.Contains(warning.String(), "warning") {
		t.Fatal(text.String(), warning.String())
	}
	var buf bytes.Buffer
	if Execute([]string{"search", "--source", "wigolo", "--query", "dust", "--filter", "x"}, &buf, &buf) == 0 || calls.Load() != 3 {
		t.Fatal(buf.String())
	}
}

func TestWigoloBatch(t *testing.T) {
	calls := paperEndpoint(t, false)
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"results":[{"id":"https://openalex.org/W42","doi":"https://doi.org/10.8877/drift","title":"Drift study"}]}`)
	}))
	defer direct.Close()
	t.Setenv("RFORGE_OPENALEX_URL", direct.URL)
	dir := t.TempDir()
	args := []string{"--sources", "wigolo,openalex", "--query", "dust?", "--query", "dust.", "--out", dir}
	if code, _, msg := runSearchBatch(t, append(args, "--fetch-pdfs")...); code != 2 || !strings.Contains(msg, "wigolo") || calls.Load() != 0 {
		t.Fatal(code, msg)
	}
	if code, out, msg := runSearchBatch(t, append(args, "--max-requests", "1")...); code != 0 || !strings.Contains(msg, "warning") || !strings.Contains(msg, "20") {
		t.Fatal(code, out, msg)
	}
	if code, out, msg := runSearchBatch(t, append(args, "--resume", "--max-requests", "4")...); code != 0 {
		t.Fatal(code, out, msg)
	}
	state := readBatchState(t, dir)
	if calls.Load() != 2 || state.RequestsUsed != 4 || len(state.Completed) != 4 || state.Completed[0].RawFile == state.Completed[2].RawFile {
		t.Fatal(state)
	}
	for i, want := range []string{"", "10.8877/drift\tDrift\n\tDust\n"} {
		b, err := os.ReadFile(filepath.Join(dir, state.Completed[i*2].RawFile))
		if err != nil || string(b) != want {
			t.Fatal(string(b), err)
		}
	}
	var manifest struct {
		Results, Deduped int
		Diagnostics      []struct {
			Query  string
			Wigolo sources.WigoloDiagnostics
		}
	}
	if err := readJSONFile(filepath.Join(dir, "manifest.json"), &manifest); err != nil || manifest.Results != 4 || manifest.Deduped != 2 || len(manifest.Diagnostics) != 2 || manifest.Diagnostics[0].Query != "dust?" || manifest.Diagnostics[0].Wigolo != (sources.WigoloDiagnostics{Status: "partial", Reason: "some_engines_failed", EffectiveLimit: 20, Discarded: 2}) {
		t.Fatal(manifest, err)
	}
	papers, err := loadSearchBatchResults(filepath.Join(dir, "results.jsonl"))
	if err != nil || len(papers) != 4 || len(papers[1].SourceRefs) != 1 {
		t.Fatal(papers, err)
	}
	ref := papers[1].SourceRefs[0]
	if ref.Source != "wigolo" || ref.Metadata["url"] != "https://doi.org/10.8877/drift" || ref.Metadata["status"] != "partial" {
		t.Fatal(ref)
	}
}

func TestWigoloBatchConfiguration(t *testing.T) {
	t.Setenv("RFORGE_WIGOLO_URL", "")
	for _, preset := range []string{"all", "scholarly-fast", "biomedical", "preprints", "datasets", "open", "oa"} {
		if slices.Contains(searchBatchSourcePreset(preset), "wigolo") {
			t.Fatal(preset)
		}
	}
	dir := t.TempDir()
	args := []string{"--sources", "wigolo", "--query", "dust", "--out", dir}
	if code, _, msg := runSearchBatch(t, args...); code != 2 || !strings.Contains(msg, "RFORGE_WIGOLO_URL") {
		t.Fatal(code, msg)
	}
	if code, out, msg := runSearchBatch(t, append(args, "--continue-on-error")...); code != 0 {
		t.Fatal(code, out, msg)
	}
	state := readBatchState(t, dir)
	if state.RequestsUsed != 0 || len(state.Failures) != 1 || !state.Failures[0].Skipped {
		t.Fatal(state)
	}
	var buf bytes.Buffer
	if Execute([]string{"search", "resume", "--failures", filepath.Join(dir, "failures.jsonl"), "--out", dir}, &buf, &buf) != 0 {
		t.Fatal(buf.String())
	}
	state = readBatchState(t, dir)
	if state.RequestsUsed != 0 || len(state.Failures) != 1 || !state.Failures[0].Skipped {
		t.Fatal(state, buf.String())
	}
}

func TestWigoloBatchRetryRefresh(t *testing.T) {
	calls := paperEndpoint(t, true)
	dir := t.TempDir()
	if code, out, msg := runSearchBatch(t, "--sources", "wigolo", "--query", "dust", "--out", dir, "--continue-on-error"); code != 0 {
		t.Fatal(code, out, msg)
	}
	var buf bytes.Buffer
	endpoint := os.Getenv("RFORGE_WIGOLO_URL")
	t.Setenv("RFORGE_WIGOLO_URL", "")
	retry := []string{"search", "resume", "--failures", filepath.Join(dir, "failures.jsonl"), "--out", dir}
	if Execute(retry, &buf, &buf) != 0 || readBatchState(t, dir).RequestsUsed != 1 {
		t.Fatal(buf.String())
	}
	t.Setenv("RFORGE_WIGOLO_URL", endpoint)
	if Execute(retry, &buf, &buf) != 0 {
		t.Fatal(buf.String())
	}
	state := readBatchState(t, dir)
	if calls.Load() != 2 || state.RequestsUsed != 2 || len(state.Completed) != 1 || len(state.Failures) != 0 || !strings.Contains(buf.String(), "warning") {
		t.Fatal(state, buf.String())
	}
	if Execute([]string{"search", "refresh", "--dir", dir}, &buf, &buf) != 0 || calls.Load() != 3 {
		t.Fatal(buf.String())
	}
	if files, err := os.ReadDir(filepath.Join(dir, "raw")); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if _, err := os.Stat(filepath.Join(dir, searchBatchStateFile)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var manifest struct {
		Requests    int `json:"requests_used"`
		Diagnostics []json.RawMessage
	}
	if err := readJSONFile(filepath.Join(dir, "manifest.json"), &manifest); err != nil || manifest.Requests != 0 || len(manifest.Diagnostics) != 1 {
		t.Fatal(manifest, err)
	}
}

func TestWigoloBatchRawCollision(t *testing.T) {
	calls := paperEndpoint(t, false)
	dir := t.TempDir()
	raw := filepath.Join(dir, "raw")
	if err := os.Mkdir(raw, 0755); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(raw, "search-wigolo-001-dust.txt")
	if err := os.WriteFile(unrelated, []byte("unrelated"), 0644); err != nil {
		t.Fatal(err)
	}
	for i, q := range []string{"dust.", "dust?", "dust?"} {
		args := []string{"--sources", "wigolo", "--query", q, "--out", dir}
		if i > 0 {
			args = append(args, "--resume")
		}
		if code, _, msg := runSearchBatch(t, args...); code != 0 {
			t.Fatal(code, msg)
		}
	}
	pairs := readBatchState(t, dir).Completed
	if b, err := os.ReadFile(unrelated); err != nil || string(b) != "unrelated" || len(pairs) != 2 || pairs[0].RawFile == pairs[1].RawFile || pairs[0].Records != 2 || pairs[1].Records != 0 || calls.Load() != 2 {
		t.Fatal(string(b), err, pairs)
	}
}

func TestWigoloBatchRefreshRetryEvidence(t *testing.T) {
	calls := paperEndpoint(t, false)
	dir := t.TempDir()
	raw := filepath.Join(dir, "raw")
	if err := os.Mkdir(raw, 0755); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(raw, "search-openalex-001-dust.txt")
	if err := os.WriteFile(unrelated, []byte("unrelated"), 0644); err != nil {
		t.Fatal(err)
	}
	var directCalls atomic.Int32
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if directCalls.Add(1) == 2 {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"results":[]}`)
	}))
	defer direct.Close()
	t.Setenv("RFORGE_OPENALEX_URL", direct.URL)
	if code, _, msg := runSearchBatch(t, "--sources", "wigolo,openalex", "--query", "dust?", "--out", dir); code != 0 {
		t.Fatal(msg)
	}
	var buf bytes.Buffer
	if Execute([]string{"search", "refresh", "--dir", dir}, &buf, &buf) != 0 {
		t.Fatal(buf.String())
	}
	if Execute([]string{"search", "resume", "--failures", filepath.Join(dir, "failures.jsonl"), "--out", dir}, &buf, &buf) != 0 {
		t.Fatal(buf.String())
	}
	if b, err := os.ReadFile(unrelated); err != nil || string(b) != "unrelated" {
		t.Errorf("overwrote unrelated raw: %q %v", b, err)
	}
	var m searchBatchManifest
	if err := readJSONFile(filepath.Join(dir, "manifest.json"), &m); err != nil || m.RequestsUsed != 1 || calls.Load() != 2 || directCalls.Load() != 3 || len(m.Diagnostics) != 1 || m.Diagnostics[0].Wigolo.Discarded != 2 {
		t.Fatal(m, err, buf.String())
	}
}

func TestWigoloBatchResumeRejectsPDFs(t *testing.T) {
	paperEndpoint(t, false)
	dir := t.TempDir()
	if code, _, msg := runSearchBatch(t, "--sources", "wigolo", "--query", "dust?", "--out", dir); code != 0 {
		t.Fatal(msg)
	}
	var calls atomic.Int32
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); fmt.Fprint(w, `{"results":[]}`) }))
	defer direct.Close()
	t.Setenv("RFORGE_OPENALEX_URL", direct.URL)
	var buf bytes.Buffer
	if Execute([]string{"--project", t.TempDir(), "search", "batch", "--resume", "--sources", "openalex", "--query", "dust?", "--out", dir, "--fetch-pdfs"}, &buf, &buf) == 0 || !strings.Contains(buf.String(), "wigolo") || calls.Load() != 0 {
		t.Fatal(buf.String(), calls.Load())
	}
}
