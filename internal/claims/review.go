package claims

import (
	"cmp"
	"slices"
	"time"
)

// ReviewBinding records the evidence and current events assessed by the reviewer.
type ReviewBinding struct {
	Reviewer    string        `json:"reviewer"`
	Timestamp   time.Time     `json:"timestamp"`
	ClaimID     string        `json:"claimId"`
	ClaimDigest string        `json:"claimDigest"`
	Events      []ReviewEvent `json:"events"`
}

type ReviewEvent struct {
	EventID        string `json:"eventId"`
	EvidenceDigest string `json:"evidenceDigest"`
}

func eventSet(events []ReviewEvent) []ReviewEvent {
	sorted := slices.Clone(events)
	slices.SortFunc(sorted, func(a, b ReviewEvent) int {
		return cmp.Or(cmp.Compare(a.EventID, b.EventID), cmp.Compare(a.EvidenceDigest, b.EvidenceDigest))
	})
	return slices.Compact(sorted)
}

func (c *Claim) Approve(reviewer string, at time.Time, events []ReviewEvent) error {
	approval, err := NewHumanApproval(Assessment{Checker: Checker{Kind: CheckerHuman, ID: reviewer}, Timestamp: at, State: StatePassed})
	if err != nil {
		return err
	}
	c.Facets.HumanApproval = &approval
	c.Review = &ReviewBinding{Reviewer: reviewer, Timestamp: at, ClaimID: c.ID, ClaimDigest: c.Digest(), Events: eventSet(events)}
	return nil
}

func (c Claim) ReviewCurrent(events []ReviewEvent) bool {
	binding := c.Review
	if binding == nil || c.Facets.HumanApproval == nil {
		return false
	}
	approval := c.Facets.HumanApproval.Assessment()
	return approval.State == StatePassed && binding.Reviewer == approval.Checker.ID && binding.Timestamp.Equal(approval.Timestamp) &&
		binding.ClaimID == c.ID && binding.ClaimDigest == c.Digest() && slices.Equal(binding.Events, eventSet(events))
}
