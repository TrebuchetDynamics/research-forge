package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
)

func TestExecuteLibraryIdentityConflictsAndDecisionRecord(t *testing.T) {
	project := t.TempDir()
	store, err := library.OpenStore(filepath.Join(project, "data", "library.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	left, _ := library.NewPaperRecord(library.PaperRecordInput{Title: "Catalyst A", Identifiers: library.Identifiers{DOI: "10.1000/same"}, Year: 2020})
	right, _ := library.NewPaperRecord(library.PaperRecordInput{Title: "Unrelated title", Identifiers: library.Identifiers{CrossrefID: "10.1000/same"}, Year: 2024})
	if err := store.ReplaceAll([]library.PaperRecord{left, right}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--json", "--project", project, "library", "identity-conflicts"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("identity-conflicts code=%d stderr=%s", code, stderr.String())
	}
	var conflictsEnv struct {
		OK   bool `json:"ok"`
		Data struct {
			Conflicts []library.IdentityConflictRecord `json:"conflicts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &conflictsEnv); err != nil {
		t.Fatalf("decode conflicts: %v\n%s", err, stdout.String())
	}
	if !conflictsEnv.OK || len(conflictsEnv.Data.Conflicts) != 1 {
		t.Fatalf("conflicts env = %#v", conflictsEnv)
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{"--json", "--project", project, "library", "identity-decision", "record", "--action", "merge", "--cluster", conflictsEnv.Data.Conflicts[0].ClusterID, "--reason", "reviewer accepted DOI match", "--reviewer", "reviewer-a", "--before-indexes", "0,1", "--after-indexes", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("identity-decision code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	log, err := library.ReadIdentityDecisionLog(filepath.Join(project, "data", "identity-decisions.jsonl"))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	if len(log.Decisions) != 1 || !log.Decisions[0].Reversible || log.Decisions[0].Action != library.IdentityDecisionMerge || len(log.Decisions[0].Before) != 2 || len(log.Decisions[0].After) != 1 {
		t.Fatalf("decision log = %#v", log)
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{"--json", "--project", project, "library", "identity-decision", "apply", "--id", log.Decisions[0].ID}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("identity-decision apply code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	papers, err := store.List()
	if err != nil {
		t.Fatalf("list after apply: %v", err)
	}
	if len(papers) != 1 || papers[0].Identifiers.DOI != "10.1000/same" {
		t.Fatalf("papers after apply = %#v", papers)
	}
}

func TestExecuteLibraryIdentityDecisionApplyPreservesUnrelatedLibraryRecords(t *testing.T) {
	project := t.TempDir()
	store, err := library.OpenStore(filepath.Join(project, "data", "library.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	left, _ := library.NewPaperRecord(library.PaperRecordInput{Title: "Catalyst A", Identifiers: library.Identifiers{DOI: "10.1000/same"}, Year: 2020})
	right, _ := library.NewPaperRecord(library.PaperRecordInput{Title: "Catalyst A dup", Identifiers: library.Identifiers{CrossrefID: "10.1000/same"}, Year: 2020})
	unrelated1, _ := library.NewPaperRecord(library.PaperRecordInput{Title: "Unrelated Paper 1", Identifiers: library.Identifiers{DOI: "10.1000/z1"}})
	unrelated2, _ := library.NewPaperRecord(library.PaperRecordInput{Title: "Unrelated Paper 2", Identifiers: library.Identifiers{DOI: "10.1000/z2"}})
	if err := store.ReplaceAll([]library.PaperRecord{left, right, unrelated1, unrelated2}); err != nil {
		t.Fatalf("replace: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--json", "--project", project, "library", "identity-decision", "record", "--action", "merge", "--cluster", "cluster-1", "--reason", "reviewer accepted DOI match", "--reviewer", "reviewer-a", "--before-indexes", "0,1", "--after-indexes", "0"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("identity-decision record code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	log, err := library.ReadIdentityDecisionLog(filepath.Join(project, "data", "identity-decisions.jsonl"))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{"--json", "--project", project, "library", "identity-decision", "apply", "--id", log.Decisions[0].ID}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("identity-decision apply code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}

	papers, err := store.List()
	if err != nil {
		t.Fatalf("list after apply: %v", err)
	}
	if len(papers) != 3 {
		t.Fatalf("papers after apply = %#v, want merged record + 2 unrelated papers surviving", papers)
	}
	titles := map[string]bool{}
	for _, paper := range papers {
		titles[paper.Title] = true
	}
	if !titles["Unrelated Paper 1"] || !titles["Unrelated Paper 2"] {
		t.Fatalf("identity-decision apply dropped unrelated library records: %#v", papers)
	}
}

func identityDecisionFixture(t *testing.T) (string, library.Store, []library.PaperRecord) {
	t.Helper()
	project := t.TempDir()
	store, err := library.OpenStore(filepath.Join(project, "data", "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	var papers []library.PaperRecord
	for _, title := range []string{"A1", "A2", "B1", "B2"} {
		paper, err := library.NewPaperRecord(library.PaperRecordInput{Title: title, Identifiers: library.Identifiers{DOI: "10.1000/" + title}})
		if err != nil {
			t.Fatal(err)
		}
		papers = append(papers, paper)
	}
	if err := store.ReplaceAll(papers); err != nil {
		t.Fatal(err)
	}
	return project, store, papers
}

func TestIdentityDecisionSameSecond(t *testing.T) {
	project, store, _ := identityDecisionFixture(t)
	var first, second string
	// The bubble clock stays fixed across both synchronous record commands.
	synctest.Test(t, func(t *testing.T) {
		record := func(cluster, before, after string) string {
			out := mustRunCLI(t, "--json", "--project", project, "library", "identity-decision", "record", "--action", "merge", "--cluster", cluster, "--reason", "reviewed", "--before-indexes", before, "--after-indexes", after)
			var env struct {
				Data struct{ Decision library.IdentityDecision }
			}
			if err := json.Unmarshal(out, &env); err != nil {
				t.Fatal(err)
			}
			return env.Data.Decision.ID
		}
		first = record("cluster-1", "0,1", "0")
		second = record("cluster-2", "2,3", "2")
	})
	log, err := library.ReadIdentityDecisionLog(identityDecisionLogPath(project))
	if err != nil {
		t.Fatal(err)
	}
	if len(log.Decisions) != 2 || log.Decisions[0].ID != first || log.Decisions[1].ID != second {
		t.Fatalf("stored decisions do not match returned IDs %q and %q", first, second)
	}
	if first == second || !strings.HasPrefix(first, "identity-decision-") || !strings.HasPrefix(second, "identity-decision-") {
		t.Errorf("expected distinct prefixed IDs, got %q and %q", first, second)
	}
	mustRunCLI(t, "--project", project, "library", "identity-decision", "apply", "--id", second)
	papers, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(papers) != 3 || papers[0].Title != "A1" || papers[1].Title != "A2" || papers[2].Title != "B1" {
		t.Fatalf("applying second decision should keep A1, A2, B1; got %+v", papers)
	}
}

func TestIdentityDecisionHistoricalIDs(t *testing.T) {
	project, store, papers := identityDecisionFixture(t)
	path := identityDecisionLogPath(project)
	const duplicate = "identity-decision-20260101T000000Z"
	for _, d := range []library.IdentityDecision{
		{ID: duplicate, ClusterID: "a", Action: "merge", Before: papers[:2], After: papers[:1]},
		{ID: "legacy", ClusterID: "a", Action: "merge", Before: papers[:2], After: papers[:1]},
		{ID: duplicate, ClusterID: "b", Action: "merge", Before: papers[2:], After: papers[2:3]},
	} {
		if err := library.AppendIdentityDecision(path, d); err != nil {
			t.Fatal(err)
		}
	}
	libraryPath := filepath.Join(project, "data", "library.json")
	beforeLibrary, beforeLog := readFileForCLITest(t, libraryPath), readFileForCLITest(t, path)
	for _, tc := range []struct{ id, code string }{
		{duplicate, ""}, {duplicate, "identity_decision_ambiguous"}, {"missing", "identity_decision_not_found"},
	} {
		args := []string{"--project", project, "library", "identity-decision", "apply", "--id", tc.id}
		if tc.code != "" {
			args = append([]string{"--json"}, args...)
		}
		var stdout, stderr bytes.Buffer
		if exit := Execute(args, &stdout, &stderr); exit != 1 {
			t.Fatalf("apply %s: exit %d, want 1", tc.id, exit)
		}
		message := stderr.String()
		if tc.code != "" {
			var env struct {
				OK    bool
				Error struct{ Code, Message string }
			}
			if err := json.Unmarshal(stdout.Bytes(), &env); err != nil || env.OK || env.Error.Code != tc.code {
				t.Fatalf("want %s, got %s", tc.code, stdout.String())
			}
			message = env.Error.Message
		}
		if tc.id == duplicate && (!strings.Contains(message, "ambiguous") || !strings.Contains(message, duplicate)) {
			t.Fatalf("unclear error: %s", message)
		}
		if readFileForCLITest(t, libraryPath) != beforeLibrary || readFileForCLITest(t, path) != beforeLog {
			t.Fatal("failed apply changed library or log")
		}
	}
	out := mustRunCLI(t, "--json", "--project", project, "library", "identity-decision", "log")
	if bytes.Count(out, []byte(duplicate)) != 2 {
		t.Fatal("expected both ambiguous decisions in log")
	}
	mustRunCLI(t, "--project", project, "library", "identity-decision", "apply", "--id", "legacy")
	remaining, err := store.List()
	if err != nil || len(remaining) != 3 || remaining[1].Title != "B1" {
		t.Fatalf("legacy merge: %v, %v", remaining, err)
	}
}

func TestIdentityConflictsRecording(t *testing.T) {
	project, store, papers := identityDecisionFixture(t)
	path := identityDecisionLogPath(project)
	args := []string{"--project", project, "library", "identity-conflicts"}
	if out := mustRunCLI(t, args...); len(out) != 0 {
		t.Fatalf("unexpected conflicts: %s", out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected no decision log, stat error: %v", err)
	}

	for _, i := range []int{0, 2} {
		papers[i].Year = 2020
		papers[i+1].Year = 2024
		papers[i+1].Identifiers = library.Identifiers{CrossrefID: papers[i].Identifiers.DOI}
	}
	if err := store.ReplaceAll(papers); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	jsonArgs := append([]string{"--json"}, args...)
	for _, mode := range []string{"text", "json"} {
		t.Run(mode, func(t *testing.T) {
			cmd := args
			if mode == "json" {
				cmd = jsonArgs
			}
			var stdout, stderr bytes.Buffer
			if code := Execute(cmd, &stdout, &stderr); code != 1 {
				t.Fatalf("exit %d, want 1; stdout=%s stderr=%s", code, &stdout, &stderr)
			}
			message := stderr.String()
			if mode == "json" {
				var env struct {
					OK    bool
					Data  json.RawMessage
					Error struct{ Message string }
				}
				if err := json.Unmarshal(stdout.Bytes(), &env); err != nil || env.OK || env.Data != nil {
					t.Fatalf("expected only an error, got %s", &stdout)
				}
				message = env.Error.Message
			} else if stdout.Len() != 0 {
				t.Fatalf("unexpected report: %s", &stdout)
			}
			for _, want := range []string{path, "not a regular file", "saved 0 of 2"} {
				if !strings.Contains(message, want) {
					t.Errorf("missing %q in %q", want, message)
				}
			}
			if info, err := os.Stat(path); err != nil || !info.IsDir() {
				t.Fatalf("expected intact log directory: %v", err)
			}
		})
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	var env struct {
		Data struct {
			Conflicts []library.IdentityConflictRecord
		}
	}
	if err := json.Unmarshal(mustRunCLI(t, jsonArgs...), &env); err != nil {
		t.Fatal(err)
	}
	log, err := library.ReadIdentityDecisionLog(path)
	if err != nil || len(env.Data.Conflicts) != 2 || !reflect.DeepEqual(log.Conflicts, env.Data.Conflicts) {
		t.Fatalf("reported %+v, saved %+v, error %v", env.Data.Conflicts, log.Conflicts, err)
	}
}
