// Package eventlog keeps the history of many cards, separated by organization.
// It is the audit trail, and the past data that policy.Simulate reads.
//
// The log only grows: Append adds a card's next entry, and nothing changes or
// removes an entry. Reads return copies in a fixed order. NewMemLog keeps
// everything in memory and loses it when the process ends; for lasting storage,
// implement Log on a database.
//
// The log checks where an entry belongs and that none is missing. It does not
// check that the steps make sense for a card: card.Replay does that.
//
// Refusing a second entry with the same Seq is also what stops two workers from
// doing one action twice. Append a card's executing event first, and act only if
// Append returned nil. A Log on a database must keep this promise, for example
// with a unique key on scope, card, and Seq.
package eventlog

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/enoraminc/rulebook/card"
)

// Check for these with errors.Is.
var (
	// ErrOutOfOrder is returned when an entry skips a Seq, or when a card's
	// first entry is not Seq 0.
	ErrOutOfOrder = errors.New("eventlog: out of order")
	// ErrAlreadyExists is returned when the card already has an entry with that
	// Seq.
	ErrAlreadyExists = errors.New("eventlog: entry already exists")
	// ErrInvalidEntry is returned for a missing organization or card id.
	ErrInvalidEntry = errors.New("eventlog: invalid entry")
)

// Entry is a card.Event together with the organization and card it belongs to.
// Its Seq counts up from 0 for each card, with no gaps.
type Entry struct {
	Scope   Scope
	CardID  string
	Subject string // optional: the record the decision is about, such as an order id
	card.Event
}

// Log stores entries.
type Log interface {
	// Append adds e as the next entry for its card. It returns ErrAlreadyExists
	// if that Seq is stored and ErrOutOfOrder if it leaves a gap.
	Append(e Entry) error
	// Replay returns one card's entries by Seq. An unknown card gives an empty
	// result, not an error.
	Replay(scope Scope, cardID string) ([]Entry, error)
	// ReplayTenant returns every entry in scope, by CardID and then Seq.
	ReplayTenant(scope Scope) ([]Entry, error)
}

// memLog is the in-memory Log. Each stream is in Seq order, because Append
// accepts only the next Seq.
type memLog struct {
	mu      sync.Mutex
	streams map[streamKey][]Entry
}

type streamKey struct {
	scope  Scope
	cardID string
}

// NewMemLog creates an empty in-memory log. It is safe for concurrent use.
func NewMemLog() Log {
	return &memLog{streams: map[streamKey][]Entry{}}
}

func (l *memLog) Append(e Entry) error {
	if !e.Scope.Valid() {
		return fmt.Errorf("%w: no organization", ErrInvalidEntry)
	}
	if strings.TrimSpace(e.CardID) == "" {
		return fmt.Errorf("%w: no card id", ErrInvalidEntry)
	}
	if e.Seq < 0 {
		return fmt.Errorf("%w: %s#%d has a negative Seq", ErrOutOfOrder, e.CardID, e.Seq)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	k := streamKey{scope: e.Scope, cardID: e.CardID}
	next := len(l.streams[k])
	if e.Seq < next {
		return fmt.Errorf("%w: %s#%d", ErrAlreadyExists, e.CardID, e.Seq)
	}
	if e.Seq > next {
		return fmt.Errorf("%w: %s next Seq is %d, got %d", ErrOutOfOrder, e.CardID, next, e.Seq)
	}
	l.streams[k] = append(l.streams[k], e)
	return nil
}

func (l *memLog) Replay(scope Scope, cardID string) ([]Entry, error) {
	if !scope.Valid() {
		return nil, fmt.Errorf("%w: no organization", ErrInvalidEntry)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Entry{}, l.streams[streamKey{scope: scope, cardID: cardID}]...), nil
}

func (l *memLog) ReplayTenant(scope Scope) ([]Entry, error) {
	if !scope.Valid() {
		return nil, fmt.Errorf("%w: no organization", ErrInvalidEntry)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []Entry{}
	for k, stream := range l.streams {
		if k.scope == scope {
			out = append(out, stream...)
		}
	}
	slices.SortFunc(out, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.CardID, b.CardID), cmp.Compare(a.Seq, b.Seq))
	})
	return out, nil
}
