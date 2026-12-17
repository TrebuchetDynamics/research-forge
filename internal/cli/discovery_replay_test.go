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
)

func TestDiscoveryWorkflowReplay(t *testing.T) {
	const dir = "../benchmarks/testdata/discovery-replay/"
	type result struct {
		Arms []struct {
			Name, Stop string
			Plan       string `json:"plan_digest"`
			Ranking    string `json:"ranking_digest"`
			Calls      []struct{ Capture, Status string }
			Edges      int
		}
		Pairs []struct{ Delta, Candidate map[string]float64 }
	}
	run := func(t *testing.T, snapshot, scorer, replay, wantErr string) (result, string) {
		t.Helper()
		var out, diag bytes.Buffer
		code := Execute([]string{"benchmark", "discovery", "--snapshot", snapshot, "--scorer", scorer, "--replay", replay}, &out, &diag)
		var r result
		if wantErr != "" {
			if code != 1 || out.Len() != 0 || !strings.Contains(diag.String(), wantErr) {
				t.Fatalf("exit %d: %s %s", code, diag.String(), out.String())
			}
			return r, ""
		}
		if code != 0 || json.Unmarshal(out.Bytes(), &r) != nil || len(r.Arms) != 5 || len(r.Pairs) != 4 {
			t.Fatalf("exit %d: %s %s", code, diag.String(), out.String())
		}
		return r, out.String()
	}
	const snapshot, scorer, replay = dir + "snapshot.json", dir + "scorer.json", dir + "http.json"
	replace := func(t *testing.T, path, old, next string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(b, []byte(old)) {
			t.Fatal(path, err)
		}
		dst := filepath.Join(t.TempDir(), filepath.Base(path))
		if err = os.WriteFile(dst, bytes.Replace(b, []byte(old), []byte(next), 1), 0600); err != nil {
			t.Fatal(err)
		}
		return dst
	}
	t.Run("primary", func(t *testing.T) {
		r, _ := run(t, snapshot, scorer, replay, "")
		for i, name := range []string{"direct", "fused", "variants", "wigolo", "citations"} {
			if a := r.Arms[i]; a.Name != name || a.Stop != "completed" || len(a.Calls) != []int{2, 2, 4, 6, 8}[i] {
				t.Fatal(a)
			}
		}
		for i, p := range r.Pairs {
			if p.Delta["macro_recall"] != []float64{0, .25, .25, .25}[i] || p.Candidate["macro_recall"] != float64(i+1)/4 || p.Candidate["http_retries"] != 1 || p.Delta["requests"] != []float64{0, 2, 2, 2}[i] {
				t.Fatal(p)
			}
		}
		if r.Pairs[0].Delta["macro_recall@10"] != .25 || r.Pairs[0].Delta["returned"] != 0 || r.Arms[4].Edges != 1 {
			t.Fatal(r)
		}
	})
	t.Run("boundary", func(t *testing.T) {
		run(t, snapshot, scorer, replace(t, replay, `10.9999/noise-a`, `10.9999/noise-b`), "snapshot mismatch")
		run(t, snapshot, scorer, replace(t, replay, "/works?query=rain", "/works?query=absent"), "snapshot mismatch")
		limited := replace(t, snapshot, `"request_limit": 8`, `"request_limit": 7`)
		hash := func(path string) string {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			return fmt.Sprintf("%x", sha256.Sum256(b))
		}
		r, _ := run(t, limited, replace(t, scorer, hash(snapshot), hash(limited)), replay, "")
		if r.Arms[4].Stop != "budget_exhausted" || r.Pairs[3].Candidate["requests"] != 7 || r.Pairs[3].Delta["macro_recall"] != 0 {
			t.Fatal(r)
		}
		for _, status := range []string{"failed", "interrupted"} {
			code := "404"
			if status == "interrupted" {
				code = "0"
			}
			r, _ = run(t, snapshot, scorer, replace(t, replay, "[503, 200]", "[503, "+code+"]"), "")
			if a := r.Arms[0]; len(a.Calls) != 1 || a.Calls[0].Status != status || r.Pairs[0].Candidate["requests"] != 1 || r.Pairs[0].Candidate["http_retries"] != 1 {
				t.Fatal(r)
			}
		}
	})
	t.Run("recovery", func(t *testing.T) {
		first, a := run(t, snapshot, scorer, replay, "")
		_, b := run(t, snapshot, scorer, replay, "")
		if a != b || strings.Contains(a, "private-") {
			t.Fatal("unstable or leaked scorer")
		}
		changed, _ := run(t, snapshot, replace(t, scorer, "private-d", "unreachable"), replay, "")
		if first.Arms[0].Plan == "" || first.Arms[0].Ranking == "" || !reflect.DeepEqual(first.Arms, changed.Arms) || changed.Pairs[3].Delta["macro_recall"] != 0 {
			t.Fatal("judgments must affect scoring only")
		}
		run(t, snapshot, scorer, replace(t, replay, `"seed": "seed"`, `"seed": "private-review"`), "forbidden reference review")
		run(t, snapshot, scorer, replace(t, replay, `"variant":`, `"labels": {}, "variant":`), "invalid replay")
		run(t, snapshot, replace(t, scorer, "private-review", "noise-a"), replay, "forbidden reference review")
	})
}
