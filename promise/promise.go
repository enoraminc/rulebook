// Package promise tracks commitments that have a deadline, such as "we will
// reply within four hours", so that someone is told before one is broken.
//
// A Promise is a plain value. The package never reads the clock: every question
// is asked for a given time, so the same input gives the same answer.
//
//	fulfilled at or before the deadline     → Kept
//	fulfilled after the deadline            → Late
//	not fulfilled, and the deadline passed  → Breached
//	not fulfilled, and still in time        → Open
package promise

import (
	"errors"
	"math"
	"time"
)

// ErrAlreadyFulfilled is returned by Fulfill for a promise that was already
// fulfilled. Check for it with errors.Is.
var ErrAlreadyFulfilled = errors.New("promise: already fulfilled")

// ErrTimeRequired is returned by Fulfill for the zero time, which would leave
// the promise open. Check for it with errors.Is.
var ErrTimeRequired = errors.New("promise: time required")

// Status is where a promise stands at a given time.
type Status string

const (
	Open     Status = "open"
	Kept     Status = "kept"
	Late     Status = "late"
	Breached Status = "breached"
)

// Promise is a commitment with a deadline.
type Promise struct {
	ID          string
	CaseRef     string // what the promise is about, for example a request id
	Owner       string // who must keep it
	MadeAt      time.Time
	Deadline    time.Time
	FulfilledAt time.Time // zero = not fulfilled
}

// Status returns where the promise stands at now.
func (p Promise) Status(now time.Time) Status {
	if !p.FulfilledAt.IsZero() {
		if p.FulfilledAt.After(p.Deadline) {
			return Late
		}
		return Kept
	}
	if now.After(p.Deadline) {
		return Breached
	}
	return Open
}

// Fulfill returns a copy of the promise marked as fulfilled at the given time.
func (p Promise) Fulfill(at time.Time) (Promise, error) {
	if !p.FulfilledAt.IsZero() {
		return Promise{}, ErrAlreadyFulfilled
	}
	if at.IsZero() {
		return Promise{}, ErrTimeRequired
	}
	p.FulfilledAt = at
	return p, nil
}

// Sweep finds the promises that need attention at now: dueSoon holds open ones
// whose deadline is no more than escalateWithin away, and breached holds those
// whose deadline has passed. Fulfilled promises are in neither.
func Sweep(now time.Time, escalateWithin time.Duration, ps []Promise) (dueSoon, breached []Promise) {
	for _, p := range ps {
		switch p.Status(now) {
		case Breached:
			breached = append(breached, p)
		case Open:
			if !now.Before(p.Deadline.Add(-escalateWithin)) {
				dueSoon = append(dueSoon, p)
			}
		}
	}
	return dueSoon, breached
}

// KeepRate returns the share of finished promises that were kept: kept divided
// by kept, late, and breached together. Open promises do not count. ok is false
// when none has finished, so that "no data" is not shown as 0%.
func KeepRate(now time.Time, ps []Promise) (rate float64, ok bool) {
	var kept, closed int
	for _, p := range ps {
		switch p.Status(now) {
		case Kept:
			kept++
			closed++
		case Late, Breached:
			closed++
		}
	}
	if closed == 0 {
		return 0, false
	}
	return float64(kept) / float64(closed), true
}

// KeepRateOrZero is KeepRate with "no data" returned as 0.
func KeepRateOrZero(now time.Time, ps []Promise) float64 {
	rate, _ := KeepRate(now, ps)
	return rate
}

// QuietDays counts the days in a row, up to and including now's day, on which
// no deadline was missed. A miss counts on the day of the deadline, even if the
// promise was fulfilled later. With no miss at all, the count starts on the day
// of the earliest MadeAt. Days follow now's time zone.
//
// ok is false when there is nothing to count from: no promises, or no miss and
// no MadeAt.
func QuietDays(now time.Time, ps []Promise) (days int, ok bool) {
	loc := now.Location()
	var lastMiss, earliest time.Time
	for _, p := range ps {
		if !p.MadeAt.IsZero() {
			if d := startOfDay(p.MadeAt.In(loc)); earliest.IsZero() || d.Before(earliest) {
				earliest = d
			}
		}
		if s := p.Status(now); s == Late || s == Breached {
			if d := startOfDay(p.Deadline.In(loc)); lastMiss.IsZero() || d.After(lastMiss) {
				lastMiss = d
			}
		}
	}

	// The count is of the days after this one.
	var dayBefore time.Time
	switch {
	case !lastMiss.IsZero():
		dayBefore = lastMiss
	case !earliest.IsZero():
		dayBefore = earliest.AddDate(0, 0, -1)
	default:
		return 0, false
	}
	// A late promise can have a deadline after now, which would count below zero.
	return max(0, daysBetween(dayBefore, startOfDay(now))), true
}

// startOfDay returns midnight of t's day, in t's time zone.
func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// daysBetween returns the number of days from a to b, both at midnight. It
// rounds to the nearest day, because a day is 23 or 25 hours long when the
// clocks change.
func daysBetween(a, b time.Time) int {
	return int(math.Round(b.Sub(a).Hours() / 24))
}
