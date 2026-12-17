package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecuteProtocolCompileJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--json", "protocol", "compile", "--type", "pico", "--question", "Do catalysts improve hydrogen evolution?", "--population", "hydrogen evolution", "--intervention", "catalysts", "--comparator", "baseline", "--outcome", "efficiency"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, stderr.String())
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Plan struct {
				Framework                string `json:"framework"`
				ReviewerApprovalRequired bool   `json:"reviewerApprovalRequired"`
				AutoAcceptedClaims       bool   `json:"autoAcceptedClaims"`
				SourceQueries            map[string]struct {
					Query string `json:"query"`
				} `json:"sourceQueries"`
				ExtractionSchema struct {
					Fields []struct {
						Name string `json:"name"`
					} `json:"fields"`
				} `json:"extractionSchema"`
			} `json:"plan"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("json decode: %v\n%s", err, stdout.String())
	}
	if !env.OK || env.Data.Plan.Framework != "pico" || !env.Data.Plan.ReviewerApprovalRequired || env.Data.Plan.AutoAcceptedClaims {
		t.Fatalf("unexpected plan gates: %#v", env.Data.Plan)
	}
	if env.Data.Plan.SourceQueries["openalex"].Query == "" || env.Data.Plan.SourceQueries["semantic-scholar"].Query == "" {
		t.Fatalf("missing source queries: %#v", env.Data.Plan.SourceQueries)
	}
	if !strings.Contains(stdout.String(), "support_ref") {
		t.Fatalf("schema missing support_ref: %s", stdout.String())
	}
}

func TestExecuteProtocolCompileRequiresQuestion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"protocol", "compile", "--type", "pico"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "research question is required") {
		t.Fatalf("stderr missing error: %s", stderr.String())
	}
}

func TestExecuteProtocolPlanSourcesJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--json", "protocol", "plan-sources", "--type", "pico", "--question", "Do catalysts improve hydrogen evolution?", "--population", "hydrogen evolution", "--intervention", "catalysts", "--outcome", "efficiency"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, stderr.String())
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			SourcePlan struct {
				Sources []struct {
					Source                   string `json:"source"`
					ReviewerApprovalRequired bool   `json:"reviewerApprovalRequired"`
					CLICommand               string `json:"cliCommand"`
				} `json:"sources"`
			} `json:"sourcePlan"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("json decode: %v\n%s", err, stdout.String())
	}
	if !env.OK || len(env.Data.SourcePlan.Sources) < 13 {
		t.Fatalf("unexpected source plan: %#v", env)
	}
	for _, want := range []string{"nasa-ads", "doaj", "core", "zotero", "jabref", "local"} {
		if !sourcePlanHas(env.Data.SourcePlan.Sources, want) {
			t.Fatalf("missing source %q in %s", want, stdout.String())
		}
	}
}

func TestExecuteProtocolSuggestExpansionsJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--json", "protocol", "suggest-expansions", "--question", "Do catalysts improve hydrogen evolution?", "--source-text", "High entropy alloy catalysts accelerate the hydrogen evolution reaction.", "--source-ref", "abstract:0-80", "--paper-id", "paper-1"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Suggestions []struct {
				Assistant                string                `json:"assistant"`
				SuggestedTerm            string                `json:"suggestedTerm"`
				SourceTextLinks          []struct{ ID string } `json:"sourceTextLinks"`
				ReviewerApprovalRequired bool                  `json:"reviewerApprovalRequired"`
				ReviewerApproved         bool                  `json:"reviewerApproved"`
			} `json:"suggestions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("json decode: %v\n%s", err, stdout.String())
	}
	if !env.OK || len(env.Data.Suggestions) < 3 {
		t.Fatalf("missing suggestions: %#v", env)
	}
	for _, suggestion := range env.Data.Suggestions {
		if suggestion.Assistant == "" || suggestion.SuggestedTerm == "" || len(suggestion.SourceTextLinks) == 0 || !suggestion.ReviewerApprovalRequired || suggestion.ReviewerApproved {
			t.Fatalf("suggestion is not a gated source-linked record: %#v", suggestion)
		}
	}
}

func TestExecuteProtocolLiveSmokeSnapshotWritesStorage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshots", "latest.json")
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"protocol", "live-smoke-snapshot", "--output", path, "--connector", "openalex", "--status", "pass", "--message", "ok", "--fields", "source,query,work_id,raw_ref"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("snapshot was not written: %v", err)
	}
	if !strings.Contains(string(payload), `"connectorId": "openalex"`) || !strings.Contains(string(payload), `"status": "pass"`) {
		t.Fatalf("snapshot payload missing openalex pass result:\n%s", string(payload))
	}
}

func TestExecuteProtocolLiveSmokeSnapshotDoesNotWriteThroughSymlink(t *testing.T) {
	outsidePath := filepath.Join(t.TempDir(), "outside-snapshot.json")
	outsideBefore := []byte("outside snapshot\n")
	if err := os.WriteFile(outsidePath, outsideBefore, 0o600); err != nil {
		t.Fatalf("write outside snapshot: %v", err)
	}
	outputPath := filepath.Join(t.TempDir(), "latest.json")
	if err := os.Symlink(outsidePath, outputPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var stdout, stderr bytes.Buffer

	code := Execute([]string{"protocol", "live-smoke-snapshot", "--output", outputPath}, &stdout, &stderr)
	if code != 1 {
		t.Errorf("exit code = %d stderr=%s stdout=%s, want snapshot failure", code, stderr.String(), stdout.String())
	}
	outsideAfter, err := os.ReadFile(outsidePath)
	if err != nil {
		t.Fatalf("read outside snapshot: %v", err)
	}
	if !bytes.Equal(outsideAfter, outsideBefore) {
		t.Errorf("snapshot wrote through symlink:\n got: %s\nwant: %s", outsideAfter, outsideBefore)
	}
	info, err := os.Stat(outsidePath)
	if err != nil {
		t.Fatalf("stat outside snapshot: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("outside snapshot mode = %o, want 600", got)
	}
}

func TestExecuteProtocolCapabilitiesJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--json", "protocol", "capabilities"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, stderr.String())
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Registry struct {
				Connectors []struct {
					ID                        string   `json:"id"`
					SupportedEntities         []string `json:"supportedEntities"`
					RateLimitPolicy           string   `json:"rateLimitPolicy"`
					AuthNeeds                 string   `json:"authNeeds"`
					LiveSmokeStatus           string   `json:"liveSmokeStatus"`
					LicenseShareabilityPolicy string   `json:"licenseShareabilityPolicy"`
					Cacheability              string   `json:"cacheability"`
					ProvenanceFields          []string `json:"provenanceFields"`
				} `json:"connectors"`
			} `json:"registry"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("json decode: %v\n%s", err, stdout.String())
	}
	if !env.OK || len(env.Data.Registry.Connectors) < 13 {
		t.Fatalf("unexpected registry: %#v", env)
	}
	for _, connector := range env.Data.Registry.Connectors {
		if connector.ID == "openalex" && (len(connector.SupportedEntities) == 0 || connector.RateLimitPolicy == "" || connector.AuthNeeds == "" || connector.LiveSmokeStatus == "" || connector.LicenseShareabilityPolicy == "" || connector.Cacheability == "" || len(connector.ProvenanceFields) == 0) {
			t.Fatalf("openalex capability incomplete: %#v", connector)
		}
	}
}

func sourcePlanHas(entries []struct {
	Source                   string `json:"source"`
	ReviewerApprovalRequired bool   `json:"reviewerApprovalRequired"`
	CLICommand               string `json:"cliCommand"`
}, source string) bool {
	for _, entry := range entries {
		if entry.Source == source && entry.ReviewerApprovalRequired && entry.CLICommand != "" {
			return true
		}
	}
	return false
}

func TestProviderConceptPlans(t *testing.T) {
	const draft = `{"concepts":[{"id":"water","term":"rain","field":"custom","expansions":[
 {"id":"s1","suggestedTerm":"heavy rain","reviewerApproved":true,"sourceTextLinks":[{"id":"a","text":"heavy rain"}]},
 {"id":"s2","suggestedTerm":"storm","reviewerApproved":true,"sourceTextLinks":[{"id":"b","text":"storm"}]},
 {"id":"no","suggestedTerm":"drizzle","sourceTextLinks":[{"id":"c","text":"drizzle"}]},
 {"id":"lost","suggestedTerm":"snow","reviewerApproved":true}]},{"id":"place","term":"city"}],
 "sourceTexts":[{"id":"1","paperId":"a","text":"rainfall rainfall","passageRef":"p1"},{"id":"2","paperId":"b","text":"rainfall","passageRef":"p2"}]}`
	type row struct {
		Source, Query                       string
		ConceptIDs, SuggestionIDs, Warnings []string
	}
	type preview struct {
		Data struct {
			DiscoveryPlan struct {
				SchemaVersion, Digest    string
				ReviewerApprovalRequired bool
				Rows                     []row
				QueryExpansionProvenance []struct{ SuggestionID, SourceTextID string }
			}
			Suggestions []struct {
				SuggestedTerm, ExtractionMethod string
				DocumentCount                   int
				SourceTextLinks                 []struct{ PassageRef string }
				ReviewerApproved                bool
			}
			KnownItemCoverage struct {
				Matched, Total int
				MissingIDs     []string
				Note           string
			}
		}
	}
	file := func(t *testing.T, text string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "input.json")
		if err := os.WriteFile(p, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	run := func(t *testing.T, extra ...string) preview {
		t.Helper()
		var out, errOut bytes.Buffer
		args := []string{"--json", "protocol", "plan-sources", "--question", "Rain in cities?", "--concepts", file(t, draft)}
		var got preview
		if Execute(append(args, extra...), &out, &errOut) != 0 || json.Unmarshal(out.Bytes(), &got) != nil {
			t.Fatalf("%s %s", out.String(), errOut.String())
		}
		return got
	}
	t.Run("primary", func(t *testing.T) {
		p := run(t).Data.DiscoveryPlan
		if p.SchemaVersion != "1" || !p.ReviewerApprovalRequired || p.Digest == "" || len(p.Rows) != 13 {
			t.Fatalf("%+v", p)
		}
		const grouped = `("rain" OR "heavy rain" OR "storm") AND ("city")`
		want := []string{
			"openalex:" + grouped,
			"crossref:rain city", "crossref:heavy rain city", "crossref:storm city",
			"pubmed:" + grouped, "europepmc:" + grouped,
			`arxiv:(all:"rain" OR all:"heavy rain" OR all:"storm") AND (all:"city")`,
			"semantic-scholar:rain city", "semantic-scholar:heavy rain city", "semantic-scholar:storm city",
			"wigolo:rain city", "wigolo:heavy rain city", "wigolo:storm city",
		}
		for i, r := range p.Rows {
			ids := "s1,s2"
			if !strings.Contains(r.Query, " OR ") {
				ids = map[string]string{"heavy rain city": "s1", "storm city": "s2"}[r.Query]
			}
			if r.Source+":"+r.Query != want[i] || strings.Join(r.ConceptIDs, ",") != "water,place" || strings.Join(r.SuggestionIDs, ",") != ids || !strings.Contains(strings.Join(r.Warnings, " "), "custom") {
				t.Errorf("row %d: %+v", i, r)
			}
		}
	})
	t.Run("boundary", func(t *testing.T) {
		d := run(t).Data
		p := d.DiscoveryPlan
		b, _ := json.Marshal(p)
		prov := p.QueryExpansionProvenance
		if strings.Contains(string(b), "snow") || strings.Contains(string(b), "drizzle") || len(prov) != 2 || prov[0].SuggestionID != "s1" || prov[0].SourceTextID != "a" || prov[1].SuggestionID != "s2" || prov[1].SourceTextID != "b" {
			t.Fatal(string(b))
		}
		s := d.Suggestions
		if len(s) != 1 || s[0].ReviewerApproved || s[0].SuggestedTerm != "rainfall" || s[0].DocumentCount != 2 || s[0].ExtractionMethod != "document-frequency" || len(s[0].SourceTextLinks) != 2 || s[0].SourceTextLinks[1].PassageRef != "p2" {
			t.Fatalf("%+v", s)
		}
	})
	t.Run("recovery", func(t *testing.T) {
		d := run(t, "--known-ids", "doi:10.1000/x,pmid:23,pmid:42", "--results", file(t, `{"ok":true,"data":{"papers":[{"Identifiers":{"DOI":"10.1000/x"}},{"Identifiers":{"PMID":"23"},"Title":"pmid:42"}]}}`)).Data
		c := d.KnownItemCoverage
		if c.Matched != 2 || c.Total != 3 || strings.Join(c.MissingIDs, ",") != "pmid:42" || !strings.Contains(c.Note, "not corpus recall") || d.DiscoveryPlan.Digest != run(t).Data.DiscoveryPlan.Digest {
			t.Fatalf("%+v", d)
		}
	})
}

func TestKnownItemInputs(t *testing.T) {
	dir := t.TempDir()
	draft := filepath.Join(dir, "draft.json")
	results := filepath.Join(dir, "results.json")
	if err := os.WriteFile(draft, []byte(`{"concepts":[{"id":"x","term":"rain"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(results, []byte(`{"ok":true,"data":{"papers":[]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		extra []string
		want  string
	}{
		{[]string{"--known-ids", "pmid:1"}, "--known-ids and --results are required together"},
		{[]string{"--known-ids", "pmid:1", "--results", draft}, "data.papers"},
		{[]string{"--known-ids", "pmid:", "--results", results}, "invalid known ID"},
	} {
		var out, stderr bytes.Buffer
		args := []string{"--json", "protocol", "plan-sources", "--question", "Rain?", "--concepts", draft}
		if Execute(append(args, tc.extra...), &out, &stderr) == 0 || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%v: want %s; got %s %s", tc.extra, tc.want, out.String(), stderr.String())
		}
	}
}

func TestSuggestExpansionsLabelsLocalHeuristic(t *testing.T) {
	var out, stderr bytes.Buffer
	code := Execute([]string{"protocol", "suggest-expansions", "--question", "Rain?", "--source-text", "Urban rainfall patterns"}, &out, &stderr)
	if code != 0 || !strings.Contains(out.String(), "keyword-frequency: rainfall") || strings.Contains(out.String(), "llm:") {
		t.Fatalf("code %d: %s %s", code, &out, &stderr)
	}
}
