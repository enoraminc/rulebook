# rulebook

A small Go library for software agents that must ask before they act. A person
approves what the agent wants to do, inside written limits, and every step is
recorded.

Say an agent answers support mail and wants to pay a refund. You may be happy for
it to pay small ones alone, want one person to approve larger ones, and want to
see later who approved what. This library holds that logic. It does not talk to
the agent, the payment system, or a database: your application does.

It uses only the Go standard library, does no input or output, and never reads
the clock. Your code passes the time in, so every decision can be tested and
replayed.

## Try it

You need Go 1.26.12 or later.

```bash
go run ./examples/refunds
```

The policy in [the example](examples/refunds/main.go) lets refunds under 50 euros
run by themselves and asks for one approval from 50 up. Amounts are whole
numbers, counted here in cents:

```go
limits.Add(policy.Line{
	ID:       "refund-large",
	Domain:   "money.refund",
	Sentence: "Refunds of 50 euros or more need one approval.",
	Rule:     policy.Rule{AmountGt: 49_99, Mode: policy.Propose},
})

d := limits.Decide("money.refund", 400_00, policy.LevelAuto)
// d.Mode is "propose", d.AutoExecute is false, d.CitedLines is ["refund-large"]
```

The example also does what the library leaves to you: it keeps a daily total,
stores each step before it pays, and stops a second worker from paying again.

It prints:

```text
refund-1, 2000 cents: auto because of [refund-small] in version 2, fits today's total: true
refund-2, 4500 cents: auto because of [refund-small] in version 2, fits today's total: false
refund-3, 40000 cents: propose because of [refund-large] in version 2, fits today's total: false
after 10 seconds: card: grace window still open (50s remaining)
refund-1, worker one:
  paying 2000 cents to customer 17, key refund-1
refund-1, worker two: eventlog: entry already exists: refund-1#2
refund-3, worker one:
  paying 40000 cents to customer 42, key refund-3
refund-3, worker two: eventlog: entry already exists: refund-3#2
refund-1 is settled, approved by auto
refund-3 is settled, approved by maria
automatic under 500 euros: 3 would run, 1 of them wrongly, 0 skipped
```

## What is in it

| Package | What it does |
|---|---|
| `card` | One action waiting for a decision: approve, hold, reject, or answer. It keeps the history, a 60-second wait before anything runs, and an optional expiry. |
| `policy` | The written limits. It decides whether an action needs one person, several people, a chance to object, or nobody. It can also test new limits against past cards. |
| `eventlog` | The audit trail across many cards, kept apart for each organization. Storage is in memory; a database needs your own implementation of the `Log` interface. |
| `promise` | Commitments with deadlines, flagged before they are missed. |
| `schema` | The JSON form of a card, as JSON Schema and as TypeScript types. |
| `ux/` | React components that show a card, in English and Indonesian. They are separate from the Go module. See [ux/README.md](ux/README.md). |

[RULEBOOK.md](RULEBOOK.md) lists the rules the code keeps, and what it leaves to
your application. Read the second part before you rely on this library: signing
people in, counting group approvals, fixing the amount and the payee, and storing
each step before you pay are all yours to do.

## Status

This is an early version, and its API may change. It has no tagged release yet.

## Tests

```bash
go vet ./...
go test -race ./...   # needs a C compiler
cd ux && npm ci && npm run typecheck && npm test && npm run build && npm run test:node
```

Two of the Go tests read the source code itself. One fails if any file imports
something outside the standard library, and the other fails if code that is not a
test reads the clock.

## Licence

Copyright 2026 Enoram Inc., under the [Apache License 2.0](LICENSE).
