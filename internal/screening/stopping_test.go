package screening

import (
	"fmt"
	"testing"
)

func TestStoppingCriteriaRecommendsStopWhenRecallTargetReachedAndPoolFullyScreened(t *testing.T) {
	events := []DecisionEvent{
		{PaperID: "p1", Stage: StageTitleAbstract, Decision: DecisionExclude},
		{PaperID: "p2", Stage: StageTitleAbstract, Decision: DecisionInclude},
	}

	_, rec := StageDiagnostics(events, StageTitleAbstract, 0.95, []ScreeningRecord{{ID: "p1"}, {ID: "p2"}})

	if !rec.CanStop || rec.CurrentRecall != 1 || rec.Screened != 2 || rec.Included != 1 {
		t.Fatalf("recommendation = %#v", rec)
	}
}

func TestStoppingCriteriaDoesNotStopWithoutIncludedSeeds(t *testing.T) {
	events := []DecisionEvent{{PaperID: "p1", Stage: StageTitleAbstract, Decision: DecisionExclude}}

	_, rec := StageDiagnostics(events, StageTitleAbstract, 0.95, []ScreeningRecord{{ID: "p1"}})

	if rec.CanStop || rec.Reason != "no included seed records observed" {
		t.Fatalf("recommendation = %#v", rec)
	}
}

// TestStoppingCriteriaDoesNotStopWithUnscreenedBacklog guards against the
// degenerate case where "recall over observed decisions" is tautologically
// 1.0 the moment a single Include exists, regardless of targetRecall. A
// large unscreened backlog must block CanStop even though CurrentRecall
// reports 100% among the records reviewed so far.
func TestStoppingCriteriaDoesNotStopWithUnscreenedBacklog(t *testing.T) {
	events := []DecisionEvent{
		{PaperID: "p1", Stage: StageTitleAbstract, Decision: DecisionExclude},
		{PaperID: "p2", Stage: StageTitleAbstract, Decision: DecisionInclude},
	}

	records := make([]ScreeningRecord, 100)
	for i := range records {
		records[i].ID = fmt.Sprintf("p%d", i+1)
	}
	_, rec := StageDiagnostics(events, StageTitleAbstract, 0.95, records)

	if rec.CanStop {
		t.Fatalf("recommendation = %#v, want CanStop=false with 98 unscreened records remaining", rec)
	}
	if rec.CurrentRecall != 1 {
		t.Fatalf("CurrentRecall = %v, want 1 (recall is still only measured over observed decisions)", rec.CurrentRecall)
	}
	if rec.Unscreened != 98 {
		t.Fatalf("Unscreened = %d, want 98", rec.Unscreened)
	}
}

func TestAuditRecomputesStoppingAfterPoolChange(t *testing.T) {
	records := []ScreeningRecord{{ID: "a"}, {ID: "b"}}
	events := []DecisionEvent{{PaperID: "a", Stage: StageTitleAbstract, Decision: DecisionInclude, Reviewer: "ada"}}
	run, err := BuildActiveLearningRun(ActiveLearningRunInput{Records: records[:1], Events: events, TargetRecall: 0.4})
	if err != nil || !run.StoppingDiagnostics.CanStop {
		t.Fatalf("initial run: %+v, %v", run, err)
	}
	bundle := BuildScreeningAuditBundle(ScreeningAuditBundleInput{Records: records, Events: events, ActiveRun: run})
	r := bundle.StoppingDiagnostics
	if r.CanStop || r.TargetRecall != .4 || r.RecallLower == nil || *r.RecallLower != .5 || bundle.Progress.Remaining != 1 {
		t.Fatalf("stale stopping diagnostics: %+v", r)
	}
}
