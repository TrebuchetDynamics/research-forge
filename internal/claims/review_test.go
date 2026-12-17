package claims

import (
	"testing"
	"time"
)

func TestReviewBinding(t *testing.T) {
	c := Claim{ID: "ice", Text: "Ice melts."}
	at := time.Unix(100, 0).UTC()
	events := []ReviewEvent{{"a", "one"}, {"b", "two"}}
	if err := c.Approve("Lee", at, events); err != nil {
		t.Fatal(err)
	}
	if !c.ReviewCurrent([]ReviewEvent{events[1], events[0]}) {
		t.Error("same event set in another order requires no reassessment")
	}
	if c.ReviewCurrent([]ReviewEvent{{"a", "changed"}, events[1]}) {
		t.Error("changed notice digest accepted")
	}
	other := c
	other.ID = "water"
	if other.ReviewCurrent(events) {
		t.Error("different claim accepted")
	}
	other = c
	other.Text += "!"
	if other.ReviewCurrent(events) {
		t.Error("changed text accepted")
	}
	other = c
	if err := other.Approve("Kim", at, events); err != nil {
		t.Fatal(err)
	}
	c.Facets.HumanApproval = other.Facets.HumanApproval
	if c.ReviewCurrent(events) {
		t.Error("unbound reviewer accepted")
	}
}
