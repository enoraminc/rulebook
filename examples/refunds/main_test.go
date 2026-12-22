package main

import (
	"testing"
	"time"

	"github.com/enoraminc/rulebook/card"
	"github.com/enoraminc/rulebook/eventlog"
	"github.com/enoraminc/rulebook/policy"
)

// Example keeps the program's output, which README.md also shows, from changing
// unnoticed.
func Example() {
	main()
	// Output:
	// refund-1, 2000 cents: auto because of [refund-small] in version 2, fits today's total: true
	// refund-2, 4500 cents: auto because of [refund-small] in version 2, fits today's total: false
	// refund-3, 40000 cents: propose because of [refund-large] in version 2, fits today's total: false
	// after 10 seconds: card: grace window still open (50s remaining)
	// refund-1, worker one:
	//   paying 2000 cents to customer 17, key refund-1
	// refund-1, worker two: eventlog: entry already exists: refund-1#2
	// refund-3, worker one:
	//   paying 40000 cents to customer 42, key refund-3
	// refund-3, worker two: eventlog: entry already exists: refund-3#2
	// refund-1 is settled, approved by auto
	// refund-3 is settled, approved by maria
	// automatic under 500 euros: 3 would run, 1 of them wrongly, 0 skipped
}

// TestTheStopReachesAnApprovedRefund: a refund was approved with no person asked,
// and then someone used the stop switch. It must not be paid.
func TestTheStopReachesAnApprovedRefund(t *testing.T) {
	shop, err := eventlog.NewScope("example-shop", "")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{shop: shop, limits: policy.NewCanon(shop), log: eventlog.NewMemLog(), refunds: map[string]refund{}}
	if err := a.limits.Add(policy.Line{ID: "refund-small", Domain: domain, Rule: policy.Rule{AmountLt: 50_00, Mode: policy.Auto}}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	if err := a.request(refund{id: "refund-1", payee: "customer 17", cents: 20_00}, now); err != nil {
		t.Fatal(err)
	}
	if err := a.limits.DisableSilentAssent("money.*"); err != nil {
		t.Fatal(err)
	}
	c, err := a.load("refund-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.pay(c, now.Add(card.GraceWindow)); err == nil || c.State() != card.Blessed {
		t.Fatalf("pay = %v with the card %s, want a refusal and no step taken", err, c.State())
	}
}
