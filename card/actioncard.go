package card

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ErrInvalidActionCard is returned by ActionCard.Validate. Check for it with
// errors.Is.
var ErrInvalidActionCard = errors.New("card: invalid action card")

// MaxFacts is the most facts a card may carry, so it can be read at a glance.
const MaxFacts = 3

// Severity says how urgent a card is. The list is fixed.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// AllSeverities returns every severity, mildest first.
func AllSeverities() []Severity {
	return []Severity{SeverityInfo, SeverityWarning, SeverityCritical}
}

// Audit says who issued the card, when, and for which surface. An empty surface
// means every surface.
type Audit struct {
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	Surface string    `json:"surface,omitempty"`
}

// ActionCard is the JSON form of a card, as shown to a person. The host builds
// it from a Card plus its own text. schema/card.schema.json and schema/card.ts
// describe the same shape, and tests compare all three.
type ActionCard struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"`
	Severity       Severity  `json:"severity"`
	Title          string    `json:"title"`           // one line
	Facts          []string  `json:"facts,omitempty"` // at most MaxFacts
	Verbs          []Verb    `json:"verbs"`           // from AllVerbs, no duplicates
	IdempotencyKey string    `json:"idempotencyKey"`
	ExpiresAt      time.Time `json:"expiresAt,omitzero"` // zero = never expires
	Audit          Audit     `json:"audit"`
	SpokenTwin     string    `json:"spokenTwin,omitempty"` // the card in one sentence, for a voice interface
}

// Validate checks that the required fields are present, the title is one line,
// the severity and verbs are known, no verb repeats, and there are at most
// MaxFacts facts. The error wraps ErrInvalidActionCard and names the problem.
//
// It checks a card built in Go. It cannot see a mistake in JSON that was already
// decoded: a misspelt or null expiresAt becomes a card that never expires. Check
// JSON from elsewhere against schema.CardSchemaJSON first.
func (a ActionCard) Validate() error {
	if blank(a.ID) {
		return fmt.Errorf("%w: id required", ErrInvalidActionCard)
	}
	if blank(a.Kind) {
		return fmt.Errorf("%w: %q has no kind", ErrInvalidActionCard, a.ID)
	}
	if !slices.Contains(AllSeverities(), a.Severity) {
		return fmt.Errorf("%w: %q has unknown severity %q", ErrInvalidActionCard, a.ID, a.Severity)
	}
	if blank(a.Title) {
		return fmt.Errorf("%w: %q has no title", ErrInvalidActionCard, a.ID)
	}
	if strings.ContainsAny(a.Title, "\r\n") {
		return fmt.Errorf("%w: %q has a title of more than one line", ErrInvalidActionCard, a.ID)
	}
	if len(a.Facts) > MaxFacts {
		return fmt.Errorf("%w: %q carries %d facts (max %d)", ErrInvalidActionCard, a.ID, len(a.Facts), MaxFacts)
	}
	if len(a.Verbs) == 0 {
		return fmt.Errorf("%w: %q offers no verbs", ErrInvalidActionCard, a.ID)
	}
	seen := map[Verb]bool{}
	for _, v := range a.Verbs {
		if !slices.Contains(AllVerbs(), v) {
			return fmt.Errorf("%w: %q offers unknown verb %q (known verbs: %v)", ErrInvalidActionCard, a.ID, v, AllVerbs())
		}
		if seen[v] {
			return fmt.Errorf("%w: %q repeats verb %q", ErrInvalidActionCard, a.ID, v)
		}
		seen[v] = true
	}
	if blank(a.IdempotencyKey) {
		return fmt.Errorf("%w: %q has no idempotency key", ErrInvalidActionCard, a.ID)
	}
	if blank(a.Audit.By) {
		return fmt.Errorf("%w: %q has no audit.by (who issued it)", ErrInvalidActionCard, a.ID)
	}
	if a.Audit.At.IsZero() {
		return fmt.Errorf("%w: %q has no audit.at (when it was issued)", ErrInvalidActionCard, a.ID)
	}
	return nil
}
