package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/jobs"
	"github.com/TrebuchetDynamics/research-forge/internal/mcp"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestResearchRecoverySummary(t *testing.T) {
	for _, name := range []string{"primary", "boundary", "compatibility"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(file, data string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("manifest.json", `{"queries":["tides"],"sources":["openalex","crossref"],"results":1,"deduped":1,"failures":1}`)
			write("results-deduped.jsonl", `{"title":"Tidal flats"}`)
			write("results.jsonl", "{\"title\":\"Tidal flats\"}\n{torn")
			const failure = `{"source":"crossref","query":"tides","error":"429 https://invalid.test/?key=synthetic-token"}`
			write("failures.jsonl", failure)
			var f search.BatchFailure
			if err := json.Unmarshal([]byte(failure), &f); err != nil {
				t.Fatal(err)
			}
			n := 1
			state := search.BatchState{SchemaVersion: "1", Queries: []string{"tides"}, Sources: []string{"openalex", "crossref"}, ResultCount: &n, Completed: []search.BatchPair{{Source: "openalex", Query: "tides", Records: 1}}, Failures: []search.BatchFailure{f}}
			state.Budget, _ = search.DepthBudget("standard")
			state.RequestsUsed = 3
			state.StopReason = "completed"
			store := jobs.NewStore(dir)
			create := func() jobs.Job {
				j, err := store.Create(search.BatchJobKind, search.BatchJobInput{Queries: state.Queries, Sources: state.Sources, Limit: 5})
				if err != nil {
					t.Fatal(err)
				}
				return j
			}
			job := create()
			state.JobID = job.ID
			save := func() {
				if err := search.WriteBatchState(dir, state); err != nil {
					t.Fatal(err)
				}
			}
			run := func(reason string, live func()) {
				_, err := store.Run(t.Context(), state.JobID, func(_ context.Context, r *jobs.Run) error {
					save()
					if live != nil {
						live()
					}
					if reason == "completed" {
						if err := r.SetResult(json.RawMessage(`{"ok":true,"data":{"requests_used":3,"results":1,"failures":1}}`)); err != nil {
							return err
						}
					}
					return r.Checkpoint(search.BatchJobProgress(&state), reason)
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			brief := []string{"brief", dir}
			status := []string{"jobs", "status", job.ID, "--dir", dir}
			cli := func(code int, args ...string) string {
				t.Helper()
				var out bytes.Buffer
				if got := Execute(args, &out, &out); got != code || strings.Contains(out.String(), "synthetic-token") || strings.Contains(out.String(), "invalid.test") {
					t.Fatalf("%v: %d %s", args, got, &out)
				}
				return out.String()
			}
			parse := func(data string) map[string]any {
				t.Helper()
				var env struct {
					Data struct{ Summary map[string]any }
				}
				if json.Unmarshal([]byte(data), &env) != nil || env.Data.Summary == nil {
					t.Fatalf("missing summary: %s", data)
				}
				return env.Data.Summary
			}
			summary := func(args []string) map[string]any {
				t.Helper()
				return parse(cli(0, append([]string{"--json"}, args...)...))
			}
			check := func(got map[string]any, want map[string]any) {
				t.Helper()
				for k, v := range want {
					if actual, ok := got[k]; !ok || !reflect.DeepEqual(actual, v) {
						t.Errorf("want %s=%v; got %v", k, v, got)
					}
				}
			}
			switch name {
			case "primary":
				run("completed", nil)
				// A held lease does not change retry guidance for a finished job.
				lease, err := store.Acquire()
				if err != nil {
					t.Fatal(err)
				}
				locked := summary(status)
				lease.Close()
				check(locked, map[string]any{"stop_reason": "completed", "coverage": "partial"})
				if after := summary(status); locked["next_action"] != after["next_action"] {
					t.Fatalf("summary under lease: %v; after release: %v", locked, after)
				}
				for _, args := range [][]string{brief, status} {
					s := summary(args)
					check(s, map[string]any{"coverage": "partial", "stop_reason": "completed", "requests_used": 3., "attempted_pairs": 2., "completed_pairs": 1., "failed_pairs": 1., "pending_pairs": 0., "retry_candidates": []any{"query 1 / crossref"}, "records": 1., "deduped": 1.})
					if !strings.Contains(s["next_action"].(string), "search resume") || strings.Contains(s["next_action"].(string), "jobs resume") {
						t.Fatal(s)
					}
					text := cli(0, args...)
					for _, want := range []string{"partial", "crossref", "failures.jsonl", "completed"} {
						if !strings.Contains(text, want) {
							t.Errorf("missing %s: %s", want, text)
						}
					}
				}
				state.RequestsUsed++
				n = 0
				state.Completed = nil
				state.Sources = []string{"crossref"}
				save()
				check(summary(brief), map[string]any{"coverage": "blocked", "records": 0.})
				state.Completed = []search.BatchPair{{Query: "tides", Source: "crossref"}}
				state.Failures = nil
				save()
				check(summary(brief), map[string]any{"coverage": "complete", "failed_pairs": 0., "records": 0.})
				if text := cli(0, brief...); strings.Contains(text, "Tidal flats") {
					t.Error("stale evidence in brief")
				}
				check(summary(status), map[string]any{"coverage": "unknown", "records": nil})
			case "boundary":
				state.StopReason = "interrupted"
				state.Failures = nil
				if err := os.Remove(filepath.Join(dir, "manifest.json")); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(dir, "results-deduped.jsonl")); err != nil {
					t.Fatal(err)
				}
				run("interrupted", func() {
					for _, args := range [][]string{brief, status} {
						s := summary(args)
						if !strings.Contains(s["next_action"].(string), "Wait") || strings.Contains(cli(0, args...), " resume ") {
							t.Fatal(s)
						}
					}
				})
				write("manifest.json", `{"queries":["tides"],"sources":["openalex","crossref"],"failures":4}`)
				write("results-deduped.jsonl", `{"title":"Tidal flats"}`)
				s := summary(status)
				check(s, map[string]any{"pending_pairs": 1., "failed_pairs": 0., "stop_reason": "interrupted"})
				if !strings.Contains(s["next_action"].(string), "jobs resume") {
					t.Fatal(s)
				}
				// A failure-only retry can change an interrupted checkpoint without
				// updating the original job or leaving a job result to compare.
				server := newJobsTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Write([]byte(`{"message":{"items":[]}}`))
				}))
				t.Setenv("RFORGE_CROSSREF_URL", server.URL)
				cli(0, "search", "resume", "--failures", filepath.Join(dir, "failures.jsonl"), "--out", dir)
				check(summary(status), map[string]any{"coverage": "unknown", "records": nil})
				check(summary(brief), map[string]any{"coverage": "complete", "stop_reason": "completed"})

				// Completed jobs must be rejected by the same validator as the hint.
				run("completed", nil)
				if got := cli(2, "--json", "jobs", "resume", job.ID, "--dir", dir); !strings.Contains(got, "job_not_resumable") {
					t.Fatal(got)
				}
				if strings.Contains(summary(status)["next_action"].(string), "jobs resume") {
					t.Fatal("completed job was resumable")
				}
				state.JobID = create().ID
				state.StopReason = "budget_exhausted"
				state.Budget.MaxAPICalls = 3
				run("budget_exhausted", nil)
				check(summary(status), map[string]any{"coverage": "unknown", "records": nil, "stop_reason": "superseded"})
				s = summary(brief)
				if !strings.Contains(s["next_action"].(string), "approval") || strings.Contains(s["next_action"].(string), "jobs resume") {
					t.Fatal(s)
				}
				state.Budget.MaxAPICalls = 6
				state.Budget.MaxSources = 1
				save()
				if !strings.Contains(summary(brief)["next_action"].(string), "depth") {
					t.Fatal("raising request cap cannot fix a depth limit")
				}
			case "compatibility":
				const private = "https://invalid.test/?token=synthetic-token"
				state.Queries = []string{private}
				secretJob := create()
				state.JobID = secretJob.ID
				save()
				cli(0, brief...)
				summary(brief)
				summary([]string{"jobs", "status", secretJob.ID, "--dir", dir})
				state.Queries = []string{"tides"}
				state.JobID = job.ID
				if err := os.Remove(filepath.Join(dir, search.BatchStateFile)); err != nil {
					t.Fatal(err)
				}
				check(summary(brief), map[string]any{"coverage": "unknown", "attempted_pairs": nil, "requests_used": nil})
				write("manifest.json", `{"stop_reason":"budget_exhausted","requests_used":6}`)
				check(summary(brief), map[string]any{"coverage": "unknown", "attempted_pairs": nil, "records": nil, "requests_used": 6., "stop_reason": "budget_exhausted"})
				run("completed", nil)
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				server, client := sdk.NewInMemoryTransports()
				go mcp.Serve(ctx, server, mcp.Config{})
				session, err := sdk.NewClient(&sdk.Implementation{Name: "recovery", Version: "1"}, nil).Connect(ctx, client, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				for tool, args := range map[string][]string{"research_status": brief, "job_status": status} {
					in := map[string]any{"dir": dir}
					if tool == "job_status" {
						in["id"] = job.ID
					}
					res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: in})
					if err != nil || res.IsError {
						t.Fatalf("%v %v", res, err)
					}
					b, _ := json.Marshal(res.StructuredContent)
					if !reflect.DeepEqual(summary(args), parse(string(b))) {
						t.Fatal(string(b))
					}
				}
				write("failures.jsonl", failure+"\n"+`{"query":"tides","source":"openalex"}`)
				if strings.Contains(summary(brief)["next_action"].(string), "search resume") {
					t.Fatal("retry included stale pair")
				}
				write("brief.md", "keep")
				write("results.jsonl", "null\n")
				if got := cli(1, "brief", dir, "--out", filepath.Join(dir, "brief.md")); !strings.Contains(got, "results.jsonl") {
					t.Fatal(got)
				}
				write("results.jsonl", "{\"title\":\"Tidal flats\"}\n{torn")
				// Syntactically valid but inconsistent committed counts must not
				// overwrite the last good report with an empty success.
				n = 0
				save()
				if got := cli(1, "brief", dir, "--out", filepath.Join(dir, "brief.md")); !strings.Contains(got, search.BatchStateFile) {
					t.Fatal(got)
				}
				n = 2
				save()
				if got := cli(1, "brief", dir, "--out", filepath.Join(dir, "brief.md")); !strings.Contains(got, "results.jsonl") {
					t.Fatal(got)
				}
				write(search.BatchStateFile, "{bad")
				if got := cli(1, "brief", dir, "--out", filepath.Join(dir, "brief.md")); !strings.Contains(got, search.BatchStateFile) {
					t.Fatal(got)
				}
				if b, err := os.ReadFile(filepath.Join(dir, "brief.md")); err != nil || string(b) != "keep" {
					t.Fatalf("%q %v", b, err)
				}
				save()
				failed := create()
				_, err = store.Run(ctx, failed.ID, func(_ context.Context, r *jobs.Run) error {
					if err := r.SetResult(json.RawMessage(`{"ok":false,"error":{"code":"search_batch_failed","message":"source HTTP status 429"}}`)); err != nil {
						return err
					}
					return errors.New("https://invalid.test/?token=synthetic-token")
				})
				if err == nil {
					t.Fatal("expected failed job")
				}
				if text := cli(0, "--json", "jobs", "status", failed.ID, "--dir", dir); !strings.Contains(text, "source HTTP status 429") {
					t.Fatal(text)
				}

			}
		})
	}
}
