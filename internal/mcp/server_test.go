package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/cli"
	"github.com/TrebuchetDynamics/research-forge/internal/jobs"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
	"github.com/TrebuchetDynamics/research-forge/internal/research"
	"github.com/TrebuchetDynamics/research-forge/internal/retrieval"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestWigoloMCP(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	project := filepath.Join(t.TempDir(), "untouched")
	t.Setenv("RFORGE_WIGOLO_TOKEN", "")
	t.Setenv("RFORGE_WIGOLO_URL", "")
	session, stop := startServer(t, ctx, project)
	check := func(args map[string]any, code string) []byte {
		t.Helper()
		result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "web_search", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(result.StructuredContent)
		if err != nil || len(result.Content) != 1 || result.IsError != (code != "") {
			t.Fatalf("%s: %+v %v", data, result, err)
		}
		equalJSON(t, data, []byte(result.Content[0].(*sdk.TextContent).Text))
		var envelope struct {
			OK    bool
			Error struct{ Code string }
		}
		if json.Unmarshal(data, &envelope) != nil || envelope.OK != (code == "") || envelope.Error.Code != code {
			t.Fatalf("want code %q, got %s", code, data)
		}
		return data
	}
	if got := check(map[string]any{"query": "atlas"}, "wigolo_unavailable"); !bytes.Contains(got, []byte("RFORGE_WIGOLO_URL")) {
		t.Fatalf("missing recovery: %s", got)
	}
	stop()
	hits := []sources.WebHit{{Title: "Tidal atlas", URL: "https://atlas.test/tides"}}
	replies := map[string]sources.WebResponse{
		"ok":      {Status: "ok", Results: hits, EnginesUsed: []string{"shore"}},
		"partial": {Status: "partial", Reason: "some_engines_failed", Results: hits},
		"empty":   {Status: "empty", Reason: "no_results", Results: []sources.WebHit{}},
		"failed":  {Status: "failed", Reason: "all_engines_failed"},
	}
	var calls atomic.Int32
	started, cancelled := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Query, Category string
			Limit           int `json:"max_results"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Category != "general" {
			t.Errorf("bad request: %+v", body)
		}
		if body.Query == "cancel" {
			close(started)
			select {
			case <-r.Context().Done():
				close(cancelled)
			case <-ctx.Done():
			}
			return
		}
		if body.Limit != map[string]int{"ok": 5, "partial": 20, "empty": 1, "failed": 5}[body.Query] {
			t.Errorf("wrong limit: %+v", body)
		}
		json.NewEncoder(w).Encode(replies[body.Query])
	}))
	defer server.Close()
	t.Setenv("RFORGE_WIGOLO_URL", server.URL)
	session, stop = startServer(t, ctx, project)
	defer stop()
	if _, err := session.ListTools(ctx, nil); err != nil || calls.Load() != 0 {
		t.Fatalf("discovery: %v, calls=%d", err, calls.Load())
	}
	for _, args := range []map[string]any{{"query": " "}, {"query": "atlas", "limit": 0}, {"query": "atlas", "limit": 21}} {
		check(args, "wigolo_invalid_input")
	}
	if calls.Load() != 0 {
		t.Fatal("invalid input reached provider")
	}
	for _, tc := range []struct {
		status string
		limit  int
	}{{"ok", 5}, {"partial", 20}, {"empty", 1}} {
		args := map[string]any{"query": tc.status}
		if tc.limit != 5 {
			args["limit"] = tc.limit
		}
		want, err := json.Marshal(map[string]any{"ok": true, "data": research.WebSearchResult{Provider: "wigolo", Query: tc.status, Limit: tc.limit, WebResponse: replies[tc.status]}})
		if err != nil {
			t.Fatal(err)
		}
		equalJSON(t, check(args, ""), want)
	}
	toolCtx, abort := context.WithCancel(ctx)
	defer abort()
	done := make(chan error, 1)
	go func() {
		_, err := session.CallTool(toolCtx, &sdk.CallToolParams{Name: "web_search", Arguments: map[string]any{"query": "cancel"}})
		done <- err
	}()
	select {
	case <-started:
		abort()
	case <-ctx.Done():
		t.Fatal("request not started")
	}
	select {
	case <-cancelled:
	case <-ctx.Done():
		t.Fatal("provider not cancelled")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	check(map[string]any{"query": "failed"}, "wigolo_engine_failed")
	stop()
	if _, err := os.Stat(project); !os.IsNotExist(err) {
		t.Fatalf("project touched: %v", err)
	}
}

// A wrong tool mapping, lost argument or alternate result shape must break parity.
func TestToolCLIParity(t *testing.T) {
	var requests atomic.Int32
	original := http.DefaultTransport
	http.DefaultTransport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		if r.URL.Host != "mcp-fixture.invalid" {
			return nil, fmt.Errorf("unexpected network request: %s", r.URL)
		}
		body := `{"results":[{"id":"https://openalex.org/W123","title":"Snapshot paper","publication_year":2024}]}`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = original })
	t.Setenv("RFORGE_OPENALEX_URL", "https://mcp-fixture.invalid")
	t.Setenv("RFORGE_SOURCE_REQUEST_DELAY", "0s")
	project := filepath.Join(t.TempDir(), "project")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	session, _ := startServer(t, ctx, project)
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"claim_check", "compare", "evidence_retrieve", "job_status", "research_status", "search", "source_get", "web_search"}) {
		t.Fatalf("tools: %v", names)
	}
	if requests.Load() != 0 {
		t.Fatal("startup performed source work")
	}
	if _, err := os.Stat(project); !os.IsNotExist(err) {
		t.Fatalf("startup touched project: %v", err)
	}

	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	for _, dir := range []string{a, b} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "manifest.json"), `{"queries":["snapshot"],"sources":["openalex"],"results":4,"deduped":4,"createdAt":"2026-01-01T00:00:00Z"}`)
		write(t, filepath.Join(dir, "results-deduped.jsonl"), `{"title":"Snapshot paper","year":2024,"identifiers":{"DOI":"10.1/snapshot"}}
{"title":"PubMed","identifiers":{"PMID":"42"}}
{"title":"OpenAlex","identifiers":{"OpenAlexID":"W123"}}
{"title":"Semantic","identifiers":{"SemanticScholarID":"S123"}}`+"\n")
	}
	index, err := retrieval.OpenSQLiteIndex(filepath.Join(project, "data", "retrieval.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := index.Rebuild([]parsing.ParsedDocument{research.ParsedTextDocument("paper-1", "Snapshot", "snapshot evidence passage", 1400)}); err != nil {
		t.Fatal(err)
	}
	index.Close()
	cases := []struct {
		name    string
		args    map[string]any
		command []string
	}{
		{"source_get", map[string]any{"id": "W123"}, []string{"paper", "W123"}},
		{"research_status", map[string]any{"dir": a}, []string{"brief", a}},
		{"compare", map[string]any{"dirs": []string{a, b}, "labels": []string{"first", "second"}}, []string{"compare", a, b, "--labels", "first,second"}},
		{"evidence_retrieve", map[string]any{"query": "snapshot"}, []string{"--project", project, "retrieve", "--query", "snapshot"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := call(t, ctx, session, tc.name, tc.args)
			want := runCLI(t, tc.command...)
			equalJSON(t, got, want)
			if tc.name == "compare" {
				var result struct {
					Data research.CompareResult `json:"data"`
				}
				if err := json.Unmarshal(got, &result); err != nil {
					t.Fatal(err)
				}
				if result.Data.Total != 4 || len(result.Data.Papers) != 4 {
					t.Fatalf("comparison: %s", got)
				}
				for i, id := range []string{"openalex:W123", "pmid:42", "semantic_scholar:S123", "10.1/snapshot"} {
					p := result.Data.Papers[i]
					if p.ID != id || !reflect.DeepEqual(p.In, []string{"first", "second"}) {
						t.Errorf("paper %d: %+v", i, p)
					}
				}
			}
		})
	}
	t.Run("claim_check", func(t *testing.T) {
		if err := os.MkdirAll(filepath.Join(project, "parsed"), 0755); err != nil {
			t.Fatal(err)
		}
		doc := parsing.EnrichParsedDocumentModel(parsing.ParsedDocument{PaperID: "10.1/study", Title: "Study", Sections: []parsing.Section{{Passages: []parsing.Passage{{ID: "p1", Text: "Observed result."}}}}})
		data, _ := json.Marshal(doc)
		write(t, filepath.Join(project, "parsed", "study.json"), string(data))
		data, _ = json.Marshal([]library.PaperRecord{{Title: "Study", Identifiers: library.Identifiers{DOI: "10.1/study"}}})
		write(t, filepath.Join(project, "data", "library.json"), string(data))
		record := claims.Claim{SchemaVersion: claims.SchemaVersion, ID: "c1", Text: "Claim", Evidence: []claims.EvidenceReference{{Identifier: claims.Identifier{Scheme: "doi", Value: "10.1/study"}, PassageID: "p1", ExactText: "Invented result.", ContentHash: doc.Sections[0].Passages[0].ContentHash, Relation: claims.RelationSupports}}}
		if err := claims.Append(project, record); err != nil {
			t.Fatal(err)
		}
		semantic := map[string]any{"state": "passed", "checker": map[string]any{"kind": "agent", "id": "pi", "model": "fixture"}, "timestamp": "2026-10-19T12:00:00Z"}
		got := call(t, ctx, session, "claim_check", map[string]any{"id": "c1", "semantic_support": semantic})
		var result struct {
			Data struct {
				Claim struct {
					claims.Claim
					Level string `json:"semanticSupportLevel"`
				}
			}
		}
		if err := json.Unmarshal(got, &result); err != nil {
			t.Fatal(err)
		}
		f := result.Data.Claim.Facets
		if f.SourceIdentity == nil || f.ContentIntegrity == nil || f.PassageMatch == nil || f.SourceIdentity.State != claims.StatePassed || f.ContentIntegrity.State != claims.StatePassed || f.PassageMatch.State != claims.StateFailed || f.SemanticSupport == nil || f.SemanticSupport.Assessment().Checker.Model != "fixture" || f.HumanApproval != nil || result.Data.Claim.Level != "agent_reported" {
			t.Fatalf("claim check lost facet separation/attribution: %s", got)
		}
		want := runCLI(t, "--project", project, "claim", "check", "--id", "c1")
		// Only engine assessment times differ between these two runs.
		normalize := func(data []byte) []byte {
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(err)
			}
			facets := m["data"].(map[string]any)["claim"].(map[string]any)["facets"].(map[string]any)
			for _, name := range []string{"sourceIdentity", "contentIntegrity", "passageMatch"} {
				delete(facets[name].(map[string]any), "timestamp")
			}
			out, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		equalJSON(t, normalize(got), normalize(want))
		before := read(t, filepath.Join(project, claims.RelativePath))
		for _, args := range []map[string]any{
			{"id": "c1", "semantic_support": map[string]any{"state": "passed", "checker": map[string]any{"kind": "engine", "id": "rforge", "model": "fixture"}, "timestamp": "2026-10-19T12:00:00Z"}},
			{"id": "c1", "semantic_support": map[string]any{"state": "passed", "checker": map[string]any{"kind": "agent", "id": "pi"}, "timestamp": "2026-10-19T12:00:00Z"}},
			{"id": "c1", "human_approval": semantic},
		} {
			result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "claim_check", Arguments: args})
			if err == nil && !result.IsError {
				t.Fatalf("accepted unauthorized assessment: %+v", args)
			}
			if !bytes.Equal(before, read(t, filepath.Join(project, claims.RelativePath))) {
				t.Fatal("rejected assessment appended a snapshot")
			}
		}
	})
	t.Run("search", func(t *testing.T) {
		session, stopServer := startServer(t, ctx, "")
		dir := filepath.Join(t.TempDir(), "search")
		initial := call(t, ctx, session, "search", map[string]any{"dir": dir, "queries": []string{"snapshot"}, "sources": []string{"openalex"}, "limit": 2, "depth": "quick"})
		var response struct {
			Data struct {
				ID string `json:"job_id"`
			}
		}
		if err := json.Unmarshal(initial, &response); err != nil {
			t.Fatal(err)
		}
		if response.Data.ID == "" {
			t.Fatalf("missing job ID: %s", initial)
		}
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		var job jobs.Job
		for {
			job, err = jobs.NewStore(dir).Status(response.Data.ID)
			// Concurrent atomic checkpoints may invalidate a read; poll for
			// a stable terminal record rather than failing on a transient read.
			if err == nil && (job.Status == jobs.Completed || job.Status == jobs.Failed) {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatalf("waiting for job: %v; last read: %v; state: %+v", ctx.Err(), err, job)
			case <-ticker.C:
			}
		}
		if job.Status != jobs.Completed {
			t.Fatalf("job: %+v", job)
		}
		// Capture MCP artifacts before running the CLI against the exact same path.
		manifest := read(t, filepath.Join(dir, "manifest.json"))
		results := read(t, filepath.Join(dir, "results-deduped.jsonl"))
		t.Run("job_status", func(t *testing.T) {
			equalJSON(t, call(t, ctx, session, "job_status", map[string]any{"dir": dir, "id": job.ID}), runCLI(t, "jobs", "status", job.ID, "--dir", dir))
		})
		// Join the publisher before reusing its exact artifact directory.
		stopServer()
		cliResult := runCLI(t, "search", "batch", "--out", dir, "--query", "snapshot", "--sources", "openalex", "--limit", "2", "--depth", "quick")
		// Identity and wall-clock fields necessarily belong to separate executions.
		equalIgnoring(t, job.Result, cliResult, "job_id", "run_id")
		equalIgnoring(t, manifest, read(t, filepath.Join(dir, "manifest.json")), "createdAt")
		if !bytes.Equal(results, read(t, filepath.Join(dir, "results-deduped.jsonl"))) {
			t.Fatal("search results differ")
		}
	})
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func startServer(t *testing.T, ctx context.Context, project string) (*sdk.ClientSession, func()) {
	t.Helper()
	input, clientWriter := io.Pipe()
	clientReader, output := io.Pipe()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- cli.ExecuteWithInput([]string{"--project", project, "mcp", "serve"}, input, output, &stderr)
		output.Close()
	}()
	client := sdk.NewClient(&sdk.Implementation{Name: "parity-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.IOTransport{Reader: clientReader, Writer: clientWriter}, nil)
	if err != nil {
		input.Close()
		output.Close()
		t.Fatalf("connect: %v", err)
	}
	stop := sync.OnceFunc(func() {
		session.Close()
		defer input.Close()
		defer output.Close()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("serve=%d: %s", code, &stderr)
			}
		case <-time.After(5 * time.Second):
			t.Error("server did not stop")
		}
	})
	t.Cleanup(stop)
	return session, stop
}
func call(t *testing.T, ctx context.Context, s *sdk.ClientSession, name string, args map[string]any) []byte {
	t.Helper()
	result, err := s.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("%s: %+v", name, result.Content)
	}
	if result.StructuredContent == nil {
		t.Fatalf("%s missing structured JSON", name)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func runCLI(t *testing.T, args ...string) []byte {
	t.Helper()
	var out, stderr bytes.Buffer
	if code := cli.Execute(append([]string{"--json"}, args...), &out, &stderr); code != 0 {
		t.Fatalf("CLI %v: %d %s %s", args, code, &out, &stderr)
	}
	return out.Bytes()
}
func equalJSON(t *testing.T, got, want []byte) { t.Helper(); equalIgnoring(t, got, want) }
func equalIgnoring(t *testing.T, got, want []byte, keys ...string) {
	t.Helper()
	var a, b map[string]any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(want, &b); err != nil {
		t.Fatal(err)
	}
	for _, m := range []map[string]any{a, b} {
		for _, k := range keys {
			delete(m, k)
			if d, ok := m["data"].(map[string]any); ok {
				delete(d, k)
			}
		}
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("JSON mismatch\ngot: %s\nwant: %s", got, want)
	}
}
func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWigoloDiscoveryParity(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	const reply = `{"status":"partial","reason":"some_engines_failed","results":[{"title":"Field notes","url":"https://notes.test/ice"},{"title":"Ice","url":"https://doi.org/10.4321/ice"}]}`
	var papers atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/works" {
			fmt.Fprint(w, `{"results":[{"id":"https://openalex.org/W43","doi":"https://doi.org/10.4321/ice","title":"Ice cores"}]}`)
			return
		}
		var q struct{ Category string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			t.Error("bad body")
		}
		if q.Category == "papers" {
			papers.Add(1)
		}
		fmt.Fprint(w, reply)
	}))
	defer server.Close()
	t.Setenv("RFORGE_WIGOLO_URL", server.URL)
	t.Setenv("RFORGE_WIGOLO_TOKEN", "")
	t.Setenv("RFORGE_OPENALEX_URL", server.URL)
	session, stop := startServer(t, ctx, "")
	defer stop()
	web := call(t, ctx, session, "web_search", map[string]any{"query": "ice"})
	equalJSON(t, web, runCLI(t, "search", "web", "--query", "ice"))
	var general struct{ Data research.WebSearchResult }
	if json.Unmarshal(web, &general) != nil || len(general.Data.Results) != 2 || general.Data.Results[0].Title != "Field notes" || general.Data.Results[1].Title != "Ice" {
		t.Fatal(string(web))
	}
	dir := t.TempDir()
	initial := call(t, ctx, session, "search", map[string]any{"dir": dir, "queries": []string{"ice"}, "sources": []string{"wigolo", "openalex"}})
	var started struct {
		Data struct {
			ID string `json:"job_id"`
		}
	}
	if json.Unmarshal(initial, &started) != nil || started.Data.ID == "" {
		t.Fatal(string(initial))
	}
	for ctx.Err() == nil {
		status := call(t, ctx, session, "job_status", map[string]any{"dir": dir, "id": started.Data.ID})
		var result struct{ Data struct{ Job jobs.Job } }
		if err := json.Unmarshal(status, &result); err != nil {
			t.Fatal(err)
		}
		job := result.Data.Job
		if job.Status == jobs.Failed {
			t.Fatal(string(status))
		}
		if job.Status == jobs.Completed {
			var got struct {
				Data struct {
					Results, Deduped int
					Used             int `json:"requests_used"`
					Diagnostics      []struct {
						Source, Query string
						Wigolo        sources.WigoloDiagnostics
					}
				}
			}
			if json.Unmarshal(job.Result, &got) != nil || got.Data.Results != 2 || got.Data.Deduped != 1 || got.Data.Used != 2 || papers.Load() != 1 || len(got.Data.Diagnostics) != 1 {
				t.Fatal(string(status))
			}
			d := got.Data.Diagnostics[0]
			if d.Source != "wigolo" || d.Query != "ice" || d.Wigolo != (sources.WigoloDiagnostics{Status: "partial", Reason: "some_engines_failed", EffectiveLimit: 20, Discarded: 1}) {
				t.Fatal(d)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(ctx.Err())
}

func TestWigoloBatchDisconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	started := make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			io.Copy(io.Discard, r.Body)
			close(started)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		fmt.Fprint(w, `{"status":"empty","reason":"no_results","results":[]}`)
	}))
	defer server.Close()
	t.Setenv("RFORGE_WIGOLO_URL", server.URL)
	t.Setenv("RFORGE_WIGOLO_TOKEN", "")
	session, stop := startServer(t, ctx, "")
	dir := t.TempDir()
	call(t, ctx, session, "search", map[string]any{"dir": dir, "queries": []string{"ice"}, "sources": []string{"wigolo"}})
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stop()
	state, _, err := search.ReadBatchState(dir)
	if err != nil || !state.Interrupted || state.RequestsUsed != 1 || len(state.Completed) != 0 {
		t.Fatal(state, err)
	}
	runCLI(t, "jobs", "resume", state.JobID, "--dir", dir)
	state, _, err = search.ReadBatchState(dir)
	if err != nil || state.Interrupted || state.RequestsUsed != 2 || calls.Load() != 2 || len(state.Completed) != 1 || state.Completed[0].Wigolo == nil || state.Completed[0].Wigolo.Status != "empty" {
		t.Fatal(state, err)
	}
}

func TestEvidencePageParity(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	project := t.TempDir()
	text := "atlas " + strings.Repeat("潮<&", 200)
	index, err := retrieval.OpenSQLiteIndex(filepath.Join(project, "data", "retrieval.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := index.Rebuild([]parsing.ParsedDocument{research.ParsedTextDocument("paper", "Atlas", text, 4000)}); err != nil {
		t.Fatal(err)
	}
	index.Close()
	hit := retrieval.PassageResult{PaperID: "paper", PassageID: "remote", Text: text}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rows := []any{map[string]any{"_source": hit, "payload": hit}}
		json.NewEncoder(w).Encode(map[string]any{"hits": map[string]any{"hits": rows}, "result": rows})
	}))
	defer server.Close()
	t.Setenv("RFORGE_OPENSEARCH_URL", server.URL)
	t.Setenv("RFORGE_QDRANT_URL", server.URL)
	t.Setenv("RFORGE_EMBEDDING_URL", "")
	session, _ := startServer(t, ctx, project)
	for _, backend := range []string{"sqlite", "opensearch", "qdrant", "hybrid"} {
		t.Run(backend, func(t *testing.T) {
			args := map[string]any{"query": "atlas", "backend": backend}
			command := []string{"--project", project, "retrieve", "--query", "atlas", "--backend", backend}
			equalJSON(t, call(t, ctx, session, "evidence_retrieve", args), runCLI(t, command...))
			args["max_bytes"] = 1024
			command = append(command, "--max-bytes", "1024")
			first := call(t, ctx, session, "evidence_retrieve", args)
			equalJSON(t, first, runCLI(t, command...))
			var env struct {
				Data struct {
					Next string `json:"next_cursor"`
				}
			}
			if json.Unmarshal(first, &env) != nil || env.Data.Next == "" {
				t.Fatal(string(first))
			}
			args["cursor"] = env.Data.Next
			equalJSON(t, call(t, ctx, session, "evidence_retrieve", args), runCLI(t, append(command, "--cursor", env.Data.Next)...))
			args["query"] = "changed"
			res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "evidence_retrieve", Arguments: args})
			if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "cursor") {
				t.Fatalf("expected stale cursor error: %+v %v", res, err)
			}
		})
	}
}
