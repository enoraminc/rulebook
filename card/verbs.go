package card

import (
	"fmt"
	"time"
)

// Verb is something a person can do to a card. The list is fixed. Steps that
// the host reports (execute, verify, settle, fail, retry) are not verbs.
type Verb string

const (
	// VerbBless approves the card and starts the grace window.
	VerbBless Verb = "bless"
	// VerbHold pauses the card; the note is the question.
	VerbHold Verb = "hold"
	// VerbReject declines the card; the note is the required reason.
	VerbReject Verb = "reject"
	// VerbAnswer returns a held card to prepared; the note is the answer.
	VerbAnswer Verb = "answer"
)

// AllVerbs returns every verb, in display order.
func AllVerbs() []Verb {
	return []Verb{VerbBless, VerbHold, VerbReject, VerbAnswer}
}

// AllowedVerbs returns what a person may do to the card at now, in AllVerbs
// order. A prepared card offers bless, hold, and reject. Once it has expired it
// offers only hold and reject, which cannot lead to the action. A held card
// offers answer. In every other state there is nothing for a person to do.
func (c *Card) AllowedVerbs(now time.Time) []Verb {
	switch c.state {
	case Prepared:
		if c.expired(now) {
			return []Verb{VerbHold, VerbReject}
		}
		return []Verb{VerbBless, VerbHold, VerbReject}
	case Held:
		return []Verb{VerbAnswer}
	default:
		return []Verb{}
	}
}

// Act performs one verb for a person and records who, when, and from which
// surface. An unknown verb is refused. The note is hold's question, answer's
// answer, or reject's reason. Bless takes no note: a condition on an approval
// would be stored but not followed, so hold or reject instead.
//
// A second identical tap changes nothing: the card has already moved on, so Act
// returns ErrIllegalTransition and records no event.
//
// Act trusts the actor it is given. The host must authenticate the person and
// check that they may decide.
func (c *Card) Act(v Verb, actor, surface, note string, at time.Time) error {
	var err error
	switch v {
	case VerbBless:
		if note != "" {
			return fmt.Errorf("card: bless takes no note")
		}
		err = c.Bless(actor, at)
	case VerbHold:
		err = c.Hold(actor, note, at)
	case VerbReject:
		err = c.Reject(actor, note, at)
	case VerbAnswer:
		err = c.Answer(actor, note, at)
	default:
		err = fmt.Errorf("card: unknown verb %q (known verbs: %v)", v, AllVerbs())
	}
	if err != nil {
		return err
	}

	// Complete the event that the verb just added.
	c.events[len(c.events)-1].Surface = surface
	return nil
}
