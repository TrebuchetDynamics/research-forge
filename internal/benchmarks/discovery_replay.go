package benchmarks

import (
	"encoding/json"
	"slices"
)

type discoveryRecording struct {
	Variant   string `json:"variant"`
	Seed      string `json:"seed"`
	Responses map[string]struct {
		Request  string         `json:"request"`
		Statuses []int          `json:"statuses"`
		Body     map[string]any `json:"body"`
	} `json:"responses"`
}

// DiscoveryRecording contains only public inputs. The plan compiler gets the
// three strings, never the response universe or private judgments.
type DiscoveryRecording struct {
	Term, Variant, Seed string
	Limit               int
	Requests            map[string]DiscoveryResponse
}

type DiscoveryResponse struct {
	Capture  string
	IDs      []string
	Statuses []int
	Body     []byte
}

type DiscoveryArm struct {
	Name    string              `json:"name"`
	Plan    string              `json:"plan_digest"`
	Run     string              `json:"run_digest"`
	Ranking string              `json:"ranking_digest"`
	Stop    string              `json:"stop"`
	Edges   int                 `json:"edges"`
	Calls   []DiscoveryCall     `json:"calls"`
	Groups  [][]DiscoveryMember `json:"-"`
}

// ReplayDiscovery is deliberately limited to a single dev family. Only public
// inputs cross the execution boundary. Score each adjacent pair with paired v1.
func ReplayDiscovery(snapshot, scorer, replay string, execute func(name string, recording DiscoveryRecording) (DiscoveryArm, error)) ([]byte, error) {
	var s discoverySnapshot
	var j discoveryScorer
	var rec discoveryRecording
	hash, err := readDiscovery(snapshot, "snapshot", &s)
	if err != nil {
		return nil, err
	}
	private, err := readDiscovery(scorer, "scorer", &j)
	if err != nil {
		return nil, err
	}
	if hash != j.Snapshot {
		return nil, invalid("scorer snapshot mismatch")
	}
	if s.Split != "dev" || len(s.Questions) != 1 {
		return nil, invalid("replay requires one synthetic dev question")
	}
	if err = s.validate(j, "", private); err != nil {
		return nil, err
	}
	recordingHash, err := readDiscovery(replay, "replay", &rec)
	if err != nil {
		return nil, err
	}
	q := s.Questions[0]
	if !distinctKeys([]string{q.Input, rec.Variant}) || !slugRE.MatchString(rec.Seed) || len(rec.Responses) != len(q.Captures) {
		return nil, invalid("replay snapshot mismatch")
	}
	for _, term := range []string{q.Input, rec.Variant, rec.Seed} {
		if slices.Contains(j.Questions[q.ID].Reviews, term) {
			return nil, invalid("forbidden reference review")
		}
	}
	public := DiscoveryRecording{Term: q.Input, Variant: rec.Variant, Seed: rec.Seed, Limit: s.Policy.RequestLimit, Requests: map[string]DiscoveryResponse{}}
	for key, response := range rec.Responses {
		capture, ok := q.Captures[key]
		request := capture.Source + " " + response.Request
		_, duplicate := public.Requests[request]
		if !ok || duplicate || response.Request == "" || len(response.Statuses) == 0 || !slices.Contains([]string{"crossref", "semantic-scholar", "wigolo"}, capture.Source) {
			return nil, invalid("replay snapshot mismatch")
		}
		for _, code := range response.Statuses {
			if code != 0 && (code < 100 || code > 599) {
				return nil, invalid("invalid replay status")
			}
		}
		body, err := json.Marshal(response.Body)
		if err != nil {
			return nil, err
		}
		public.Requests[request] = DiscoveryResponse{Capture: key, IDs: capture.IDs, Statuses: response.Statuses, Body: body}
	}
	var arms []DiscoveryArm
	var pairs []json.RawMessage
	var previous discoveryRun
	for _, name := range []string{"direct", "fused", "variants", "wigolo", "citations"} {
		arm, err := execute(name, public)
		if err != nil {
			return nil, err
		}
		arm.Name = name
		row := discoveryRow{ID: q.ID, Family: q.Family, Calls: arm.Calls, Groups: arm.Groups, Status: arm.Stop}
		switch arm.Stop {
		case "completed", "coverage_saturated":
			row.Status = "complete"
		case "error_threshold":
			row.Status = "failed"
		}
		run := discoveryRun{Version: 1, Split: s.Split, Snapshot: hash, Policy: structuredHash(s.Policy), Questions: []discoveryRow{row}}
		if err = run.validate(s, hash); err != nil {
			return nil, err
		}
		if len(arms) > 0 {
			pair, err := discoveryReport(s, j, [2]discoveryRun{previous, run})
			if err != nil {
				return nil, err
			}
			pairs = append(pairs, pair)
		}
		arms = append(arms, arm)
		previous = run
	}
	return CanonicalJSON(map[string]any{"version": 1, "scope": "synthetic-dev-only", "replay_sha256": recordingHash, "arms": arms, "pairs": pairs})
}
