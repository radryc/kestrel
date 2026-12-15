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

	for _, s := range []State{
		StateOpen, StateInProgress, StateInReview, StateBlocked, StateClosed,
		StateWontFix, StateDuplicate, StateApproved, StateRejected, StateMerged,
	} {
		if !s.Valid() {
			t.Errorf("state %q should be valid", s)
		}
	}
	if State("sideways").Valid() {
		t.Error("unknown state should be invalid")
	}
	for _, s := range []State{StateOpen, StateInProgress, StateInReview, StateBlocked, StateClosed, StateWontFix, StateDuplicate} {
		if !s.ValidIssue() {
			t.Errorf("issue state %q should be valid", s)
		}
	}
	for _, s := range []State{StateApproved, StateRejected, StateMerged} {
		if s.ValidIssue() {
			t.Errorf("review state %q should not be an issue state", s)
		}
	}
	for _, s := range []State{StateOpen, StateApproved, StateRejected, StateMerged} {
		if !s.ValidReview() {
			t.Errorf("review state %q should be valid", s)
		}
	}
	if StateInProgress.ValidReview() || StateClosed.ValidReview() {
		t.Error("issue states should not be review states")
	}
	for _, s := range []State{StateClosed, StateWontFix, StateDuplicate} {
		if !s.IsDone() {
			t.Errorf("state %q should be done", s)
		}
	}
	if StateOpen.IsDone() || StateInProgress.IsDone() {
		t.Error("active states should not be done")
	}
	if got := ActiveIssueStates(); len(got) != 4 {
		t.Fatalf("active issue states = %v", got)
	}
	for _, typ := range []IssueType{IssueTypeBug, IssueTypeFeature, IssueTypeTask, IssueTypeChore} {
		if !typ.Valid() {
			t.Errorf("issue type %q should be valid", typ)
		}
	}
	if IssueType("story").Valid() {
		t.Error("unknown issue type should be invalid")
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
