package domain

import "testing"

func TestUnknownAndLate(t *testing.T) {
	s, e := Apply(Dispatching, OutcomeUnknown)
	if e != nil || s.State != Unknown || s.ReleaseQuota {
		t.Fatal(s, e)
	}
	if _, e = Apply(Unknown, LocalRejected); e == nil {
		t.Fatal("ambiguous attempt released")
	}
	s, e = Apply(Unknown, VerifiedClosed)
	if e != nil || !s.ReleaseQuota {
		t.Fatal(s, e)
	}
	s, e = Apply(Closed, VerifiedSuccess)
	if e != nil || !s.LateSuccess || !s.ConfirmQuota {
		t.Fatal(s, e)
	}
	s, e = Apply(Succeeded, VerifiedSuccess)
	if e != nil || s.ConfirmQuota {
		t.Fatal(s, e)
	}
	if _, e = Apply(Succeeded, VerifiedFailure); e == nil {
		t.Fatal("success regressed")
	}
}
