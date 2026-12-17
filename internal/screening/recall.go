package screening

// RecallEffortPoint records cumulative recall over screening effort.
type RecallEffortPoint struct {
	Screened int     `json:"screened"`
	Included int     `json:"included"`
	Recall   float64 `json:"recall"`
}

// RecallEffortCurve computes a deterministic cumulative recall curve for one stage.
func RecallEffortCurve(events []DecisionEvent, stage Stage) []RecallEffortPoint {
	totalIncluded := 0
	for _, event := range events {
		if event.Stage == stage && event.Decision == DecisionInclude {
			totalIncluded++
		}
	}
	points := []RecallEffortPoint{}
	included := 0
	screened := 0
	for _, event := range events {
		if event.Stage != stage {
			continue
		}
		screened++
		if event.Decision == DecisionInclude {
			included++
		}
		recall := 0.0
		if totalIncluded > 0 {
			recall = float64(included) / float64(totalIncluded)
		}
		points = append(points, RecallEffortPoint{Screened: screened, Included: included, Recall: recall})
	}
	return points
}

// With fixed decided labels and at least one inclusion, the extremes occur
// when all unresolved papers are relevant or none of them are.
func recallBounds(included, unresolved int) (*float64, *float64) {
	lower := float64(included) / float64(included+unresolved)
	upper := 1.0
	return &lower, &upper
}
