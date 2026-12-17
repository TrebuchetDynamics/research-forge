package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
)

func TestExecuteLibraryIdentityResolveJSON(t *testing.T) {
	project := t.TempDir()
	store, err := library.OpenStore(filepath.Join(project, "data", "library.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	left, _ := library.NewPaperRecord(library.PaperRecordInput{Title: "Identity DOI", Identifiers: library.Identifiers{DOI: "10.1000/identity"}})
	right, _ := library.NewPaperRecord(library.PaperRecordInput{Title: "Identity Crossref", Identifiers: library.Identifiers{CrossrefID: "https://doi.org/10.1000/identity"}})
	if _, err := store.ImportRecords([]library.PaperRecord{left, right}); err != nil {
		t.Fatalf("import: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--json", "--project", project, "library", "identity-resolve"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Report struct {
				SupportedIdentifiers map[string]bool `json:"supportedIdentifiers"`
				Clusters             []struct {
					Matches []struct {
						Rule string `json:"rule"`
					} `json:"matches"`
				} `json:"clusters"`
			} `json:"report"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("json decode: %v\n%s", err, stdout.String())
	}
	if !env.OK || !env.Data.Report.SupportedIdentifiers["ads_bibcode"] || len(env.Data.Report.Clusters) != 1 {
		t.Fatalf("unexpected identity report: %#v", env)
	}
	matched := false
	for _, match := range env.Data.Report.Clusters[0].Matches {
		if match.Rule == "exact_doi_crossref" || match.Rule == "exact_doi" {
			matched = true
		}
	}
	if !matched {
		t.Fatalf("identity report missing DOI/Crossref rule: %#v", env.Data.Report.Clusters[0].Matches)
	}
}

func TestReviewIdentityCandidates(t *testing.T) {
	run := func(t *testing.T, args ...string) []library.ReviewGroup {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := Execute(append([]string{"--json"}, args...), &out, &stderr); code != 0 {
			t.Fatalf("exit %d: %s %s", code, out.String(), stderr.String())
		}
		var env struct {
			Data struct{ Groups []library.ReviewGroup }
		}
		if err := json.Unmarshal(out.Bytes(), &env); err != nil || len(env.Data.Groups) == 0 {
			t.Fatalf("groups: %v %s", err, out.String())
		}
		return env.Data.Groups
	}
	batch := func(t *testing.T, rows ...string) []library.ReviewGroup {
		t.Helper()
		dir := t.TempDir()
		for name, data := range map[string]string{
			"results.jsonl":         strings.Join(rows, "\n") + "\n{torn",
			"results-deduped.jsonl": "{}",
			"batch-state.json":      fmt.Sprintf(`{"result_count":%d}`, len(rows)),
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return run(t, "library", "identity-resolve", "--batch", dir)
	}
	const left = `{"Identifiers":{"DOI":"10.1000/Fog"},"SourceRefs":[{"Source":"index","RawPayloadRef":"raw/index"}]}`
	const right = `{"Identifiers":{"CrossrefID":"https://doi.org/10.1000/fog"},"SourceRefs":[{"Source":"crossref","RawPayloadRef":"raw/work"}]}`
	t.Run("primary", func(t *testing.T) {
		g := batch(t, left, `{"Identifiers":{"PMCID":"12"}}`, right, `{"Identifiers":{"PMCID":"PMC12"}}`)
		if len(g) != 2 || !slices.Equal(g[0].RecordIndexes, []int{0, 2}) || !slices.Equal(g[1].RecordIndexes, []int{1, 3}) {
			t.Fatalf("ordered groups: %+v", g)
		}
		if g[0].MatchKind != "exact" || !slices.Contains(g[0].Reasons, "exact_doi: 10.1000/fog") || !slices.Contains(g[1].Reasons, "exact_pmcid: PMC12") {
			t.Fatalf("exact reasons: %+v", g)
		}
		refs := g[0].SourceRefs
		if len(refs) != 2 || refs[0].RawPayloadRef != "raw/index" || refs[1].RawPayloadRef != "raw/work" {
			t.Fatalf("origins: %+v", refs)
		}
	})
	const title = `{"Title":"Cold fog over rivers","Year":2024,"Authors":[{"Family":"Lin"}]}`
	const variant = `{"Title":"Cold fog over rivers: survey","Year":2024,"Authors":[{"Family":"Lin"}]}`
	t.Run("boundary", func(t *testing.T) {
		g := batch(t, title, variant, strings.Replace(variant, "Lin", "Wu", 1),
			`{"Identifiers":{"DOI":"10.1000/x","PMID":"1"}}`,
			`{"Identifiers":{"PMID":"1","OpenAlexID":"W2"}}`,
			`{"Identifiers":{"OpenAlexID":"W2","DOI":"10.1000/y"}}`,
			`{"Identifiers":{"DOI":"10.1000/pre"},"SourceRefs":[{"Metadata":{"relations":"is-preprint-of:10.1000/fog"}}]}`, left)
		if len(g) != 8 || len(g[0].Candidates) != 1 || len(g[2].Candidates) != 0 {
			t.Fatalf("boundary: %+v", g)
		}
		c := g[0].Candidates[0]
		if c.TitleJaccard != .8 || c.AuthorOverlap != 1 || c.RelatedID != g[1].ID || c.MatchKind != "review" {
			t.Fatalf("scores: %+v", c)
		}
		for _, row := range g[3:6] {
			if row.MatchKind != "conflict" || !slices.Contains(row.Reasons, "conflicting doi") {
				t.Fatalf("bridge: %+v", row)
			}
		}
		if len(g[6].Candidates) != 1 || g[6].Candidates[0].MatchKind != "related" || !strings.Contains(g[6].Candidates[0].Reason, "is-preprint-of") {
			t.Fatalf("versions: %+v", g)
		}
	})
	t.Run("recovery", func(t *testing.T) {
		a, b := batch(t, left, right, title, variant), batch(t, variant, title, right, left)
		if len(a) != 3 || len(b) != 3 || a[0].ID == "" || a[0].ID != b[2].ID || !slices.Equal(a[0].Reasons, b[2].Reasons) ||
			a[1].ID != b[1].ID || a[2].ID != b[0].ID || a[1].ID == a[2].ID {
			t.Fatalf("reordered: %+v %+v", a, b)
		}
		if a[0].ID != "doi:10.1000/fog" {
			t.Fatalf("expected canonical DOI, got %s", a[0].ID)
		}
		dir := t.TempDir()
		path := filepath.Join(dir, "data", "library.json")
		original := "[" + left + "," + right + `,{"SourceRefs":[{"Metadata":{"relations":"is-preprint-of:10.1000/fog"}}]}]`
		if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(original), 0600); err != nil {
			t.Fatal(err)
		}
		g := run(t, "--project", dir, "library", "identity-resolve", "--review")
		if data, err := os.ReadFile(path); err != nil || string(data) != original || len(g) != 2 || g[0].ID != a[0].ID {
			t.Fatalf("read-only: %s %v %+v", data, err, g)
		}
		var out, stderr bytes.Buffer
		code := Execute([]string{"--project", dir, "library", "identity-resolve", "--review"}, &out, &stderr)
		if code != 0 || strings.Contains(out.String(), "  : ") || !strings.Contains(out.String(), "is-preprint-of:10.1000/fog") {
			t.Fatalf("text review: %s %s", out.String(), stderr.String())
		}

	})
}

func TestReviewIdentityShortCheckpoint(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{"results.jsonl": "{}\n", "batch-state.json": `{"result_count":2}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out, stderr bytes.Buffer
	code := Execute([]string{"library", "identity-resolve", "--batch", dir}, &out, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "checkpoint requires 2") || !strings.Contains(stderr.String(), "restore") {
		t.Fatalf("exit %d: %s %s", code, out.String(), stderr.String())
	}
}
