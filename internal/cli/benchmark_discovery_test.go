package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoveryComparison(t *testing.T) {
	const dir = "../benchmarks/testdata/discovery/"
	const candidate = dir + "candidate.json"
	run := func(t *testing.T, base, other string, valid bool) string {
		t.Helper()
		var out, err bytes.Buffer
		code := Execute([]string{"benchmark", "discovery", "--snapshot", dir + "snapshot.json", "--scorer", dir + "scorer.json", "--baseline", base, "--candidate", other}, &out, &err)
		if valid && code != 0 || !valid && (code != 1 || out.Len() != 0 || err.Len() == 0) {
			t.Fatalf("exit %d: %s %s", code, err.String(), out.String())
		}
		if !valid {
			return err.String()
		}
		return out.String()
	}
	t.Run("primary", func(t *testing.T) {
		s := run(t, dir+"baseline.json", candidate, true)
		var r struct {
			Status                     string
			Questions                  []struct{ Baseline, Candidate string }
			Baseline, Candidate, Delta map[string]any
		}
		if err := json.Unmarshal([]byte(s), &r); err != nil || r.Status != "partial" || len(r.Questions) != 2 || r.Questions[1].Baseline != "failed" || r.Questions[1].Candidate != "failed" || strings.Contains(s, "acorn") || strings.Contains(s, "review2") {
			t.Fatal(s, err)
		}
		check := func(m map[string]any, want map[string]any) {
			t.Helper()
			for k, v := range want {
				if got, ok := m[k]; !ok || got != v {
					t.Errorf("%s got %v want %v in %v", k, got, v, m)
				}
			}
		}
		check(r.Baseline, map[string]any{"macro_recall": 0.25, "micro_recall": 1.0 / 3, "requests": 4., "returned": 1., "http_retries": 1., "tokens": 12., "cost_usd": 0.75})
		check(r.Candidate, map[string]any{"macro_recall": 0.5, "micro_recall": 2.0 / 3,
			"macro_recall@10": 0.5, "micro_recall@20": 2.0 / 3, "micro_precision@10": 0.1, "macro_precision@20": 0.05, "micro_precision@50": 0.02,
			"returned": 3., "requests": 3., "partial_questions": 1.,
			"true_merges": 1., "false_merges": 0., "unjudged_merges": 2., "missed_merges": 1.,
			"source:beta": 2., "round:2": 2., "http_retries": nil, "tokens": nil, "cost_usd": nil})
		check(r.Delta, map[string]any{"macro_recall": 0.25, "requests": -1., "cost_usd": nil, "source:beta": 2.})
	})
	t.Run("boundary", func(t *testing.T) {
		b, err := os.ReadFile(candidate)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range [][2]string{
			{`"oak"`, `"outside"`},
			{`"oak"`, `"review"`},
			{`"dev"`, `"held_out"`},
			{`"trees"`, `"flowers"`},
			{`"version": 1`, `"version": 2`},
			{`"snapshot_sha256": "`, `"snapshot_sha256": "0`},
			{`"policy_sha256": "`, `"policy_sha256": "0`},
			{`"elm"`, `"rose"`},
			{`"capture": "a"`, `"capture": "z"`},
			{`"calls": [`, `"calls": [{"capture":"a","round":1,"status":"ok"},{"capture":"a","round":1,"status":"ok"},`},
		} {
			path := filepath.Join(t.TempDir(), "bad.json")
			if err := os.WriteFile(path, []byte(strings.Replace(string(b), bad[0], bad[1], 1)), 0600); err != nil {
				t.Fatal(err)
			}
			msg := run(t, candidate, path, false)
			if bad[0] == `"oak"` && msg != "benchmark discovery: candidate: identifier outside captured response\n" {
				t.Fatalf("expected public capture diagnostic, got %q", msg)
			}
		}
	})
	t.Run("recovery", func(t *testing.T) {
		s := run(t, candidate, candidate, true)
		if s != run(t, candidate, candidate, true) {
			t.Fatal("unstable report")
		}
		var r struct{ Delta map[string]*float64 }
		if err := json.Unmarshal([]byte(s), &r); err != nil || len(r.Delta) == 0 {
			t.Fatal(s)
		}
		for k, v := range r.Delta {
			if v != nil && *v != 0 {
				t.Fatal(k, *v)
			}
		}
	})
}
