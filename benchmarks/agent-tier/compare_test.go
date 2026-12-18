package main

import (
	"bytes"
	"fmt"
	"os"
	"testing"

	b "github.com/TrebuchetDynamics/research-forge/internal/benchmarks"
)

func TestHostResearchReport(t *testing.T) {
	const set = "../../internal/benchmarks/testdata/fixture-tiny"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	trial := func(host string) string {
		dir := root + "/" + host
		must(os.Mkdir(dir, 0700))
		private := dir + "/private"
		must(stub(set, private, "crossref"))
		p, e, err := loadPrivate(private)
		must(err)
		id := b.Identifier{Scheme: "doi", Value: "10.9999/p1"}
		corpus := dir + "/corpus.json"
		must(save(corpus, []corpusPaper{{id, "Blue", 2018, []corpusPassage{}}}))
		data, err := os.ReadFile(corpus)
		must(err)
		binary, err := evaluatorDigest()
		must(err)
		p.Version, p.Host, p.ScorerVersion, p.CitationVersion = 4, Host{host, "fixture-" + host}, "agent-v2", "citation-v1"
		p.Prompts.With = "Use the registered tools. Allow one gateway retry for HTTP 503 only, within budget; skip after 429."
		p.RequiredArtifacts = []string{"answer", "provenance"}
		p.Citation = &citationLock{hashBytes(data), binary, "2026-01-01T00:00:00Z"}
		if host == "codex" {
			p.Caps.Tokens++
		}
		e.ProtocolSHA256 = hash(p)
		for i := range e.Runs {
			r := &e.Runs[i]
			r.Caps = p.Caps
			if r.Slot.Condition == "without_rforge" || r.Slot.Repetition == 1 {
				r.Answer.Bibliography = []Paper{}
				r.StopReason = "error_threshold"
			} else {
				r.Answer.Claims = append(r.Answer.Claims, Claim{Text: "Blue", References: []reference{{Index: new(0), Identifier: id, Title: "Blue", Year: 2018}}})
			}
			if r.Slot.Repetition == 3 {
				r.StopReason = "budget_exhausted"
				r.Usage.InputTokens = 33000
				failed := ProviderEvent{Provider: "arxiv", Query: "synthetic energy", Action: "failed", HTTPStatus: 503, Error: "offline", StopReason: "error_threshold"}
				r.ProviderEvents = append([]ProviderEvent{failed}, r.ProviderEvents...)
				r.Usage.HTTPRequests++
			} else if r.Slot.Repetition == 1 {
				r.ProviderEvents[1] = ProviderEvent{Provider: "semantic-scholar", Query: "other", Action: "failed", HTTPStatus: 503, Error: "offline", StopReason: "error_threshold"}
			}
			sidecar := []byte("{\"source\":\"fixture\"}\n")
			r.Receipts = &artifactReceipts{hash(r.Answer), hashBytes(sidecar)}
			if host == "codex" && r.Slot.Repetition == 1 {
				r.Receipts.Answer = hash("wrong answer")
			}
			if host == "codex" && r.Slot.Repetition == 3 {
				sidecar = []byte("changed")
			}
			if r.Slot.Repetition != 2 {
				must(os.WriteFile(fmt.Sprintf("%s/%04d.provenance.json", private, i), sidecar, 0600))
			}
		}
		for name, v := range map[string]any{"protocol": p, "experiment": e} {
			path := private + "/" + name + ".json"
			must(os.Remove(path))
			must(save(path, v))
		}
		// An explicit empty references array is valid and part of the JCS receipt.
		if host == "pi" {
			path := private + "/experiment.json"
			obj := readObject(t, path)
			for _, item := range obj["runs"].([]any) {
				run := item.(map[string]any)
				answer := run["answer"].(map[string]any)
				answer["claims"].([]any)[0].(map[string]any)["references"] = []any{}
				run["artifact_receipts"].(map[string]any)["answer_sha256"] = hash(answer)
			}
			must(os.Remove(path))
			must(save(path, obj))
		}
		must(blind(private, dir+"/blind"))
		scores := dir + "/scores.json"
		must(scoreWithCorpus(set, dir+"/blind", scores, corpus))
		must(report(set, private, dir+"/blind", scores, dir+"/report.json", corpus))
		for _, path := range []string{scores, dir + "/blind/answers.json", scores + ".citations.json"} {
			raw, err := os.ReadFile(path)
			must(err)
			if bytes.Contains(raw, []byte("provenance_sha256")) || bytes.Contains(raw, []byte("answer_sha256")) {
				t.Fatal("private receipt leak")
			}
		}
		return dir
	}
	pi, codex := trial("pi"), trial("codex")
	compare := func(second, out string) error {
		return run([]string{"compare", "--set", set, "--pi", pi, "--codex", second, "--out", root + "/" + out})
	}
	must(compare(codex, "result"))
	result := readObject(t, root+"/result")
	panels := result["panels"].(map[string]any)
	arm := func(condition string) map[string]any {
		return panels["pi"].(map[string]any)["conditions"].(map[string]any)[condition].(map[string]any)
	}
	t.Run("primary", func(t *testing.T) {
		a := arm("with_rforge")
		for key, want := range map[string]float64{
			"observations": 3, "artifact_complete": 2, "missing_or_invalid_provenance": 1,
			"empty_bibliography": 1, "usable_retrieval": 2, "outage_observations": 3,
			"recovered_pairs": 1, "unresolved_pairs": 4, "failed_attempts": 5, "skips": 3, "attempts": 16,
			"cost_usd": .003, "wall_clock_ms": 300, "budget_overruns": 1,
		} {
			if a[key] != want {
				t.Errorf("%s=%v want %v", key, a[key], want)
			}
		}
		other := panels["codex"].(map[string]any)["conditions"].(map[string]any)["with_rforge"].(map[string]any)
		if other["artifact_complete"] != 0.0 || other["missing_or_invalid_answer"] != 1.0 || other["missing_or_invalid_provenance"] != 2.0 {
			t.Fatal(other)
		}
		if a["stops"].(map[string]any)["error_threshold"] != 1.0 {
			t.Fatal(a)
		}
		c := a["citations"].(map[string]any)
		if c["uncited_claims"] != 3.0 || c["source_identity"].(map[string]any)["counts"].(map[string]any)["passed"] != 2.0 {
			t.Fatal(c)
		}
	})
	t.Run("boundary", func(t *testing.T) {
		a := arm("with_rforge")
		z := arm("without_rforge")
		if a["distinct_relevant_hits"] != 4.0 || a["tokens_per_distinct_relevant_hit"] != 33350.0/4 || z["input_tokens"] != 33200.0 {
			t.Fatal(a, z)
		}
		if v, ok := z["tokens_per_distinct_relevant_hit"]; !ok || v != nil {
			t.Fatal("expected explicit null efficiency")
		}
		for _, entry := range panels["pi"].(map[string]any)["paired"].([]any) {
			delta := entry.(map[string]any)
			if delta["metric"] == "recall" {
				if low, ok := delta["ci95_low"]; !ok || low != nil || delta["mean_difference"] != 4.0/9 {
					t.Fatal(delta)
				}
				return
			}
		}
		t.Fatal("missing paired recall")
	})
	t.Run("compatibility", func(t *testing.T) {
		if len(panels) != 2 || panels["codex"] == nil || result["pooled"] != nil || result["comparability_limits"] == nil {
			t.Fatal("expected separate panels")
		}
		if fmt.Sprint(result["protocol_differences"]) != "[caps host]" {
			t.Fatal(result["protocol_differences"])
		}
		if err := compare(codex, "again"); err != nil {
			t.Fatal(err)
		}
		first, _ := os.ReadFile(root + "/result")
		second, _ := os.ReadFile(root + "/again")
		if !bytes.Equal(first, second) {
			t.Fatal("unstable panels")
		}
		if compare(pi, "bad") == nil {
			t.Fatal("repeated host")
		}
		for _, path := range []string{"scores.json", "scores.json.citations.json", "scores.json.freeze.json", "private/mapping.json", "private/protocol.json", "private/experiment.json", "private/schedule.json", "report.json", "report.json.audit.json"} {
			f := codex + "/" + path
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			changed := []byte("{}\n")
			if path == "scores.json.citations.json" {
				changed = bytes.ReplaceAll(raw, []byte(`"uncited_claims":1`), []byte(`"uncited_claims":2`))
			}
			if path == "private/experiment.json" {
				changed = bytes.Replace(raw, []byte(`"quote":`), []byte(`"references":[],"quote":`), 1)
			}
			if path == "report.json" {
				changed = bytes.ReplaceAll(raw, []byte("held_out"), []byte("dev"))
			}
			if err = os.WriteFile(f, changed, 0600); err != nil {
				t.Fatal(err)
			}
			if err := compare(codex, "bad"); err == nil {
				t.Fatalf("accepted changed %s", path)
			} else if (path == "report.json" || path == "scores.json.citations.json") && errorCode(err) != "checksum_mismatch" {
				t.Fatal(err)
			}
			if _, err := os.Stat(root + "/bad"); !os.IsNotExist(err) {
				t.Fatal("invalid comparison published")
			}
			if err = os.WriteFile(f, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	})
}
