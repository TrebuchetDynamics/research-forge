package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const readinessFixture = `{"version":1,"paper_id":"paper-7","results":[
 {"id":"table1","requirements":[{"field":"split","reported_value":"test","source":"paper","status":"inspected","paper_locator":{"path":"paper.txt","start":0,"end":4,"excerpt_hash":"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"},"evidence_hash":"2977e1c1fe73105a013c3dd5e8617f2226fa86e8bf20355311120cbc81e6d24e"}]},
 {"id":"table2","requirements":[{"field":"split","reported_value":"dev","source":"appendix","status":"reported","paper_locator":{"path":"paper.txt","start":5,"end":8,"excerpt_hash":"ef260e9aa3c673af240d17a2660480361a8e081d1ffeca2a5ed0e3219fc18567"},"evidence_hash":"2977e1c1fe73105a013c3dd5e8617f2226fa86e8bf20355311120cbc81e6d24e"},{"field":"metrics","reported_value":91.2,"unit":"%","source":"paper","status":"reported"}]}]}`

func TestReplicationReadiness(t *testing.T) {
	run := func(t *testing.T, ok bool, args ...string) string {
		t.Helper()
		var out, err bytes.Buffer
		code := Execute(append([]string{"replicate"}, args...), &out, &err)
		if (code == 0) != ok {
			t.Fatalf("%v: exit %d: %s %s", args, code, &out, &err)
		}
		return out.String()
	}
	read := func(t *testing.T, path string) string {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	write := func(t *testing.T, path, data string) {
		t.Helper()
		if e := os.WriteFile(path, []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	t.Run("primary", func(t *testing.T) {
		workflowFixtureServer(t)
		plan := run(t, true, "10.1000/example")
		for _, s := range []string{"Open access", "10.1000/example", "github.com/example/scaling", "located (uninspected)", "dataset | missing (availability unknown)", "## Sources", "## Replication Checklist"} {
			if !strings.Contains(plan, s) {
				t.Errorf("missing %s in %s", s, plan)
			}
		}
	})
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); http.NotFound(w, r) }))
	defer server.Close()
	for _, name := range []string{"OPENALEX", "CROSSREF", "UNPAYWALL", "ARXIV", "SEMANTIC_SCHOLAR"} {
		t.Setenv("RFORGE_"+name+"_URL", server.URL)
	}
	dir := t.TempDir()
	input, paper, plan, record := filepath.Join(dir, "input.json"), filepath.Join(dir, "paper.txt"), filepath.Join(dir, "plan.md"), filepath.Join(dir, "record.json")
	write(t, input, readinessFixture)
	t.Run("boundary", func(t *testing.T) {
		write(t, paper, "test dev")
		raw := run(t, true, "--json", "--input", input, "--out", plan, "--record-out", record)
		md := read(t, plan)
		body := read(t, record)
		var env struct {
			OK   bool
			Data map[string]json.RawMessage
		}
		if err := json.Unmarshal([]byte(raw), &env); err != nil || !env.OK {
			t.Fatal(raw)
		}
		for _, key := range []string{"paper", "oa", "code", "out", "planLen"} {
			if env.Data[key] == nil {
				t.Error(key)
			}
		}
		var v struct {
			Version int
			Paper   string `json:"paper_id"`
			Results []struct {
				ID           string
				Requirements []struct {
					Field, Status, Source string
					Value                 any `json:"reported_value"`
				}
			}
		}
		if err := json.Unmarshal([]byte(body), &v); err != nil || v.Version != 1 || v.Paper != "paper-7" || len(v.Results) != 2 {
			t.Fatal(body)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(body)); err != nil || !strings.Contains(compact.String(), string(env.Data["results"])) || strings.Contains(raw+md+body, dir) {
			t.Fatal(raw)
		}
		for i, r := range v.Results {
			if r.ID != []string{"table1", "table2"}[i] || len(r.Requirements) < 12 {
				t.Fatal(body)
			}
			for _, q := range r.Requirements {
				switch q.Field {
				case "split":
					if q.Value != []string{"test", "dev"}[i] || q.Status != []string{"inspected", "reported"}[i] {
						t.Fatal(body)
					}
				case "metrics":
					if i == 1 && q.Value != 91.2 {
						t.Fatal(body)
					}
				case "dataset":
					if q.Status != "missing" || !strings.Contains(q.Source, "inferred") {
						t.Fatal(body)
					}
				}
			}
		}
		for _, s := range []string{"table1", "table2", "test", "dev", "91.2 %", "paper.txt[0:4]", "paper.txt[5:8]", "2977e1c1"} {
			if !strings.Contains(md, s) {
				t.Error(s, md)
			}
		}
	})
	t.Run("compatibility", func(t *testing.T) {
		write(t, paper, "test bad")
		for _, missing := range []bool{false, true} {
			if missing {
				if err := os.Remove(paper); err != nil {
					t.Fatal(err)
				}
			}
			md := run(t, true, "--input", input, "--out", plan, "--record-out", record)
			if md != read(t, plan) || !strings.Contains(md, "split | missing") || strings.Contains(read(t, record), `"inspected"`) {
				t.Fatal(md)
			}
		}
		write(t, paper, "test dev")
		oldPlan, oldRecord := read(t, plan), read(t, record)
		for _, args := range [][]string{{"--out", input}, {"--record-out", paper}, {"--out", plan, "--record-out", plan}, {"--out", plan, "--record-out", dir}} {
			run(t, false, append([]string{"--input", input}, args...)...)
		}
		if read(t, input) != readinessFixture || read(t, paper) != "test dev" {
			t.Fatal("overwrote inputs")
		}
		write(t, filepath.Join(dir, "provenance"), "blocked")
		var out, stderr bytes.Buffer
		if code := Execute([]string{"--project", dir, "--json", "replicate", "--input", input, "--out", plan, "--record-out", record}, &out, &stderr); code == 0 || !strings.Contains(out.String(), "provenance_append_failed") {
			t.Fatalf("expected ledger failure: %s %s", &out, &stderr)
		}
		if read(t, plan) != oldPlan || read(t, record) != oldRecord {
			t.Fatal("ledger failure didn't restore both files")
		}
		for _, bad := range [][2]string{{`"version":1`, `"version":2`}, {"table2", "table1"}, {`"start":0`, `"start":4`}, {`"inspected"`, `"guessed"`}, {`"appendix"`, `"/private/notes"`}, {`"reported"`, `"conflicting-invalid"`}, {`"2977e1c1`, `"2977`}} {
			write(t, input, strings.Replace(readinessFixture, bad[0], bad[1], 1))
			run(t, false, "--input", input, "--out", plan, "--record-out", record)
		}
		if err := os.Symlink(t.TempDir(), filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"../escape", "link/paper.txt", paper} {
			write(t, input, strings.ReplaceAll(readinessFixture, "paper.txt", bad))
			run(t, false, "--input", input, "--out", plan, "--record-out", record)
		}
		if read(t, plan) != oldPlan || read(t, record) != oldRecord {
			t.Fatal("overwrote outputs")
		}
	})
	t.Run("ledger is not evidence", func(t *testing.T) {
		project := t.TempDir()
		local := filepath.Join(project, "results.json")
		write(t, local, strings.ReplaceAll(readinessFixture, "paper.txt", "provenance/events.jsonl"))
		var out, stderr bytes.Buffer
		if Execute([]string{"--project", project, "replicate", "--input", local}, &out, &stderr) == 0 || !strings.Contains(stderr.String(), "distinct") {
			t.Errorf("expected collision: %s", &stderr)
		}
		if _, err := os.Stat(filepath.Join(project, "provenance/events.jsonl")); !os.IsNotExist(err) {
			t.Fatal("created missing evidence")
		}
	})
	t.Run("private source", func(t *testing.T) {
		write(t, input, strings.Replace(readinessFixture, "appendix", "inferred:/home/alice/private", 1))
		run(t, false, "--input", input)
	})
	t.Run("input directory", func(t *testing.T) {
		base, target := t.TempDir(), t.TempDir()
		if err := os.Mkdir(filepath.Join(target, "child"), 0700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(base, "link")
		if err := os.Symlink(filepath.Join(target, "child"), link); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(target, "results.json"), readinessFixture)
		write(t, filepath.Join(base, "paper.txt"), "test dev")
		md := run(t, true, "--input", link+"/../results.json")
		if strings.Contains(md, "split | inspected") {
			t.Fatal("inspected paper outside input directory")
		}
	})
	t.Run("excerpt", func(t *testing.T) {
		write(t, paper, "test dev")
		fixture := strings.Replace(readinessFixture, "9f86d081", "00000000", 1)
		write(t, input, strings.Replace(fixture, `"reported"`, `"conflicting"`, 1))
		md := run(t, true, "--input", input)
		if !strings.Contains(md, "split | missing | test") || !strings.Contains(md, "split | conflicting | dev") {
			t.Fatal(md)
		}
	})
	if hits.Load() != 0 {
		t.Fatal("local resolution attempted")
	}
}
