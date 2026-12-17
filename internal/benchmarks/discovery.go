package benchmarks

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// Discovery has its own contract: no replay set, engine ranks or live source access.
type discoverySnapshot struct {
	Version int    `json:"version"`
	Split   string `json:"split"`
	Policy  struct {
		Protocol     string   `json:"protocol"`
		Sources      []string `json:"sources"`
		RequestLimit int      `json:"request_limit"`
	} `json:"policy"`
	Questions []discoveryInput `json:"questions"`
}
type discoveryInput struct {
	ID       string `json:"question_id"`
	Family   string `json:"family"`
	Input    string `json:"input"`
	Captures map[string]struct {
		Source string   `json:"source"`
		IDs    []string `json:"ids"`
	} `json:"captures"`
}
type discoveryScorer struct {
	Version   int                           `json:"version"`
	Snapshot  string                        `json:"snapshot_sha256"`
	Questions map[string]discoveryJudgments `json:"questions"`
	Approval  *struct {
		Curator     string   `json:"curator"`
		Approver    string   `json:"approver"`
		DevFamilies []string `json:"dev_families"`
	} `json:"approval,omitempty"`
}
type discoveryJudgments struct {
	Relevant []string          `json:"relevant"`
	Labels   map[string]string `json:"labels"`
	Reviews  []string          `json:"review_aliases"`
}
type discoveryRun struct {
	Version   int            `json:"version"`
	Split     string         `json:"split"`
	Snapshot  string         `json:"snapshot_sha256"`
	Policy    string         `json:"policy_sha256"`
	Questions []discoveryRow `json:"questions"`
}
type discoveryRow struct {
	ID     string              `json:"question_id"`
	Family string              `json:"family"`
	Status string              `json:"status"`
	Calls  []DiscoveryCall     `json:"calls"`
	Groups [][]DiscoveryMember `json:"groups"`
	Usage  *struct {
		Tokens *int     `json:"tokens,omitempty"`
		Cost   *float64 `json:"cost_usd,omitempty"`
	} `json:"usage,omitempty"`
}

type DiscoveryCall struct {
	Capture string `json:"capture"`
	Round   int    `json:"round"`
	Status  string `json:"status"`
	Retries *int   `json:"http_retries,omitempty"`
}
type DiscoveryMember struct {
	Call int    `json:"call"`
	ID   string `json:"id"`
}

func readDiscovery(path, kind string, dst any) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read %s", kind)
	}
	// Never echo untrusted fields, aliases or private judgments in diagnostics.
	if _, err = decodeStrict(b, dst); err != nil {
		return "", fmt.Errorf("invalid %s JSON", kind)
	}
	return digest(b), nil
}

func distinctKeys(keys []string) bool {
	seen := map[string]bool{}
	for _, k := range keys {
		if !slugRE.MatchString(k) || seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}

func (s discoverySnapshot) validate(j discoveryScorer, lock, scorerHash string) error {
	p := s.Policy
	if s.Version != 1 || j.Version != 1 || p.Protocol != "discovery-v1" || p.RequestLimit < 1 || len(p.Sources) == 0 || !distinctKeys(p.Sources) {
		return invalid("invalid discovery version or policy")
	}
	a := j.Approval
	switch s.Split {
	case "dev":
		if lock != "" || a != nil {
			return invalid("dev snapshot cannot qualify")
		}
	case "held_out":
		if lock != scorerHash || a == nil || !slugRE.MatchString(a.Curator) || !slugRE.MatchString(a.Approver) || a.Curator == a.Approver || len(a.DevFamilies) == 0 || !distinctKeys(a.DevFamilies) {
			return invalid("independent approval and scorer lock required")
		}
	default:
		return invalid("invalid discovery split")
	}
	if len(s.Questions) == 0 || len(s.Questions) != len(j.Questions) {
		return invalid("question set mismatch")
	}
	seen, families := map[string]bool{}, map[string]bool{}
	for _, q := range s.Questions {
		g, ok := j.Questions[q.ID]
		if !ok || !slugRE.MatchString(q.ID) || seen[q.ID] || strings.TrimSpace(q.Input) == "" || !slugRE.MatchString(q.Family) || families[q.Family] || a != nil && slices.Contains(a.DevFamilies, q.Family) {
			return invalid("invalid question or overlapping family")
		}
		seen[q.ID], families[q.Family] = true, true
		if len(g.Relevant) == 0 || !distinctKeys(g.Relevant) || len(g.Reviews) == 0 || !distinctKeys(g.Reviews) {
			return invalid("invalid scorer identifiers")
		}
		for id, paper := range g.Labels {
			if !slugRE.MatchString(id) || !slugRE.MatchString(paper) || slices.Contains(g.Reviews, id) {
				return invalid("invalid scorer labels")
			}
		}
		if len(q.Captures) == 0 {
			return invalid("missing response universe")
		}
		for key, c := range q.Captures {
			if !slugRE.MatchString(key) || !slices.Contains(p.Sources, c.Source) || !distinctKeys(c.IDs) {
				return invalid("invalid capture or unapproved source")
			}
			for _, id := range c.IDs {
				if slices.Contains(g.Reviews, id) {
					return invalid("forbidden reference review")
				}
			}
		}
	}
	return nil
}

func (r discoveryRun) validate(s discoverySnapshot, snapshotHash string) error {
	if r.Snapshot != snapshotHash {
		return invalid("snapshot mismatch")
	}
	if r.Version != 1 || r.Split != s.Split || r.Policy != structuredHash(s.Policy) || len(r.Questions) != len(s.Questions) {
		return invalid("version, split, policy or question set mismatch")
	}
	for i, row := range r.Questions {
		q := s.Questions[i]
		if q.ID != row.ID || q.Family != row.Family {
			return invalid("question or family mismatch")
		}
		switch row.Status {
		case "complete", "failed", "interrupted", "budget_exhausted":
		default:
			return invalid("invalid question status")
		}
		if len(row.Calls) > s.Policy.RequestLimit || row.Status == "budget_exhausted" && len(row.Calls) != s.Policy.RequestLimit {
			return invalid("request limit mismatch")
		}
		if u := row.Usage; u != nil && (u.Tokens != nil && *u.Tokens < 0 || u.Cost != nil && *u.Cost < 0) {
			return invalid("invalid usage")
		}
		round := 1
		for _, c := range row.Calls {
			if _, ok := q.Captures[c.Capture]; !ok || c.Round < round || c.Retries != nil && *c.Retries < 0 {
				return invalid("invalid dispatch")
			}
			round = c.Round
			switch c.Status {
			case "ok", "failed", "interrupted":
			default:
				return invalid("invalid dispatch status")
			}
		}
		// Captures already exclude review aliases. Validate against public IDs
		// only, so rejected guesses cannot reveal private alias membership.
		for _, group := range row.Groups {
			if len(group) == 0 {
				return invalid("empty identifier group")
			}
			for _, m := range group {
				if m.Call < 1 || m.Call > len(row.Calls) {
					return invalid("invalid call membership")
				}
				call := row.Calls[m.Call-1]
				if call.Status != "ok" || !slices.Contains(q.Captures[call.Capture].IDs, m.ID) {
					return invalid("identifier outside captured response")
				}
			}
		}
	}
	return nil
}

// CompareDiscovery validates both arms before emitting any measurements.
func CompareDiscovery(snapshot, scorer, baseline, candidate, lock string) ([]byte, error) {
	var s discoverySnapshot
	var j discoveryScorer
	h, err := readDiscovery(snapshot, "snapshot", &s)
	if err != nil {
		return nil, err
	}
	privateHash, err := readDiscovery(scorer, "scorer", &j)
	if err != nil {
		return nil, err
	}
	if h != j.Snapshot {
		return nil, invalid("scorer snapshot mismatch")
	}
	if err = s.validate(j, lock, privateHash); err != nil {
		return nil, err
	}
	var runs [2]discoveryRun
	for i, path := range []string{baseline, candidate} {
		name := []string{"baseline", "candidate"}[i]
		if _, err = readDiscovery(path, name, &runs[i]); err != nil {
			return nil, err
		}
		if err = runs[i].validate(s, h); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return discoveryReport(s, j, runs)
}
