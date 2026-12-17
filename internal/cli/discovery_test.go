package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/protocol"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
)

func TestDiscoveryRound(t *testing.T) {
	for _, name := range []string{"primary", "boundary", "recovery", "interrupted", "missing-counter", "depth"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "run")
			path := filepath.Join(dir, "plan.json")
			plan := protocol.DiscoveryPlan{SchemaVersion: "1", Question: "Rain?", ReviewerApprovalRequired: true, Rows: []protocol.DiscoveryRow{
				{Source: "openalex", Query: "dry", ConceptIDs: []string{"gap"}}, {Source: "semantic-scholar", Query: "rain", ConceptIDs: []string{"rain"}}}}
			b, _ := json.Marshal(plan)
			plan.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(b))
			save := func(path string, v any) {
				t.Helper()
				if err := writeJSONFile(path, v); err != nil {
					t.Fatal(err)
				}
			}
			if name == "depth" {
				var err error
				plan, err = protocol.CompileDiscoveryPlan("Rain?", []protocol.SearchConcept{{ID: "rain", Term: "rain"}})
				if err != nil {
					t.Fatal(err)
				}
				t.Setenv("RFORGE_WIGOLO_URL", "")
			}
			save(path, plan)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			texts := filepath.Join(dir, "texts.json")
			save(texts, []protocol.SourceTextLink{{ID: "a", Text: "freshwater flow"}, {ID: "b", Text: "freshwater cycle"}})
			var mu sync.Mutex
			var calls []string
			history := func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(calls, ",") }
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key := r.URL.Query().Get("search") + r.URL.Query().Get("query")
				if key == "" {
					key = r.URL.Path
				}
				mu.Lock()
				calls = append(calls, key)
				n := len(calls)
				mu.Unlock()
				var state struct {
					Used int `json:"requests_used"`
				}
				want := n
				if name == "primary" && n > 3 {
					want--
				}
				if err := readJSONFile(filepath.Join(out, "manifest.json"), &state); err != nil || state.Used != want {
					t.Errorf("not reserved: %+v %v", state, err)
				}
				if name == "interrupted" && n == 3 || name == "missing-counter" && n == 1 {
					cancel()
					return
				}
				if name == "boundary" && n == 2 {
					w.WriteHeader(404)
					return
				}
				if name == "primary" && n == 3 {
					w.WriteHeader(503)
					return
				}
				switch key {
				case "dry", `("rain")`:
					fmt.Fprint(w, `{"results":[]}`)
				case "rain":
					fmt.Fprint(w, `{"data":[{"paperId":"S1","title":"Seed"}]}`)
				case "/graph/v1/paper/S1/references":
					fmt.Fprint(w, `{"data":[{"citedPaper":{"paperId":"S2","title":"River"}}]}`)
				case "/graph/v1/paper/S1/citations":
					fmt.Fprint(w, `{"data":[{"citingPaper":{"paperId":"S2","title":"River"}},{"citingPaper":{"paperId":"S3","title":"Lake"}}]}`)
				default:
					t.Errorf("unexpected %s", key)
				}
			}))
			defer server.Close()
			t.Setenv("RFORGE_OPENALEX_URL", server.URL)
			t.Setenv("RFORGE_SEMANTIC_SCHOLAR_URL", server.URL)
			t.Setenv("RFORGE_SEMANTIC_SCHOLAR_REQUEST_DELAY", "0s")
			t.Setenv("RFORGE_SEMANTIC_SCHOLAR_MAX_RETRIES", "1")
			cap := "6"
			if name == "boundary" {
				cap = "4"
			}
			if name == "depth" || name == "missing-counter" {
				cap = "1"
			}
			args := []string{"--json", "search", "discover", "--plan", path, "--out", out, "--seeds", "S1", "--texts", texts, "--max-requests", cap}
			run := func(ok bool, extra ...string) string {
				t.Helper()
				var buf bytes.Buffer
				code := Execute(append(args, extra...), &buf, &buf)
				if (code == 0) != ok {
					t.Fatalf("exit %d %s", code, buf.String())
				}
				return buf.String()
			}
			var preview struct {
				Data struct{ PlanDigest, RunDigest string }
			}
			if err := json.Unmarshal([]byte(run(true, "--preview")), &preview); err != nil || preview.Data.PlanDigest != plan.Digest || preview.Data.RunDigest == "" {
				t.Fatalf("preview %+v %v", preview, err)
			}
			approval := []string{"--approve-plan", plan.Digest, "--approve-run", preview.Data.RunDigest}
			if name == "recovery" {
				if err := os.Mkdir(out, 0755); err != nil {
					t.Fatal(err)
				}
				marker := filepath.Join(out, "unrelated.txt")
				save(marker, "preserve")
				run(false, approval...)
				if files, err := os.ReadDir(out); err != nil || len(files) != 1 || files[0].Name() != "unrelated.txt" {
					t.Fatalf("unrelated output changed: %v %v", files, err)
				}
				if err := os.Remove(marker); err != nil {
					t.Fatal(err)
				}
				run(false)
				args[8] = "S4"
				run(false, approval...)
				args[8] = "S1"
				plan.Rows[0].Query = "changed"
				save(path, plan)
				run(false, approval...)
				plan.Rows[0].Query = "dry"
				save(path, plan)
				if history() != "" {
					t.Fatal(history())
				}
			}
			args = append(args, approval...)
			if name == "depth" {
				if got := run(true); !strings.Contains(got, `"stop_reason":"budget_exhausted"`) || history() != `("rain")` {
					t.Fatal(got, history())
				}
				return
			}
			if name == "interrupted" || name == "missing-counter" {
				var buf bytes.Buffer
				code := executeDiscovery(ctx, args[3:], &buf, &buf, globalOptions{JSON: true})
				if code != 130 || !strings.Contains(buf.String(), `"stop_reason":"interrupted"`) {
					t.Fatal(code, buf.String())
				}
				if name == "missing-counter" {
					manifest := filepath.Join(out, "manifest.json")
					var fields map[string]json.RawMessage
					if err := readJSONFile(manifest, &fields); err != nil {
						t.Fatal(err)
					}
					delete(fields, "requests_used")
					save(manifest, fields)
					if got := run(false, "--resume"); !strings.Contains(got, "checkpoint does not match") || history() != "dry" {
						t.Fatal(got, history())
					}
					return
				}
				if got := run(true, "--resume"); !strings.Contains(got, `"requests_used":5`) || history() != "dry,rain,/graph/v1/paper/S1/references,/graph/v1/paper/S1/references,/graph/v1/paper/S1/citations" {
					t.Fatal(got, history())
				}
				return
			}
			if name == "boundary" {
				if got := run(false); !strings.Contains(got, `"stop_reason":"error_threshold"`) {
					t.Fatal(got)
				}
				args[12] = "5"
				run(false, "--resume")
				var changed struct{ Data struct{ RunDigest string } }
				if err := json.Unmarshal([]byte(run(true, "--preview")), &changed); err != nil {
					t.Fatal(err)
				}
				args[len(args)-1] = changed.Data.RunDigest
				if got := run(false, "--resume"); !strings.Contains(got, "checkpoint does not match") {
					t.Fatal(got)
				}
				args[len(args)-1] = preview.Data.RunDigest
				args[12] = cap
				// A damaged trace cannot be ranked. Do not spend the remaining
				// budget before telling the reviewer which file to restore.
				raw := filepath.Join(out, "raw", "pair-0001.txt")
				if err := os.Remove(raw); err != nil {
					t.Fatal(err)
				}
				if got := run(false, "--resume"); !strings.Contains(got, "pair-0001.txt") || history() != "dry,rain" {
					t.Fatal(got, history())
				}
				if err := os.WriteFile(raw, nil, 0644); err != nil {
					t.Fatal(err)
				}
				for range 2 {
					got := run(true, "--resume")
					if !strings.Contains(got, `"stop_reason":"budget_exhausted"`) || !strings.Contains(got, `"requests_used":4`) {
						t.Fatal(got)
					}
				}
				if history() != "dry,rain,rain,/graph/v1/paper/S1/references" {
					t.Fatal(history())
				}
				return
			}
			got := run(true)
			if !strings.Contains(got, `"draftTerms":["freshwater"]`) || !strings.Contains(got, `"emptyConcepts":["gap"]`) || !strings.Contains(got, `"stop_reason":"completed"`) {
				t.Fatal(got)
			}
			draft, err := os.ReadFile(filepath.Join(out, "next-draft.json"))
			if err != nil || !bytes.Contains(draft, []byte("freshwater")) {
				t.Fatalf("draft %s %v", draft, err)
			}
			if name == "recovery" {
				return
			}
			resumed := run(true, "--resume")
			for _, result := range []string{got, resumed} {
				if !strings.Contains(result, `"unique_records":3`) {
					t.Fatal("coverage should include citation records before and after resume", result)
				}
			}
			if history() != "dry,rain,/graph/v1/paper/S1/references,/graph/v1/paper/S1/references,/graph/v1/paper/S1/citations" {
				t.Fatal(history())
			}
			for _, want := range []string{`"http_retries":1`, `"requests_used":4`, `"parentID":"S1"`, `"direction":"citations"`, `"direction":"references"`, `"novelRecords":2`, `"duplicateRate":0.25`} {
				if !strings.Contains(got, want) {
					t.Fatalf("missing %s: %s", want, got)
				}
			}
			var ranked search.RankedDiscovery
			if err := readJSONFile(filepath.Join(out, search.RankedResultsFile), &ranked); err != nil || len(ranked.Groups) != 3 {
				t.Fatalf("%+v %v", ranked, err)
			}
			for _, g := range ranked.Groups {
				if len(g.Positions) == 0 || g.Positions[0].Query == "" {
					t.Fatal(g)
				}
			}
		})
	}
}
