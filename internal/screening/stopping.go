package screening

import "fmt"

// StoppingRecommendation separates observed recall from fixed-label bounds.
type StoppingRecommendation struct {
	Stage         Stage    `json:"stage"`
	TargetRecall  float64  `json:"targetRecall"`
	CurrentRecall float64  `json:"currentRecall"`
	RecallBasis   string   `json:"recallBasis"`
	RecallLower   *float64 `json:"recallLower"`
	RecallUpper   *float64 `json:"recallUpper"`
	TotalRecords  int      `json:"totalRecords"`
	Screened      int      `json:"screened"`
	Included      int      `json:"included"`
	Unscreened    int      `json:"unscreened"`
	CanStop       bool     `json:"canStop"`
	Reason        string   `json:"reason"`
}

func (r StoppingRecommendation) BoundsText() string {
	if r.RecallLower == nil || r.RecallUpper == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.12g%% to %.12g%%", *r.RecallLower*100, *r.RecallUpper*100)
}

// StageDiagnostics keeps reviewer effort distinct from resolved eligible papers.
func StageDiagnostics(events []DecisionEvent, stage Stage, target float64, records []ScreeningRecord) (ProgressReport, StoppingRecommendation) {
	if !(target > 0 && target <= 1) {
		target = .95
	}
	eligible, reviews, problem := stageReviews(events, stage, records)
	progress := Progress(reviews, stage, len(eligible))
	rec := StoppingRecommendation{Stage: stage, TargetRecall: target, TotalRecords: len(eligible), RecallBasis: "observed decisions only"}
	for _, decision := range eligible {
		switch decision {
		case DecisionInclude:
			rec.Included++
			rec.Screened++
		case DecisionExclude:
			rec.Screened++
		default:
			rec.Unscreened++
		}
	}
	if rec.Included > 0 {
		rec.CurrentRecall = 1
	}
	switch {
	case problem != "":
		rec.Reason = problem
	case rec.Included == 0:
		rec.Reason = "no included seed records observed"
	default:
		rec.RecallLower, rec.RecallUpper = recallBounds(rec.Included, rec.Unscreened)
		if rec.Unscreened > 0 {
			rec.Reason = fmt.Sprintf("%d eligible record(s) unresolved; continue screening", rec.Unscreened)
		} else {
			rec.CanStop = true
			rec.Reason = "all eligible records resolved; target recall reached"
		}
	}
	return progress, rec
}
