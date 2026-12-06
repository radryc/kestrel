package domain

import "testing"

func TestValidators(t *testing.T) {
	for _, k := range []Kind{KindIssue, KindReview} {
		if !k.Valid() {
			t.Errorf("kind %q should be valid", k)
		}
	}
	if Kind("nope").Valid() {
		t.Error("unknown kind should be invalid")
	}

	for _, p := range []Priority{PriorityLow, PriorityMedium, PriorityHigh, PriorityUrgent} {
		if !p.Valid() {
			t.Errorf("priority %q should be valid", p)
		}
	}
	if Priority("whenever").Valid() {
		t.Error("unknown priority should be invalid")
	}

	for _, s := range []State{StateOpen, StateClosed, StateApproved, StateRejected, StateMerged} {
		if !s.Valid() {
			t.Errorf("state %q should be valid", s)
		}
	}
	if State("sideways").Valid() {
		t.Error("unknown state should be invalid")
	}

	for _, r := range []ReviewKind{ReviewCode, ReviewDeploy, ReviewIncident, ReviewDesign} {
		if !r.Valid() {
			t.Errorf("review kind %q should be valid", r)
		}
	}
	if ReviewKind("vibes").Valid() {
		t.Error("unknown review kind should be invalid")
	}

	for _, v := range []VoteDecision{VoteApprove, VoteReject, VoteRequestChanges} {
		if !v.Valid() {
			t.Errorf("vote %q should be valid", v)
		}
	}
	if VoteDecision("abstain").Valid() {
		t.Error("unknown vote should be invalid")
	}

	for _, c := range []CheckStatus{CheckPending, CheckPassing, CheckFailing, CheckNeutral} {
		if !c.Valid() {
			t.Errorf("check %q should be valid", c)
		}
	}
	if CheckStatus("flaky").Valid() {
		t.Error("unknown check status should be invalid")
	}

	for _, l := range []LinkKind{LinkMonoFS, LinkGuardian, LinkDeploy, LinkTrace, LinkIncident, LinkRepo, LinkDoc, LinkURL} {
		if !l.Valid() {
			t.Errorf("link %q should be valid", l)
		}
	}
	if LinkKind("carrier-pigeon").Valid() {
		t.Error("unknown link kind should be invalid")
	}
}
