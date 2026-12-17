package screening

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"sort"
	"strings"
)

type ActiveLearningRunInput struct {
	RunID         string
	Records       []ScreeningRecord
	Events        []DecisionEvent
	Stage         Stage
	RankingMethod string
	TargetRecall  float64
}

type ActiveLearningRun struct {
	SchemaVersion       string                 `json:"schemaVersion"`
	RunID               string                 `json:"runId"`
	Stage               Stage                  `json:"stage"`
	InputHash           string                 `json:"inputHash"`
	DecisionHash        string                 `json:"decisionHash"`
	RankingMethod       string                 `json:"rankingMethod"`
	SeedDecisions       []DecisionEvent        `json:"seedDecisions"`
	RankedOutput        []PrioritizedRecord    `json:"rankedOutput"`
	ReviewerProgress    ProgressReport         `json:"reviewerProgress"`
	StoppingDiagnostics StoppingRecommendation `json:"stoppingDiagnostics"`
	AdjudicationState   AdjudicationState      `json:"adjudicationState"`
}

type AdjudicationState struct {
	Conflicts        int      `json:"conflicts"`
	ConflictPaperIDs []string `json:"conflictPaperIds"`
	Adjudicated      int      `json:"adjudicated"`
	Pending          int      `json:"pending"`
}

func BuildActiveLearningRun(input ActiveLearningRunInput) (ActiveLearningRun, error) {
	if len(input.Records) == 0 {
		return ActiveLearningRun{}, fmt.Errorf("active-learning input records are required")
	}
	stage := input.Stage
	if stage == "" {
		stage = StageTitleAbstract
	}
	method := strings.TrimSpace(input.RankingMethod)
	if method == "" {
		method = "active-learning"
	}
	var ranked []PrioritizedRecord
	switch method {
	case "active-learning", "asreview":
		method = "active-learning"
		ranked = PrioritizeActiveLearningRecords(input.Records, input.Events, stage)
	case "model", "naive-bayes":
		method = "model"
		ranked = PrioritizeModelRecords(input.Records, input.Events, stage)
	case "uncertainty":
		ranked = PrioritizeUncertaintyRecords(input.Records, input.Events, stage)
	default:
		return ActiveLearningRun{}, fmt.Errorf("unknown active-learning ranking method %q", method)
	}
	runID := strings.TrimSpace(input.RunID)
	if runID == "" {
		runID = fmt.Sprintf("%s-%s", stage, method)
	}
	return ActiveLearningRun{SchemaVersion: "1", RunID: runID, Stage: stage, InputHash: hashJSON(input.Records), DecisionHash: hashJSON(input.Events), RankingMethod: method, SeedDecisions: seedDecisions(input.Events, stage), RankedOutput: ranked, ReviewerProgress: Progress(input.Events, stage, len(input.Records)), StoppingDiagnostics: StoppingCriteria(input.Events, stage, input.TargetRecall, len(input.Records)), AdjudicationState: buildAdjudicationState(input.Events, stage)}, nil
}

func seedDecisions(events []DecisionEvent, stage Stage) []DecisionEvent {
	out := []DecisionEvent{}
	for _, event := range events {
		if event.Stage == stage && (event.Decision == DecisionInclude || event.Decision == DecisionExclude) {
			out = append(out, event)
		}
	}
	return out
}

func buildAdjudicationState(events []DecisionEvent, stage Stage) AdjudicationState {
	decisionsByPaper := map[string]map[Decision]bool{}
	adjudicated := map[string]bool{}
	for _, event := range events {
		if event.Stage != stage {
			continue
		}
		if decisionsByPaper[event.PaperID] == nil {
			decisionsByPaper[event.PaperID] = map[Decision]bool{}
		}
		decisionsByPaper[event.PaperID][event.Decision] = true
		if event.Adjudicated {
			adjudicated[event.PaperID] = true
		}
	}
	conflicts := []string{}
	for paperID, decisions := range decisionsByPaper {
		if adjudicated[paperID] {
			continue
		}
		if decisions[DecisionInclude] && decisions[DecisionExclude] {
			conflicts = append(conflicts, paperID)
		}
	}
	sort.Strings(conflicts)
	state := AdjudicationState{Conflicts: len(conflicts), ConflictPaperIDs: conflicts, Adjudicated: len(adjudicated)}
	state.Pending = state.Conflicts
	return state
}

func hashJSON(value any) string {
	data, _ := json.Marshal(value)
	sum := sha256.Sum256(data)
	return fmt.Sprintf("sha256:%x", sum[:])
}

// LabelledRecord is split before ranking so hidden decisions never enter the model.
type LabelledRecord struct {
	ScreeningRecord
	Decision Decision `json:"decision"`
}

// UnmarshalJSON checks field names before normal decoding: encoding/json
// otherwise silently replaces an earlier decision with the last one.
func (r *LabelledRecord) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return fmt.Errorf("expected a record object with id and decision")
	}
	seen := map[string]bool{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		name := strings.ToLower(key.(string))
		if seen[name] {
			return fmt.Errorf("duplicate field %q: supply one value per record", name)
		}
		seen[name] = true
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return err
		}
	}
	type record LabelledRecord
	return json.Unmarshal(data, (*record)(r))
}

type ReplayDecision struct {
	PaperID  string   `json:"paperId"`
	Decision Decision `json:"decision"`
}

type ReplayStep struct {
	Stage          Stage            `json:"stage"`
	CandidateIDs   []string         `json:"candidateIds"`
	DecisionPrefix []ReplayDecision `json:"decisionPrefix"`
	NextPaperID    string           `json:"nextPaperId"`
	Decision       Decision         `json:"decision"`
	Screened       int              `json:"screened"`
	KnownRecall    *float64         `json:"knownRecall"`
}

type ReplayTrace map[string][]ReplayStep

func ReplayScreening(corpus []LabelledRecord, stage Stage, seed int64, initial []string) (ReplayReport, ReplayTrace, error) {
	if stage != StageTitleAbstract && stage != StageFullText && stage != StageFinalInclusion {
		return ReplayReport{}, nil, fmt.Errorf("unknown stage %q", stage)
	}
	if len(corpus) == 0 {
		return ReplayReport{}, nil, fmt.Errorf("replay requires labelled records")
	}
	records := make([]ScreeningRecord, 0, len(corpus))
	labels := make(map[string]Decision, len(corpus))
	positives := 0
	for _, row := range corpus {
		if strings.TrimSpace(row.ID) == "" {
			return ReplayReport{}, nil, fmt.Errorf("missing paper ID")
		}
		if _, ok := labels[row.ID]; ok {
			return ReplayReport{}, nil, fmt.Errorf("duplicate label for %q", row.ID)
		}
		switch row.Decision {
		case DecisionInclude:
			positives++
		case DecisionExclude:
		default:
			return ReplayReport{}, nil, fmt.Errorf("paper %q: expected include or exclude", row.ID)
		}
		labels[row.ID] = row.Decision
		records = append(records, row.ScreeningRecord)
	}
	seeded := map[string]bool{}
	for _, id := range initial {
		if _, ok := labels[id]; !ok || seeded[id] {
			return ReplayReport{}, nil, fmt.Errorf("unknown or duplicate initial ID %q", id)
		}
		seeded[id] = true
	}
	queue := append([]string(nil), initial...)
	for _, record := range records {
		if !seeded[record.ID] {
			queue = append(queue, record.ID)
		}
	}
	trace := ReplayTrace{}
	for _, policy := range []string{"random", "static", "iterative"} {
		candidates := slices.Clone(queue)
		if policy == "random" {
			rest := candidates[len(initial):]
			rand.New(rand.NewSource(seed)).Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
		}
		prefix := make([]ReplayDecision, 0, len(records))
		found := 0
		for len(candidates) > 0 {
			// Both balanced policies start from the same complete seed prefix.
			if policy == "static" && len(prefix) == len(initial) || policy == "iterative" && len(prefix) >= len(initial) {
				candidates = rankReplayCandidates(records, prefix, stage)
			}
			id := candidates[0]
			decision := labels[id]
			step := ReplayStep{Stage: stage, CandidateIDs: candidates, DecisionPrefix: prefix, NextPaperID: id, Decision: decision, Screened: len(prefix) + 1}
			if decision == DecisionInclude {
				found++
			}
			if positives > 0 {
				recall := float64(found) / float64(positives)
				step.KnownRecall = &recall
			}
			trace[policy] = append(trace[policy], step)
			prefix = append(prefix, ReplayDecision{PaperID: id, Decision: decision})
			candidates = candidates[1:]
		}
	}
	report := ReplayReport{
		SchemaVersion: "1", Stage: stage, Seed: seed, InitialIDs: initial,
		TotalRecords: len(records), TotalRelevant: positives,
		InputHash: hashJSON(records), LabelHash: hashJSON(labels),
		Policies: replayMetrics(trace, len(initial)),
	}
	return report, trace, nil
}
