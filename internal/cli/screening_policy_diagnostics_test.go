package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/screening"
)

func TestExecuteScreenSensitivityWritesBalancedPolicyDiagnostics(t *testing.T) {
	project := t.TempDir()
	if code := Execute([]string{"project", "create", project, "--title", "Screen Sensitivity"}, ioDiscard{}, ioDiscard{}); code != 0 {
		t.Fatalf("project create code = %d", code)
	}
	if code := Execute([]string{"--project", project, "screen", "configure", "--reason", "off-topic"}, ioDiscard{}, ioDiscard{}); code != 0 {
		t.Fatalf("configure code = %d", code)
	}
	store, err := library.OpenStore(filepath.Join(project, "data", "library.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	inputs := []library.PaperRecordInput{{Title: "Solar catalyst", Identifiers: library.Identifiers{DOI: "10.1/in"}}, {Title: "Battery", Identifiers: library.Identifiers{DOI: "10.1/out"}}, {Title: "Solar fuel", Identifiers: library.Identifiers{DOI: "10.1/candidate"}}}
	papers := []library.PaperRecord{}
	for _, input := range inputs {
		p, _ := library.NewPaperRecord(input)
		papers = append(papers, p)
	}
	if _, err := store.ImportRecords(papers); err != nil {
		t.Fatalf("import: %v", err)
	}
	mustScreen(t, project, "10.1/in", "include", "", "r1")
	mustScreen(t, project, "10.1/out", "exclude", "off-topic", "r1")
	out := filepath.Join(project, "data", "screening-sensitivity.json")
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--json", "--project", project, "screen", "sensitivity", "--stage", "title_abstract", "--relevant", "10.1/candidate", "--target-recall", "1.0", "--out", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var report screening.ActiveLearningSensitivityReport
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read out: %v", err)
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if report.SelectedPolicy == "" || len(report.PolicyResults) == 0 || report.PolicyResults[0].Simulation.TotalRelevant != 1 {
		t.Fatalf("report = %#v", report)
	}
}

func TestIterativeScreenReplay(t *testing.T) {
	const corpus = `[{"id":"s","title":"Solar","decision":"include"},
 {"id":"a","title":"Solar catalyst","decision":"include"},
 {"id":"b","title":"Battery","decision":"exclude"},
 {"id":"c","title":"Catalyst","decision":"include"}]`
	run := func(t *testing.T, data, wantErr string) (screening.ReplayReport, screening.ReplayTrace) {
		t.Helper()
		dir := t.TempDir()
		in, out := filepath.Join(dir, "input.json"), filepath.Join(dir, "report.json")
		if err := os.WriteFile(in, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		var log bytes.Buffer
		code := Execute([]string{"--json", "screen", "sensitivity", "--simulate", in, "--stage", "title_abstract", "--seed", "7", "--initial", "s", "--out", out}, &log, &log)
		if wantErr != "" {
			if code == 0 || !strings.Contains(log.String(), wantErr) {
				t.Fatalf("expected %s: %d %s", wantErr, code, &log)
			}
			return screening.ReplayReport{}, nil
		}
		if code != 0 {
			t.Fatalf("code=%d %s", code, &log)
		}
		var r screening.ReplayReport
		var trace screening.ReplayTrace
		if err := readJSONFile(out, &r); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(out + ".trace.json")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &trace); err != nil {
			t.Fatal(err)
		}
		if r.TraceHash != fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) || r.InputHash == "" || r.LabelHash == "" {
			t.Fatal("missing or incorrect hashes")
		}
		return r, trace
	}
	t.Run("primary", func(t *testing.T) {
		r, tr := run(t, corpus, "")
		for policy, order := range map[string]string{"static": "sabc", "iterative": "sacb", "random": "sbac"} {
			steps := tr[policy]
			targets := r.Policies[policy].Targets
			if len(steps) != 4 || len(targets) != 3 {
				t.Fatalf("%s: %#v %#v", policy, steps, targets)
			}
			found := 0
			effort := 0
			for i, s := range steps {
				if s.Stage != "title_abstract" || s.Screened != i+1 || len(s.DecisionPrefix) != i || len(s.CandidateIDs) != 4-i || s.CandidateIDs[0] != s.NextPaperID || s.NextPaperID != order[i:i+1] {
					t.Fatalf("%s step %d: %+v", policy, i, s)
				}
				if i > 0 && (s.DecisionPrefix[i-1].PaperID != steps[i-1].NextPaperID || s.DecisionPrefix[i-1].Decision != steps[i-1].Decision) {
					t.Fatalf("incorrect prefix: %+v", s.DecisionPrefix)
				}
				if s.NextPaperID != "b" {
					found++
					if found == 3 {
						effort = i + 1
					}
				}
				if s.KnownRecall == nil || *s.KnownRecall != float64(found)/3 {
					t.Fatalf("recall: %+v", s)
				}
			}
			for i, target := range targets {
				delta := 4 - effort
				if target.TargetRecall != []float64{.9, .95, 1}[i] || *target.Screened != effort || *target.WorkloadSaved != 1-float64(effort)/4 || *target.AbsoluteScreenedDifferenceVsRandom != delta || *target.AbsoluteWorkloadDifferenceVsRandom != float64(delta)/4 {
					t.Fatalf("%s target: %+v", policy, target)
				}
			}
		}
	})
	t.Run("boundary", func(t *testing.T) {
		r, a := run(t, corpus, "")
		again, b := run(t, corpus, "")
		if !reflect.DeepEqual(a, b) || !reflect.DeepEqual(r, again) {
			t.Fatal("not reproducible")
		}
		changed, c := run(t, strings.Replace(corpus, `"Solar catalyst","decision":"include"`, `"Solar catalyst","decision":"exclude"`, 1), "")
		if changed.InputHash != r.InputHash || changed.LabelHash == r.LabelHash {
			t.Fatal("labels mixed into features")
		}
		for policy, steps := range a {
			for i, s := range steps {
				other := c[policy][i]
				if !reflect.DeepEqual(s.CandidateIDs, other.CandidateIDs) || s.NextPaperID != other.NextPaperID {
					t.Fatalf("%s leaked label at %d", policy, i)
				}
				if s.NextPaperID == "a" {
					break
				}
			}
		}
	})
	t.Run("recovery", func(t *testing.T) {
		project := t.TempDir()
		in := filepath.Join(project, "corpus.json")
		if err := os.WriteFile(in, []byte(corpus), 0600); err != nil {
			t.Fatal(err)
		}
		for _, out := range []string{in, screenEventsPath(project)} {
			var log bytes.Buffer
			if Execute([]string{"--project", project, "screen", "sensitivity", "--simulate", in, "--stage", "title_abstract", "--seed", "7", "--out", out}, &log, &log) == 0 || !strings.Contains(log.String(), "distinct output") {
				t.Fatalf("unsafe output %s: %s", out, &log)
			}
		}
		run(t, strings.Replace(corpus, `,"decision":"include"`, "", 1), "expected include or exclude")
		run(t, strings.Replace(corpus, `"id":"b"`, `"id":"a"`, 1), "duplicate")
		run(t, `[{"id":"s","decision":"include","decision":"exclude"}]`, "duplicate")
		r, tr := run(t, strings.ReplaceAll(corpus, "include", "exclude"), "")
		for policy, steps := range tr {
			for _, s := range steps {
				if s.KnownRecall != nil {
					t.Fatal("recall available")
				}
			}
			for _, target := range r.Policies[policy].Targets {
				if target.Screened != nil || target.WorkloadSaved != nil {
					t.Fatal("effort available")
				}
			}
		}
	})
}
