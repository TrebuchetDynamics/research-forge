package screening

import (
	"fmt"
	"maps"
	"sort"
	"strings"
)

// ReviewerProgress summarizes one reviewer's work for a screening stage.
type ReviewerProgress struct {
	Reviewer  string `json:"reviewer"`
	Decisions int    `json:"decisions"`
	Included  int    `json:"included"`
	Excluded  int    `json:"excluded"`
	Uncertain int    `json:"uncertain"`
}

// ProgressReport summarizes auditable human screening progress for one stage.
type ProgressReport struct {
	Stage           Stage              `json:"stage"`
	TotalRecords    int                `json:"totalRecords"`
	ScreenedRecords int                `json:"screenedRecords"`
	Remaining       int                `json:"remaining"`
	Conflicts       int                `json:"conflicts"`
	Reviewers       []ReviewerProgress `json:"reviewers"`
}

// Progress computes deterministic reviewer progress metrics for a stage.
func Progress(events []DecisionEvent, stage Stage, totalRecords int) ProgressReport {
	seenPapers := map[string]bool{}
	decisionsByPaper := map[string]map[Decision]bool{}
	adjudicated := map[string]bool{}
	byReviewer := map[string]*ReviewerProgress{}
	for _, event := range events {
		if event.Stage != stage {
			continue
		}
		seenPapers[event.PaperID] = true
		if event.Adjudicated {
			adjudicated[event.PaperID] = true
		}
		if decisionsByPaper[event.PaperID] == nil {
			decisionsByPaper[event.PaperID] = map[Decision]bool{}
		}
		decisionsByPaper[event.PaperID][event.Decision] = true
		reviewer := event.Reviewer
		if reviewer == "" {
			reviewer = "unknown"
		}
		progress := byReviewer[reviewer]
		if progress == nil {
			progress = &ReviewerProgress{Reviewer: reviewer}
			byReviewer[reviewer] = progress
		}
		progress.Decisions++
		switch event.Decision {
		case DecisionInclude:
			progress.Included++
		case DecisionExclude:
			progress.Excluded++
		case DecisionUncertain:
			progress.Uncertain++
		}
	}
	reviewers := make([]ReviewerProgress, 0, len(byReviewer))
	for _, progress := range byReviewer {
		reviewers = append(reviewers, *progress)
	}
	sort.Slice(reviewers, func(i, j int) bool { return reviewers[i].Reviewer < reviewers[j].Reviewer })
	for paper := range adjudicated {
		delete(decisionsByPaper, paper)
	}
	conflicts := 0
	for _, decisions := range decisionsByPaper {
		if decisions[DecisionInclude] && decisions[DecisionExclude] {
			conflicts++
		}
	}
	screened := len(seenPapers)
	remaining := 0
	if totalRecords > screened {
		remaining = totalRecords - screened
	}
	return ProgressReport{Stage: stage, TotalRecords: totalRecords, ScreenedRecords: screened, Remaining: remaining, Conflicts: conflicts, Reviewers: reviewers}
}

// stageReviews carries only resolved inclusions through each upstream gate.
// A partial pool can show effort but cannot support bounds or stopping.
func stageReviews(events []DecisionEvent, stage Stage, records []ScreeningRecord) (map[string]Decision, []DecisionEvent, string) {
	pool := make(map[string]Decision, len(records))
	problem := ""
	if len(records) == 0 {
		problem = "missing library membership; import the screening library"
	}
	for _, record := range records {
		id := strings.TrimSpace(record.ID)
		if _, exists := pool[id]; id == "" || exists {
			problem = "ambiguous library membership; supply unique paper IDs"
			continue
		}
		pool[id] = ""
	}
	for _, current := range []Stage{StageTitleAbstract, StageFullText, StageFinalInclusion} {
		var reviews []DecisionEvent
		adjudicated := map[string]Decision{}
		for _, event := range events {
			if event.Stage != current {
				continue
			}
			event = NormalizeDecisionEvent(event)
			// Without a library, retain historical reviewer effort only.
			if len(records) == 0 {
				reviews = append(reviews, event)
				continue
			}
			previous, ok := pool[event.PaperID]
			if !ok {
				if problem == "" {
					problem = fmt.Sprintf("decision outside %s pool; check paper IDs and eligibility", current)
				}
				continue
			}
			reviews = append(reviews, event)
			if event.Adjudicated {
				adjudicated[event.PaperID] = event.Decision
				continue
			}
			if previous != "" && previous != event.Decision {
				pool[event.PaperID] = DecisionUncertain
			} else {
				pool[event.PaperID] = event.Decision
			}
		}
		// Last adjudication wins, regardless of ordinary reviewer order.
		maps.Copy(pool, adjudicated)
		if current == stage {
			return pool, reviews, problem
		}
		for id, d := range pool {
			if d == DecisionInclude {
				pool[id] = ""
				continue
			}
			if d != DecisionExclude && problem == "" {
				problem = fmt.Sprintf("unresolved %s eligibility; resolve upstream decisions first", current)
			}
			delete(pool, id)
		}
	}
	return nil, nil, "unknown screening stage"
}
