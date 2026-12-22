// Package policy decides who must agree before an agent's action may run.
//
// A Canon is one organization's set of policy Lines. Each Line pairs a plain
// sentence for people with a Rule for the machine. Decide takes a domain (such
// as "money.refund"), an amount, and how far the agent is trusted, and returns
// how the action must be approved. Simulate runs a proposed Canon against past
// cards, so a bad line can be caught before it is used.
//
// Three rules hold whatever the lines say:
//   - If no line matches, a person decides.
//   - An action runs unattended only if both the line and the agent's Level
//     allow it. At LevelObserve and LevelPropose nothing does.
//   - Where DisableSilentAssent is in force, nothing runs unattended.
//
// The package never reads the clock, so the same input gives the same answer.
package policy

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/enoraminc/rulebook/card"
	"github.com/enoraminc/rulebook/eventlog"
	"github.com/enoraminc/rulebook/internal/permit"
)

// ErrInvalidLine is returned by Validate, Add, and Restore for a line that
// breaks a rule. Check for it with errors.Is.
var ErrInvalidLine = errors.New("policy: invalid line")

// ErrInvalidPattern is returned by DisableSilentAssent and Restore for a pattern
// that is not a domain, a domain followed by ".*", or "*". Check for it with
// errors.Is.
var ErrInvalidPattern = errors.New("policy: invalid domain pattern")

// Level is how far an agent is trusted with a type of action. The host decides
// the level and passes it to Decide.
type Level int

const (
	// LevelObserve is for watching only. Decide never allows an action to run
	// unattended, and the host should not run approved ones either.
	LevelObserve Level = iota
	// LevelPropose: every action needs a person's approval.
	LevelPropose
	// LevelSilentAssent: SilentAssent lines may run if nobody objects in time.
	// Auto lines still need approval.
	LevelSilentAssent
	// LevelAuto: SilentAssent and Auto lines may both run unattended.
	LevelAuto
)

// Mode is the kind of approval an action needs.
type Mode string

const (
	// Propose: one person must approve.
	Propose Mode = "propose"
	// SilentAssent: the action runs unless a person objects within the veto window.
	SilentAssent Mode = "silent_assent"
	// Deliberate: several people must agree. This package states how many and in
	// which roles; the host collects and counts the approvals.
	Deliberate Mode = "deliberate"
	// Auto: the action needs no approval of its own.
	Auto Mode = "auto"
)

// Rule is the machine-readable half of a Line. A line matches amounts above
// AmountGt and below AmountLt; zero leaves that side open.
//
// An amount is a bare whole number. Use one currency in each domain, and count
// in its smallest unit, such as cents. A limit is for one action: many small
// actions can each pass it, so the host must keep running totals.
type Rule struct {
	AmountLt, AmountGt int
	// Mode is required.
	Mode Mode
	// VetoWindow is how long people have to object. SilentAssent requires it.
	VetoWindow time.Duration
	// Quorum is how many people must agree, and Roles is who may be among them.
	// Deliberate requires both.
	Quorum int
	Roles  []string
}

// clone returns a copy that shares no memory with r.
func (r Rule) clone() Rule {
	r.Roles = slices.Clone(r.Roles)
	return r
}

// Line is one policy line. Sentence is for people and Rule is what the code
// follows. Nothing checks that the two agree, so review them together.
type Line struct {
	ID       string
	Sentence string
	Domain   string // for example "money.refund"; see Validate
	Rule     Rule
}

// clone returns a copy that shares no memory with k.
func (k Line) clone() Line {
	k.Rule = k.Rule.clone()
	return k
}

// matches reports whether the line covers this domain and amount. A negative
// amount matches nothing: otherwise a minus sign would turn a large payment
// into one "under" every limit.
func (k Line) matches(domain string, amount int) bool {
	return k.Domain == domain && amount >= 0 &&
		(k.Rule.AmountLt == 0 || amount < k.Rule.AmountLt) &&
		(k.Rule.AmountGt == 0 || amount > k.Rule.AmountGt)
}

// Decision is the answer from Decide.
type Decision struct {
	// Mode is the approval needed now. It is SilentAssent or Auto only when
	// AutoExecute is true.
	Mode Mode
	// VetoWindow is how long to wait for an objection. It is set only for
	// SilentAssent.
	VetoWindow time.Duration
	// Quorum and Roles come from a Deliberate line: how many people must agree,
	// and who may be among them.
	Quorum int
	Roles  []string
	// CitedLines holds the id of the line that matched, if one did.
	CitedLines []string
	// Version is the canon version that gave this answer. Store it and CitedLines
	// with the action. A stop does not raise the version, so the version alone does
	// not explain an answer: see Canon.Version.
	Version int
	// AutoExecute reports whether the action may run with no person approving.
	// Approve puts it into effect on a card.
	AutoExecute bool
}

// ErrNeedsPerson is returned by Approve for a decision that does not let the
// action run unattended. Check for it with errors.Is.
var ErrNeedsPerson = errors.New("policy: this decision needs a person")

// Approve approves c with no person, if the decision allows that. An Auto decision
// approves at once. A SilentAssent decision approves only once its VetoWindow has
// passed since c was created. Every other decision is refused with ErrNeedsPerson,
// and so is any card that a person has ever held.
//
// Call Decide just before this, so that a stop is seen. A Decision does not name
// its action: the caller must use the domain and amount that c stands for.
func (d Decision) Approve(c *card.Card, at time.Time) error {
	if !d.AutoExecute || (d.Mode != Auto && d.Mode != SilentAssent) {
		return fmt.Errorf("%w: mode %q, AutoExecute %t", ErrNeedsPerson, d.Mode, d.AutoExecute)
	}
	if len(d.CitedLines) != 1 {
		return fmt.Errorf("policy: approve needs one cited line, got %d", len(d.CitedLines))
	}
	p := permit.Auto(d.CitedLines[0])
	if d.Mode == SilentAssent {
		p = permit.Silence(d.CitedLines[0], d.VetoWindow)
	}
	return c.ApproveUnattended(p, at)
}

// Canon is one organization's versioned set of policy lines. It is safe for
// concurrent use.
type Canon struct {
	mu       sync.RWMutex // guards the fields below
	scope    eventlog.Scope
	version  int
	order    []string // line ids, in the order they are checked
	lines    map[string]Line
	disabled []string // domain patterns where nothing runs unattended
}

// NewCanon creates an empty canon for scope.
func NewCanon(scope eventlog.Scope) *Canon {
	return &Canon{scope: scope, lines: map[string]Line{}}
}

// InheritFrom creates a canon for scope that starts with a copy of parent's
// lines and disabled domains. Adding a line with an inherited id replaces that
// line. A new id is checked after the inherited lines, so it cannot override
// them.
//
// The copy is taken once. A later change to parent, including a later
// DisableSilentAssent, does not reach the new canon.
func InheritFrom(parent *Canon, scope eventlog.Scope) *Canon {
	c := NewCanon(scope)
	parent.mu.RLock()
	defer parent.mu.RUnlock()
	c.order = slices.Clone(parent.order)
	for id, k := range parent.lines {
		c.lines[id] = k.clone()
	}
	c.disabled = slices.Clone(parent.disabled)
	return c
}

// AllModes returns every mode a line may use.
func AllModes() []Mode {
	return []Mode{Propose, SilentAssent, Deliberate, Auto}
}

// validDomain reports whether d is a domain name: parts made of a-z, 0-9, "_", and
// "-", joined by dots. Lines and stops share this check, so that a stop cannot
// miss a line because of a capital letter or a space.
func validDomain(d string) bool {
	for _, part := range strings.Split(d, ".") {
		if part == "" || strings.Trim(part, "abcdefghijklmnopqrstuvwxyz0123456789_-") != "" {
			return false
		}
	}
	return true
}

// Validate reports whether k is a usable line. Add and Restore call it. The
// error wraps ErrInvalidLine and names the problem. A line needs:
//   - an id and a known mode;
//   - a domain made of a-z, 0-9, "_", and "-", with dots between the parts. A
//     line covers one exact domain, so "money.*" is refused;
//   - amount limits that are not negative and that leave room for an amount;
//   - for SilentAssent, a veto window longer than zero;
//   - for Deliberate, a quorum of at least two and at least one role.
func Validate(k Line) error {
	if strings.TrimSpace(k.ID) == "" {
		return fmt.Errorf("%w: id required", ErrInvalidLine)
	}
	if !validDomain(k.Domain) {
		return fmt.Errorf("%w: %q has an unusable domain %q", ErrInvalidLine, k.ID, k.Domain)
	}
	r := k.Rule
	if r.Mode == "" {
		return fmt.Errorf("%w: %q has no mode, so it does not say who decides", ErrInvalidLine, k.ID)
	}
	if !slices.Contains(AllModes(), r.Mode) {
		return fmt.Errorf("%w: %q has unknown mode %q", ErrInvalidLine, k.ID, r.Mode)
	}
	if r.AmountLt < 0 || r.AmountGt < 0 {
		return fmt.Errorf("%w: %q has a negative amount limit (AmountLt=%d, AmountGt=%d)", ErrInvalidLine, k.ID, r.AmountLt, r.AmountGt)
	}
	// Amounts are whole numbers, so (5, 6) is as empty as (5, 5).
	if r.AmountLt != 0 && r.AmountLt-r.AmountGt < 2 && r.AmountGt != 0 {
		return fmt.Errorf("%w: %q matches no amount (above %d and below %d)", ErrInvalidLine, k.ID, r.AmountGt, r.AmountLt)
	}
	if r.Mode == SilentAssent && r.VetoWindow <= 0 {
		return fmt.Errorf("%w: %q is silent_assent but leaves no time to object", ErrInvalidLine, k.ID)
	}
	if r.Mode == Deliberate {
		if r.Quorum < 2 {
			return fmt.Errorf("%w: %q is deliberate but its quorum is %d (at least 2)", ErrInvalidLine, k.ID, r.Quorum)
		}
		if len(r.Roles) == 0 {
			return fmt.Errorf("%w: %q is deliberate but names no roles", ErrInvalidLine, k.ID)
		}
	}
	return nil
}

// Restore rebuilds a stored canon from what List, Version, and
// SilentAssentDisabled returned. It refuses the whole canon if any line or
// pattern is invalid, or if two lines have the same id. The version is stored separately because it counts every
// Add, including replacements.
func Restore(scope eventlog.Scope, lines []Line, version int, silentAssentDisabled []string) (*Canon, error) {
	c := NewCanon(scope)
	for _, k := range lines {
		if _, exists := c.lines[k.ID]; exists {
			return nil, fmt.Errorf("policy: restore: %w: id %q appears twice", ErrInvalidLine, k.ID)
		}
		if err := c.Add(k); err != nil {
			return nil, fmt.Errorf("policy: restore: %w", err)
		}
	}
	for _, p := range silentAssentDisabled {
		if err := c.DisableSilentAssent(p); err != nil {
			return nil, fmt.Errorf("policy: restore: %w", err)
		}
	}
	c.version = version
	return c, nil
}

// Add adds a line, or replaces the line with the same id in its old position,
// and raises the version by one. An invalid line changes nothing.
func (c *Canon) Add(k Line) error {
	if err := Validate(k); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.lines[k.ID]; !exists {
		c.order = append(c.order, k.ID)
	}
	c.lines[k.ID] = k.clone()
	c.version++
	return nil
}

// DisableSilentAssent stops all unattended execution in the domains that match
// pattern. Despite the name it covers Auto lines as well as SilentAssent lines:
// both become Propose at every level. There is no method to undo it.
//
// It changes later answers from Decide. It cannot reach an action that was
// already decided, so call Decide again just before one runs unattended, at each
// retry too. A stop does not raise the version.
//
// A pattern is an exact domain ("money.refund"), a domain and everything below
// it ("money.*"), or "*" for every domain. Anything else is refused with
// ErrInvalidPattern. A well-formed pattern that matches no line is accepted, so
// check the spelling.
func (c *Canon) DisableSilentAssent(pattern string) error {
	if pattern != "*" && !validDomain(strings.TrimSuffix(pattern, ".*")) {
		return fmt.Errorf("%w: %q", ErrInvalidPattern, pattern)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.disabled = append(c.disabled, pattern)
	return nil
}

// SilentAssentDisabled returns a copy of the patterns given to
// DisableSilentAssent. Store them with the lines: a canon restored without them
// would allow unattended execution again.
func (c *Canon) SilentAssentDisabled() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]string{}, c.disabled...)
}

// Version returns the version, which each successful Add raises by one.
// DisableSilentAssent does not change it: the same version can answer Auto before
// a stop and Propose after it. To explain an old answer, keep the time and pattern
// of every stop as well.
func (c *Canon) Version() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.version
}

// Scope returns the organization this canon belongs to.
func (c *Canon) Scope() eventlog.Scope { return c.scope }

// List returns a copy of every line, in the order they are checked. The result
// is never nil.
func (c *Canon) List() []Line {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]Line, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.lines[id].clone())
	}
	return out
}

// ByID returns a copy of the line with this id, and whether there is one.
func (c *Canon) ByID(id string) (Line, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	k, ok := c.lines[id]
	return k.clone(), ok
}

// Resolve returns a copy of the first line that matches, and whether one did.
// Lines are checked in the order they were first added.
func (c *Canon) Resolve(domain string, amount int) (Line, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.resolveLocked(domain, amount)
}

// resolveLocked is Resolve for a caller that already holds c.mu.
func (c *Canon) resolveLocked(domain string, amount int) (Line, bool) {
	for _, id := range c.order {
		if k := c.lines[id]; k.matches(domain, amount) {
			return k.clone(), true
		}
	}
	return Line{}, false
}

// disabledLocked reports whether unattended execution is stopped for domain.
// The caller must hold c.mu.
func (c *Canon) disabledLocked(domain string) bool {
	for _, pattern := range c.disabled {
		if pattern == "*" || pattern == domain {
			return true
		}
		if base, ok := strings.CutSuffix(pattern, ".*"); ok &&
			(domain == base || strings.HasPrefix(domain, base+".")) {
			return true
		}
	}
	return false
}

// mayRunUnattended reports whether a line of this mode may run with no person
// approving at this level. An unknown level allows nothing.
func mayRunUnattended(m Mode, level Level) bool {
	switch m {
	case SilentAssent:
		return level == LevelSilentAssent || level == LevelAuto
	case Auto:
		return level == LevelAuto
	default:
		return false
	}
}

// Decide returns the approval that an action needs. The first matching line
// sets the mode. A SilentAssent or Auto line that may not run unattended, because
// of the level or DisableSilentAssent, becomes Propose and still cites its line.
// If no line matches, the answer is Propose with no citation.
func (c *Canon) Decide(domain string, amount int, level Level) Decision {
	c.mu.RLock()
	defer c.mu.RUnlock()
	line, ok := c.resolveLocked(domain, amount)
	if !ok {
		return Decision{Mode: Propose, Version: c.version}
	}
	d := Decision{Mode: line.Rule.Mode, CitedLines: []string{line.ID}, Version: c.version}
	if d.Mode == Deliberate {
		d.Quorum, d.Roles = line.Rule.Quorum, line.Rule.Roles
	}
	if d.Mode != SilentAssent && d.Mode != Auto {
		return d
	}
	if !mayRunUnattended(d.Mode, level) || c.disabledLocked(domain) {
		d.Mode = Propose
		return d
	}
	d.AutoExecute = true
	if d.Mode == SilentAssent {
		d.VetoWindow = line.Rule.VetoWindow
	}
	return d
}

// factsPrefix marks a created event's Note that MarkFacts wrote.
const factsPrefix = "policy-facts:"

// MarkFacts packs a domain and amount into a Note. Put it on a card's created
// entry in the event log so that Simulate can use the card later.
func MarkFacts(domain string, amount int) string {
	return factsPrefix + domain + "|" + strconv.Itoa(amount)
}

// parseFacts reads back what MarkFacts wrote, and reports whether it could.
func parseFacts(note string) (domain string, amount int, ok bool) {
	rest, found := strings.CutPrefix(note, factsPrefix)
	domain, number, _ := strings.Cut(rest, "|")
	amount, err := strconv.Atoi(number)
	return domain, amount, found && validDomain(domain) && err == nil
}

// Report is the result of Simulate.
type Report struct {
	// WouldAutoExecute counts past cards that would have run unattended.
	WouldAutoExecute int
	// WouldBeWrong counts those that in fact ended in a rejection or a mismatch.
	WouldBeWrong int
	// Skipped counts past cards left out because their created entry has no usable
	// MarkFacts note. If it is high, the other numbers say little.
	Skipped int
	// Samples describes each card counted in WouldBeWrong.
	Samples []string
}

// outcome is what Simulate needs to know about one past card.
type outcome struct {
	cardID string
	domain string
	amount int
	wrong  card.EventType // rejected or mismatch; empty if neither happened
}

// outcomes reads one outcome per card, in the order the cards first appear.
func outcomes(corpus []eventlog.Entry) []*outcome {
	byCard := map[string]*outcome{}
	var out []*outcome
	for _, e := range corpus {
		o, seen := byCard[e.CardID]
		if !seen {
			o = &outcome{cardID: e.CardID}
			byCard[e.CardID] = o
			out = append(out, o)
		}
		switch e.Type {
		case card.EvtCreated:
			if d, a, ok := parseFacts(e.Note); ok {
				o.domain, o.amount = d, a
			}
		case card.EvtRejected, card.EvtMismatch:
			o.wrong = e.Type
		}
	}
	return out
}

// Simulate asks what proposed would have decided for past cards, and compares
// that with how each card really ended. The corpus is one organization's
// entries, as eventlog's ReplayTenant returns them.
func Simulate(proposed *Canon, level Level, corpus []eventlog.Entry) Report {
	rep := Report{Samples: []string{}}
	for _, o := range outcomes(corpus) {
		if o.domain == "" {
			rep.Skipped++
			continue
		}
		d := proposed.Decide(o.domain, o.amount, level)
		if !d.AutoExecute {
			continue
		}
		rep.WouldAutoExecute++
		if o.wrong != "" {
			rep.WouldBeWrong++
			rep.Samples = append(rep.Samples, fmt.Sprintf(
				"%s: line %v would have run it unattended, but it ended in %q (%s, amount %d)",
				o.cardID, d.CitedLines, o.wrong, o.domain, o.amount))
		}
	}
	return rep
}
