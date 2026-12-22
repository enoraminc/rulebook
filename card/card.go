// Package card is the state machine for one action that a software agent wants
// to take and a person may approve. A Card moves through a fixed set of states
// and records every step in an append-only history.
//
// The package never reads the clock. The caller passes the time in, so every
// step can be tested and replayed.
//
// Lifecycle ("bless" is the word used in code for an approval):
//
//	prepared ─(bless | silent-assent lapse | auto-approve)→ blessed ─(grace ≥60s)→ executing → executed → verified → settled
//	prepared ─(hold)→ held ─(answer)→ prepared
//	prepared ─(reject+reason)→ rejected [terminal]
//	executing ─(fail)→ failed ─(retry)→ executing
//	failed ─(fail-permanent)→ failed-permanent [terminal] (+alert)
//	executed ─(read-back mismatch)→ mismatch [terminal] (+alert)
//
// A Card does not perform the action, and it is not safe for concurrent use.
// The host application does the work, reports what happened, and stores the
// history.
package card

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/enoraminc/rulebook/internal/permit"
)

// GraceWindow is the least time between an approval and the start of execution.
// It gives the host time to stop a mistaken approval by not calling
// BeginExecute. The card itself has no "undo" step.
const GraceWindow = 60 * time.Second

// State is a card lifecycle state.
type State string

const (
	Prepared        State = "prepared"
	Held            State = "held"
	Rejected        State = "rejected"
	Blessed         State = "blessed"
	Executing       State = "executing"
	Executed        State = "executed"
	Verified        State = "verified"
	Settled         State = "settled"
	Failed          State = "failed"           // may be retried
	FailedPermanent State = "failed_permanent" // terminal, the host gave up
	Mismatch        State = "mismatch"         // terminal, the result was not as expected
)

// IsTerminal reports whether no further transitions are allowed from this state.
func (s State) IsTerminal() bool {
	switch s {
	case Rejected, Settled, FailedPermanent, Mismatch:
		return true
	default:
		return false
	}
}

// EventType names an entry in a card's history.
type EventType string

const (
	EvtCreated         EventType = "created"
	EvtBlessed         EventType = "blessed"
	EvtHeld            EventType = "held"
	EvtAnswered        EventType = "answered"
	EvtRejected        EventType = "rejected"
	EvtExecuting       EventType = "executing"
	EvtExecuted        EventType = "executed"
	EvtVerified        EventType = "verified"
	EvtSettled         EventType = "settled"
	EvtFailed          EventType = "failed"
	EvtRetried         EventType = "retried"
	EvtFailedPermanent EventType = "failed_permanent"
	EvtMismatch        EventType = "mismatch"
)

// Event is one entry in a card's history. Actor, At, and Surface say who acted,
// when, and from where (for example "web" or "voice"). Only Act sets Surface.
// Note holds the question, the answer, the reason, or for an approval without a
// person, the policy line that allowed it.
//
// MarkExecuted, Verify, and Settle take no time, so their events repeat the last
// time given.
type Event struct {
	Seq     int
	Type    EventType
	At      time.Time
	Actor   string
	Surface string
	Note    string
	// ExpiresAt is the card's expiry. Only the created event has it, and zero
	// means the card never expires.
	ExpiresAt time.Time
}

// ErrIllegalTransition is returned when a method is called from a state that
// does not permit it. Check for it with errors.Is.
var ErrIllegalTransition = errors.New("card: illegal transition")

// ErrExpired is returned when a step that leads to the action (bless,
// silent-assent lapse, auto-approve, begin-execute, or retry) is attempted at or past the
// card's expiry. Check for it with errors.Is.
var ErrExpired = errors.New("card: expired")

// ErrTimeRequired is returned when a step is given the zero time. A forgotten
// time would otherwise count as long ago and skip the grace window and expiry.
var ErrTimeRequired = errors.New("card: time required")

// ErrTimeBackwards is returned when a step is given a time before the card's
// last event. Going back in time would skip the grace window and expiry. Equal
// times are allowed. Check for it with errors.Is.
var ErrTimeBackwards = errors.New("card: time is before the last event")

// These actors mark steps that no person took. A person cannot use them.
//
// ActorSilence and ActorAuto mark an approval. Before the action of such a card
// is sent, by BeginExecute and again by each Retry, ask policy.Decide again.
const (
	ActorSilence = "silent-assent"
	ActorAuto    = "auto"
	ActorSystem  = "system" // created an alert card
)

// Card is an action prepared by an agent and waiting for a decision.
type Card struct {
	id        string
	kind      string
	state     State
	expiresAt time.Time // zero = never expires
	held      bool      // a person has held the card at least once
	blessed   time.Time
	lastAt    time.Time
	events    []Event
}

// New creates a card in the prepared state, with no expiry. Create it when it is
// shown to people: the veto window counts from at.
func New(id, kind string, at time.Time) (*Card, error) {
	return NewWithExpiry(id, kind, at, time.Time{})
}

// NewWithExpiry creates a card in the prepared state that expires at expiresAt.
// From that instant on it cannot be approved, begun, or retried. A zero
// expiresAt means the card never expires.
func NewWithExpiry(id, kind string, at, expiresAt time.Time) (*Card, error) {
	return create(id, kind, Event{Type: EvtCreated, At: at, ExpiresAt: expiresAt})
}

// create makes a card from its created event.
func create(id, kind string, e Event) (*Card, error) {
	if blank(id) {
		return nil, fmt.Errorf("card: id required")
	}
	if blank(kind) {
		return nil, fmt.Errorf("card: kind required")
	}
	if e.At.IsZero() {
		return nil, fmt.Errorf("%w: create", ErrTimeRequired)
	}
	if !e.ExpiresAt.IsZero() && !e.ExpiresAt.After(e.At) {
		return nil, fmt.Errorf("card: expiry %s is not after the creation time %s", e.ExpiresAt.Format(time.RFC3339), e.At.Format(time.RFC3339))
	}
	// Round(0) drops the hidden clock reading of time.Now, which storage loses.
	e.At, e.ExpiresAt = e.At.Round(0), e.ExpiresAt.Round(0)
	return &Card{id: id, kind: kind, state: Prepared, expiresAt: e.ExpiresAt, lastAt: e.At, events: []Event{e}}, nil
}

// Replay rebuilds a card from its stored history, expiry included, and leaves it
// ready to continue.
//
// It takes each stored event through the same method that would have produced
// it, and compares the result. A history those methods could not have written is
// refused: a missing or repeated step, a gap in Seq, a time that goes back, or a
// changed time, actor, or note on a step that fixes it. The created event may
// carry any actor, surface, and note, because the host may add them. Accepted
// events are kept exactly as stored.
//
// Store times at full precision, or round them before you pass them in. A
// history that is false but possible cannot be detected here: protecting the
// store is the host's job.
func Replay(id, kind string, events []Event) (*Card, error) {
	if len(events) == 0 || events[0].Type != EvtCreated || events[0].Seq != 0 {
		return nil, fmt.Errorf("card: replay needs a history beginning with the created event")
	}
	c, err := create(id, kind, events[0])
	if err != nil {
		return nil, err
	}
	for i, e := range events[1:] {
		if err := c.replay(e); err != nil {
			return nil, fmt.Errorf("card: replay event %d: %w", i+1, err)
		}
	}
	return c, nil
}

// replay takes one stored event and checks that the card would have written the
// same one.
func (c *Card) replay(e Event) error {
	if e.Seq != len(c.events) {
		return fmt.Errorf("sequence number is %d, want %d", e.Seq, len(c.events))
	}
	if err := c.apply(e); err != nil {
		return err
	}
	last := &c.events[len(c.events)-1]
	byPerson := last.Actor != "" && last.Actor != ActorSilence && last.Actor != ActorAuto
	switch {
	case !e.At.Equal(last.At):
		return fmt.Errorf("%q has the time %s, want %s", e.Type, e.At, last.At)
	case e.Actor != last.Actor || e.Note != last.Note:
		return fmt.Errorf("%q has actor %q and note %q, want %q and %q", e.Type, e.Actor, e.Note, last.Actor, last.Note)
	case e.Surface != "" && !byPerson:
		return fmt.Errorf("%q has a surface, but no person took this step", e.Type)
	case !e.ExpiresAt.IsZero():
		return fmt.Errorf("%q has an expiry, which only the created event may have", e.Type)
	}
	*last = e
	return nil
}

// apply calls the method that emits events of e's type.
func (c *Card) apply(e Event) error {
	switch e.Type {
	case EvtBlessed:
		switch e.Actor {
		case ActorSilence:
			window, line, _ := strings.Cut(e.Note, " ")
			d, err := time.ParseDuration(window)
			if err != nil {
				return fmt.Errorf("silent-assent approval does not record its veto window: %w", err)
			}
			return c.lapse(line, d, e.At)
		case ActorAuto:
			return c.autoApprove(e.Note, e.At)
		}
		return c.Bless(e.Actor, e.At)
	case EvtHeld:
		return c.Hold(e.Actor, e.Note, e.At)
	case EvtAnswered:
		return c.Answer(e.Actor, e.Note, e.At)
	case EvtRejected:
		return c.Reject(e.Actor, e.Note, e.At)
	case EvtExecuting:
		return c.BeginExecute(e.At)
	case EvtExecuted:
		return c.MarkExecuted()
	case EvtVerified:
		return c.Verify()
	case EvtSettled:
		return c.Settle()
	case EvtFailed:
		return c.Fail(e.Note, e.At)
	case EvtRetried:
		return c.Retry(e.At)
	case EvtFailedPermanent:
		_, err := c.FailPermanent(e.At)
		return err
	case EvtMismatch:
		_, err := c.ReadBackMismatch(e.Note, e.At)
		return err
	default: // a second created event, or a type this package does not know
		return fmt.Errorf("%w: event %q cannot follow state %q", ErrIllegalTransition, e.Type, c.state)
	}
}

// ID returns the card's id.
func (c *Card) ID() string { return c.id }

// Kind returns the type of action, as named by the host.
func (c *Card) Kind() string { return c.kind }

// State returns the current lifecycle state.
func (c *Card) State() State { return c.state }

// IdempotencyKey returns the key to send with the real write. It is the card id
// and never changes, so a retry carries the same key and a system that honours
// the key can refuse the duplicate.
func (c *Card) IdempotencyKey() string { return c.id }

// ExpiresAt returns the card's expiry instant; the zero time means the card
// never expires.
func (c *Card) ExpiresAt() time.Time { return c.expiresAt }

// expired reports whether the card is at or past its expiry at now.
func (c *Card) expired(now time.Time) bool {
	return !c.expiresAt.IsZero() && !now.Before(c.expiresAt)
}

// Events returns a copy of the history.
func (c *Card) Events() []Event {
	out := make([]Event, len(c.events))
	copy(out, c.events)
	return out
}

// append adds one event to the history. Every step goes through it.
func (c *Card) append(t EventType, at time.Time, actor, note string) {
	at = at.Round(0) // see create
	c.lastAt = at
	c.events = append(c.events, Event{Seq: len(c.events), Type: t, At: at, Actor: actor, Note: note})
}

// require refuses a step that the current state does not permit.
func (c *Card) require(s State, what string) error {
	if c.state != s {
		return fmt.Errorf("%w: %s requires %q, card is %q", ErrIllegalTransition, what, s, c.state)
	}
	return nil
}

// blank reports whether s has nothing to read in it.
func blank(s string) bool { return strings.TrimSpace(s) == "" }

// visible returns s without characters that do not show, and without space around
// it. It does not catch letters that look alike, such as a Cyrillic "a".
func visible(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\u2800' || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) {
			return -1
		}
		return r
	}, s))
}

// requireTime refuses a step with no time, or with a time before the last event.
func (c *Card) requireTime(what string, at time.Time) error {
	if at.IsZero() {
		return fmt.Errorf("%w: %s", ErrTimeRequired, what)
	}
	if at.Before(c.lastAt) {
		return fmt.Errorf("%w: %s at %s, last event at %s", ErrTimeBackwards, what, at.Format(time.RFC3339Nano), c.lastAt.Format(time.RFC3339Nano))
	}
	return nil
}

// requirePerson checks what every step by a person must record.
func (c *Card) requirePerson(what, actor string, at time.Time) error {
	name := visible(actor)
	if name == "" {
		return fmt.Errorf("card: %s requires an actor", what)
	}
	for _, reserved := range []string{ActorSilence, ActorAuto, ActorSystem} {
		if strings.EqualFold(name, reserved) {
			return fmt.Errorf("card: %s: the actor name %q is reserved", what, actor)
		}
	}
	return c.requireTime(what, at)
}

// requireFresh refuses a step that leads to the action if its time is wrong or
// the card has expired.
func (c *Card) requireFresh(what string, at time.Time) error {
	if err := c.requireTime(what, at); err != nil {
		return err
	}
	if c.expired(at) {
		return fmt.Errorf("%w: %s refused at %s (expired %s)", ErrExpired, what, at.Format(time.RFC3339), c.expiresAt.Format(time.RFC3339))
	}
	return nil
}

// Bless records a person's approval of a prepared card and starts the grace
// window. One call is one person. If a decision needs several people, the host
// counts them and calls Bless once they have agreed.
func (c *Card) Bless(actor string, at time.Time) error {
	if err := c.require(Prepared, "bless"); err != nil {
		return err
	}
	if err := c.requirePerson("bless", actor, at); err != nil {
		return err
	}
	if err := c.requireFresh("bless", at); err != nil {
		return err
	}
	c.bless(actor, "", at)
	return nil
}

// ApproveUnattended approves a prepared card with no person. Do not call it: use
// policy's Decision.Approve, which checks the decision first. Its argument comes
// from an internal package, so other modules cannot make a usable one.
func (c *Card) ApproveUnattended(p permit.Permit, at time.Time) error {
	line, silence, window := p.Terms()
	if silence {
		return c.lapse(line, window, at)
	}
	return c.autoApprove(line, at)
}

// lapse approves the card because nobody objected within the veto window, which
// counts from the card's creation.
func (c *Card) lapse(line string, window time.Duration, at time.Time) error {
	if err := c.requireUnattended("silent-assent lapse", line, at); err != nil {
		return err
	}
	if window <= 0 {
		return fmt.Errorf("card: silent-assent lapse requires a veto window")
	}
	if end := c.events[0].At.Add(window); at.Before(end) {
		return fmt.Errorf("card: veto window still open (%s remaining)", end.Sub(at))
	}
	c.bless(ActorSilence, window.String()+" "+line, at)
	return nil
}

// autoApprove approves the card because a policy line lets the action run with no
// approval of its own. The grace window still applies.
func (c *Card) autoApprove(line string, at time.Time) error {
	if err := c.requireUnattended("auto-approve", line, at); err != nil {
		return err
	}
	c.bless(ActorAuto, line, at)
	return nil
}

// requireUnattended checks what every approval without a person needs.
func (c *Card) requireUnattended(what, line string, at time.Time) error {
	if err := c.require(Prepared, what); err != nil {
		return err
	}
	if c.held {
		return fmt.Errorf("%w: %s: a person held this card, so a person must approve it", ErrIllegalTransition, what)
	}
	if blank(line) {
		return fmt.Errorf("card: %s requires the policy line that allows it", what)
	}
	return c.requireFresh(what, at)
}

// bless records an approval that has passed its checks.
func (c *Card) bless(actor, note string, at time.Time) {
	c.state = Blessed
	c.append(EvtBlessed, at, actor, note)
	c.blessed = c.lastAt
}

// Hold pauses a prepared card with a question. From then on only a person can
// approve the card, even after the question is answered.
func (c *Card) Hold(actor, question string, at time.Time) error {
	if err := c.require(Prepared, "hold"); err != nil {
		return err
	}
	if err := c.requirePerson("hold", actor, at); err != nil {
		return err
	}
	if blank(question) {
		return fmt.Errorf("card: hold requires a question")
	}
	c.state = Held
	c.held = true
	c.append(EvtHeld, at, actor, question)
	return nil
}

// Answer records the answer to the question and returns a held card to prepared.
func (c *Card) Answer(actor, answer string, at time.Time) error {
	if err := c.require(Held, "answer"); err != nil {
		return err
	}
	if err := c.requirePerson("answer", actor, at); err != nil {
		return err
	}
	if blank(answer) {
		return fmt.Errorf("card: answer requires a text")
	}
	c.state = Prepared
	c.append(EvtAnswered, at, actor, answer)
	return nil
}

// Reject rejects a prepared card with a required reason (terminal).
func (c *Card) Reject(actor, reason string, at time.Time) error {
	if err := c.require(Prepared, "reject"); err != nil {
		return err
	}
	if err := c.requirePerson("reject", actor, at); err != nil {
		return err
	}
	if blank(reason) {
		return fmt.Errorf("card: reject requires a reason")
	}
	c.state = Rejected
	c.append(EvtRejected, at, actor, reason)
	return nil
}

// BeginExecute moves a blessed card to executing. It refuses while the grace
// window is still open and once the card has expired.
//
// Store the executing event before the real write, and do the write only if the
// store accepted it. Two workers that loaded the same card both get nil here, and
// only the store can tell them apart.
func (c *Card) BeginExecute(now time.Time) error {
	if err := c.require(Blessed, "begin-execute"); err != nil {
		return err
	}
	if err := c.requireFresh("begin-execute", now); err != nil {
		return err
	}
	if end := c.blessed.Add(GraceWindow); now.Before(end) {
		return fmt.Errorf("card: grace window still open (%s remaining)", end.Sub(now))
	}
	c.state = Executing
	c.append(EvtExecuting, now, "", "")
	return nil
}

// MarkExecuted records that the write completed.
func (c *Card) MarkExecuted() error {
	if err := c.require(Executing, "mark-executed"); err != nil {
		return err
	}
	c.state = Executed
	c.append(EvtExecuted, c.lastAt, "", "")
	return nil
}

// Verify records that reading the result back confirmed it.
func (c *Card) Verify() error {
	if err := c.require(Executed, "verify"); err != nil {
		return err
	}
	c.state = Verified
	c.append(EvtVerified, c.lastAt, "", "")
	return nil
}

// Settle closes a verified card (terminal).
func (c *Card) Settle() error {
	if err := c.require(Verified, "settle"); err != nil {
		return err
	}
	c.state = Settled
	c.append(EvtSettled, c.lastAt, "", "")
	return nil
}

// Fail records a failed attempt. The card may be retried.
func (c *Card) Fail(reason string, at time.Time) error {
	if err := c.require(Executing, "fail"); err != nil {
		return err
	}
	if err := c.requireTime("fail", at); err != nil {
		return err
	}
	c.state = Failed
	c.append(EvtFailed, at, "", reason)
	return nil
}

// Retry starts execution again after a failed attempt, with the same
// idempotency key. It sends the write again, so an expired card refuses it. As
// with BeginExecute, store the event first and write only if that succeeded. If no
// person approved the card, ask policy.Decide again before each retry.
func (c *Card) Retry(at time.Time) error {
	if err := c.require(Failed, "retry"); err != nil {
		return err
	}
	if err := c.requireFresh("retry", at); err != nil {
		return err
	}
	c.state = Executing
	c.append(EvtRetried, at, "", "")
	return nil
}

// FailPermanent gives up on a failed card (terminal) and returns a new alert
// card for a person to pick up.
func (c *Card) FailPermanent(at time.Time) (*Card, error) {
	if err := c.require(Failed, "fail-permanent"); err != nil {
		return nil, err
	}
	if err := c.requireTime("fail-permanent", at); err != nil {
		return nil, err
	}
	c.state = FailedPermanent
	c.append(EvtFailedPermanent, at, "", "")
	return c.newAlert("repeated failure", at)
}

// ReadBackMismatch closes an executed card as a mismatch (terminal), because
// reading the result back showed something else. It returns a new alert card for
// a person to investigate.
func (c *Card) ReadBackMismatch(detail string, at time.Time) (*Card, error) {
	if err := c.require(Executed, "read-back mismatch"); err != nil {
		return nil, err
	}
	if err := c.requireTime("read-back mismatch", at); err != nil {
		return nil, err
	}
	c.state = Mismatch
	c.append(EvtMismatch, at, "", detail)
	return c.newAlert("mismatch: "+detail, at)
}

// newAlert returns a prepared card whose created event says why it exists and
// which card raised it. Both callers end in a terminal state, so one card raises
// at most one alert.
func (c *Card) newAlert(note string, at time.Time) (*Card, error) {
	return create(c.id+"-alert-1", "alert."+c.kind, Event{
		Type: EvtCreated, At: at, Actor: ActorSystem, Note: "from " + c.id + ": " + note,
	})
}
