package card

import (
	"errors"
	"testing"
	"time"
)

// at returns baseTime plus an offset.
func at(d time.Duration) time.Time { return baseTime.Add(d) }

// ev builds one stored event at an offset from baseTime.
func ev(seq int, typ EventType, offset time.Duration, actor, note string) Event {
	return Event{Seq: seq, Type: typ, At: at(offset), Actor: actor, Note: note}
}

// step is one thing that happens to a card.
type step func(c *Card) error

func bless(c *Card) error  { return c.Act(VerbBless, "approver", "web", "", at(0)) }
func hold(c *Card) error   { return c.Act(VerbHold, "approver", "web", "why?", at(0)) }
func answer(c *Card) error { return c.Act(VerbAnswer, "assistant", "web", "because", at(0)) }
func reject(c *Card) error { return c.Act(VerbReject, "approver", "web", "duplicate", at(0)) }
func begin(c *Card) error  { return c.BeginExecute(at(GraceWindow)) }
func fail(c *Card) error   { return c.Fail("timeout", at(2*time.Minute)) }
func retry(c *Card) error  { return c.Retry(at(3 * time.Minute)) }
func giveUp(c *Card) error { _, err := c.FailPermanent(at(4 * time.Minute)); return err }
func differ(c *Card) error {
	_, err := c.ReadBackMismatch("amount differs", at(4*time.Minute))
	return err
}
func auto(c *Card) error { return c.autoApprove("refund-small", at(0)) }

// after returns a new card, expiring in a day, that has been through the steps.
func after(t *testing.T, steps ...step) *Card {
	t.Helper()
	c, err := NewWithExpiry("REQ-1", "refund", at(0), at(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range steps {
		if err := s(c); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	return c
}

// everyState has one way to reach each state.
var everyState = map[State][]step{
	Prepared:        nil,
	Held:            {hold},
	Rejected:        {reject},
	Blessed:         {bless},
	Executing:       {bless, begin},
	Executed:        {bless, begin, (*Card).MarkExecuted},
	Verified:        {bless, begin, (*Card).MarkExecuted, (*Card).Verify},
	Settled:         {bless, begin, (*Card).MarkExecuted, (*Card).Verify, (*Card).Settle},
	Failed:          {bless, begin, fail},
	FailedPermanent: {bless, begin, fail, giveUp},
	Mismatch:        {bless, begin, (*Card).MarkExecuted, differ},
}

// TestOnlyAPreparedCardIsApprovedWithoutAPerson tries silence and autoApprove in
// every state.
func TestOnlyAPreparedCardIsApprovedWithoutAPerson(t *testing.T) {
	for state, steps := range everyState {
		for name, approve := range map[string]step{
			"silence": func(c *Card) error { return c.lapse("refund-small", time.Hour, at(time.Hour)) },
			"auto":    func(c *Card) error { return c.autoApprove("refund-small", at(time.Hour)) },
		} {
			c := after(t, steps...)
			before := len(c.Events())
			if c.State() != state {
				t.Fatalf("the steps lead to %q, not %q", c.State(), state)
			}
			err := approve(c)
			if state == Prepared {
				if err != nil {
					t.Errorf("%s on a prepared card: %v", name, err)
				}
				continue
			}
			if !errors.Is(err, ErrIllegalTransition) || len(c.Events()) != before {
				t.Errorf("%s on a %s card = %v with %d new events, want ErrIllegalTransition and none", name, state, err, len(c.Events())-before)
			}
		}
	}
}

// TestAHeldCardNeedsAPerson: an agent can answer a question, but its answer does
// not make the person's objection go away.
func TestAHeldCardNeedsAPerson(t *testing.T) {
	c := after(t, hold, answer)
	reloaded, err := Replay(c.ID(), c.Kind(), c.Events())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*Card{"live": c, "reloaded": reloaded} {
		if err := c.lapse("refund-small", time.Hour, at(2*time.Hour)); !errors.Is(err, ErrIllegalTransition) {
			t.Errorf("%s: silence after a hold = %v, want ErrIllegalTransition", name, err)
		}
		if err := c.autoApprove("refund-small", at(2*time.Hour)); !errors.Is(err, ErrIllegalTransition) {
			t.Errorf("%s: auto-approve after a hold = %v, want ErrIllegalTransition", name, err)
		}
		if err := c.Bless("approver", at(2*time.Hour)); err != nil {
			t.Errorf("%s: a person must still be able to approve: %v", name, err)
		}
	}
	for actor, note := range map[string]string{ActorSilence: "1h0m0s refund-small", ActorAuto: "refund-small"} {
		stored := append(after(t, hold, answer).Events(), ev(3, EvtBlessed, 2*time.Hour, actor, note))
		if _, err := Replay("REQ-1", "refund", stored); !errors.Is(err, ErrIllegalTransition) {
			t.Errorf("replay of %s after a hold = %v, want ErrIllegalTransition", actor, err)
		}
	}
}

// TestSilenceWaitsForTheWindow: the card knows when it was created, so silence
// cannot approve it early, and the history shows which window and line applied.
func TestSilenceWaitsForTheWindow(t *testing.T) {
	c := after(t)
	if err := c.lapse("refund-small", time.Hour, at(time.Hour-1)); err == nil {
		t.Fatal("approved before the window had passed")
	}
	if err := c.lapse("refund-small", 0, at(time.Hour)); err == nil {
		t.Fatal("approved with no window")
	}
	if err := c.lapse(" ", time.Hour, at(time.Hour)); err == nil {
		t.Fatal("approved without naming a policy line")
	}
	if err := c.lapse("refund-small", time.Hour, at(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if e := c.Events()[1]; e.Actor != "silent-assent" || e.Note != "1h0m0s refund-small" {
		t.Fatalf("got %+v, want the window and the line in the note", e)
	}
}

// TestAutoApproveRecordsTheLine: nobody approved, so the history says what did.
func TestAutoApproveRecordsTheLine(t *testing.T) {
	c := after(t)
	if err := c.autoApprove("", at(0)); err == nil {
		t.Fatal("approved without naming a policy line")
	}
	if err := auto(c); err != nil {
		t.Fatal(err)
	}
	if e := c.Events()[1]; e.Actor != "auto" || e.Note != "refund-small" {
		t.Fatalf("got %+v, want actor auto and the line in the note", e)
	}
	if err := c.BeginExecute(at(GraceWindow - 1)); err == nil {
		t.Fatal("the grace window applies to an automatic approval too")
	}
}

// TestReplayRejectsImpossibleHistories: a history the card's own methods could
// not have written is refused. Otherwise an edited or damaged store could present
// an action that nobody approved as finished.
func TestReplayRejectsImpossibleHistories(t *testing.T) {
	created := ev(0, EvtCreated, 0, "", "")
	expiring := created
	expiring.ExpiresAt = at(time.Hour)
	approved := ev(1, EvtBlessed, 0, "approver", "")
	executing := ev(2, EvtExecuting, time.Minute, "", "")
	with := func(e Event, change func(*Event)) Event { change(&e); return e }
	for name, events := range map[string][]Event{
		"created then settled":                   {created, ev(1, EvtSettled, 0, "", "")},
		"executed without approval":              {created, ev(1, EvtExecuting, time.Hour, "", "")},
		"approved twice":                         {created, approved, ev(2, EvtBlessed, 0, "approver", "")},
		"created twice":                          {created, ev(1, EvtCreated, 0, "", "")},
		"unknown event":                          {created, ev(1, "teleported", 0, "", "")},
		"approved after a rejection":             {created, ev(1, EvtRejected, 0, "approver", "no"), ev(2, EvtBlessed, 0, "approver", "")},
		"silence after a rejection":              {created, ev(1, EvtRejected, 0, "approver", "no"), ev(2, EvtBlessed, time.Hour, ActorSilence, "1h0m0s line")},
		"missing sequence":                       {created, ev(2, EvtBlessed, 0, "approver", "")},
		"first sequence is not zero":             {ev(5, EvtCreated, 0, "", "")},
		"created with no time":                   {{Type: EvtCreated}},
		"expiry before creation":                 {with(created, func(e *Event) { e.ExpiresAt = at(-time.Hour) })},
		"executed inside the grace window":       {created, approved, ev(2, EvtExecuting, 59*time.Second, "", "")},
		"approved with no time":                  {created, {Seq: 1, Type: EvtBlessed, Actor: "approver"}},
		"approved by nobody":                     {created, ev(1, EvtBlessed, 0, "", "")},
		"rejected without a reason":              {created, ev(1, EvtRejected, 0, "approver", "")},
		"held without a question":                {created, ev(1, EvtHeld, 0, "approver", "")},
		"answered without an answer":             {created, ev(1, EvtHeld, 0, "approver", "why?"), ev(2, EvtAnswered, 0, "assistant", "")},
		"approved at the expiry":                 {expiring, ev(1, EvtBlessed, time.Hour, "approver", "")},
		"silence after the expiry":               {expiring, ev(1, EvtBlessed, 2*time.Hour, ActorSilence, "1h0m0s line")},
		"executed after the expiry":              {expiring, approved, ev(2, EvtExecuting, 2*time.Hour, "", "")},
		"silence before the window passed":       {created, ev(1, EvtBlessed, time.Minute, ActorSilence, "1h0m0s line")},
		"silence with no window":                 {created, ev(1, EvtBlessed, time.Hour, ActorSilence, "lapse")},
		"mismatch without executing":             {created, approved, ev(2, EvtMismatch, time.Hour, "", "x")},
		"permanent failure too early":            {created, approved, ev(2, EvtFailedPermanent, time.Hour, "", "")},
		"time goes back":                         {created, ev(1, EvtBlessed, -time.Hour, "approver", "")},
		"changed time on a step that takes none": {created, approved, executing, ev(3, EvtExecuted, time.Hour, "", "")},
		"no time on a step that takes none":      {created, approved, executing, {Seq: 3, Type: EvtExecuted}},
		"note on an approval":                    {created, with(approved, func(e *Event) { e.Note = "approved for 5000" })},
		"actor on a host step":                   {created, approved, with(executing, func(e *Event) { e.Actor = "bob" })},
		"surface on a host step":                 {created, approved, with(executing, func(e *Event) { e.Surface = "web" })},
		"expiry on a later event":                {created, with(approved, func(e *Event) { e.ExpiresAt = at(time.Hour) })},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := Replay("REQ-1", "refund", events); err == nil {
				t.Fatalf("accepted, landing in state %q", got.State())
			}
		})
	}
}

// TestReplayAcceptsEveryRealHistory takes cards down every branch and checks,
// after each step, that replay gives back the same state and events. Strict must
// not mean broken.
func TestReplayAcceptsEveryRealHistory(t *testing.T) {
	lapse := func(c *Card) error { return c.lapse("refund-small", time.Second, at(time.Second)) }
	beginLater := func(c *Card) error { return c.BeginExecute(at(GraceWindow + time.Second)) }
	paths := map[string][]step{
		"held first": {hold, answer, bless, begin, (*Card).MarkExecuted, (*Card).Verify, (*Card).Settle},
		"silence":    {lapse, beginLater, fail, retry, (*Card).MarkExecuted},
		"auto":       {auto, begin, (*Card).MarkExecuted},
	}
	for state, steps := range everyState {
		paths[string(state)] = steps
	}
	for name, steps := range paths {
		t.Run(name, func(t *testing.T) {
			for n := 0; n <= len(steps); n++ {
				c := after(t, steps[:n]...)
				r, err := Replay(c.ID(), c.Kind(), c.Events())
				if err != nil {
					t.Fatalf("replay after %d steps: %v", n, err)
				}
				if r.State() != c.State() || !r.ExpiresAt().Equal(c.ExpiresAt()) {
					t.Fatalf("after %d steps replay is %q, card is %q", n, r.State(), c.State())
				}
				got, want := r.Events(), c.Events()
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("event %d changed in replay: got %+v, want %+v", i, got[i], want[i])
					}
				}
			}
		})
	}
}

// TestReplayAcceptsHostNotesOnTheCreatedEvent: the host may add its own facts there.
func TestReplayAcceptsHostNotesOnTheCreatedEvent(t *testing.T) {
	events := after(t, bless).Events()
	events[0].Actor, events[0].Surface, events[0].Note = "refund-agent", "mail", "policy-facts:money.refund|400"
	r, err := Replay("REQ-1", "refund", events)
	if err != nil {
		t.Fatal(err)
	}
	if r.Events()[0] != events[0] {
		t.Fatalf("got %+v, want %+v", r.Events()[0], events[0])
	}
}

// TestAlertCanBeReplayed: an alert card is stored and loaded like any other.
func TestAlertCanBeReplayed(t *testing.T) {
	alert, err := after(t, bless, begin, fail).FailPermanent(at(4 * time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Replay(alert.ID(), alert.Kind(), alert.Events()); err != nil {
		t.Fatal(err)
	}
}

// TestStepsCheckTheTime: no step accepts a missing time, or one before the last
// event. The last event's own time is fine.
func TestStepsCheckTheTime(t *testing.T) {
	for name, tc := range map[string]struct {
		setup []step
		last  time.Duration // when the setup ends
		do    func(c *Card, at time.Time) error
	}{
		"bless":          {nil, 0, func(c *Card, at time.Time) error { return c.Bless("approver", at) }},
		"act":            {nil, 0, func(c *Card, at time.Time) error { return c.Act(VerbBless, "approver", "web", "", at) }},
		"auto-approve":   {nil, 0, func(c *Card, at time.Time) error { return c.autoApprove("line", at) }},
		"hold":           {nil, 0, func(c *Card, at time.Time) error { return c.Hold("approver", "why?", at) }},
		"reject":         {nil, 0, func(c *Card, at time.Time) error { return c.Reject("approver", "no", at) }},
		"answer":         {[]step{hold}, 0, func(c *Card, at time.Time) error { return c.Answer("assistant", "because", at) }},
		"fail":           {[]step{bless, begin}, GraceWindow, func(c *Card, at time.Time) error { return c.Fail("timeout", at) }},
		"retry":          {[]step{bless, begin, fail}, 2 * time.Minute, (*Card).Retry},
		"fail-permanent": {[]step{bless, begin, fail}, 2 * time.Minute, func(c *Card, at time.Time) error { _, err := c.FailPermanent(at); return err }},
		"mismatch": {[]step{bless, begin, (*Card).MarkExecuted}, GraceWindow, func(c *Card, at time.Time) error {
			_, err := c.ReadBackMismatch("amount differs", at)
			return err
		}},
	} {
		c := after(t, tc.setup...)
		state, events := c.State(), len(c.Events())
		if err := tc.do(c, time.Time{}); !errors.Is(err, ErrTimeRequired) {
			t.Errorf("%s with no time = %v, want ErrTimeRequired", name, err)
		}
		if err := tc.do(c, at(tc.last-1)); !errors.Is(err, ErrTimeBackwards) {
			t.Errorf("%s before the last event = %v, want ErrTimeBackwards", name, err)
		}
		if c.State() != state || len(c.Events()) != events {
			t.Errorf("%s changed the card although it was refused", name)
		}
		if err := tc.do(c, at(tc.last)); err != nil {
			t.Errorf("%s at the time of the last event: %v", name, err)
		}
	}

	// These two cannot succeed at the time of the last event, because they wait.
	for name, do := range map[string]func(at time.Time) error{
		"begin-execute": after(t, bless).BeginExecute,
		"silence":       func(at time.Time) error { return after(t).lapse("line", time.Hour, at) },
	} {
		if err := do(time.Time{}); !errors.Is(err, ErrTimeRequired) {
			t.Errorf("%s with no time = %v, want ErrTimeRequired", name, err)
		}
		if err := do(at(-1)); !errors.Is(err, ErrTimeBackwards) {
			t.Errorf("%s before the last event = %v, want ErrTimeBackwards", name, err)
		}
	}
}

// TestNewChecksItsTimes: a card has a creation time, and expires after it. This
// also catches the two times given in the wrong order.
func TestNewChecksItsTimes(t *testing.T) {
	if _, err := New("REQ-1", "refund", time.Time{}); !errors.Is(err, ErrTimeRequired) {
		t.Errorf("New with no time = %v, want ErrTimeRequired", err)
	}
	for _, expiry := range []time.Duration{0, -time.Hour} {
		if _, err := NewWithExpiry("REQ-1", "refund", at(0), at(expiry)); err == nil {
			t.Errorf("accepted an expiry %v after creation", expiry)
		}
	}
}

// TestNamesAndTextsAreRequired: a space is not a name, a reason, or an answer, and
// a person cannot act under a name that means "no person".
func TestNamesAndTextsAreRequired(t *testing.T) {
	for _, id := range []string{"", "  "} {
		if _, err := New(id, "refund", at(0)); err == nil {
			t.Errorf("New accepted the id %q", id)
		}
		if _, err := New("REQ-1", id, at(0)); err == nil {
			t.Errorf("New accepted the kind %q", id)
		}
	}
	for _, actor := range []string{"", "  ", ActorSilence, ActorAuto, ActorSystem} {
		for name, err := range map[string]error{
			"bless":  after(t).Bless(actor, at(0)),
			"hold":   after(t).Hold(actor, "why?", at(0)),
			"reject": after(t).Reject(actor, "no", at(0)),
			"answer": after(t, hold).Answer(actor, "because", at(0)),
		} {
			if err == nil {
				t.Errorf("%s accepted the actor %q", name, actor)
			}
		}
	}
	for _, text := range []string{"", "  "} {
		for name, err := range map[string]error{
			"hold":   after(t).Hold("approver", text, at(0)),
			"reject": after(t).Reject("approver", text, at(0)),
			"answer": after(t, hold).Answer("assistant", text, at(0)),
		} {
			if err == nil {
				t.Errorf("%s accepted the text %q", name, text)
			}
		}
	}
}

// TestTheAnswerIsKept: the history holds the answer and who gave it.
func TestTheAnswerIsKept(t *testing.T) {
	c := after(t, hold, answer)
	if e := c.Events()[2]; e.Actor != "assistant" || e.Note != "because" || e.Surface != "web" {
		t.Fatalf("got %+v, want the assistant's answer from the web", e)
	}
}

// TestApprovalTakesNoNote: a condition typed with an approval would be lost, so it
// is refused.
func TestApprovalTakesNoNote(t *testing.T) {
	c := after(t)
	if err := c.Act(VerbBless, "approver", "web", "only if under 50", at(0)); err == nil {
		t.Fatal("accepted a note that nothing would follow")
	}
	if c.State() != Prepared {
		t.Fatalf("the refused approval left the card %q", c.State())
	}
}

// TestExpiredCardCannotRetry: a retry sends the write again, so it needs a fresh
// card like the first attempt. The card can still be failed for good, which raises
// an alert for a person.
func TestExpiredCardCannotRetry(t *testing.T) {
	c := after(t, bless, begin, fail)
	if err := c.Retry(at(24 * time.Hour)); !errors.Is(err, ErrExpired) {
		t.Fatalf("Retry at the expiry = %v, want ErrExpired", err)
	}
	if _, err := c.FailPermanent(at(24 * time.Hour)); err != nil {
		t.Fatalf("FailPermanent must stay possible: %v", err)
	}
}

// TestActionCardText: required texts are not blank, and the title is one line.
func TestActionCardText(t *testing.T) {
	for name, change := range map[string]func(a *ActionCard){
		"two-line title":  func(a *ActionCard) { a.Title = "Refund 40\nto order 7" },
		"return in title": func(a *ActionCard) { a.Title = "Refund 40\r" },
		"blank title":     func(a *ActionCard) { a.Title = " " },
		"blank id":        func(a *ActionCard) { a.ID = " " },
		"blank issuer":    func(a *ActionCard) { a.Audit.By = " " },
	} {
		a := canonicalActionCard()
		change(&a)
		if err := a.Validate(); !errors.Is(err, ErrInvalidActionCard) {
			t.Errorf("%s: got %v, want ErrInvalidActionCard", name, err)
		}
	}
}

// TestTheHistoryUsesTheWallClock: time.Now carries a second, hidden clock reading
// that is lost in storage. Comparing by it could accept a step that replay later
// refuses, so the card drops it.
func TestTheHistoryUsesTheWallClock(t *testing.T) {
	c, err := NewWithExpiry("REQ-1", "refund", time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Bless("approver", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, e := range c.Events() {
		if e.At != e.At.Round(0) || e.ExpiresAt != e.ExpiresAt.Round(0) {
			t.Errorf("event %d keeps the hidden clock reading: %v, %v", e.Seq, e.At, e.ExpiresAt)
		}
	}
}

// TestTheGraceWindowStartsAtTheApproval: a card may wait a long time for its
// approval. The 60 seconds count from the approval, not from the creation.
func TestTheGraceWindowStartsAtTheApproval(t *testing.T) {
	live := after(t)
	if err := live.Bless("approver", at(time.Hour)); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Replay(live.ID(), live.Kind(), live.Events())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*Card{"live": live, "reloaded": reloaded} {
		if err := c.BeginExecute(at(time.Hour + 59*time.Second)); err == nil {
			t.Errorf("%s: began 59 seconds after the approval", name)
			continue
		}
		if err := c.BeginExecute(at(time.Hour + 60*time.Second)); err != nil {
			t.Errorf("%s: 60 seconds after the approval: %v", name, err)
		}
	}
	early := ev(2, EvtExecuting, time.Hour+59*time.Second, "", "")
	if _, err := Replay("REQ-1", "refund", append(live.Events()[:2], early)); err == nil {
		t.Error("replay accepted a start 59 seconds after the approval")
	}
}

// TestReservedNames: a name that only looks different from a reserved one would
// mislead whoever reads the history.
func TestReservedNames(t *testing.T) {
	for _, actor := range []string{
		"system", "System", "AUTO", " auto ", "Silent-Assent", "auto\u200b", "\ufeffsystem",
		"sys\u00adtem", "au\u2060to", "auto\u3164", "auto\ufe0f", "auto\x00", "\u00a0auto", "\u200b", "\u2800",
	} {
		if err := after(t).Bless(actor, at(0)); err == nil {
			t.Errorf("Bless accepted the actor %q", actor)
		}
	}
	for _, actor := range []string{"maria", "autumn", "system-admin@example.com", "Otto", "سارا", "नेहा"} {
		c := after(t)
		if err := c.Bless(actor, at(0)); err != nil {
			t.Errorf("Bless refused the actor %q: %v", actor, err)
			continue
		}
		if got := c.Events()[1].Actor; got != actor {
			t.Errorf("the actor %q was stored as %q", actor, got)
		}
	}
}
