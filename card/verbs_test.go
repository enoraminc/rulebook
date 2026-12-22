package card

import (
	"errors"
	"testing"
	"time"
)

func verbsEq(a []Verb, b ...Verb) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestAllVerbsIsClosed: there are exactly four verbs, in a fixed order.
func TestAllVerbsIsClosed(t *testing.T) {
	if got := AllVerbs(); !verbsEq(got, VerbBless, VerbHold, VerbReject, VerbAnswer) {
		t.Fatalf("AllVerbs() = %v, want [bless hold reject answer]", got)
	}
}

// TestAllowedVerbsPerState: a prepared card offers three verbs, a held card offers
// answer, and every other state offers none.
func TestAllowedVerbsPerState(t *testing.T) {
	c := newPrepared(t)
	if got := c.AllowedVerbs(baseTime); !verbsEq(got, VerbBless, VerbHold, VerbReject) {
		t.Fatalf("prepared AllowedVerbs = %v, want [bless hold reject]", got)
	}
	if err := c.Hold("reviewer", "why?", baseTime); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	if got := c.AllowedVerbs(baseTime); !verbsEq(got, VerbAnswer) {
		t.Fatalf("held AllowedVerbs = %v, want [answer]", got)
	}
	if err := c.Answer("assistant", "because", baseTime); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if err := c.Bless("approver", baseTime); err != nil {
		t.Fatalf("Bless: %v", err)
	}
	if got := c.AllowedVerbs(baseTime); len(got) != 0 {
		t.Fatalf("blessed AllowedVerbs = %v, want none (no human verb applies)", got)
	}
	// Terminal state offers nothing.
	c2 := newPrepared(t)
	if err := c2.Reject("approver", "no", baseTime); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if got := c2.AllowedVerbs(baseTime); len(got) != 0 {
		t.Fatalf("rejected AllowedVerbs = %v, want none", got)
	}
}

// TestAllowedVerbsDropsBlessWhenExpired: an expired card can still be held or
// rejected, but not approved.
func TestAllowedVerbsDropsBlessWhenExpired(t *testing.T) {
	c, err := NewWithExpiry("REQ-EXP", "purchase.payment", baseTime, baseTime.Add(time.Hour))
	if err != nil {
		t.Fatalf("NewWithExpiry: %v", err)
	}
	if got := c.AllowedVerbs(baseTime); !verbsEq(got, VerbBless, VerbHold, VerbReject) {
		t.Fatalf("unexpired AllowedVerbs = %v, want all three", got)
	}
	if got := c.AllowedVerbs(baseTime.Add(time.Hour)); !verbsEq(got, VerbHold, VerbReject) {
		t.Fatalf("expired AllowedVerbs = %v, want [hold reject]", got)
	}
}

// TestActDispatchesWithinClosedList: Act performs the four verbs and refuses
// anything else without changing the card.
func TestActDispatchesWithinClosedList(t *testing.T) {
	c := newPrepared(t)
	before := len(c.Events())
	if err := c.Act("transfer-everything", "approver", "web", "", baseTime); err == nil {
		t.Fatalf("Act with an unknown verb must be refused")
	}
	if c.State() != Prepared || len(c.Events()) != before {
		t.Fatalf("a refused Act must not change state or history")
	}

	if err := c.Act(VerbHold, "reviewer", "web", "why this vendor?", baseTime); err != nil {
		t.Fatalf("Act(hold): %v", err)
	}
	if c.State() != Held {
		t.Fatalf("after Act(hold) state = %q, want held", c.State())
	}
	if err := c.Act(VerbAnswer, "assistant", "web", "it is the cheapest", baseTime); err != nil {
		t.Fatalf("Act(answer): %v", err)
	}
	if err := c.Act(VerbBless, "approver", "mobile", "", baseTime); err != nil {
		t.Fatalf("Act(bless): %v", err)
	}
	if c.State() != Blessed {
		t.Fatalf("after Act(bless) state = %q, want blessed", c.State())
	}

	c2 := newPrepared(t)
	if err := c2.Act(VerbReject, "approver", "web", "vendor not registered", baseTime); err != nil {
		t.Fatalf("Act(reject): %v", err)
	}
	if c2.State() != Rejected {
		t.Fatalf("after Act(reject) state = %q, want rejected", c2.State())
	}
}

// TestActStampsAudit: the event records who, when, and from which surface.
func TestActStampsAudit(t *testing.T) {
	c := newPrepared(t)
	if err := c.Act(VerbBless, "approver", "voice", "", baseTime); err != nil {
		t.Fatalf("Act(bless): %v", err)
	}
	evs := c.Events()
	last := evs[len(evs)-1]
	if last.Type != EvtBlessed {
		t.Fatalf("last event = %q, want blessed", last.Type)
	}
	if last.Actor != "approver" || !last.At.Equal(baseTime) || last.Surface != "voice" {
		t.Fatalf("audit fields = (%q, %v, %q), want (approver, %v, voice)", last.Actor, last.At, last.Surface, baseTime)
	}
}

// TestActRequiresActorForDecisionVerbs: an anonymous decision is refused.
func TestActRequiresActorForDecisionVerbs(t *testing.T) {
	for _, v := range []Verb{VerbHold, VerbReject, VerbBless} {
		c := newPrepared(t)
		before := len(c.Events())
		note := "note"
		if v == VerbBless {
			note = ""
		}
		if err := c.Act(v, "", "web", note, baseTime); err == nil {
			t.Fatalf("Act(%s) without an actor must be refused", v)
		}
		if c.State() != Prepared || len(c.Events()) != before {
			t.Fatalf("a refused Act(%s) must not change state or history", v)
		}
	}
}

// TestActIsDoubleTapSafe: a second identical tap changes nothing.
func TestActIsDoubleTapSafe(t *testing.T) {
	c := newPrepared(t)
	key := c.IdempotencyKey()
	if err := c.Act(VerbBless, "approver", "web", "", baseTime); err != nil {
		t.Fatalf("first Act(bless): %v", err)
	}
	events := len(c.Events())

	err := c.Act(VerbBless, "approver", "web", "", baseTime)
	if !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("double-tap Act(bless) = %v, want ErrIllegalTransition", err)
	}
	if c.State() != Blessed {
		t.Fatalf("double-tap must leave state blessed, got %q", c.State())
	}
	if len(c.Events()) != events {
		t.Fatalf("double-tap appended an event: %d -> %d", events, len(c.Events()))
	}
	if c.IdempotencyKey() != key {
		t.Fatalf("double-tap changed the idempotency key")
	}
}

// TestExpiredCardCannotFire: from the expiry on, a card cannot be approved, by a
// person or by silence.
func TestExpiredCardCannotFire(t *testing.T) {
	expiry := baseTime.Add(time.Hour)

	c, err := NewWithExpiry("REQ-EXP", "purchase.payment", baseTime, expiry)
	if err != nil {
		t.Fatalf("NewWithExpiry: %v", err)
	}
	if !c.ExpiresAt().Equal(expiry) {
		t.Fatalf("ExpiresAt = %v, want %v", c.ExpiresAt(), expiry)
	}
	if err := c.Bless("approver", expiry); !errors.Is(err, ErrExpired) {
		t.Fatalf("Bless at the expiry instant = %v, want ErrExpired", err)
	}
	if c.State() != Prepared || len(c.Events()) != 1 {
		t.Fatalf("a refused Bless must not change state or history")
	}
	if err := c.lapse("payment-small", time.Minute, expiry.Add(time.Minute)); !errors.Is(err, ErrExpired) {
		t.Fatalf("lapse past expiry = %v, want ErrExpired", err)
	}
	if err := c.Act(VerbBless, "approver", "web", "", expiry.Add(time.Minute)); !errors.Is(err, ErrExpired) {
		t.Fatalf("Act(bless) past expiry = %v, want ErrExpired", err)
	}
	// Rejecting an expired card is still possible.
	if err := c.Reject("approver", "stale", expiry.Add(time.Minute)); err != nil {
		t.Fatalf("Reject on an expired card must stay legal: %v", err)
	}
}

// TestExpiryGuardsBeginExecute: a card approved in time but expired by the end of
// the grace window does not run.
func TestExpiryGuardsBeginExecute(t *testing.T) {
	expiry := baseTime.Add(30 * time.Second) // inside the grace window
	c, err := NewWithExpiry("REQ-EXP2", "purchase.payment", baseTime, expiry)
	if err != nil {
		t.Fatalf("NewWithExpiry: %v", err)
	}
	if err := c.Bless("approver", baseTime); err != nil {
		t.Fatalf("Bless before expiry: %v", err)
	}
	if err := c.BeginExecute(baseTime.Add(61 * time.Second)); !errors.Is(err, ErrExpired) {
		t.Fatalf("BeginExecute past expiry = %v, want ErrExpired", err)
	}
	if c.State() != Blessed {
		t.Fatalf("refused BeginExecute must not change state, got %q", c.State())
	}
}

// TestUnexpiredAndZeroExpiryFireNormally: before its expiry a card works as usual,
// and a zero expiry means never.
func TestUnexpiredAndZeroExpiryFireNormally(t *testing.T) {
	c, err := NewWithExpiry("REQ-OK", "purchase.payment", baseTime, baseTime.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("NewWithExpiry: %v", err)
	}
	if err := c.Bless("approver", baseTime); err != nil {
		t.Fatalf("Bless before expiry: %v", err)
	}
	if err := c.BeginExecute(baseTime.Add(61 * time.Second)); err != nil {
		t.Fatalf("BeginExecute before expiry: %v", err)
	}

	// A card from New never expires.
	c2 := newPrepared(t)
	if !c2.ExpiresAt().IsZero() {
		t.Fatalf("New card must carry a zero expiry, got %v", c2.ExpiresAt())
	}
	if err := c2.Bless("approver", baseTime.AddDate(10, 0, 0)); err != nil {
		t.Fatalf("a zero-expiry card must never expire: %v", err)
	}
}

// TestReplayKeepsTheExpiry: the expiry is part of the history, so a rebuilt card
// expires when the first one did.
func TestReplayKeepsTheExpiry(t *testing.T) {
	expiry := baseTime.Add(time.Hour)
	orig, err := NewWithExpiry("REQ-R", "purchase.payment", baseTime, expiry)
	if err != nil {
		t.Fatalf("NewWithExpiry: %v", err)
	}
	r, err := Replay(orig.ID(), orig.Kind(), orig.Events())
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if !r.ExpiresAt().Equal(expiry) {
		t.Fatalf("replayed ExpiresAt = %v, want %v", r.ExpiresAt(), expiry)
	}
	if err := r.Bless("approver", expiry.Add(time.Minute)); !errors.Is(err, ErrExpired) {
		t.Fatalf("replayed expired card Bless = %v, want ErrExpired", err)
	}
}
