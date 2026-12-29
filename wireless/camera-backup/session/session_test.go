package session

import (
	"encoding/json"
	"testing"
)

var path = []struct {
	step   Step
	result Result
}{
	{WaitReady, Ready}, {Inventory, Sealed}, {SaveBaseline, OK},
	{HoldAwake, OK}, {JoinNetwork, OK}, {CheckTarget, OK},
	{Archive, OK}, {Recheck, ScopeVerified}, {StopWork, OK},
	{RestoreNetwork, OK}, {ReleaseAwake, OK},
}

func next(t *testing.T, s State, result Result) State {
	t.Helper()
	n, err := s.Apply(Reply{s.ID, s.Revision, result})
	if err != nil || n.Revision != s.Revision+1 || n.ID != s.ID {
		t.Fatalf("%+v + %s -> %+v (%v)", s, result, n, err)
	}
	return n
}

func until(t *testing.T, step Step) State {
	t.Helper()
	s, err := New("test-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range path {
		if s.Step != pair.step || s.Successful() {
			t.Fatalf("premature success or wrong step: %+v", s)
		}
		if pair.step == step {
			return s
		}
		s = next(t, s, pair.result)
	}
	if s.Step != step {
		t.Fatalf("want %s, got %+v", step, s)
	}
	return s
}

func cleanup(t *testing.T, s State) State {
	t.Helper()
	for _, item := range []struct {
		needed bool
		step   Step
	}{
		{s.NeedsStop, StopWork}, {s.NeedsNetworkRestore, RestoreNetwork}, {s.NeedsRelease, ReleaseAwake},
	} {
		if !item.needed {
			continue
		}
		if s.Step != item.step {
			t.Fatalf("want %s, got %+v", item.step, s)
		}
		s = next(t, s, OK)
	}
	if s.Step != Finished || s.NeedsStop || s.NeedsNetworkRestore || s.NeedsRelease {
		t.Fatalf("cleanup incomplete: %+v", s)
	}
	return s
}

func TestCompletion(t *testing.T) {
	if _, err := New(""); err != ErrInvalid {
		t.Fatal(err)
	}
	done := until(t, Finished)
	if !done.Successful() || done.Recover() != done {
		t.Fatalf("unexpected end: %+v", done)
	}
	if _, err := done.Apply(Reply{done.ID, done.Revision, OK}); err != ErrInvalid {
		t.Fatal(err)
	}
	for _, step := range []Step{WaitReady, Inventory, Recheck} {
		s := until(t, step)
		if got, err := s.Apply(Reply{s.ID, s.Revision, OK}); err != ErrInvalid || got != s {
			t.Fatalf("generic OK accepted at %s", step)
		}
	}
}

func TestInventoryOutcomes(t *testing.T) {
	for _, tc := range []struct {
		step   Step
		result Result
		want   Outcome
	}{
		{Inventory, NoMedia, Empty}, {Inventory, Failed, Incomplete}, {Inventory, NotStable, Deferred},
		{Recheck, NotStable, Deferred}, {Recheck, Failed, Incomplete},
	} {
		s := cleanup(t, next(t, until(t, tc.step), tc.result))
		if s.Outcome != tc.want || s.Successful() {
			t.Fatalf("%+v -> %+v", tc, s)
		}
	}
}

func TestExitAtEachStep(t *testing.T) {
	for _, pair := range path {
		t.Run(string(pair.step), func(t *testing.T) {
			s := until(t, pair.step)
			var stop, restore, release bool
			switch s.Step {
			case Inventory, SaveBaseline:
				stop = true
			case HoldAwake:
				stop, release = true, true
			case JoinNetwork, CheckTarget, Archive, Recheck, StopWork:
				stop, restore, release = true, true, true
			case RestoreNetwork:
				restore, release = true, true
			case ReleaseAwake:
				release = true
			}
			if s.NeedsStop != stop || s.NeedsRelease != release || s.NeedsNetworkRestore != restore {
				t.Fatalf("missing or excessive restoration intent: %+v", s)
			}
			for _, reason := range []Outcome{Cancelled, Deferred} {
				n, err := s.Interrupt(reason)
				if err != nil {
					t.Fatal(err)
				}
				if s.Outcome != Pending {
					if n != s {
						t.Fatalf("interrupted cleanup: %+v", n)
					}
					continue
				}
				done := cleanup(t, n)
				if done.Successful() || done.Outcome != reason {
					t.Fatal(done)
				}
			}
			if s.Outcome == Pending {
				failed := cleanup(t, next(t, s, Failed))
				if failed.Successful() || failed.Outcome != Incomplete {
					t.Fatal(failed)
				}
			}
			// Simulate a crash after storing intent, before the result was saved.
			raw, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			var disk State
			if err := json.Unmarshal(raw, &disk); err != nil {
				t.Fatal(err)
			}
			recovered := disk.Recover()
			if recovered.Revision <= s.Revision {
				t.Fatal("old reply still current")
			}
			done := cleanup(t, recovered)
			if done.Successful() != (s.Outcome == Verified) {
				t.Fatal(done)
			}
		})
	}
}

func TestOutstandingCleanup(t *testing.T) {
	for mask := 1; mask < 8; mask++ {
		s := until(t, StopWork)
		for i, step := range []Step{StopWork, RestoreNetwork, ReleaseAwake} {
			if s.Step != step {
				t.Fatalf("skipped cleanup step %s", step)
			}
			result := OK
			if mask&(1<<i) != 0 {
				result = Failed
			}
			s = next(t, s, result)
		}
		if s.Successful() || s.NeedsStop != (mask&1 != 0) || s.NeedsNetworkRestore != (mask&2 != 0) || s.NeedsRelease != (mask&4 != 0) {
			t.Fatalf("lost outstanding obligations: mask=%d state=%+v", mask, s)
		}
		if done := cleanup(t, s.Recover()); !done.Successful() {
			t.Fatal(done)
		}
	}
}

func TestStaleReply(t *testing.T) {
	s := until(t, Archive)
	n, err := s.Interrupt(Cancelled)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []Reply{{s.ID, s.Revision, OK}, {"another", n.Revision, OK}} {
		if got, err := n.Apply(r); err != ErrStale || got != n {
			t.Fatalf("accepted %+v", r)
		}
	}
	if got, err := n.Interrupt(Deferred); err != nil || got != n {
		t.Fatal(got, err)
	}
	stopping := next(t, n, Failed)
	if !stopping.NeedsStop || stopping.Settled() {
		t.Fatal(stopping)
	}
}

func TestCancellationWaitsForConfirmedStop(t *testing.T) {
	s := until(t, Archive)
	s, err := s.Interrupt(Cancelled)
	if err != nil {
		t.Fatal(err)
	}
	s = next(t, s, Failed)
	s = next(t, s, OK)
	s = next(t, s, OK)
	if s.Step != Finished || s.Settled() || !s.NeedsStop {
		t.Fatal(s)
	}
	s = cleanup(t, s.Recover())
	if !s.Settled() || s.Outcome != Cancelled || s.Successful() {
		t.Fatal(s)
	}
}

func TestInvalidInput(t *testing.T) {
	for _, s := range []State{{}, until(t, StopWork)} {
		if got, err := s.Interrupt(Verified); err != ErrInvalid || got != s {
			t.Fatal(got, err)
		}
		if got, err := s.Apply(Reply{s.ID, s.Revision, ScopeVerified}); err != ErrInvalid || got != s {
			t.Fatal(got, err)
		}
	}
}
