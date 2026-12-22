package policy

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/enoraminc/rulebook/card"
	"github.com/enoraminc/rulebook/eventlog"
)

// baseTime is a fixed time, so that every run is the same.
var baseTime = time.Date(2026, 7, 2, 8, 0, 0, 0, time.UTC)

func mustScope(t *testing.T, org, subTenant string) eventlog.Scope {
	t.Helper()
	s, err := eventlog.NewScope(org, subTenant)
	if err != nil {
		t.Fatalf("NewScope: %v", err)
	}
	return s
}

// smallPayment is a silent-assent line for small amounts.
func smallPayment() Line {
	return Line{
		ID:       "payment-small",
		Sentence: "Payments under 1,000,000: silent assent, 24-hour veto window.",
		Domain:   "money.out",
		Rule:     Rule{AmountLt: 1_000_000, Mode: SilentAssent, VetoWindow: 24 * time.Hour},
	}
}

// largePayment is a deliberate line for large amounts.
func largePayment() Line {
	return Line{
		ID:       "payment-large",
		Sentence: "Payments over 5,000,000: two directors must agree.",
		Domain:   "money.out",
		Rule:     Rule{AmountGt: 5_000_000, Mode: Deliberate, Quorum: 2, Roles: []string{"director"}},
	}
}

// TestByIDReturnsLineOrFalse: a known id returns a copy of the line, and an
// unknown id returns false.
func TestByIDReturnsLineOrFalse(t *testing.T) {
	c := newCanon(t, smallPayment(), largePayment())

	got, ok := c.ByID("payment-large")
	if !ok {
		t.Fatal("ByID must find a present line")
	}
	if got.Rule.Mode != Deliberate || got.Rule.Quorum != 2 {
		t.Fatalf("ByID returned the wrong line: %+v", got.Rule)
	}
	if _, ok := c.ByID("nope"); ok {
		t.Fatal("ByID must return false for an absent id")
	}

	got.Rule.Quorum = 99 // mutate the copy
	if again, _ := c.ByID("payment-large"); again.Rule.Quorum != 2 {
		t.Fatalf("ByID must return a defensive copy, canon corrupted to %d", again.Rule.Quorum)
	}
}

func newCanon(t *testing.T, ks ...Line) *Canon {
	t.Helper()
	c := NewCanon(mustScope(t, "org-parent", ""))
	for _, k := range ks {
		if err := c.Add(k); err != nil {
			t.Fatalf("Add %q: %v", k.ID, err)
		}
	}
	return c
}

// TestLineCarriesSentenceAndRuleAddBumpsVersion: a line keeps both its sentence
// and its rule, and each Add raises the version.
func TestLineCarriesSentenceAndRuleAddBumpsVersion(t *testing.T) {
	c := NewCanon(mustScope(t, "org-parent", ""))
	if c.Version() != 0 {
		t.Fatalf("fresh canon Version = %d, want 0", c.Version())
	}
	if err := c.Add(smallPayment()); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if c.Version() != 1 {
		t.Fatalf("after one Add Version = %d, want 1", c.Version())
	}
	if err := c.Add(largePayment()); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if c.Version() != 2 {
		t.Fatalf("after two Add Version = %d, want 2", c.Version())
	}
	got, ok := c.Resolve("money.out", 500_000)
	if !ok {
		t.Fatalf("Resolve should find the small-money line")
	}
	if got.Sentence == "" || got.Rule.Mode != SilentAssent {
		t.Fatalf("resolved line missing sentence or rule: %+v", got)
	}
}

// TestAddRejectsEmpty: a line needs an id and a domain.
func TestAddRejectsEmpty(t *testing.T) {
	c := NewCanon(mustScope(t, "org-parent", ""))
	if err := c.Add(Line{ID: "", Domain: "money.out"}); !errors.Is(err, ErrInvalidLine) {
		t.Fatalf("Add with empty id err = %v, want ErrInvalidLine", err)
	}
	if err := c.Add(Line{ID: "x", Domain: ""}); !errors.Is(err, ErrInvalidLine) {
		t.Fatalf("Add with empty domain err = %v, want ErrInvalidLine", err)
	}
	if c.Version() != 0 {
		t.Fatalf("rejected Add must not bump Version, got %d", c.Version())
	}
}

// TestResolvePicksByDomainAndThresholds: the domain and the amount limits select
// the line.
func TestResolvePicksByDomainAndThresholds(t *testing.T) {
	c := newCanon(t, smallPayment(), largePayment())
	tests := []struct {
		name   string
		domain string
		amount int
		wantID string
		found  bool
	}{
		{"below the small threshold", "money.out", 500_000, "payment-small", true},
		{"above the large threshold", "money.out", 6_000_000, "payment-large", true},
		{"between thresholds matches nothing", "money.out", 3_000_000, "", false},
		{"just below the upper limit", "money.out", 999_999, "payment-small", true},
		{"at the upper limit", "money.out", 1_000_000, "", false},
		{"at the lower limit", "money.out", 5_000_000, "", false},
		{"just above the lower limit", "money.out", 5_000_001, "payment-large", true},
		{"unknown domain matches nothing", "message.out", 500_000, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := c.Resolve(tc.domain, tc.amount)
			if ok != tc.found {
				t.Fatalf("Resolve found = %v, want %v", ok, tc.found)
			}
			if ok && got.ID != tc.wantID {
				t.Fatalf("Resolve id = %q, want %q", got.ID, tc.wantID)
			}
		})
	}
}

// TestDecideCitesItsLine: the mode comes from the line that matched, and the
// decision names that line.
func TestDecideCitesItsLine(t *testing.T) {
	c := newCanon(t, smallPayment(), largePayment())

	small := c.Decide("money.out", 500_000, LevelAuto)
	if small.Mode != SilentAssent {
		t.Fatalf("small payment Mode = %q, want silent_assent", small.Mode)
	}
	if small.VetoWindow != 24*time.Hour {
		t.Fatalf("small payment VetoWindow = %v, want 24h", small.VetoWindow)
	}
	if len(small.CitedLines) != 1 || small.CitedLines[0] != "payment-small" {
		t.Fatalf("small payment cited = %v, want [payment-small]", small.CitedLines)
	}

	big := c.Decide("money.out", 6_000_000, LevelAuto)
	if big.Mode != Deliberate {
		t.Fatalf("big payment Mode = %q, want deliberate", big.Mode)
	}
	if len(big.CitedLines) != 1 || big.CitedLines[0] != "payment-large" {
		t.Fatalf("big payment cited = %v, want [payment-large]", big.CitedLines)
	}
	// Silence is never enough for a deliberate line.
	if big.AutoExecute {
		t.Fatalf("deliberate must not auto-execute")
	}
}

// TestDecideLevelAutoExecutesSilentAssent: a trusted agent may proceed when nobody
// objects.
func TestDecideLevelAutoExecutesSilentAssent(t *testing.T) {
	c := newCanon(t, smallPayment())
	d := c.Decide("money.out", 500_000, LevelAuto)
	if !d.AutoExecute {
		t.Fatalf("silent_assent at LevelAuto must auto-execute, got %+v", d)
	}
}

// TestObserveNeverAutoExecutes: below LevelSilentAssent nothing runs unattended,
// whatever the line says.
func TestObserveNeverAutoExecutes(t *testing.T) {
	c := newCanon(t, smallPayment(), largePayment())
	domains := []struct {
		domain string
		amount int
	}{
		{"money.out", 500_000},   // would be silent_assent
		{"money.out", 6_000_000}, // would be deliberate
	}
	for _, d := range domains {
		got := c.Decide(d.domain, d.amount, LevelObserve)
		if got.AutoExecute {
			t.Fatalf("LevelObserve %s@%d auto-executed", d.domain, d.amount)
		}
	}
	if c.Decide("money.out", 500_000, LevelPropose).AutoExecute {
		t.Fatalf("LevelPropose must not auto-execute")
	}
}

// TestDisableSilentAssentForMoney: a disabled domain falls back to Propose, even at
// LevelAuto.
func TestDisableSilentAssentForMoney(t *testing.T) {
	c := newCanon(t, smallPayment())
	c.DisableSilentAssent("money.*")

	d := c.Decide("money.out", 500_000, LevelAuto)
	if d.Mode != Propose {
		t.Fatalf("disabled money line Mode = %q, want propose", d.Mode)
	}
	if d.AutoExecute {
		t.Fatalf("disabled money line must not auto-execute even at LevelAuto")
	}
	// It still cites the line it fell back from.
	if len(d.CitedLines) != 1 || d.CitedLines[0] != "payment-small" {
		t.Fatalf("fallback still cites its line, got %v", d.CitedLines)
	}
}

// TestInheritanceLocalOverrides: a branch starts with its parent's lines, and a line
// with the same id replaces the inherited one.
func TestInheritanceLocalOverrides(t *testing.T) {
	parent := newCanon(t, smallPayment(), largePayment())

	branch := InheritFrom(parent, mustScope(t, "org-parent", "branch-east"))
	// Inherited: the parent's large-money line resolves through the branch.
	if got, ok := branch.Resolve("money.out", 6_000_000); !ok || got.ID != "payment-large" {
		t.Fatalf("branch should inherit payment-large, got %q ok=%v", got.ID, ok)
	}

	// Local override: same id, a tighter threshold and a different veto window.
	local := smallPayment()
	local.Sentence = "East branch: payments under 500,000: silent assent, 12-hour veto window."
	local.Rule = Rule{AmountLt: 500_000, Mode: SilentAssent, VetoWindow: 12 * time.Hour}
	if err := branch.Add(local); err != nil {
		t.Fatalf("branch Add override: %v", err)
	}
	got, ok := branch.Resolve("money.out", 400_000)
	if !ok {
		t.Fatalf("override should resolve for 400k")
	}
	if got.Rule.VetoWindow != 12*time.Hour {
		t.Fatalf("branch override VetoWindow = %v, want 12h (local wins)", got.Rule.VetoWindow)
	}
	// The 600k that the parent's 1M line covered no longer matches the tighter local line.
	if _, ok := branch.Resolve("money.out", 600_000); ok {
		t.Fatalf("tighter local override should not match 600k")
	}
	// The parent is unchanged.
	if pk, _ := parent.Resolve("money.out", 600_000); pk.ID != "payment-small" {
		t.Fatalf("parent canon must be unaffected by branch override, got %q", pk.ID)
	}
}

// TestResolveReturnsDefensiveRuleCopy: changing a returned line must not change the
// canon.
func TestResolveReturnsDefensiveRuleCopy(t *testing.T) {
	c := newCanon(t, largePayment())
	got, ok := c.Resolve("money.out", 6_000_000)
	if !ok {
		t.Fatalf("Resolve should find payment-large")
	}
	if len(got.Rule.Roles) == 0 {
		t.Fatalf("payment-large should carry roles")
	}
	got.Rule.Roles[0] = "TAMPERED"
	again, _ := c.Resolve("money.out", 6_000_000)
	if again.Rule.Roles[0] == "TAMPERED" {
		t.Fatalf("Resolve must return a defensive copy of Roles")
	}
}

// historyEntry writes a shortened history: the created entry, with the facts that
// Simulate reads, and the entry that ended it.
func historyEntry(t *testing.T, log eventlog.Log, scope eventlog.Scope, id, domain string, amount int, term card.EventType) {
	t.Helper()
	created := eventlog.Entry{
		Scope: scope, CardID: id,
		Event: card.Event{Seq: 0, Type: card.EvtCreated, At: baseTime, Note: MarkFacts(domain, amount)},
	}
	if err := log.Append(created); err != nil {
		t.Fatalf("append created for %s: %v", id, err)
	}
	last := eventlog.Entry{Scope: scope, CardID: id, Event: card.Event{Seq: 1, Type: term, At: baseTime.Add(time.Hour)}}
	if err := log.Append(last); err != nil {
		t.Fatalf("append terminal for %s: %v", id, err)
	}
}

// TestSimulateCountsWouldAutoExecute: Simulate counts the past cards that would
// have run unattended.
func TestSimulateCountsWouldAutoExecute(t *testing.T) {
	scope := mustScope(t, "org-parent", "branch-east")
	log := eventlog.NewMemLog()
	// Three small payments and one large one, all completed.
	historyEntry(t, log, scope, "REQ-1", "money.out", 300_000, card.EvtSettled)
	historyEntry(t, log, scope, "REQ-2", "money.out", 400_000, card.EvtSettled)
	historyEntry(t, log, scope, "REQ-3", "money.out", 900_000, card.EvtSettled)
	historyEntry(t, log, scope, "REQ-4", "money.out", 6_000_000, card.EvtSettled)

	corpus, err := log.ReplayTenant(scope)
	if err != nil {
		t.Fatalf("ReplayTenant: %v", err)
	}

	proposed := newCanon(t, smallPayment(), largePayment())
	rep := Simulate(proposed, LevelAuto, corpus)
	if rep.WouldAutoExecute != 3 {
		t.Fatalf("WouldAutoExecute = %d, want 3 (the three small payments)", rep.WouldAutoExecute)
	}
	if rep.WouldBeWrong != 0 {
		t.Fatalf("clean history should have WouldBeWrong 0, got %d", rep.WouldBeWrong)
	}
}

// TestSimulateCatchesBadPolicy: a line that is too loose shows up as cards that a
// person rejected or that ended in a mismatch.
func TestSimulateCatchesBadPolicy(t *testing.T) {
	scope := mustScope(t, "org-parent", "branch-east")
	log := eventlog.NewMemLog()
	// A person rejected the 900,000 payment, and the 600,000 one was a mismatch.
	historyEntry(t, log, scope, "REQ-1", "money.out", 300_000, card.EvtSettled)
	historyEntry(t, log, scope, "REQ-2", "money.out", 900_000, card.EvtRejected)
	historyEntry(t, log, scope, "REQ-3", "money.out", 600_000, card.EvtMismatch)

	corpus, err := log.ReplayTenant(scope)
	if err != nil {
		t.Fatalf("ReplayTenant: %v", err)
	}

	bad := Line{
		ID:       "payment-loose",
		Sentence: "Payments under 1,000,000: silent assent.",
		Domain:   "money.out",
		Rule:     Rule{AmountLt: 1_000_000, Mode: SilentAssent, VetoWindow: time.Hour},
	}
	proposed := newCanon(t, bad)
	rep := Simulate(proposed, LevelAuto, corpus)
	if rep.WouldAutoExecute != 3 {
		t.Fatalf("WouldAutoExecute = %d, want 3 (all three under 1M)", rep.WouldAutoExecute)
	}
	if rep.WouldBeWrong != 2 {
		t.Fatalf("WouldBeWrong = %d, want 2 (the rejected + the mismatch)", rep.WouldBeWrong)
	}
	if len(rep.Samples) == 0 {
		t.Fatalf("a caught bad policy should list its wrong samples")
	}
}

// TestSimulateObserveNeverAutoExecutes: the level limits a simulation too.
func TestSimulateObserveNeverAutoExecutes(t *testing.T) {
	scope := mustScope(t, "org-parent", "branch-east")
	log := eventlog.NewMemLog()
	historyEntry(t, log, scope, "REQ-1", "money.out", 900_000, card.EvtRejected)
	corpus, _ := log.ReplayTenant(scope)

	proposed := newCanon(t, smallPayment())
	rep := Simulate(proposed, LevelObserve, corpus)
	if rep.WouldAutoExecute != 0 || rep.WouldBeWrong != 0 {
		t.Fatalf("LevelObserve Simulate must auto-execute nothing, got %+v", rep)
	}
}

// TestCanonConcurrentDecideAndAdd is for the race detector: many readers and
// writers share one canon.
func TestCanonConcurrentDecideAndAdd(t *testing.T) {
	c := newCanon(t, smallPayment(), largePayment())

	const (
		writers       = 8
		readers       = 16
		addsPerWorker = 50
		decidesPer    = 200
	)
	var wg sync.WaitGroup

	// Every writer uses its own ids, so the canon keeps growing.
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < addsPerWorker; i++ {
				k := smallPayment()
				k.ID = fmt.Sprintf("dynamic-%d-%d", w, i)
				if err := c.Add(k); err != nil {
					t.Errorf("concurrent Add: %v", err)
					return
				}
				c.DisableSilentAssent(fmt.Sprintf("message-%d.*", w))
			}
		}(w)
	}

	for r := 0; r < readers; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < decidesPer; i++ {
				_ = c.Decide("money.out", 500_000, LevelAuto)
				_, _ = c.Resolve("money.out", 6_000_000)
				_ = c.Version()
			}
		}()
	}

	wg.Wait()

	// No Add was lost.
	if got, ok := c.Resolve("money.out", 500_000); !ok || got.ID != "payment-small" {
		t.Fatalf("Resolve = %q ok=%v, want payment-small", got.ID, ok)
	}
	if want := 2 + writers*addsPerWorker; c.Version() != want {
		t.Fatalf("Version = %d, want %d", c.Version(), want)
	}
}

// TestSimulateReportSamplesAreDefensiveCopy: each run builds its own samples.
func TestSimulateReportSamplesAreDefensiveCopy(t *testing.T) {
	scope := mustScope(t, "org-parent", "branch-east")
	log := eventlog.NewMemLog()
	historyEntry(t, log, scope, "REQ-1", "money.out", 900_000, card.EvtRejected)
	corpus, _ := log.ReplayTenant(scope)

	bad := Line{ID: "x", Sentence: "s", Domain: "money.out", Rule: Rule{AmountLt: 1_000_000, Mode: SilentAssent, VetoWindow: 24 * time.Hour}}
	proposed := newCanon(t, bad)
	rep := Simulate(proposed, LevelAuto, corpus)
	if len(rep.Samples) == 0 {
		t.Fatalf("expected a sample")
	}
	rep.Samples[0] = "TAMPERED"
	again := Simulate(proposed, LevelAuto, corpus)
	if again.Samples[0] == "TAMPERED" {
		t.Fatalf("Simulate Samples must be freshly built each run (no shared backing)")
	}
}

// TestValidate: usable lines pass, and each broken rule is refused.
func TestValidate(t *testing.T) {
	for _, ok := range []Line{
		smallPayment(),
		largePayment(),
		{ID: "u", Domain: "money.out", Rule: Rule{Mode: Propose}},
		{ID: "band", Domain: "money.out", Rule: Rule{AmountGt: 1_000_000, AmountLt: 5_000_000, Mode: Propose}},
	} {
		if err := Validate(ok); err != nil {
			t.Fatalf("valid line %q rejected: %v", ok.ID, err)
		}
	}
	cases := map[string]Line{
		"no id":                 {ID: "", Domain: "money.out"},
		"blank id":              {ID: "  ", Domain: "money.out", Rule: Rule{Mode: Propose}},
		"no domain":             {ID: "x", Domain: "", Rule: Rule{Mode: Propose}},
		"bad mode":              {ID: "x", Domain: "money.out", Rule: Rule{Mode: "roughly"}},
		"negative amount":       {ID: "x", Domain: "money.out", Rule: Rule{AmountLt: -1, Mode: Propose}},
		"negative lower limit":  {ID: "x", Domain: "money.out", Rule: Rule{AmountGt: -1, Mode: Propose}},
		"empty band lt<=gt":     {ID: "x", Domain: "money.out", Rule: Rule{AmountGt: 5_000_000, AmountLt: 1_000_000, Mode: Propose}},
		"empty band lt==gt":     {ID: "x", Domain: "money.out", Rule: Rule{AmountGt: 1_000_000, AmountLt: 1_000_000, Mode: Propose}},
		"no whole amount fits":  {ID: "x", Domain: "money.out", Rule: Rule{AmountGt: 5, AmountLt: 6, Mode: Propose}},
		"silent_assent no veto": {ID: "x", Domain: "money.out", Rule: Rule{Mode: SilentAssent}},
		"deliberate quorum<2":   {ID: "x", Domain: "money.out", Rule: Rule{Mode: Deliberate, Quorum: 1, Roles: []string{"director"}}},
		"deliberate no roles":   {ID: "x", Domain: "money.out", Rule: Rule{Mode: Deliberate, Quorum: 2}},
	}
	for name, k := range cases {
		if err := Validate(k); !errors.Is(err, ErrInvalidLine) {
			t.Fatalf("%s: want ErrInvalidLine, got %v", name, err)
		}
	}
}

// TestListReturnsOrderedDefensiveCopies: List keeps the order and returns copies.
func TestListReturnsOrderedDefensiveCopies(t *testing.T) {
	c := newCanon(t, smallPayment(), largePayment())
	got := c.List()
	if len(got) != 2 || got[0].ID != "payment-small" || got[1].ID != "payment-large" {
		t.Fatalf("List order wrong: %+v", got)
	}
	got[0].Sentence = "MUT"
	got[1].Rule.Roles[0] = "MUT"
	fresh := c.List()
	if fresh[0].Sentence == "MUT" || fresh[1].Rule.Roles[0] == "MUT" {
		t.Fatal("List must deep-copy; canon mutated through the result")
	}
	// an empty canon lists as a non-nil empty slice
	empty := NewCanon(mustScope(t, "org-x", "")).List()
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty canon should List as [], got %#v", empty)
	}
}

func TestAllModesIsClosedAndAllowsAuto(t *testing.T) {
	modes := AllModes()
	if len(modes) != 4 {
		t.Fatalf("want 4 modes, got %d", len(modes))
	}
	auto := false
	for _, m := range modes {
		if m == Auto {
			auto = true
		}
	}
	if !auto {
		t.Fatal("Auto must be offered")
	}
}

// TestAddRejectsUnknownModeNoVersionBump: a refused Add changes nothing.
func TestAddRejectsUnknownModeNoVersionBump(t *testing.T) {
	c := NewCanon(mustScope(t, "org-x", ""))
	if err := c.Add(Line{ID: "x", Domain: "money.out", Rule: Rule{Mode: "roughly"}}); !errors.Is(err, ErrInvalidLine) {
		t.Fatalf("Add of an unknown mode should reject, got %v", err)
	}
	if c.Version() != 0 {
		t.Fatalf("a rejected Add must not bump Version, got %d", c.Version())
	}
}

// TestRestoreRoundTrip: a restored canon decides as the original did. The version
// counts replacements, so it is stored and not derived, and disabled domains must
// survive.
func TestRestoreRoundTrip(t *testing.T) {
	scope := mustScope(t, "org-restore", "")
	orig := NewCanon(scope)
	// Two lines; then override the first — 3 Adds, so Version=3 but only 2 lines.
	if err := orig.Add(Line{ID: "money-small", Domain: "money.out", Rule: Rule{AmountLt: 100000, Mode: SilentAssent, VetoWindow: 30 * time.Minute}}); err != nil {
		t.Fatal(err)
	}
	if err := orig.Add(Line{ID: "message", Domain: "message.out", Rule: Rule{Mode: Propose}}); err != nil {
		t.Fatal(err)
	}
	if err := orig.Add(Line{ID: "money-small", Domain: "money.out", Rule: Rule{AmountLt: 200000, Mode: SilentAssent, VetoWindow: 15 * time.Minute}}); err != nil {
		t.Fatal(err)
	}
	orig.DisableSilentAssent("money.*")

	// What a host would store.
	lines, version, disabled := orig.List(), orig.Version(), orig.SilentAssentDisabled()
	if version != 3 {
		t.Fatalf("precondition: version should be 3 (three Adds), got %d", version)
	}
	if len(lines) != 2 {
		t.Fatalf("precondition: two deduped lines, got %d", len(lines))
	}

	restored, err := Restore(scope, lines, version, disabled)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.Version() != 3 {
		t.Fatalf("restored version = %d, want 3 (must be restored, not derived from line count)", restored.Version())
	}
	if got := restored.List(); len(got) != 2 || got[0].ID != "money-small" || got[0].Rule.AmountLt != 200000 {
		t.Fatalf("restored lines mismatch: %+v", got)
	}
	if got := restored.SilentAssentDisabled(); len(got) != 1 || got[0] != "money.*" {
		t.Fatalf("restored silentAssentDisabled = %v, want [money.*]", got)
	}
	for _, c := range []*Canon{orig, restored} {
		d := c.Decide("money.out", 50000, LevelAuto)
		if d.Mode != Propose || d.AutoExecute {
			t.Fatalf("disabled money line must fall back to propose/no-auto-exec, got %+v", d)
		}
	}
}

// TestRestoreEmptyIsZeroCanon: nothing stored gives an empty canon.
func TestRestoreEmptyIsZeroCanon(t *testing.T) {
	scope := mustScope(t, "org-empty", "")
	c, err := Restore(scope, nil, 0, nil)
	if err != nil {
		t.Fatalf("Restore(empty): %v", err)
	}
	if c.Version() != 0 || len(c.List()) != 0 || len(c.SilentAssentDisabled()) != 0 {
		t.Fatalf("empty restore should be a zero canon, got v%d lines=%d disabled=%d", c.Version(), len(c.List()), len(c.SilentAssentDisabled()))
	}
	// A fresh Add on a restored canon continues the version from the restored value.
	base, _ := Restore(scope, []Line{{ID: "a", Domain: "money.out", Rule: Rule{Mode: Propose}}}, 7, nil)
	if err := base.Add(Line{ID: "b", Domain: "message.out", Rule: Rule{Mode: Propose}}); err != nil {
		t.Fatal(err)
	}
	if base.Version() != 8 {
		t.Fatalf("Add after Restore(v7) should bump to v8, got %d", base.Version())
	}
}

// TestRestoreRejectsInvalidLine: a damaged line stops the restore.
func TestRestoreRejectsInvalidLine(t *testing.T) {
	scope := mustScope(t, "org-bad", "")
	_, err := Restore(scope, []Line{{ID: "", Domain: "money.out"}}, 1, nil)
	if !errors.Is(err, ErrInvalidLine) {
		t.Fatalf("Restore of a line with no id must be ErrInvalidLine, got %v", err)
	}
}

// TestSilentAssentDisabledIsDefensiveCopy: changing the result must not change the
// canon.
func TestSilentAssentDisabledIsDefensiveCopy(t *testing.T) {
	c := NewCanon(mustScope(t, "org-def", ""))
	c.DisableSilentAssent("money.*")
	got := c.SilentAssentDisabled()
	got[0] = "mutated"
	if fresh := c.SilentAssentDisabled(); fresh[0] != "money.*" {
		t.Fatalf("SilentAssentDisabled must deep-copy; canon was mutated through the result: %v", fresh)
	}
}
