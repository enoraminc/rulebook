// Command refunds shows an agent asking to pay three refunds. The policy lets
// small ones run by themselves, a daily total holds one of those back, and a
// person decides the rest. All times are fixed, so the output is always the same.
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/enoraminc/rulebook/card"
	"github.com/enoraminc/rulebook/eventlog"
	"github.com/enoraminc/rulebook/policy"
)

const (
	domain = "money.refund" // always euros, counted in cents
	perDay = 60_00          // the most that may leave in a day with no person asked
)

// refund is what gets approved. It is fixed when its card is made, and exactly
// this is paid.
type refund struct {
	id, payee string
	cents     int
	decision  policy.Decision // the cited line and policy version, kept as evidence
}

// app is the host application. A real one keeps all of this in a database.
type app struct {
	shop       eventlog.Scope
	limits     *policy.Canon
	log        eventlog.Log
	refunds    map[string]refund
	unattended int // cents approved today with no person asked
}

// record stores the step a card has just taken, or passes on its error.
func (a *app) record(c *card.Card, err error) error {
	if err != nil {
		return err
	}
	events := c.Events()
	e := events[len(events)-1]
	if e.Type == card.EvtCreated {
		// Simulate reads this note later.
		e.Note = policy.MarkFacts(domain, a.refunds[c.ID()].cents)
	}
	return a.log.Append(eventlog.Entry{Scope: a.shop, CardID: c.ID(), Subject: a.refunds[c.ID()].payee, Event: e})
}

// load rebuilds a card from its stored history.
func (a *app) load(id string) (*card.Card, error) {
	entries, err := a.log.Replay(a.shop, id)
	if err != nil {
		return nil, err
	}
	var events []card.Event
	for _, e := range entries {
		events = append(events, e.Event)
	}
	return card.Replay(id, domain, events)
}

// request makes a card for a refund, and approves it if the policy and the daily
// total both allow that.
func (a *app) request(r refund, now time.Time) error {
	d := a.limits.Decide(domain, r.cents, policy.LevelAuto)
	r.decision = d
	a.refunds[r.id] = r
	c, err := card.NewWithExpiry(r.id, domain, now, now.Add(24*time.Hour))
	if err := a.record(c, err); err != nil {
		return err
	}
	fits := a.unattended+r.cents <= perDay
	fmt.Printf("%s, %d cents: %s because of %v in version %d, fits today's total: %t\n",
		r.id, r.cents, d.Mode, d.CitedLines, d.Version, fits)
	if d.Mode != policy.Auto || !fits {
		return nil // a person decides
	}
	if err := a.record(c, d.Approve(c, now)); err != nil {
		return err
	}
	a.unattended += r.cents
	return nil
}

// pay pays an approved refund.
func (a *app) pay(c *card.Card, now time.Time) error {
	r := a.refunds[c.ID()]

	// If no person approved it, the policy must still allow it. Someone may have
	// used the stop switch since. A real application that calls Retry checks this
	// again before each retry.
	if events := c.Events(); events[len(events)-1].Actor == card.ActorAuto &&
		!a.limits.Decide(domain, r.cents, policy.LevelAuto).AutoExecute {
		return fmt.Errorf("%s: the policy no longer allows this unattended", r.id)
	}

	// Store first, pay second. If another worker was faster, storing fails.
	if err := a.record(c, c.BeginExecute(now)); err != nil {
		return err
	}
	fmt.Printf("  paying %d cents to %s, key %s\n", r.cents, r.payee, c.IdempotencyKey())

	if err := a.record(c, c.MarkExecuted()); err != nil {
		return err
	}
	// A real application reads the payment back here and compares it with r.
	if err := a.record(c, c.Verify()); err != nil {
		return err
	}
	return a.record(c, c.Settle())
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	shop, err := eventlog.NewScope("example-shop", "")
	if err != nil {
		return err
	}
	a := &app{shop: shop, limits: policy.NewCanon(shop), log: eventlog.NewMemLog(), refunds: map[string]refund{}}
	for _, line := range []policy.Line{
		{ID: "refund-small", Domain: domain, Sentence: "Refunds under 50 euros are automatic.",
			Rule: policy.Rule{AmountLt: 50_00, Mode: policy.Auto}},
		{ID: "refund-large", Domain: domain, Sentence: "Refunds of 50 euros or more need one approval.",
			Rule: policy.Rule{AmountGt: 49_99, Mode: policy.Propose}},
	} {
		if err := a.limits.Add(line); err != nil {
			return err
		}
	}

	now := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	for _, r := range []refund{
		{id: "refund-1", payee: "customer 17", cents: 20_00},
		{id: "refund-2", payee: "customer 17", cents: 45_00},
		{id: "refund-3", payee: "customer 42", cents: 400_00},
	} {
		if err := a.request(r, now); err != nil {
			return err
		}
	}

	// A person decides the two that wait.
	second, err := a.load("refund-2")
	if err != nil {
		return err
	}
	if err := a.record(second, second.Act(card.VerbReject, "maria", "web", "already refunded", now)); err != nil {
		return err
	}
	third, err := a.load("refund-3")
	if err != nil {
		return err
	}
	if err := a.record(third, third.Act(card.VerbBless, "maria", "web", "", now)); err != nil {
		return err
	}
	fmt.Println("after 10 seconds:", a.pay(third, now.Add(10*time.Second)))

	// Two workers pick up the approved refunds at the same moment.
	later := now.Add(card.GraceWindow)
	for _, id := range []string{"refund-1", "refund-3"} {
		one, err := a.load(id)
		if err != nil {
			return err
		}
		two, err := a.load(id)
		if err != nil {
			return err
		}
		fmt.Printf("%s, worker one:\n", id)
		if err := a.pay(one, later); err != nil {
			return err
		}
		fmt.Printf("%s, worker two: %v\n", id, a.pay(two, later))
	}

	// The history shows who approved.
	for _, id := range []string{"refund-1", "refund-3"} {
		c, err := a.load(id)
		if err != nil {
			return err
		}
		fmt.Printf("%s is %s, approved by %s\n", id, c.State(), c.Events()[1].Actor)
	}

	// Would a higher limit have been safe? Ask the past.
	higher := policy.NewCanon(shop)
	if err := higher.Add(policy.Line{ID: "refund-any", Domain: domain, Rule: policy.Rule{AmountLt: 500_00, Mode: policy.Auto}}); err != nil {
		return err
	}
	past, err := a.log.ReplayTenant(shop)
	if err != nil {
		return err
	}
	report := policy.Simulate(higher, policy.LevelAuto, past)
	fmt.Printf("automatic under 500 euros: %d would run, %d of them wrongly, %d skipped\n",
		report.WouldAutoExecute, report.WouldBeWrong, report.Skipped)
	return nil
}
