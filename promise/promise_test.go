package promise

import (
	"errors"
	"testing"
	"time"
)

// baseTime is a fixed time, so that every run is the same.
var baseTime = time.Date(2026, 7, 2, 8, 0, 0, 0, time.UTC)

// mk builds a promise with a deadline at baseTime+deadline and, when fulfilled
// is non-nil, a FulfilledAt at baseTime+*fulfilled.
func mk(id string, deadline time.Duration, fulfilled *time.Duration) Promise {
	p := Promise{ID: id, CaseRef: "case-" + id, Owner: "owner-1", MadeAt: baseTime, Deadline: baseTime.Add(deadline)}
	if fulfilled != nil {
		p.FulfilledAt = baseTime.Add(*fulfilled)
	}
	return p
}

func dur(d time.Duration) *time.Duration { return &d }

func TestStatus(t *testing.T) {
	cases := []struct {
		name      string
		deadline  time.Duration
		fulfilled *time.Duration
		now       time.Duration
		want      Status
	}{
		{"fulfilled before deadline is kept", 4 * time.Hour, dur(1 * time.Hour), 4 * time.Hour, Kept},
		{"fulfilled exactly at deadline is kept", 4 * time.Hour, dur(4 * time.Hour), 4 * time.Hour, Kept},
		{"fulfilled after deadline is late", 4 * time.Hour, dur(6 * time.Hour), 6 * time.Hour, Late},
		{"unfulfilled past deadline is breached", 4 * time.Hour, nil, 5 * time.Hour, Breached},
		{"unfulfilled before deadline is open", 4 * time.Hour, nil, 1 * time.Hour, Open},
		{"unfulfilled exactly at deadline is open", 4 * time.Hour, nil, 4 * time.Hour, Open},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := mk("p1", c.deadline, c.fulfilled)
			if got := p.Status(baseTime.Add(c.now)); got != c.want {
				t.Fatalf("Status = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFulfillReturnsCopy(t *testing.T) {
	p := mk("p1", 4*time.Hour, nil)
	at := baseTime.Add(2 * time.Hour)
	got, err := p.Fulfill(at)
	if err != nil {
		t.Fatalf("Fulfill: unexpected error: %v", err)
	}
	if !got.FulfilledAt.Equal(at) {
		t.Fatalf("FulfilledAt = %v, want %v", got.FulfilledAt, at)
	}
	if !p.FulfilledAt.IsZero() {
		t.Fatalf("original promise mutated: FulfilledAt = %v, want zero", p.FulfilledAt)
	}
	if got.Status(at) != Kept {
		t.Fatalf("fulfilled copy Status = %q, want kept", got.Status(at))
	}
}

func TestFulfillAlreadyFulfilledErrors(t *testing.T) {
	p := mk("p1", 4*time.Hour, dur(1*time.Hour))
	if _, err := p.Fulfill(baseTime.Add(2 * time.Hour)); !errors.Is(err, ErrAlreadyFulfilled) {
		t.Fatalf("Fulfill on fulfilled promise: err = %v, want ErrAlreadyFulfilled", err)
	}
}

// TestSweepEscalatesBeforeBreak: an open promise is reported before its deadline,
// once the deadline is close enough.
func TestSweepEscalatesBeforeBreak(t *testing.T) {
	escalateWithin := 1 * time.Hour
	// deadline at +4h for all three open promises.
	early := mk("early", 4*time.Hour, nil)   // now +2h: 2h out, before the window
	soon := mk("soon", 4*time.Hour, nil)     // now +3h30m: 30m out, inside the window
	broken := mk("broken", 4*time.Hour, nil) // now +5h: past deadline → breached
	kept := mk("kept", 4*time.Hour, dur(1*time.Hour))
	// far's deadline is +6h, so at now +3h30m it is 2h30m out — outside the window.
	far := mk("far", 6*time.Hour, nil)
	// past's deadline is +2h, so at now +3h30m it is already breached.
	past := mk("past", 2*time.Hour, nil)

	cases := []struct {
		name         string
		now          time.Duration
		ps           []Promise
		wantDueSoon  []string
		wantBreached []string
	}{
		{"before window is not due soon", 2 * time.Hour, []Promise{early}, nil, nil},
		{"inside window is due soon", 3*time.Hour + 30*time.Minute, []Promise{soon}, []string{"soon"}, nil},
		{"exactly at window edge is due soon", 3 * time.Hour, []Promise{soon}, []string{"soon"}, nil},
		{"past deadline is breached not due soon", 5 * time.Hour, []Promise{broken}, nil, []string{"broken"}},
		{"fulfilled promise is neither", 3*time.Hour + 30*time.Minute, []Promise{kept}, nil, nil},
		{
			"mixed set partitions correctly",
			3*time.Hour + 30*time.Minute,
			[]Promise{far, soon, kept, past},
			[]string{"soon"},
			[]string{"past"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dueSoon, breached := Sweep(baseTime.Add(c.now), escalateWithin, c.ps)
			if got := ids(dueSoon); !eq(got, c.wantDueSoon) {
				t.Fatalf("dueSoon = %v, want %v", got, c.wantDueSoon)
			}
			if got := ids(breached); !eq(got, c.wantBreached) {
				t.Fatalf("breached = %v, want %v", got, c.wantBreached)
			}
		})
	}
}

func TestSweepReturnsDefensiveCopies(t *testing.T) {
	soon := mk("soon", 4*time.Hour, nil)
	ps := []Promise{soon}
	dueSoon, _ := Sweep(baseTime.Add(3*time.Hour+30*time.Minute), 1*time.Hour, ps)
	if len(dueSoon) != 1 {
		t.Fatalf("dueSoon len = %d, want 1", len(dueSoon))
	}
	dueSoon[0].ID = "mutated"
	if ps[0].ID != "soon" {
		t.Fatalf("Sweep leaked internal reference: input ID = %q, want soon", ps[0].ID)
	}
}

func TestKeepRateOrZero(t *testing.T) {
	cases := []struct {
		name string
		ps   []Promise
		now  time.Duration
		want float64
	}{
		{"empty is zero", nil, 5 * time.Hour, 0},
		{"all open is zero", []Promise{mk("a", 4*time.Hour, nil)}, 1 * time.Hour, 0},
		{
			"kept over kept plus late plus breached, ignoring open",
			[]Promise{
				mk("kept1", 4*time.Hour, dur(1*time.Hour)), // kept
				mk("kept2", 4*time.Hour, dur(2*time.Hour)), // kept
				mk("late1", 4*time.Hour, dur(6*time.Hour)), // late
				mk("brk1", 4*time.Hour, nil),               // breached (past deadline at now)
				mk("open1", 8*time.Hour, nil),              // open, ignored
			},
			6 * time.Hour,
			2.0 / 4.0,
		},
		{"all kept is one", []Promise{mk("k", 4*time.Hour, dur(1*time.Hour))}, 6 * time.Hour, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := KeepRateOrZero(baseTime.Add(c.now), c.ps); got != c.want {
				t.Fatalf("KeepRateOrZero = %v, want %v", got, c.want)
			}
		})
	}
}

func ids(ps []Promise) []string {
	if len(ps) == 0 {
		return nil
	}
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.ID
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// fixedTZ is seven hours ahead of UTC.
var fixedTZ = time.FixedZone("UTC+7", 7*3600)

func TestKeepRate(t *testing.T) {
	twoAgo := -2 * time.Hour
	sixAfter := 6 * time.Hour
	cases := []struct {
		name     string
		ps       []Promise
		now      time.Duration
		wantRate float64
		wantOK   bool
	}{
		{"no promises is no data", nil, 4 * time.Hour, 0, false},
		{"only open promises is no data", []Promise{mk("a", 4*time.Hour, nil)}, 1 * time.Hour, 0, false},
		{"all kept is 1.0", []Promise{mk("a", 4*time.Hour, dur(2*time.Hour)), mk("b", 4*time.Hour, dur(3*time.Hour))}, 5 * time.Hour, 1.0, true},
		{"two kept one breached is 2/3", []Promise{mk("a", 4*time.Hour, dur(twoAgo+4*time.Hour)), mk("b", 4*time.Hour, dur(1*time.Hour)), mk("c", 4*time.Hour, nil)}, sixAfter, 2.0 / 3.0, true},
		{"one breached only is 0 but has data", []Promise{mk("a", 4*time.Hour, nil)}, 6 * time.Hour, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rate, ok := KeepRate(baseTime.Add(c.now), c.ps)
			if ok != c.wantOK {
				t.Fatalf("ok = %v, want %v", ok, c.wantOK)
			}
			if ok && rate != c.wantRate {
				t.Fatalf("rate = %v, want %v", rate, c.wantRate)
			}
		})
	}
}

// TestKeepRateOrZeroDelegates: it gives the same rate as KeepRate, and 0 for no
// data.
func TestKeepRateOrZeroDelegates(t *testing.T) {
	ps := []Promise{mk("a", 4*time.Hour, dur(2*time.Hour)), mk("b", 4*time.Hour, nil)}
	now := baseTime.Add(6 * time.Hour) // b is breached, a is kept → 1/2
	if got := KeepRateOrZero(now, ps); got != 0.5 {
		t.Fatalf("KeepRateOrZero = %v, want 0.5", got)
	}
	if got := KeepRateOrZero(now, nil); got != 0 {
		t.Fatalf("KeepRateOrZero over no data must be 0, got %v", got)
	}
}

// dayP builds a promise from day offsets. All its times are 06:00, so at 10:00 a
// deadline on the same day has passed.
func dayP(id string, ref time.Time, madeDay, deadlineDay int, fulfilDay *int) Promise {
	at := func(off int) time.Time {
		d := ref.AddDate(0, 0, off)
		return time.Date(d.Year(), d.Month(), d.Day(), 6, 0, 0, 0, ref.Location())
	}
	p := Promise{ID: id, CaseRef: "c-" + id, Owner: "owner-1", MadeAt: at(madeDay), Deadline: at(deadlineDay)}
	if fulfilDay != nil {
		p.FulfilledAt = at(*fulfilDay)
	}
	return p
}

func iptr(i int) *int { return &i }

func TestQuietDays(t *testing.T) {
	// now is a fixed instant; the reference for day offsets is now itself.
	now := time.Date(2026, 7, 6, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		ps       []Promise
		wantDays int
		wantOK   bool
	}{
		{"no promises is no data", nil, 0, false},
		{"one open made today: today is quiet", []Promise{dayP("a", now, 0, 3, nil)}, 1, true},
		{"one kept made 5 days ago: 6 quiet days", []Promise{dayP("a", now, -5, -4, iptr(-4))}, 6, true},
		{"one breached 2 days ago: 2 quiet days since", []Promise{dayP("a", now, -3, -2, nil)}, 2, true},
		{"breach today breaks the streak to 0", []Promise{dayP("a", now, -1, 0, nil)}, 0, true},
		{"a late promise counts as a miss on its deadline day", []Promise{dayP("a", now, -4, -3, iptr(-1))}, 3, true},
		{"streak counts back to the most recent miss", []Promise{dayP("old", now, -6, -5, nil), dayP("recent", now, -4, -3, nil), dayP("kept", now, 0, 2, iptr(1))}, 3, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			days, ok := QuietDays(now, c.ps)
			if ok != c.wantOK {
				t.Fatalf("ok = %v, want %v", ok, c.wantOK)
			}
			if ok && days != c.wantDays {
				t.Fatalf("days = %d, want %d", days, c.wantDays)
			}
		})
	}
}

// TestQuietDaysUndatedPromiseIsNoData: with no miss and no MadeAt there is no day
// to count from.
func TestQuietDaysUndatedPromiseIsNoData(t *testing.T) {
	now := time.Date(2026, 7, 6, 10, 0, 0, 0, time.UTC)
	at := func(off int) time.Time {
		d := now.AddDate(0, 0, off)
		return time.Date(d.Year(), d.Month(), d.Day(), 6, 0, 0, 0, now.Location())
	}
	cases := []struct {
		name string
		p    Promise
	}{
		// Zero MadeAt, future deadline, unfulfilled → Open (not a miss), no dated activity.
		{"undated open promise", Promise{ID: "o", CaseRef: "c", Owner: "owner-1", Deadline: at(5)}},
		// Zero MadeAt, fulfilled on time → Kept (not a miss), no dated activity.
		{"undated kept promise", Promise{ID: "k", CaseRef: "c", Owner: "owner-1", Deadline: at(-2), FulfilledAt: at(-3)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			days, ok := QuietDays(now, []Promise{c.p})
			if ok {
				t.Fatalf("an undated non-miss promise has nothing to bucket: got days=%d ok=%v, want 0,false", days, ok)
			}
			if days != 0 {
				t.Fatalf("no-data days must be 0, got %d", days)
			}
		})
	}
}

// TestQuietDaysFutureDatedMissClampsToZero: a late promise with a deadline after now
// must not give a negative count.
func TestQuietDaysFutureDatedMissClampsToZero(t *testing.T) {
	now := time.Date(2026, 7, 6, 10, 0, 0, 0, time.UTC)
	at := func(off int) time.Time {
		d := now.AddDate(0, 0, off)
		return time.Date(d.Year(), d.Month(), d.Day(), 6, 0, 0, 0, now.Location())
	}
	// Deadline +2 days (future), fulfilled +3 days → Late; the miss day is after now.
	futureLate := Promise{ID: "fl", CaseRef: "c", Owner: "owner-1", MadeAt: at(-1), Deadline: at(2), FulfilledAt: at(3)}
	days, ok := QuietDays(now, []Promise{futureLate})
	if !ok || days != 0 {
		t.Fatalf("a future-dated miss must clamp the streak to 0 (not negative), got days=%d ok=%v", days, ok)
	}
}

// TestQuietDaysCleanRecordSpansEarliestActivity: with no miss, the count starts at
// the earliest promise, in whatever order they come.
func TestQuietDaysCleanRecordSpansEarliestActivity(t *testing.T) {
	now := time.Date(2026, 7, 6, 10, 0, 0, 0, time.UTC)
	// Earliest activity 5 days ago (order deliberately not sorted, to prove min-picking).
	ps := []Promise{
		dayP("recent", now, -2, -1, iptr(-1)),   // kept, made 2 days ago
		dayP("earliest", now, -5, -4, iptr(-4)), // kept, made 5 days ago
		dayP("mid", now, -3, -2, iptr(-2)),      // kept, made 3 days ago
	}
	// Clean record: streak = today - (earliest-1) = day(-5) preceded by day(-6) boundary
	// → 6 quiet days (days -5,-4,-3,-2,-1,0).
	days, ok := QuietDays(now, ps)
	if !ok || days != 6 {
		t.Fatalf("clean record must span from the earliest activity: got days=%d ok=%v, want 6,true", days, ok)
	}
}

// TestQuietDaysBucketsInNowTimezone: days follow now's time zone, not UTC.
func TestQuietDaysBucketsInNowTimezone(t *testing.T) {
	nowLocal := time.Date(2026, 7, 6, 10, 0, 0, 0, fixedTZ) // 2026-07-06 10:00 UTC+7
	// Deadline 2026-07-05 22:00 UTC == 2026-07-06 05:00 UTC+7 → same local day as now.
	breach := Promise{ID: "x", CaseRef: "c", Owner: "owner-1",
		MadeAt:   time.Date(2026, 7, 5, 0, 0, 0, 0, time.UTC),
		Deadline: time.Date(2026, 7, 5, 22, 0, 0, 0, time.UTC)}
	days, ok := QuietDays(nowLocal, []Promise{breach})
	if !ok || days != 0 {
		t.Fatalf("a breach on the same local day as now must zero the streak, got days=%d ok=%v", days, ok)
	}
}
