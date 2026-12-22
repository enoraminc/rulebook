package policy

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/enoraminc/rulebook/card"
	"github.com/enoraminc/rulebook/eventlog"
)

// autoRefund is a line that needs no approval per action once fully trusted.
func autoRefund() Line {
	return Line{
		ID:       "refund-auto",
		Sentence: "Refunds under 100: automatic.",
		Domain:   "money.refund",
		Rule:     Rule{AmountLt: 100, Mode: Auto},
	}
}

// TestDisableStopsAutoLines: once unattended execution is disabled for a
// domain, an Auto line needs a person too. Checking only silent_assent lines
// would leave the stricter-sounding switch weaker than its promise.
func TestDisableStopsAutoLines(t *testing.T) {
	c := newCanon(t, autoRefund())
	if d := c.Decide("money.refund", 50, LevelAuto); !d.AutoExecute {
		t.Fatalf("precondition: an auto line runs unattended at LevelAuto, got %+v", d)
	}
	if err := c.DisableSilentAssent("money.*"); err != nil {
		t.Fatal(err)
	}
	d := c.Decide("money.refund", 50, LevelAuto)
	if d.AutoExecute || d.Mode != Propose {
		t.Fatalf("disabled domain: got %+v, want propose with no auto-execute", d)
	}
	if len(d.CitedLines) != 1 || d.CitedLines[0] != "refund-auto" {
		t.Fatalf("the fallback must still cite its line, got %v", d.CitedLines)
	}
}

// TestDisableIsCopiedOnceToABranch: a new branch keeps its parent's stops. A
// stop added to the parent afterwards does not reach it, as documented.
func TestDisableIsCopiedOnceToABranch(t *testing.T) {
	parent := newCanon(t, autoRefund())
	before := InheritFrom(parent, mustScope(t, "org-parent", "branch-east"))
	if err := parent.DisableSilentAssent("money.*"); err != nil {
		t.Fatal(err)
	}
	after := InheritFrom(parent, mustScope(t, "org-parent", "branch-west"))
	if !before.Decide("money.refund", 50, LevelAuto).AutoExecute {
		t.Error("a branch made before the stop is documented as unaffected")
	}
	if after.Decide("money.refund", 50, LevelAuto).AutoExecute {
		t.Error("a branch made after the stop must keep it")
	}
}

// TestDisableStarStopsEverything: "*" is the switch for every domain. It must
// not be stored as a pattern that quietly matches nothing.
func TestDisableStarStopsEverything(t *testing.T) {
	c := newCanon(t, autoRefund(), smallPayment())
	if err := c.DisableSilentAssent("*"); err != nil {
		t.Fatal(err)
	}
	for _, domain := range []string{"money.refund", "money.out"} {
		if d := c.Decide(domain, 50, LevelAuto); d.AutoExecute {
			t.Fatalf("%s still auto-executes after disabling *: %+v", domain, d)
		}
	}
}

// TestRestoreRejectsUnusableDisablePattern: a pattern that could never match
// is an error, because a stop switch that does nothing is worse than none.
func TestRestoreRejectsUnusableDisablePattern(t *testing.T) {
	for _, p := range []string{"", "money*", "*.out", ".*", "money.*.*"} {
		if _, err := Restore(mustScope(t, "org-1", ""), nil, 0, []string{p}); !errors.Is(err, ErrInvalidPattern) {
			t.Errorf("Restore with disable pattern %q = %v, want ErrInvalidPattern", p, err)
		}
	}
}

// TestLineWithoutModeIsRefused: a line that does not say who decides is not a
// rule. Validate, Add and Restore all refuse it.
func TestLineWithoutModeIsRefused(t *testing.T) {
	k := Line{ID: "cap", Domain: "money.out", Rule: Rule{AmountLt: 1000}}
	if err := Validate(k); !errors.Is(err, ErrInvalidLine) {
		t.Errorf("Validate = %v, want ErrInvalidLine", err)
	}
	c := NewCanon(mustScope(t, "org-1", ""))
	if err := c.Add(k); !errors.Is(err, ErrInvalidLine) {
		t.Errorf("Add = %v, want ErrInvalidLine", err)
	}
	if c.Version() != 0 {
		t.Errorf("a refused Add must not bump Version, got %d", c.Version())
	}
	if _, err := Restore(mustScope(t, "org-1", ""), []Line{k}, 1, nil); !errors.Is(err, ErrInvalidLine) {
		t.Errorf("Restore = %v, want ErrInvalidLine", err)
	}
}

// TestDecideByModeAndLevel is the whole table: which mode runs unattended at
// which level. Everything the level does not allow comes back as Propose, so
// Mode and AutoExecute never contradict each other.
func TestDecideByModeAndLevel(t *testing.T) {
	window := 24 * time.Hour
	rules := map[Mode]Rule{
		Propose:      {Mode: Propose},
		SilentAssent: {Mode: SilentAssent, VetoWindow: window},
		Deliberate:   {Mode: Deliberate, Quorum: 2, Roles: []string{"finance"}},
		Auto:         {Mode: Auto},
	}
	// The levels at which each mode is honoured as written.
	runs := map[Mode]map[Level]bool{
		SilentAssent: {LevelSilentAssent: true, LevelAuto: true},
		Auto:         {LevelAuto: true},
	}
	levels := []Level{Level(-1), LevelObserve, LevelPropose, LevelSilentAssent, LevelAuto, Level(99)}
	for mode, rule := range rules {
		c := newCanon(t, Line{ID: "line", Domain: "d", Rule: rule})
		for _, level := range levels {
			want := Decision{Mode: Propose}
			switch {
			case mode == Deliberate:
				want.Mode = Deliberate
			case runs[mode][level]:
				want.Mode, want.AutoExecute = mode, true
				if mode == SilentAssent {
					want.VetoWindow = window
				}
			}
			got := c.Decide("d", 0, level)
			if got.Mode != want.Mode || got.AutoExecute != want.AutoExecute || got.VetoWindow != want.VetoWindow {
				t.Errorf("mode %s at level %d: got %+v, want %+v", mode, level, got, want)
			}
		}
	}
}

// TestNegativeAmountAsksAPerson: "under 1,000,000" must not cover minus five
// million because a caller used a minus sign for money going out.
func TestNegativeAmountAsksAPerson(t *testing.T) {
	c := newCanon(t, smallPayment())
	d := c.Decide("money.out", -5_000_000, LevelAuto)
	if d.Mode != Propose || d.AutoExecute || len(d.CitedLines) != 0 {
		t.Fatalf("negative amount: got %+v, want an uncited propose", d)
	}
}

// TestOneDomainCheck: lines and stops accept the same names, so a stop cannot
// miss a line because of a capital letter, a space, or a stray dot.
func TestOneDomainCheck(t *testing.T) {
	for _, d := range []string{"Money.out", " money.out", "money.out ", "money out", "money.", ".money", "money..out", "money|out"} {
		if err := Validate(Line{ID: "x", Domain: d, Rule: Rule{Mode: Propose}}); !errors.Is(err, ErrInvalidLine) {
			t.Errorf("line with domain %q = %v, want ErrInvalidLine", d, err)
		}
		for _, p := range []string{d, d + ".*"} {
			if err := newCanon(t).DisableSilentAssent(p); !errors.Is(err, ErrInvalidPattern) {
				t.Errorf("stop %q = %v, want ErrInvalidPattern", p, err)
			}
		}
	}
	// A line covers one domain. A wildcard would look like more and match nothing.
	for _, d := range []string{"*", "money.*"} {
		if err := Validate(Line{ID: "x", Domain: d, Rule: Rule{Mode: Propose}}); !errors.Is(err, ErrInvalidLine) {
			t.Errorf("line with domain %q = %v, want ErrInvalidLine", d, err)
		}
	}
	if err := Validate(Line{ID: "x", Domain: "money.pay-out_2", Rule: Rule{Mode: Propose}}); err != nil {
		t.Errorf("a plain domain was refused: %v", err)
	}
}

// TestStopReach: which domains each kind of stop covers.
func TestStopReach(t *testing.T) {
	for _, tc := range []struct {
		pattern, domain string
		stopped         bool
	}{
		{"money.refund", "money.refund", true},
		{"money.refund", "money.refund.small", false},
		{"money.refund", "money.payout", false},
		{"money.*", "money", true},
		{"money.*", "money.refund.small", true},
		{"money.*", "moneyx.refund", false},
		{"*", "anything", true},
	} {
		c := newCanon(t, Line{ID: "x", Domain: tc.domain, Rule: Rule{Mode: Auto}})
		if err := c.DisableSilentAssent(tc.pattern); err != nil {
			t.Fatal(err)
		}
		if got := !c.Decide(tc.domain, 1, LevelAuto).AutoExecute; got != tc.stopped {
			t.Errorf("stop %q on %q: stopped = %t, want %t", tc.pattern, tc.domain, got, tc.stopped)
		}
	}
}

// TestDecisionCarriesQuorumAndVersion: the answer holds all that a host needs, so
// a later change to the policy cannot take the quorum away.
func TestDecisionCarriesQuorumAndVersion(t *testing.T) {
	c := newCanon(t, largePayment())
	d := c.Decide("money.out", 6_000_000, LevelAuto)
	if err := c.Add(Line{ID: "payment-large", Domain: "money.out", Rule: Rule{Mode: Propose}}); err != nil {
		t.Fatal(err)
	}
	if d.Quorum != 2 || len(d.Roles) != 1 || d.Roles[0] != "director" || d.Version != 1 {
		t.Fatalf("got %+v, want quorum 2, role director, version 1", d)
	}
	if later := c.Decide("money.out", 6_000_000, LevelAuto); later.Version != 2 || later.Quorum != 0 {
		t.Fatalf("got %+v, want version 2 and no quorum", later)
	}
	if none := c.Decide("message.out", 1, LevelAuto); none.Version != 2 {
		t.Fatalf("an answer with no matching line must carry the version too, got %+v", none)
	}
}

// TestDecisionRolesAreACopy: changing an answer must not change the canon.
func TestDecisionRolesAreACopy(t *testing.T) {
	c := newCanon(t, largePayment())
	c.Decide("money.out", 6_000_000, LevelAuto).Roles[0] = "TAMPERED"
	if got := c.Decide("money.out", 6_000_000, LevelAuto).Roles[0]; got != "director" {
		t.Fatalf("role is now %q", got)
	}
}

// TestRestoreRefusesARepeatedID: two lines with one id are a damaged store. Keeping
// the last could turn a group decision into an automatic one.
func TestRestoreRefusesARepeatedID(t *testing.T) {
	first, second := largePayment(), largePayment()
	second.Rule = Rule{Mode: Auto}
	if _, err := Restore(mustScope(t, "org-1", ""), []Line{first, second}, 2, nil); !errors.Is(err, ErrInvalidLine) {
		t.Fatalf("Restore = %v, want ErrInvalidLine", err)
	}
}

// TestSimulateCountsSkippedCards: a card without facts cannot be judged, and the
// report must say so instead of looking safe.
func TestSimulateCountsSkippedCards(t *testing.T) {
	scope := mustScope(t, "org-1", "")
	log := eventlog.NewMemLog()
	for i, note := range []string{"", "policy-facts:money.refund|many", MarkFacts("Money", 1), MarkFacts("money.refund", 50)} {
		e := eventlog.Entry{Scope: scope, CardID: fmt.Sprintf("REQ-%d", i), Event: card.Event{Type: card.EvtCreated, At: baseTime, Note: note}}
		if err := log.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	corpus, err := log.ReplayTenant(scope)
	if err != nil {
		t.Fatal(err)
	}
	if rep := Simulate(newCanon(t, autoRefund()), LevelAuto, corpus); rep.Skipped != 3 || rep.WouldAutoExecute != 1 {
		t.Fatalf("got %+v, want 3 skipped and 1 counted", rep)
	}
}
