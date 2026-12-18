package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	b "github.com/TrebuchetDynamics/research-forge/internal/benchmarks"
)

type armSummary struct {
	Observations      int            `json:"observations"`
	Complete          int            `json:"artifact_complete"`
	InvalidAnswers    int            `json:"missing_or_invalid_answer"`
	InvalidProvenance int            `json:"missing_or_invalid_provenance"`
	Empty             int            `json:"empty_bibliography"`
	Usable            int            `json:"usable_retrieval"`
	Stops             map[string]int `json:"stops"`
	Overruns          int            `json:"budget_overruns"`
	Attempts          int            `json:"attempts"`
	FailedAttempts    int            `json:"failed_attempts"`
	Failures          map[string]int `json:"failures_by_http_status"`
	Skips             int            `json:"skips"`
	Outages           int            `json:"outage_observations"`
	Recovered         int            `json:"recovered_observations"`
	NoSuccess         int            `json:"no_provider_success"`
	RecoveredPairs    int            `json:"recovered_pairs"`
	Unresolved        int            `json:"unresolved_pairs"`
	Hits              int64          `json:"distinct_relevant_hits"`
	TokensPerHit      *float64       `json:"tokens_per_distinct_relevant_hit"`
	Input             int64          `json:"input_tokens"`
	Output            int64          `json:"output_tokens"`
	Cost              float64        `json:"cost_usd"`
	Wall              int64          `json:"wall_clock_ms"`
	Citations         citationRow    `json:"citations"`
}

func addRatio(sum *b.CitationRatio, row b.CitationRatio) {
	sum.Numerator += row.Numerator
	sum.Denominator += row.Denominator
	if sum.Denominator > 0 {
		sum.Value = new(float64(sum.Numerator) / float64(sum.Denominator))
	}
}

func addFacet(sum *citationFacet, row citationFacet) {
	addRatio(&sum.Ratio, row.Ratio)
	sum.Counts.Passed += row.Counts.Passed
	sum.Counts.Failed += row.Counts.Failed
	sum.Counts.Missing += row.Counts.Missing
	sum.Counts.Inconclusive += row.Counts.Inconclusive
}

func (sum *citationRow) add(row citationRow) {
	sum.UncitedClaims += row.UncitedClaims
	addRatio(&sum.Missing, row.Missing)
	addRatio(&sum.Inconclusive, row.Inconclusive)
	addRatio(&sum.Correctness, row.Correctness)
	addFacet(&sum.Identity, row.Identity)
	addFacet(&sum.Integrity, row.Integrity)
	addFacet(&sum.Passage, row.Passage)
}

func (j joinedTrial) summarize(private string) (map[string]*armSummary, error) {
	arms := map[string]*armSummary{}
	for _, condition := range conditions {
		arms[condition] = &armSummary{Stops: map[string]int{}, Failures: map[string]int{}}
	}
	// The scorer already resolves aliases and only credits each gold identity once.
	hits := map[Slot]int64{}
	for _, row := range j.report.Runs {
		if row.Recall.Numerator == nil {
			return nil, fmt.Errorf("protocol_violation: missing frozen recall")
		}
		hits[Slot{row.QuestionID, row.Repetition, row.Condition}] = *row.Recall.Numerator
	}
	for i, r := range j.experiment.Runs {
		a := arms[r.Slot.Condition]
		a.Observations++
		a.Stops[r.StopReason]++
		data, err := os.ReadFile(filepath.Join(private, fmt.Sprintf("%04d.provenance.json", i)))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		answerOK := j.experiment.answerDigests[i] == r.Receipts.Answer
		provenanceOK := len(bytes.TrimSpace(data)) > 0 && hashBytes(data) == r.Receipts.Provenance
		if !answerOK {
			a.InvalidAnswers++
		}
		if !provenanceOK {
			a.InvalidProvenance++
		}
		if answerOK && provenanceOK {
			a.Complete++
		}
		if len(r.Answer.Bibliography) == 0 {
			a.Empty++
		}
		if hits[r.Slot] > 0 {
			a.Usable++
		}
		a.Hits += hits[r.Slot]
		a.observeEvents(r.ProviderEvents)
		a.Citations.add(j.citations[r.Slot])
		if r.Usage.overBudget(r.Caps) {
			a.Overruns++
		}
		a.Input += r.Usage.InputTokens
		a.Output += r.Usage.OutputTokens
		a.Cost += r.Usage.CostUSD
		a.Wall += r.Usage.WallClockMS
	}
	for _, a := range arms {
		if a.Hits > 0 {
			a.TokensPerHit = new((float64(a.Input) + float64(a.Output)) / float64(a.Hits))
		}
	}
	return arms, nil
}

type hostPanel struct {
	Registration map[string]any         `json:"registration"`
	Audit        map[string]string      `json:"audit"`
	Conditions   map[string]*armSummary `json:"conditions"`
	Aggregates   []b.Aggregate          `json:"aggregates"`
	Paired       []any                  `json:"paired"`
}

func verifyFile(path string, expected any) error {
	got, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	want, err := b.CanonicalJSON(expected)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("checksum_mismatch: changed %s", filepath.Base(path))
	}
	return nil
}

func loadPanel(s b.Set, host, root string) (hostPanel, error) {
	private := filepath.Join(root, "private")
	var p Protocol
	var panel hostPanel
	if err := b.ReadAgentArtifact(filepath.Join(private, "protocol.json"), &p); err != nil {
		return panel, err
	}
	if p.Version != 4 || p.Host.Name != host {
		return panel, fmt.Errorf("protocol_violation: expected separate v4 %s registration", host)
	}
	if err := validateProtocol(p, s); err != nil {
		return panel, err
	}
	if err := verifyFile(filepath.Join(private, "schedule.json"), schedule(p)); err != nil {
		return panel, err
	}
	var j joinedTrial
	if err := j.load(s, p, private, filepath.Join(root, "blind"), filepath.Join(root, "scores.json"), filepath.Join(root, "corpus.json")); err != nil {
		return panel, err
	}
	path := filepath.Join(root, "report.json")
	if err := verifyFile(path, j.report); err != nil {
		return panel, err
	}
	if err := verifyFile(path+".audit.json", j.audit); err != nil {
		return panel, err
	}
	panel.Registration = map[string]any{
		"schema_version": p.Version, "host": p.Host, "model": p.Model, "caps": p.Caps,
		"sampling": p.Sampling, "prompts_sha256": hash(p.Prompts), "rforge_version": p.RforgeVersion,
		"revision": p.Revision, "repetitions": p.Repetitions, "run_order_seed": p.RunOrderSeed,
		"provider_policy": p.ProviderPolicy, "citation": p.Citation, "required_artifacts": p.RequiredArtifacts,
		"scorer_version": p.ScorerVersion, "citation_metric_version": p.CitationVersion,
	}
	panel.Audit, panel.Aggregates, panel.Paired = j.audit, j.report.Aggregates, j.report.Paired
	var err error
	panel.Conditions, err = j.summarize(private)
	return panel, err
}

func compareHosts(setDir, pi, codex, out string) error {
	s, err := b.LoadAgentSet(setDir)
	if err != nil {
		return err
	}
	panels := map[string]hostPanel{}
	for _, trial := range []struct{ name, root string }{{"pi", pi}, {"codex", codex}} {
		panel, err := loadPanel(s, trial.name, trial.root)
		if err != nil {
			return fmt.Errorf("%s: %w", trial.name, err)
		}
		panels[trial.name] = panel
	}
	differences := []string{}
	for field, value := range panels["pi"].Registration {
		if !reflect.DeepEqual(value, panels["codex"].Registration[field]) {
			differences = append(differences, field)
		}
	}
	sort.Strings(differences)
	return save(out, map[string]any{"set_id": s.SetID, "set_checksum": s.SetChecksum, "split": "held_out", "panels": panels, "protocol_differences": differences, "comparability_limits": []string{
		"Separate registrations: only within-host contrasts. Models, budgets, native tools and provider availability may differ.",
		"Stopped and failed slots remain included. A failed or nonfunctional control cannot establish a benefit.",
		"Mechanical citation checks do not establish semantic support. Missing metrics and undefined ratios are null.",
		"Intervals use questions, not repeated runs, as independent units. Fixture results are not live evidence.",
	}})
}
