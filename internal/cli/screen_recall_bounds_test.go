package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/screening"
	"github.com/TrebuchetDynamics/research-forge/internal/webui"
)

func TestScreenRecallBounds(t *testing.T) {
	project := t.TempDir()
	run := func(args ...string) []byte {
		t.Helper()
		var out, errOut bytes.Buffer
		if Execute(args, &out, &errOut) != 0 {
			t.Fatalf("%v: %s %s", args, out.String(), errOut.String())
		}
		return out.Bytes()
	}
	run("project", "create", project, "--title", "Bounds")
	run("--project", project, "screen", "configure", "--reason", "off-topic")
	const ta = screening.StageTitleAbstract
	const ft = screening.StageFullText
	const final = screening.StageFinalInclusion
	event := func(id string, stage screening.Stage, d screening.Decision) screening.DecisionEvent {
		return screening.DecisionEvent{PaperID: id, Stage: stage, Decision: d, Reviewer: "ada", Reason: "off-topic"}
	}
	check := func(stage screening.Stage, ids []string, events ...screening.DecisionEvent) screening.StoppingRecommendation {
		t.Helper()
		var papers []library.PaperRecord
		for i, id := range ids {
			papers = append(papers, library.PaperRecord{Title: fmt.Sprintf("Study %d", i), Identifiers: library.Identifiers{OpenAlexID: id}})
		}
		if err := writeJSONFile(filepath.Join(project, "data", "library.json"), papers); err != nil {
			t.Fatal(err)
		}
		if err := writeJSONFile(screenEventsPath(project), events); err != nil {
			t.Fatal(err)
		}
		data := run("--json", "--project", project, "screen", "stopping", "--stage", string(stage))
		var env struct {
			Data struct {
				Stopping screening.StoppingRecommendation
			}
		}
		if err := json.Unmarshal(data, &env); err != nil {
			t.Fatal(err)
		}
		return env.Data.Stopping
	}
	a := event(" a ", ta, "include")
	t.Run("primary", func(t *testing.T) {
		ids := []string{"a"}
		for i := 1; i < 100; i++ {
			ids = append(ids, fmt.Sprint(i))
		}
		r := check(ta, ids, a)
		if r.CanStop || !strings.Contains(r.RecallBasis, "observed") || r.CurrentRecall != 1 || r.Unscreened != 99 || r.TotalRecords != 100 || r.RecallLower == nil || *r.RecallLower != .01 || r.RecallUpper == nil || *r.RecallUpper != 1 {
			t.Fatalf("one positive: %+v", r)
		}
		text := string(run("--project", project, "screen", "stopping", "--stage", string(ta)))
		for _, want := range []string{"observed recall", "1%", "100%", "title_abstract", "99"} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %s: %s", want, text)
			}
		}
		path := filepath.Join(project, "audit.json")
		run("--project", project, "screen", "audit-bundle", "--stage", string(ta), "--out", path)
		var bundle screening.ScreeningAuditBundle
		if err := readJSONFile(path, &bundle); err != nil {
			t.Fatal(err)
		}
		state, err := webui.BuildScreeningCockpitState(project)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(state.Stopping, r) || !reflect.DeepEqual(bundle.StoppingDiagnostics, r) {
			t.Fatalf("dashboard=%+v audit=%+v live=%+v", state.Stopping, bundle.StoppingDiagnostics, r)
		}
	})
	t.Run("boundary", func(t *testing.T) {
		ids := []string{"a", "b"}
		b := event("b", ta, "include")
		out := event("b", ta, "exclude")
		full := event("a", ft, "include")
		for _, events := range [][]screening.DecisionEvent{{a, a}, {a, b, out}, {a, event("b", ta, "uncertain")}, {a, full}} {
			if r := check(ta, ids, events...); r.CanStop || r.Included != 1 || r.Unscreened != 1 || r.RecallLower == nil || *r.RecallLower != .5 {
				t.Fatalf("%v: %+v", events, r)
			}
		}
		for _, r := range []screening.StoppingRecommendation{
			check(ta, nil, a),
			check(ta, []string{"a", " a "}, a),
			check(ta, ids, a, b, event("x", ta, "include")),
			check(ft, ids, a, full),
			check(ft, ids, a, b, out, full),
			check(ft, ids, a, out, full, event("b", ft, "include")),
			check(final, ids, a, b, full, event("a", final, "include")),
		} {
			if r.CanStop || r.RecallLower != nil || r.RecallUpper != nil || r.Reason == "" {
				t.Fatalf("invalid pool: %+v", r)
			}
		}
		yes, no := b, out
		yes.Adjudicated = true
		no.Adjudicated = true
		for _, stage := range []screening.Stage{ft, final} {
			if r := check(stage, ids, a, b, out, yes, no, full, event("a", final, "include")); !r.CanStop || r.TotalRecords != 1 {
				t.Fatalf("%s: %+v", stage, r)
			}
		}
		// A migrating library read would silently assign a new identity to b.
		path := filepath.Join(project, "data", "library.json")
		papers := []library.PaperRecord{{RecordID: "same", Title: "a"}, {RecordID: "same", Title: "b"}}
		if err := writeJSONFile(path, papers); err != nil {
			t.Fatal(err)
		}
		if err := writeJSONFile(screenEventsPath(project), []screening.DecisionEvent{a, b}); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		if code := Execute([]string{"--project", project, "screen", "stopping", "--stage", string(ta)}, &output, &output); code == 0 || !strings.Contains(output.String(), "duplicate library record ID") {
			t.Fatalf("ambiguous identities: %d %s", code, output.String())
		}
		if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
			t.Fatalf("screening changed library identities: %v", err)
		}
	})
	t.Run("recovery", func(t *testing.T) {
		corpus := []screening.LabelledRecord{
			{ScreeningRecord: screening.ScreeningRecord{ID: "a"}, Decision: "include"},
			{ScreeningRecord: screening.ScreeningRecord{ID: "b"}, Decision: "exclude"},
			{ScreeningRecord: screening.ScreeningRecord{ID: "c"}, Decision: "include"},
		}
		for _, positive := range []bool{true, false} {
			if !positive {
				for i := range corpus {
					corpus[i].Decision = "exclude"
				}
			}
			_, trace, err := screening.ReplayScreening(corpus, ta, 33, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, policy := range []string{"random", "static", "iterative"} {
				steps := trace[policy]
				if len(steps) != len(corpus) {
					t.Fatalf("%s: incomplete trace", policy)
				}
				for _, step := range steps {
					var ids []string
					var events []screening.DecisionEvent
					for _, d := range step.DecisionPrefix {
						ids = append(ids, d.PaperID)
						events = append(events, event(d.PaperID, step.Stage, d.Decision))
					}
					ids = append(ids, step.CandidateIDs...)
					events = append(events, event(step.NextPaperID, step.Stage, step.Decision))
					r := check(step.Stage, ids, events...)
					if r.CanStop != (positive && step.Screened == len(corpus)) {
						t.Fatalf("%s %+v: %+v", policy, step, r)
					}
					if step.KnownRecall == nil || *step.KnownRecall == 0 {
						if r.RecallLower != nil || r.RecallUpper != nil {
							t.Fatalf("expected unknown: %+v", r)
						}
					} else if r.RecallLower == nil || r.RecallUpper == nil || *r.RecallLower > *step.KnownRecall || *r.RecallUpper < *step.KnownRecall {
						t.Fatalf("%s step %d: recall %g outside %+v", policy, step.Screened, *step.KnownRecall, r)
					}
				}
			}
		}
	})
}
