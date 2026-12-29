// Package session models one camera backup request. It never operates a device.
// Save each new State before dispatching its Step. An adapter may only acknowledge
// work for the exact request and revision it was given.
package session

import "errors"

type Step string

const (
	WaitReady      Step = "wait_ready"
	Inventory      Step = "inventory"
	SaveBaseline   Step = "save_baseline"
	HoldAwake      Step = "hold_awake"
	JoinNetwork    Step = "join_network"
	CheckTarget    Step = "check_target"
	Archive        Step = "archive"
	Recheck        Step = "recheck"
	StopWork       Step = "stop_work"
	RestoreNetwork Step = "restore_network"
	ReleaseAwake   Step = "release_awake"
	Finished       Step = "finished"
)

type Outcome string

const (
	Pending    Outcome = "pending"
	Empty      Outcome = "empty"
	Verified   Outcome = "verified"
	Incomplete Outcome = "incomplete"
	Cancelled  Outcome = "cancelled"
	Deferred   Outcome = "deferred"
)

// State stores obligations, not assumptions about what actually happened.
// An interrupted action can have taken effect even without a reply.
type State struct {
	ID                  string
	Revision            uint64
	Step                Step
	Outcome             Outcome
	NeedsStop           bool
	NeedsNetworkRestore bool
	NeedsRelease        bool
}

// Ready must be based on positive camera observations. An unknown value is
// never enough to declare readiness. Sealed and ScopeVerified are aggregate
// results supplied by the media and verification layers, not transport exits.
type Result string

const (
	Ready         Result = "ready"
	Sealed        Result = "sealed"
	NoMedia       Result = "no_media"
	NotStable     Result = "not_stable"
	OK            Result = "ok"
	ScopeVerified Result = "scope_verified"
	Failed        Result = "failed"
)

type Reply struct {
	ID       string
	Revision uint64
	Result   Result
}

var (
	ErrStale   = errors.New("reply belongs to another request or step")
	ErrInvalid = errors.New("invalid session transition")
)

func New(id string) (State, error) {
	if id == "" {
		return State{}, ErrInvalid
	}
	return State{ID: id, Revision: 1, Step: WaitReady, Outcome: Pending}, nil
}

// Successful excludes an empty scope, incomplete cleanup, and all pending
// outcomes. The final State must itself be committed before publishing it.
func (s State) Successful() bool {
	return s.Settled() && s.Outcome == Verified
}

// Settled permits publishing the final outcome or starting another request.
// Finished by itself only says that this pass has no more actions.
func (s State) Settled() bool {
	return s.ID != "" && s.Step == Finished && !s.NeedsStop && !s.NeedsNetworkRestore && !s.NeedsRelease
}

func (s State) advance(step Step) State {
	s.Step = step
	s.Revision++
	return s
}

func (s State) finish(outcome Outcome) State {
	s.Outcome = outcome
	if s.NeedsStop {
		return s.advance(StopWork)
	}
	if s.NeedsNetworkRestore {
		return s.advance(RestoreNetwork)
	}
	if s.NeedsRelease {
		return s.advance(ReleaseAwake)
	}
	return s.advance(Finished)
}

// Interrupt is for a request-scoped cancellation or a camera preemption.
// Cancellation during cleanup must not cancel the cleanup itself.
func (s State) Interrupt(reason Outcome) (State, error) {
	if s.ID == "" || (reason != Cancelled && reason != Deferred) {
		return s, ErrInvalid
	}
	if s.Outcome != Pending {
		return s, nil
	}
	return s.finish(reason), nil
}

// Recover invalidates old callbacks. Reconcile unfinished work before any
// retry. Actions must be idempotent and limited to resources owned by this ID.
func (s State) Recover() State {
	if s.Settled() {
		return s
	}
	if s.Outcome == Pending {
		s.Outcome = Incomplete
	}
	return s.finish(s.Outcome)
}

func (s State) Apply(r Reply) (State, error) {
	if s.ID == "" || s.Step == Finished {
		return s, ErrInvalid
	}
	if r.ID != s.ID || r.Revision != s.Revision {
		return s, ErrStale
	}
	// A failed cleanup step remains outstanding. Try the remaining steps
	// once even if a previous one timed out. Never loop while holding power.
	if s.Step == StopWork || s.Step == RestoreNetwork || s.Step == ReleaseAwake {
		if r.Result != OK && r.Result != Failed {
			return s, ErrInvalid
		}
		switch s.Step {
		case StopWork:
			s.NeedsStop = r.Result != OK
			if s.NeedsNetworkRestore {
				return s.advance(RestoreNetwork), nil
			}
			if s.NeedsRelease {
				return s.advance(ReleaseAwake), nil
			}
		case RestoreNetwork:
			s.NeedsNetworkRestore = r.Result != OK
			if s.NeedsRelease {
				return s.advance(ReleaseAwake), nil
			}
		case ReleaseAwake:
			s.NeedsRelease = r.Result != OK
		}
		return s.advance(Finished), nil
	}
	if r.Result == Failed {
		return s.finish(Incomplete), nil
	}
	switch s.Step {
	case WaitReady:
		if r.Result == Ready {
			s.NeedsStop = true
			return s.advance(Inventory), nil
		}
	case Inventory:
		switch r.Result {
		case NoMedia:
			s.NeedsStop = false // scanning finished, no device changes
			return s.finish(Empty), nil
		case NotStable:
			return s.finish(Deferred), nil
		case Sealed:
			return s.advance(SaveBaseline), nil
		}
	case SaveBaseline:
		if r.Result == OK {
			s.NeedsRelease = true
			return s.advance(HoldAwake), nil
		}
	case HoldAwake:
		if r.Result == OK {
			s.NeedsNetworkRestore = true
			return s.advance(JoinNetwork), nil
		}
	case JoinNetwork:
		if r.Result == OK {
			return s.advance(CheckTarget), nil
		}
	case CheckTarget:
		if r.Result == OK {
			return s.advance(Archive), nil
		}
	case Archive:
		if r.Result == OK {
			return s.advance(Recheck), nil
		}
	case Recheck:
		switch r.Result {
		case ScopeVerified:
			return s.finish(Verified), nil
		case NotStable:
			return s.finish(Deferred), nil
		}
	}
	return s, ErrInvalid
}
