package benchmarks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoveryQualification(t *testing.T) {
	var s discoverySnapshot
	var j discoveryScorer
	var r discoveryRun
	for name, dst := range map[string]any{"snapshot": &s, "scorer": &j, "candidate": &r} {
		if _, err := readDiscovery("testdata/discovery/"+name+".json", name, dst); err != nil {
			t.Fatal(err)
		}
	}
	s.Split, r.Split = "held_out", "held_out"
	if err := json.Unmarshal([]byte(`{"curator":"writer","approver":"owner","dev_families":["grasses"]}`), &j.Approval); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
		return digest(b)
	}
	check := func(wantOK, locked bool) {
		t.Helper()
		j.Snapshot = write("snapshot", s)
		r.Snapshot = j.Snapshot
		r.Policy = structuredHash(s.Policy)
		lock := write("private", j)
		if !locked {
			lock = ""
		}
		write("run", r)
		b, err := CompareDiscovery(dir+"/snapshot", dir+"/private", dir+"/run", dir+"/run", lock)
		if (err == nil) != wantOK || err != nil && len(b) > 0 {
			t.Fatalf("report=%s err=%v", b, err)
		}
	}
	check(true, true)
	check(false, false)
	j.Approval.Approver = "writer"
	check(false, true)
	j.Approval.Approver = "owner"
	j.Approval.DevFamilies[0] = "trees"
	check(false, true)
	j.Approval.DevFamilies[0] = "grasses"
	s.Policy.Protocol = "other"
	check(false, true)
	s.Policy.Protocol = "discovery-v1"
	s.Policy.Sources = []string{"alpha"}
	check(false, true)
	s.Policy.Sources = append(s.Policy.Sources, "beta")
	s.Questions[1].Captures["c"].IDs[0] = "review2"
	check(false, true)
}

func TestDiscoveryDistinctRanks(t *testing.T) {
	// Nine distinct misses, a repeated member of an unjudged group, then a hit.
	var row discoveryRow
	var q discoveryInput
	if err := json.Unmarshal([]byte(`{"captures":{"a":{"source":"alpha"}}}`), &q); err != nil {
		t.Fatal(err)
	}
	groups := `[{"call":1,"id":"x"},{"call":1,"id":"y"}],[{"call":1,"id":"y"}]`
	for i := 0; i < 8; i++ {
		groups += fmt.Sprintf(`,[{"call":1,"id":"m%d"}]`, i)
	}
	groups += `,[{"call":1,"id":"hit"}],[{"call":1,"id":"late"}]`
	if err := json.Unmarshal([]byte(`{"calls":[{"capture":"a","round":1}],"groups":[`+groups+`]}`), &row); err != nil {
		t.Fatal(err)
	}
	j := discoveryScorer{Questions: map[string]discoveryJudgments{"": {Relevant: []string{"p", "q"}, Labels: map[string]string{"hit": "p", "late": "q"}}}}
	m := (discoveryRun{Questions: []discoveryRow{row}}).metrics(discoverySnapshot{Questions: []discoveryInput{q}}, j)
	if *m["micro_recall@10"] != 0.5 || *m["macro_precision@10"] != 0.1 || *m["macro_recall@20"] != 1 {
		t.Fatalf("recall@10=%g returned=%g", *m["micro_recall@10"], *m["returned"])
	}
}
