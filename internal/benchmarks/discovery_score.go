package benchmarks

import (
	"slices"
	"sort"
	"strconv"
)

type discoveryMetrics map[string]*float64

func (m discoveryMetrics) add(key string, v float64) {
	if old, ok := m[key]; ok {
		if old != nil {
			*old += v
		}
		return
	}
	m[key] = new(v)
}

// Pair membership uses first occurrence of each raw ID. Retrieval ranks instead
// compact repeated paper identities, without changing the engine's rank rules.
func (r discoveryRow) score(q discoveryInput, g discoveryJudgments, m discoveryMetrics) []int {
	membership := map[string]int{}
	seen := map[string]bool{}
	returned := 0
	ranks := []int{}
	for index, group := range r.Groups {
		before := len(membership)
		paper := ""
		conflict := false
		for _, member := range group {
			id := member.ID
			label := g.Labels[id]
			if label != "" {
				if paper != "" && paper != label {
					conflict = true
				}
				paper = label
			}
			if _, exists := membership[id]; exists {
				continue
			}
			for other, cluster := range membership {
				b := g.Labels[other]
				switch {
				case cluster != index:
					if label != "" && label == b {
						m.add("missed_merges", 1)
					}
				case label == "" || b == "":
					m.add("unjudged_merges", 1)
				case label == b:
					m.add("true_merges", 1)
				default:
					m.add("false_merges", 1)
				}
			}
			membership[id] = index
		}
		if len(membership) == before {
			continue
		}
		// A conflicting merge occupies a rank but earns no relevance credit.
		if paper != "" && !conflict {
			if seen[paper] {
				continue
			}
			seen[paper] = true
			if slices.Contains(g.Relevant, paper) {
				ranks = append(ranks, returned+1)
			}
		}
		returned++
		first := r.Calls[group[0].Call-1]
		m.add("source:"+q.Captures[first.Capture].Source, 1)
		m.add("round:"+strconv.Itoa(first.Round), 1)
	}
	m.add("returned", float64(returned))
	return ranks
}

func (r discoveryRow) measureUsage(m discoveryMetrics) {
	m.add("requests", float64(len(r.Calls)))
	for _, c := range r.Calls {
		m.add("round:"+strconv.Itoa(c.Round), 0)
		if c.Retries == nil {
			m["http_retries"] = nil
		} else {
			m.add("http_retries", float64(*c.Retries))
		}
	}
	if r.Usage == nil || r.Usage.Tokens == nil {
		m["tokens"] = nil
	} else {
		m.add("tokens", float64(*r.Usage.Tokens))
	}
	if r.Usage == nil || r.Usage.Cost == nil {
		m["cost_usd"] = nil
	} else {
		m.add("cost_usd", *r.Usage.Cost)
	}
}

func (r discoveryRun) metrics(s discoverySnapshot, j discoveryScorer) discoveryMetrics {
	m := discoveryMetrics{}
	for _, key := range []string{"partial_questions", "true_merges", "false_merges", "unjudged_merges", "missed_merges", "http_retries"} {
		m.add(key, 0)
	}
	for _, src := range s.Policy.Sources {
		m.add("source:"+src, 0)
	}
	n := float64(len(r.Questions))
	ranks := make([][]int, len(r.Questions))
	gold := 0
	for i, row := range r.Questions {
		g := j.Questions[row.ID]
		if row.Status != "complete" {
			m.add("partial_questions", 1)
		}
		row.measureUsage(m)
		ranks[i] = row.score(s.Questions[i], g, m)
		gold += len(g.Relevant)
	}
	// Zero denotes recall over the entire output, not a cutoff.
	for _, k := range []int{0, 10, 20, 50} {
		total := 0
		sum := 0.0
		for i, row := range r.Questions {
			hits := len(ranks[i])
			if k != 0 {
				hits = sort.SearchInts(ranks[i], k+1)
			}
			total += hits
			sum += float64(hits) / float64(len(j.Questions[row.ID].Relevant))
		}
		suffix := ""
		if k != 0 {
			suffix = "@" + strconv.Itoa(k)
			// With fixed K and every question retained, macro and micro precision coincide.
			precision := float64(total) / (n * float64(k))
			m.add("macro_precision"+suffix, precision)
			m.add("micro_precision"+suffix, precision)
		}
		m.add("macro_recall"+suffix, sum/n)
		m.add("micro_recall"+suffix, float64(total)/float64(gold))
	}
	return m
}

func discoveryReport(s discoverySnapshot, j discoveryScorer, runs [2]discoveryRun) ([]byte, error) {
	base, next := runs[0].metrics(s, j), runs[1].metrics(s, j)
	delta := discoveryMetrics{}
	// An unused round has measured zero yield, not unknown yield.
	for k := range next {
		base.add(k, 0)
	}
	for k, b := range base {
		next.add(k, 0)
		if b == nil || next[k] == nil {
			delta[k] = nil
		} else {
			delta[k] = new(*next[k] - *b)
		}
	}
	status := "complete"
	questions := []map[string]string{}
	for i, b := range runs[0].Questions {
		c := runs[1].Questions[i]
		if b.Status != "complete" || c.Status != "complete" {
			status = "partial"
		}
		questions = append(questions, map[string]string{"question_id": b.ID, "baseline": b.Status, "candidate": c.Status})
	}
	return CanonicalJSON(map[string]any{
		"version": 1, "split": s.Split, "status": status, "questions": questions,
		"snapshot_sha256": j.Snapshot, "policy_sha256": runs[0].Policy,
		"baseline": base, "candidate": next, "delta": delta,
	})
}
