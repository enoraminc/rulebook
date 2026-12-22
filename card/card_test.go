package card

import (
	"testing"
	"time"
)

// baseTime is a fixed time, so that every run is the same.
var baseTime = time.Date(2026, 7, 2, 8, 0, 0, 0, time.UTC)

func newPrepared(t *testing.T) *Card {
	t.Helper()
	c, err := New("REQ-1", "purchase.payment", baseTime)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.State() != Prepared {
		t.Fatalf("new card state = %q, want prepared", c.State())
	}
	if c.IdempotencyKey() != "REQ-1" {
		t.Fatalf("idempotency key = %q, want the card id", c.IdempotencyKey())
	}
	return c
}

func TestHappyPath(t *testing.T) {
	c := newPrepared(t)
	if err := c.Bless("approver", baseTime); err != nil {
		t.Fatalf("Bless: %v", err)
	}
	if c.State() != Blessed {
		t.Fatalf("after Bless state = %q, want blessed", c.State())
	}
	// BeginExecute waits for the grace window.
	if err := c.BeginExecute(baseTime.Add(59 * time.Second)); err == nil {
		t.Fatalf("BeginExecute before grace should error")
	}
	if c.State() != Blessed {
		t.Fatalf("failed BeginExecute must not change state, got %q", c.State())
	}
	if err := c.BeginExecute(baseTime.Add(60 * time.Second)); err != nil {
		t.Fatalf("BeginExecute at grace boundary: %v", err)
	}
	if c.State() != Executing {
		t.Fatalf("state = %q, want executing", c.State())
	}
	for _, step := range []func() error{c.MarkExecuted, c.Verify, c.Settle} {
		if err := step(); err != nil {
			t.Fatalf("lifecycle step: %v", err)
		}
	}
	if c.State() != Settled {
		t.Fatalf("final state = %q, want settled", c.State())
	}
	if !c.State().IsTerminal() {
		t.Fatalf("settled must be terminal")
	}
}

func TestSilentAssentLapseThenExecute(t *testing.T) {
	c := newPrepared(t)
	if err := c.lapse("payment-small", time.Hour, baseTime.Add(time.Hour)); err != nil {
		t.Fatalf("lapse: %v", err)
	}
	if c.State() != Blessed {
		t.Fatalf("state = %q, want blessed", c.State())
	}
	if err := c.BeginExecute(baseTime.Add(time.Hour + 90*time.Second)); err != nil {
		t.Fatalf("BeginExecute after grace: %v", err)
	}
}

func TestHoldAnswerRoundTrip(t *testing.T) {
	c := newPrepared(t)
	if err := c.Hold("reviewer", "why this vendor?", baseTime); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	if c.State() != Held {
		t.Fatalf("state = %q, want held", c.State())
	}
	if err := c.Answer("assistant", "it is the cheapest", baseTime); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if c.State() != Prepared {
		t.Fatalf("state = %q, want prepared after answer", c.State())
	}
	// Can still be blessed after the round trip.
	if err := c.Bless("approver", baseTime); err != nil {
		t.Fatalf("Bless after answer: %v", err)
	}
}

func TestRejectRequiresReasonAndIsTerminal(t *testing.T) {
	c := newPrepared(t)
	if err := c.Reject("approver", "", baseTime); err == nil {
		t.Fatalf("Reject without reason must error")
	}
	if c.State() != Prepared {
		t.Fatalf("failed Reject must not change state")
	}
	if err := c.Reject("approver", "vendor not registered", baseTime); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if c.State() != Rejected || !c.State().IsTerminal() {
		t.Fatalf("state = %q, want terminal rejected", c.State())
	}
	// Terminal rejects further transitions.
	if err := c.Bless("x", baseTime); err == nil {
		t.Fatalf("Bless on rejected card must error")
	}
}

func TestFailRetryReusesIdempotencyKey(t *testing.T) {
	c := newPrepared(t)
	mustReach(t, c, "executing")
	if err := c.Fail("vendor connection lost", baseTime.Add(2*time.Minute)); err != nil {
		t.Fatalf("Fail: %v", err)
	}
	if c.State() != Failed {
		t.Fatalf("state = %q, want failed", c.State())
	}
	keyBefore := c.IdempotencyKey()
	if err := c.Retry(baseTime.Add(2 * time.Minute)); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if c.State() != Executing {
		t.Fatalf("state = %q, want executing after retry", c.State())
	}
	if c.IdempotencyKey() != keyBefore {
		t.Fatalf("retry changed idempotency key: %q -> %q", keyBefore, c.IdempotencyKey())
	}
	if err := c.MarkExecuted(); err != nil {
		t.Fatalf("MarkExecuted after retry: %v", err)
	}
}

func TestFailPermanentSpawnsAlert(t *testing.T) {
	c := newPrepared(t)
	mustReach(t, c, "executing")
	if err := c.Fail("failed", baseTime.Add(2*time.Minute)); err != nil {
		t.Fatalf("Fail: %v", err)
	}
	alert, err := c.FailPermanent(baseTime.Add(2 * time.Minute))
	if err != nil {
		t.Fatalf("FailPermanent: %v", err)
	}
	if !c.State().IsTerminal() {
		t.Fatalf("permanent failure must be terminal, got %q", c.State())
	}
	if alert == nil {
		t.Fatalf("FailPermanent must spawn an alert follow-up card")
	}
	if alert.State() != Prepared {
		t.Fatalf("spawned card state = %q, want prepared", alert.State())
	}
	if alert.ID() == c.ID() {
		t.Fatalf("spawned card must have a distinct id")
	}
}

func TestReadBackMismatchSpawnsAlertAndIsTerminal(t *testing.T) {
	c := newPrepared(t)
	mustReach(t, c, "executed")
	alert, err := c.ReadBackMismatch("balance does not match", baseTime.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ReadBackMismatch: %v", err)
	}
	if c.State() != Mismatch || !c.State().IsTerminal() {
		t.Fatalf("state = %q, want terminal mismatch", c.State())
	}
	if alert == nil {
		t.Fatalf("mismatch must spawn an alert follow-up card")
	}
	// Terminal: no further transitions.
	if err := c.Verify(); err == nil {
		t.Fatalf("Verify on mismatch card must error")
	}
}

func TestEveryTransitionAppendsOneEvent(t *testing.T) {
	c := newPrepared(t)
	if got := len(c.Events()); got != 1 {
		t.Fatalf("new card should have 1 (created) event, got %d", got)
	}
	steps := []struct {
		name string
		do   func() error
		want EventType
	}{
		{"bless", func() error { return c.Bless("a", baseTime) }, EvtBlessed},
		{"begin", func() error { return c.BeginExecute(baseTime.Add(61 * time.Second)) }, EvtExecuting},
		{"executed", c.MarkExecuted, EvtExecuted},
		{"verify", c.Verify, EvtVerified},
		{"settle", c.Settle, EvtSettled},
	}
	for i, s := range steps {
		before := len(c.Events())
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		after := c.Events()
		if len(after)-before != 1 {
			t.Fatalf("%s appended %d events, want exactly 1", s.name, len(after)-before)
		}
		last := after[len(after)-1]
		if last.Type != s.want {
			t.Fatalf("step %d %s emitted %q, want %q", i, s.name, last.Type, s.want)
		}
	}
}

func TestEventLogIsAppendOnly(t *testing.T) {
	c := newPrepared(t)
	_ = c.Bless("a", baseTime)
	snapshot := c.Events()
	firstType := snapshot[0].Type
	// Mutating the returned slice must not corrupt the card's log.
	if len(snapshot) > 0 {
		snapshot[0].Type = "TAMPERED"
	}
	if c.Events()[0].Type != firstType {
		t.Fatalf("Events() must return a defensive copy; internal log was mutated")
	}
}

func TestIllegalTransitionsError(t *testing.T) {
	c := newPrepared(t)
	// Cannot execute before blessing.
	if err := c.BeginExecute(baseTime); err == nil {
		t.Fatalf("BeginExecute on prepared card must error")
	}
	// Cannot verify before executing.
	if err := c.Verify(); err == nil {
		t.Fatalf("Verify on prepared card must error")
	}
	// Bless twice.
	_ = c.Bless("a", baseTime)
	if err := c.Bless("a", baseTime); err == nil {
		t.Fatalf("double Bless must error")
	}
}

// mustReach drives a fresh card to a target state for tests that start mid-lifecycle.
func mustReach(t *testing.T, c *Card, target string) {
	t.Helper()
	if err := c.Bless("a", baseTime); err != nil {
		t.Fatalf("reach: bless: %v", err)
	}
	if err := c.BeginExecute(baseTime.Add(61 * time.Second)); err != nil {
		t.Fatalf("reach: begin: %v", err)
	}
	if target == "executing" {
		return
	}
	if err := c.MarkExecuted(); err != nil {
		t.Fatalf("reach: executed: %v", err)
	}
	if target == "executed" {
		return
	}
	t.Fatalf("mustReach: unknown target %q", target)
}

// TestTerminalStatesRejectFurtherTransitions covers settled and failed_permanent.
// The tests above cover rejected and mismatch.
func TestTerminalStatesRejectFurtherTransitions(t *testing.T) {
	// settled is terminal: no further transition may fire.
	c := newPrepared(t)
	if err := c.Bless("a", baseTime); err != nil {
		t.Fatalf("bless: %v", err)
	}
	if err := c.BeginExecute(baseTime.Add(61 * time.Second)); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := c.MarkExecuted(); err != nil {
		t.Fatalf("executed: %v", err)
	}
	if err := c.Verify(); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := c.Settle(); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if c.State() != Settled || !c.State().IsTerminal() {
		t.Fatalf("want terminal settled, got %q", c.State())
	}
	if err := c.Verify(); err == nil {
		t.Fatalf("Verify on settled must error")
	}
	if err := c.Settle(); err == nil {
		t.Fatalf("Settle on settled must error")
	}

	// failed_permanent is terminal: retry (and a second permanent failure) refused.
	c2 := newPrepared(t)
	mustReach(t, c2, "executing")
	if err := c2.Fail("failed", baseTime.Add(2*time.Minute)); err != nil {
		t.Fatalf("fail: %v", err)
	}
	if _, err := c2.FailPermanent(baseTime.Add(2 * time.Minute)); err != nil {
		t.Fatalf("fail-permanent: %v", err)
	}
	if c2.State() != FailedPermanent || !c2.State().IsTerminal() {
		t.Fatalf("want terminal failed_permanent, got %q", c2.State())
	}
	if err := c2.Retry(baseTime.Add(2 * time.Minute)); err == nil {
		t.Fatalf("Retry on failed_permanent must error")
	}
	if _, err := c2.FailPermanent(baseTime.Add(2 * time.Minute)); err == nil {
		t.Fatalf("FailPermanent on failed_permanent must error")
	}
}

// TestReplayReconstructsState: a card rebuilt from its stored events has the same
// state and can continue.
func TestReplayReconstructsState(t *testing.T) {
	// Drive a fresh card to blessed, capture its events, replay them.
	orig := newPrepared(t)
	if err := orig.Bless("approver", baseTime); err != nil {
		t.Fatalf("Bless: %v", err)
	}
	evs := orig.Events()

	c, err := Replay(orig.ID(), orig.Kind(), evs)
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if c.State() != Blessed {
		t.Fatalf("replayed state = %q, want blessed", c.State())
	}
	if c.IdempotencyKey() != orig.ID() {
		t.Fatalf("replayed idempotency key = %q, want %q", c.IdempotencyKey(), orig.ID())
	}
	if len(c.Events()) != len(evs) {
		t.Fatalf("replayed events = %d, want %d", len(c.Events()), len(evs))
	}
	// A replayed blessed card can continue: BeginExecute after the grace window.
	if err := c.BeginExecute(baseTime.Add(61 * time.Second)); err != nil {
		t.Fatalf("replayed card must continue transitioning: %v", err)
	}
}

func TestReplayRoundTripsEveryState(t *testing.T) {
	// Drive to a terminal (settled) and confirm replay preserves terminality.
	c := newPrepared(t)
	mustReach(t, c, "executed")
	if err := c.Verify(); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := c.Settle(); err != nil {
		t.Fatalf("settle: %v", err)
	}
	r, err := Replay(c.ID(), c.Kind(), c.Events())
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if r.State() != Settled || !r.State().IsTerminal() {
		t.Fatalf("replayed state = %q, want terminal settled", r.State())
	}
	// Terminal replayed card rejects further transitions.
	if err := r.Verify(); err == nil {
		t.Fatalf("replayed terminal card must reject transitions")
	}
}

func TestReplayRejectsBadHistory(t *testing.T) {
	if _, err := Replay("", "k", []Event{{Seq: 0, Type: EvtCreated, At: baseTime}}); err == nil {
		t.Fatalf("Replay with empty id must error")
	}
	if _, err := Replay("C", "k", nil); err == nil {
		t.Fatalf("Replay with no events must error")
	}
	// A history must start with the created event.
	if _, err := Replay("C", "k", []Event{{Seq: 0, Type: EvtBlessed}}); err == nil {
		t.Fatalf("Replay of a history not starting with created must error")
	}
}
