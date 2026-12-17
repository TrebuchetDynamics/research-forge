package report

import (
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
)

func TestClaimManifestByteRanges(t *testing.T) {
	data := []byte("# Δ\n雪.")
	records := []claims.Claim{{ID: "snow", Text: "雪."}}
	span := ClaimSpan{ClaimID: "snow", Start: 5, End: 9}
	for _, bad := range [][]ClaimSpan{nil, {span, span}, {{ClaimID: "snow", Start: -1, End: 9}}, {{ClaimID: "snow", Start: 5, End: 10}}, {{ClaimID: "snow", Start: 4, End: 6}}, {{ClaimID: "other", Start: 5, End: 9}}} {
		if _, err := BindClaims(data, bad, records); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	m, err := BindClaims(data, []ClaimSpan{span}, records)
	if err != nil {
		t.Fatal(err)
	}
	m.Claims[0].Start++
	if _, err := StrictCoverage(data, m, ClaimTraceabilityPanel{}, records, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "snow: report span") {
		t.Fatalf("tampered byte range: %v", err)
	}
}
