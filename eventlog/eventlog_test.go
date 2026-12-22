package eventlog

import (
	"errors"
	"testing"
	"time"

	"github.com/enoraminc/rulebook/card"
)

// baseTime is a fixed time, so that every run is the same.
var baseTime = time.Date(2026, 7, 2, 8, 0, 0, 0, time.UTC)

func mustScope(t *testing.T, org, subTenant string) Scope {
	t.Helper()
	s, err := NewScope(org, subTenant)
	if err != nil {
		t.Fatalf("NewScope(%q,%q): %v", org, subTenant, err)
	}
	return s
}

// entry builds an Entry for cardID at seq under scope, at baseTime+seq seconds.
func entry(scope Scope, cardID string, seq int, typ card.EventType) Entry {
	return Entry{
		Scope:  scope,
		CardID: cardID,
		Event: card.Event{
			Seq:   seq,
			Type:  typ,
			At:    baseTime.Add(time.Duration(seq) * time.Second),
			Actor: "approver",
		},
	}
}

// mustAppend appends e and fails the test on error.
func mustAppend(t *testing.T, log Log, e Entry) {
	t.Helper()
	if err := log.Append(e); err != nil {
		t.Fatalf("Append(%s#%d): %v", e.CardID, e.Seq, err)
	}
}

func TestReplayReturnsEntriesInSeqOrder(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()
	mustAppend(t, log, entry(scope, "REQ-1", 0, card.EvtCreated))
	mustAppend(t, log, entry(scope, "REQ-1", 1, card.EvtBlessed))
	mustAppend(t, log, entry(scope, "REQ-1", 2, card.EvtExecuting))

	got, err := log.Replay(scope, "REQ-1")
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("Replay returned %d entries, want 3", len(got))
	}
	for i, e := range got {
		if e.Seq != i {
			t.Fatalf("entry %d has Seq %d, want %d — not ordered by Seq", i, e.Seq, i)
		}
	}
}

// TestAppendIsAppendOnly: an entry that exists cannot be replaced.
func TestAppendIsAppendOnly(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()
	mustAppend(t, log, entry(scope, "REQ-1", 0, card.EvtCreated))

	dup := entry(scope, "REQ-1", 0, card.EvtRejected)
	dup.Note = "TAMPERED"
	err := log.Append(dup)
	if !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("re-appending an existing (scope,cardID,Seq) = %v, want ErrAlreadyExists", err)
	}

	got, err := log.Replay(scope, "REQ-1")
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("Replay returned %d entries, want 1 — overwrite must not append", len(got))
	}
	if got[0].Type != card.EvtCreated || got[0].Note != "" {
		t.Fatalf("stored entry was mutated by the rejected overwrite: %+v", got[0])
	}
}

func TestAppendEnforcesContiguity(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")

	// The first append for a card must be Seq==0.
	log := NewMemLog()
	if err := log.Append(entry(scope, "REQ-1", 1, card.EvtBlessed)); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("first append at Seq 1 = %v, want ErrOutOfOrder", err)
	}

	// A gap (lastSeq+2) is rejected.
	log2 := NewMemLog()
	mustAppend(t, log2, entry(scope, "REQ-1", 0, card.EvtCreated))
	if err := log2.Append(entry(scope, "REQ-1", 2, card.EvtExecuting)); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("append at Seq 2 after Seq 0 (a gap) = %v, want ErrOutOfOrder", err)
	}

	// The contiguous next Seq is accepted.
	if err := log2.Append(entry(scope, "REQ-1", 1, card.EvtBlessed)); err != nil {
		t.Fatalf("contiguous append at Seq 1: %v", err)
	}
}

func TestReplayReturnsDefensiveCopy(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()
	mustAppend(t, log, entry(scope, "REQ-1", 0, card.EvtCreated))

	got, err := log.Replay(scope, "REQ-1")
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	got[0].Type = "TAMPERED"

	again, err := log.Replay(scope, "REQ-1")
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if again[0].Type != card.EvtCreated {
		t.Fatalf("Replay must return a defensive copy; the store was mutated to %q", again[0].Type)
	}
}

func TestReplayTenantReturnsDefensiveCopy(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()
	mustAppend(t, log, entry(scope, "REQ-1", 0, card.EvtCreated))

	got, err := log.ReplayTenant(scope)
	if err != nil {
		t.Fatalf("ReplayTenant: %v", err)
	}
	got[0].Type = "TAMPERED"

	again, err := log.ReplayTenant(scope)
	if err != nil {
		t.Fatalf("ReplayTenant: %v", err)
	}
	if again[0].Type != card.EvtCreated {
		t.Fatalf("ReplayTenant must return a defensive copy; the store was mutated to %q", again[0].Type)
	}
}

func TestPerTenantScope(t *testing.T) {
	a := mustScope(t, "org-a", "sub1")
	b := mustScope(t, "org-b", "sub1")
	log := NewMemLog()

	// Two tenants, each with a card of the *same* id.
	mustAppend(t, log, entry(a, "REQ-1", 0, card.EvtCreated))
	mustAppend(t, log, entry(a, "REQ-1", 1, card.EvtBlessed))
	mustAppend(t, log, entry(b, "REQ-1", 0, card.EvtCreated))

	// ReplayTenant(A) excludes B.
	whole, err := log.ReplayTenant(a)
	if err != nil {
		t.Fatalf("ReplayTenant(A): %v", err)
	}
	if len(whole) != 2 {
		t.Fatalf("ReplayTenant(A) returned %d entries, want 2 — B leaked in", len(whole))
	}

	// Replay(A,id) cannot see B's card of the same id.
	one, err := log.Replay(a, "REQ-1")
	if err != nil {
		t.Fatalf("Replay(A): %v", err)
	}
	if len(one) != 2 {
		t.Fatalf("Replay(A,REQ-1) returned %d entries, want 2 — B's same-id card leaked in", len(one))
	}

	// B keeps its own independent Seq-0 card.
	bOne, err := log.Replay(b, "REQ-1")
	if err != nil {
		t.Fatalf("Replay(B): %v", err)
	}
	if len(bOne) != 1 || bOne[0].Type != card.EvtCreated {
		t.Fatalf("Replay(B,REQ-1) = %+v, want B's single created entry", bOne)
	}
}

func TestMultipleCardsInOneTenant(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()
	mustAppend(t, log, entry(scope, "REQ-1", 0, card.EvtCreated))
	mustAppend(t, log, entry(scope, "REQ-1", 1, card.EvtBlessed))
	mustAppend(t, log, entry(scope, "REQ-2", 0, card.EvtCreated))

	whole, err := log.ReplayTenant(scope)
	if err != nil {
		t.Fatalf("ReplayTenant: %v", err)
	}
	if len(whole) != 3 {
		t.Fatalf("ReplayTenant returned %d entries, want all 3 across both cards", len(whole))
	}

	one, err := log.Replay(scope, "REQ-2")
	if err != nil {
		t.Fatalf("Replay(REQ-2): %v", err)
	}
	if len(one) != 1 {
		t.Fatalf("Replay(REQ-2) returned %d entries, want just REQ-2's one", len(one))
	}
	if one[0].CardID != "REQ-2" {
		t.Fatalf("Replay(REQ-2) returned a %q entry", one[0].CardID)
	}
}

// TestReplayTenantStableOrder: the order does not change from run to run.
func TestReplayTenantStableOrder(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()
	mustAppend(t, log, entry(scope, "REQ-2", 0, card.EvtCreated))
	mustAppend(t, log, entry(scope, "REQ-1", 0, card.EvtCreated))
	mustAppend(t, log, entry(scope, "REQ-1", 1, card.EvtBlessed))
	mustAppend(t, log, entry(scope, "REQ-2", 1, card.EvtBlessed))

	first, err := log.ReplayTenant(scope)
	if err != nil {
		t.Fatalf("ReplayTenant: %v", err)
	}
	second, err := log.ReplayTenant(scope)
	if err != nil {
		t.Fatalf("ReplayTenant: %v", err)
	}
	if len(first) != len(second) {
		t.Fatalf("ReplayTenant length not stable: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i].CardID != second[i].CardID || first[i].Seq != second[i].Seq {
			t.Fatalf("ReplayTenant order not stable at %d: (%s#%d) vs (%s#%d)",
				i, first[i].CardID, first[i].Seq, second[i].CardID, second[i].Seq)
		}
	}
	// Within a card, entries stay in Seq order.
	for i := 1; i < len(first); i++ {
		if first[i].CardID == first[i-1].CardID && first[i].Seq <= first[i-1].Seq {
			t.Fatalf("entries for %q not in Seq order: %d then %d", first[i].CardID, first[i-1].Seq, first[i].Seq)
		}
	}
}

// TestBridgeToCard stores the events of a real card and reads back the same
// history, including who, when, and from which surface.
func TestBridgeToCard(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()

	c, err := card.New("REQ-9", "purchase.payment", baseTime)
	if err != nil {
		t.Fatalf("card.New: %v", err)
	}
	// Act records the surface.
	if err := c.Act(card.VerbBless, "approver", "web", "", baseTime); err != nil {
		t.Fatalf("Act(bless): %v", err)
	}
	if err := c.BeginExecute(baseTime.Add(61 * time.Second)); err != nil {
		t.Fatalf("BeginExecute: %v", err)
	}
	if err := c.MarkExecuted(); err != nil {
		t.Fatalf("MarkExecuted: %v", err)
	}
	if err := c.Verify(); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if err := c.Settle(); err != nil {
		t.Fatalf("Settle: %v", err)
	}

	events := c.Events()
	for _, ev := range events {
		mustAppend(t, log, Entry{Scope: scope, CardID: c.ID(), Event: ev})
	}

	replayed, err := log.Replay(scope, c.ID())
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if len(replayed) != len(events) {
		t.Fatalf("Replay returned %d entries, want %d (one per card event)", len(replayed), len(events))
	}
	for i := range events {
		if replayed[i].Type != events[i].Type {
			t.Fatalf("Type sequence diverges at %d: replayed %q, card emitted %q",
				i, replayed[i].Type, events[i].Type)
		}
	}
	blessed := replayed[1]
	if blessed.Type != card.EvtBlessed {
		t.Fatalf("entry 1 = %q, want blessed", blessed.Type)
	}
	if blessed.Actor != "approver" || !blessed.At.Equal(baseTime) || blessed.Surface != "web" {
		t.Fatalf("stored audit fields = (%q, %v, %q), want (approver, %v, web)",
			blessed.Actor, blessed.At, blessed.Surface, baseTime)
	}
}

func TestReplayUnknownCardIsEmpty(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()
	got, err := log.Replay(scope, "does-not-exist")
	if err != nil {
		t.Fatalf("Replay of unknown card should not error, got %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Replay of unknown card returned %d entries, want 0", len(got))
	}
}

func TestAppendRejectsInvalidScope(t *testing.T) {
	log := NewMemLog()
	err := log.Append(entry(Scope{}, "REQ-1", 0, card.EvtCreated))
	if err == nil {
		t.Fatalf("Append with a tenant-less scope must be rejected")
	}
}

func TestAppendRejectsEmptyCardID(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()
	if err := log.Append(entry(scope, "", 0, card.EvtCreated)); err == nil {
		t.Fatalf("Append with an empty CardID must be rejected")
	}
}

// TestNewScopeRejectsEmptyOrganization: a scope needs an organization.
func TestNewScopeRejectsEmptyOrganization(t *testing.T) {
	if _, err := NewScope("", "sub1"); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("NewScope with empty OrganizationID = %v, want ErrInvalidScope", err)
	}
	if _, err := NewScope("", ""); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("NewScope with empty OrganizationID must be rejected even org-level, got %v", err)
	}
	s, err := NewScope("org1", "sub1")
	if err != nil {
		t.Fatalf("NewScope(org1,sub1): %v", err)
	}
	if !s.Valid() {
		t.Fatalf("constructed scope must be valid")
	}
	orgLevel, err := NewScope("org1", "")
	if err != nil {
		t.Fatalf("org-level NewScope(org1,\"\") should be allowed: %v", err)
	}
	if !orgLevel.Valid() {
		t.Fatalf("org-level scope must be valid")
	}
}

// TestOnlyOneWorkerMayAct: two workers load the same approved card, and both may
// begin. The log accepts the executing event of the first one only, so a host that
// stores before it acts does the work once.
func TestOnlyOneWorkerMayAct(t *testing.T) {
	scope := mustScope(t, "org1", "sub1")
	log := NewMemLog()
	c, err := card.New("REQ-1", "purchase.payment", baseTime)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Bless("approver", baseTime); err != nil {
		t.Fatal(err)
	}
	for _, e := range c.Events() {
		mustAppend(t, log, Entry{Scope: scope, CardID: c.ID(), Event: e})
	}

	var results []error
	workers := make([]*card.Card, 2)
	for i := range workers {
		if workers[i], err = card.Replay(c.ID(), c.Kind(), c.Events()); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range workers {
		if err := w.BeginExecute(baseTime.Add(card.GraceWindow)); err != nil {
			t.Fatal(err)
		}
		events := w.Events()
		results = append(results, log.Append(Entry{Scope: scope, CardID: w.ID(), Event: events[len(events)-1]}))
	}
	if results[0] != nil || !errors.Is(results[1], ErrAlreadyExists) {
		t.Fatalf("got %v, want the first stored and the second refused", results)
	}
}

// TestBlankNamesAreRefused: a space is not an organization or a card id.
func TestBlankNamesAreRefused(t *testing.T) {
	if _, err := NewScope("  ", "sub1"); !errors.Is(err, ErrInvalidScope) {
		t.Errorf("NewScope = %v, want ErrInvalidScope", err)
	}
	if err := NewMemLog().Append(entry(mustScope(t, "org1", ""), "  ", 0, card.EvtCreated)); err == nil {
		t.Error("Append accepted a blank card id")
	}
}
