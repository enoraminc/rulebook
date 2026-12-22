package policy

import (
	"errors"
	"testing"
	"time"

	"github.com/enoraminc/rulebook/card"
)

// approveCard returns a new card created at baseTime.
func approveCard(t *testing.T) *card.Card {
	t.Helper()
	c, err := card.New("REQ-1", "money.out", baseTime)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestApproveFollowsTheDecision: each mode at each level, at once and after the
// veto window. Only an unattended answer may approve, and only on its own terms.
func TestApproveFollowsTheDecision(t *testing.T) {
	const window = time.Hour
	for _, tc := range []struct {
		rule         Rule
		level        Level
		atOnce, late string // the actor of the approval; empty means refused
	}{
		{Rule{Mode: Propose}, LevelAuto, "", ""},
		{Rule{Mode: Deliberate, Quorum: 2, Roles: []string{"director"}}, LevelAuto, "", ""},
		{Rule{Mode: SilentAssent, VetoWindow: window}, LevelAuto, "", card.ActorSilence},
		{Rule{Mode: SilentAssent, VetoWindow: window}, LevelSilentAssent, "", card.ActorSilence},
		{Rule{Mode: SilentAssent, VetoWindow: window}, LevelPropose, "", ""},
		{Rule{Mode: Auto}, LevelAuto, card.ActorAuto, card.ActorAuto},
		{Rule{Mode: Auto}, LevelSilentAssent, "", ""},
		{Rule{Mode: Auto}, LevelObserve, "", ""},
	} {
		canon := newCanon(t, Line{ID: "line-1", Domain: "money.out", Rule: tc.rule})
		d := canon.Decide("money.out", 1, tc.level)
		for _, when := range []struct {
			after time.Duration
			want  string
		}{{0, tc.atOnce}, {window - 1, tc.atOnce}, {window, tc.late}} {
			c := approveCard(t)
			err := d.Approve(c, baseTime.Add(when.after))
			if when.want == "" {
				if err == nil || c.State() != card.Prepared {
					t.Errorf("%s at level %v after %v: %v, card %s, want a refusal", tc.rule.Mode, tc.level, when.after, err, c.State())
				}
				if !d.AutoExecute && !errors.Is(err, ErrNeedsPerson) {
					t.Errorf("%s at level %v: %v, want ErrNeedsPerson", tc.rule.Mode, tc.level, err)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s at level %v after %v: %v", tc.rule.Mode, tc.level, when.after, err)
				continue
			}
			e := c.Events()[1]
			note := "line-1"
			if when.want == card.ActorSilence {
				note = "1h0m0s line-1"
			}
			if e.Actor != when.want || e.Note != note {
				t.Errorf("%s: approved by %q with note %q, want %q and %q", tc.rule.Mode, e.Actor, e.Note, when.want, note)
			}
			if _, err := card.Replay(c.ID(), c.Kind(), c.Events()); err != nil {
				t.Errorf("%s: replay: %v", tc.rule.Mode, err)
			}
		}
	}
}

// TestApproveAfterAStop: the fresh answer refuses, although the version is the same.
func TestApproveAfterAStop(t *testing.T) {
	canon := newCanon(t, Line{ID: "line-1", Domain: "money.out", Rule: Rule{Mode: Auto}})
	before := canon.Decide("money.out", 1, LevelAuto)
	if err := canon.DisableSilentAssent("money.*"); err != nil {
		t.Fatal(err)
	}
	d := canon.Decide("money.out", 1, LevelAuto)
	if err := d.Approve(approveCard(t), baseTime); !errors.Is(err, ErrNeedsPerson) {
		t.Fatalf("Approve after a stop = %v, want ErrNeedsPerson", err)
	}
	if d.Version != before.Version {
		t.Fatalf("a stop raised the version from %d to %d; the comments say it does not", before.Version, d.Version)
	}
}

// TestApproveRefusesABrokenDecision: a Decision is a plain value, so one read from
// a store may be incomplete.
func TestApproveRefusesABrokenDecision(t *testing.T) {
	lines := []string{"line-1"}
	for name, d := range map[string]Decision{
		"empty":                  {},
		"propose, marked auto":   {Mode: Propose, CitedLines: lines, AutoExecute: true},
		"group, marked auto":     {Mode: Deliberate, CitedLines: lines, AutoExecute: true},
		"auto, not marked":       {Mode: Auto, CitedLines: lines},
		"silence with no window": {Mode: SilentAssent, CitedLines: lines, AutoExecute: true},
		"no line":                {Mode: Auto, AutoExecute: true},
		"two lines":              {Mode: Auto, CitedLines: []string{"line-1", "line-2"}, AutoExecute: true},
		"blank line":             {Mode: Auto, CitedLines: []string{" "}, AutoExecute: true},
	} {
		c := approveCard(t)
		if err := d.Approve(c, baseTime.Add(time.Hour)); err == nil || c.State() != card.Prepared {
			t.Errorf("%s: approved", name)
		}
	}
}

// TestApproveRefusesAHeldCard: the decision cannot override a person's question.
func TestApproveRefusesAHeldCard(t *testing.T) {
	c := approveCard(t)
	if err := c.Hold("maria", "why?", baseTime); err != nil {
		t.Fatal(err)
	}
	if err := c.Answer("assistant", "because", baseTime); err != nil {
		t.Fatal(err)
	}
	d := newCanon(t, Line{ID: "line-1", Domain: "money.out", Rule: Rule{Mode: Auto}}).Decide("money.out", 1, LevelAuto)
	if err := d.Approve(c, baseTime); !errors.Is(err, card.ErrIllegalTransition) {
		t.Fatalf("Approve after a hold = %v, want ErrIllegalTransition", err)
	}
}
