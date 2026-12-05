// Package domain models a payment attempt. No HTTP callback may directly
// supply an Event without authenticated provider evidence.
package domain

import "errors"

type State string

const (
	Created     State = "CREATED"
	Reserved    State = "RESERVED"
	Dispatching State = "DISPATCHING"
	Paying      State = "PAYING"
	Unknown     State = "UNKNOWN"
	Succeeded   State = "SUCCESS"
	Failed      State = "FAILED"
	Closed      State = "CLOSED"
)

type Event string

const (
	QuotaReserved    Event = "quota_reserved"
	DispatchStarted  Event = "dispatch_started"
	ProviderAccepted Event = "provider_accepted"
	OutcomeUnknown   Event = "outcome_unknown"
	VerifiedSuccess  Event = "verified_success"
	VerifiedFailure  Event = "verified_failure"
	VerifiedClosed   Event = "verified_closed"
	LocalRejected    Event = "local_rejected"
)

type Transition struct {
	State        State
	LateSuccess  bool
	ConfirmQuota bool
	ReleaseQuota bool
}

func Apply(from State, event Event) (Transition, error) {
	invalid := func() (Transition, error) { return Transition{}, errors.New("invalid payment transition") }
	switch event {
	case QuotaReserved:
		if from == Created {
			return Transition{State: Reserved}, nil
		}
	case DispatchStarted:
		if from == Reserved {
			return Transition{State: Dispatching}, nil
		}
	case ProviderAccepted:
		if from == Dispatching || from == Unknown {
			return Transition{State: Paying}, nil
		}
	case OutcomeUnknown:
		if from == Dispatching || from == Paying || from == Unknown {
			return Transition{State: Unknown}, nil
		}
	case LocalRejected:
		if from == Created {
			return Transition{State: Failed}, nil
		}
		if from == Reserved {
			return Transition{State: Failed, ReleaseQuota: true}, nil
		}
	case VerifiedSuccess:
		switch from {
		case Dispatching, Paying, Unknown:
			return Transition{State: Succeeded, ConfirmQuota: true}, nil
		case Failed, Closed:
			return Transition{State: Succeeded, LateSuccess: true, ConfirmQuota: true}, nil
		case Succeeded:
			return Transition{State: Succeeded}, nil
		}
	case VerifiedFailure:
		if from == Dispatching || from == Paying || from == Unknown {
			return Transition{State: Failed, ReleaseQuota: true}, nil
		}
		if from == Failed {
			return Transition{State: Failed}, nil
		}
	case VerifiedClosed:
		if from == Created || from == Reserved || from == Dispatching || from == Paying || from == Unknown {
			return Transition{State: Closed, ReleaseQuota: true}, nil
		}
		if from == Closed {
			return Transition{State: Closed}, nil
		}
	}
	return invalid()
}
