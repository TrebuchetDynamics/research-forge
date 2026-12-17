package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/TrebuchetDynamics/research-forge/internal/jobs"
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

func TestIdentityMergeUndo(t *testing.T) {
	t.Run("primary", func(t *testing.T) { testIdentityUndo(t, "restore") })
	t.Run("boundary", func(t *testing.T) {
		for _, scenario := range []string{"ambiguous", "unapplied", "repeated", "stale", "collision", "record ID collision", "digest", "missing reviewer", "incomplete", "busy"} {
			t.Run(scenario, func(t *testing.T) { testIdentityUndo(t, scenario) })
		}
	})
	t.Run("recovery", func(t *testing.T) {
		for _, scenario := range []string{"log", "store", "provenance", "apply provenance"} {
			t.Run(scenario, func(t *testing.T) { testIdentityUndo(t, scenario) })
		}
	})
}

func testIdentityUndo(t *testing.T, scenario string) {
	project, store, papers := identityDecisionFixture(t)
	papers[1].SourceRefs = []library.SourceRef{{Source: "local", Metadata: map[string]string{"page": "7"}}}
	save := func(records []library.PaperRecord) {
		t.Helper()
		if err := store.ReplaceAll(records); err != nil {
			t.Fatal(err)
		}
	}
	save(papers)
	logPath := identityDecisionLogPath(project)
	storePath := filepath.Join(project, "data", "library.json")
	events := filepath.Join(project, "provenance", "events.jsonl")
	d := library.IdentityDecision{ID: "old:merge/7", ClusterID: "A", Action: "merge", Reason: "match", Before: papers[:2], After: papers[:1]}
	if scenario == "incomplete" {
		d.Before = nil
	}
	appendMerge := func() {
		if err := library.AppendIdentityDecision(logPath, d); err != nil {
			t.Fatal(err)
		}
	}
	appendMerge()
	cmd := []string{"--project", project, "library", "identity-decision"}
	undo := append(cmd, "undo", "--id", d.ID, "--reviewer", "Rae", "--reason", "distinct editions")
	apply := append(cmd, "apply", "--id", d.ID)
	if scenario == "apply provenance" {
		undo = apply
		mustRunCLI(t, append(cmd, "record", "--action", "merge", "--cluster", "B", "--reason", "match", "--before-indexes", "2,3", "--after-indexes", "2")...)
		if err := os.WriteFile(events, []byte("bad ledger"), 0600); err != nil {
			t.Fatal(err)
		}
	} else if scenario != "unapplied" {
		mustRunCLI(t, apply...)
	} else {
		save([]library.PaperRecord{papers[0], papers[2], papers[3]})
	}
	write := func(path, data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	switch scenario {
	case "restore":
		papers[2].Abstract = "later edit"
		if err := store.Update(papers[2]); err != nil {
			t.Fatal(err)
		}
		prior := readFileForCLITest(t, logPath)
		// A ledger reader must see a complete snapshot, never a partial event
		// written into the old file while the other participants can roll back.
		ledger, err := os.Open(events)
		if err != nil {
			t.Fatal(err)
		}
		defer ledger.Close()
		old := readFileForCLITest(t, events)
		mustRunCLI(t, undo...)
		if b, err := io.ReadAll(ledger); err != nil || string(b) != old {
			t.Fatalf("existing ledger mutated in place: %v", err)
		}
		got, err := store.List()
		if err != nil || !reflect.DeepEqual(got, papers) {
			t.Fatalf("restored: %+v, %v", got, err)
		}
		log, err := library.ReadIdentityDecisionLog(logPath)
		if err != nil || len(log.Decisions) != 2 {
			t.Fatalf("history: %+v %v", log, err)
		}
		split := log.Decisions[1]
		if len(log.Applications) != 1 || split.InverseOf == nil || *split.InverseOf != log.Applications[0] || split.InverseOf.DecisionID != d.ID || len(split.InverseOf.Digest) != 64 {
			t.Fatalf("incorrect application link: %+v", log)
		}
		history := readFileForCLITest(t, logPath)
		if split.Action != "split" || split.Reviewer != "Rae" || split.Reason != "distinct editions" || !reflect.DeepEqual(split.Before, d.After) || !reflect.DeepEqual(split.After, d.Before) || !strings.HasPrefix(history, prior) || !strings.Contains(history[len(prior):], d.ID) {
			t.Fatalf("bad inverse: %s", history)
		}
		event := readFileForCLITest(t, events)
		if !strings.Contains(event, `"actor":"Rae"`) || !strings.Contains(event, split.ID) {
			t.Fatal(event)
		}
		return
	case "ambiguous":
		appendMerge()
	case "repeated":
		mustRunCLI(t, undo...)
	case "stale":
		// A copied library and decision log may have no local lease file yet.
		if err := os.Remove(filepath.Join(project, "jobs", "run.lock")); err != nil {
			t.Fatal(err)
		}
		// A rejected undo must not repair unrelated legacy records on read.
		papers[2].RecordID = ""
		papers[0].Year = 2025
		raw, err := json.Marshal([]library.PaperRecord{papers[0], papers[2], papers[3]})
		if err != nil {
			t.Fatal(err)
		}
		write(storePath, string(raw))
	case "busy":
		lease, err := jobs.NewStore(project).Acquire()
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Close()
	case "record ID collision":
		papers[1].Identifiers.DOI = "10.1000/other"
		save(papers)
	case "collision":
		papers[1].RecordID = "another"
		save(papers)
	case "digest":
		write(logPath, strings.Replace(readFileForCLITest(t, logPath), "match", "altered", 1))
	case "missing reviewer":
		undo[8] = " "
	case "log", "store":
		path := logPath
		if scenario == "store" {
			path = storePath
		}
		if err := os.Rename(path, path+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	case "provenance":
		write(events, "invalid ledger\n")
	}
	snapshot := func() []string {
		var state []string
		for _, p := range []string{logPath, storePath, events, filepath.Join(project, "jobs", "run.lock")} {
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				p += ".saved"
			}
			b, err := os.ReadFile(p)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if os.IsNotExist(err) {
				state = append(state, "missing")
			} else {
				state = append(state, "file:"+string(b))
			}
		}
		return state
	}
	before := snapshot()
	var stdout, stderr bytes.Buffer
	if code := Execute(undo, &stdout, &stderr); code == 0 || stderr.Len() == 0 {
		t.Fatalf("expected rejection: %d %s %s", code, &stdout, &stderr)
	}
	if !reflect.DeepEqual(before, snapshot()) {
		t.Fatal("failed undo changed persisted data")
	}
}
