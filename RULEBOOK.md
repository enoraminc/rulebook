# The rules this library keeps

Each rule below is enforced by the code and covered by a test. The last section
lists what the library does not do, which matters just as much.

The code says "bless" for a person's approval of a card.

## What the code enforces

**1. If no rule matches, a person decides.** `Decide` answers `Propose` for an
unknown domain, an amount that no line covers, and any negative amount.

**2. Running unattended needs two permissions.** The policy line must allow it,
and so must the level of trust the host passes in. Otherwise `Decide` sets
`AutoExecute` to false, and `Decision.Approve` refuses to approve the card. No
other call gives a new approval without naming a person. `Replay` restores
approvals already in the stored history, so protect that history.

| Line's mode | Observe | Propose | SilentAssent | Auto |
|---|---|---|---|---|
| `Propose` | one approval | one approval | one approval | one approval |
| `SilentAssent` | one approval | one approval | runs unless stopped | runs unless stopped |
| `Auto` | one approval | one approval | one approval | runs |
| `Deliberate` | group | group | group | group |

The columns are the levels. The code does not check three things, and the host
must:

- The decision belongs to this card. A `Decision` does not name its action, so ask
  `Decide` with the card's own domain and amount.
- A group really agreed. `Bless` takes one name, also for a `Deliberate` line.
- At `LevelObserve` nothing runs. The agent is only being watched, but the code
  does not stop an action that a person approved.

**3. There is a stop switch.** After `DisableSilentAssent("money.*")`, `Decide`
never answers `AutoExecute` for those domains, at any level. It covers `Auto`
lines as well as `SilentAssent` lines. A malformed pattern is an error.

The switch changes later answers from `Decide` only. An older `Decision` still
approves, and a card already approved still runs, unless the host asks `Decide`
again first. A stop does not raise the policy version either, so the version alone
does not explain a decision.

**4. A policy line must be complete.** A line with no mode is refused. So is a
`SilentAssent` line with no time to object, a `Deliberate` line with fewer than
two people, a line whose limits leave no amount, and a line whose domain is not
one plain name. Domains use only `a-z`, `0-9`, `_`, and `-`, with dots between the
parts. Stops follow the same spelling, so a capital letter or a space cannot make
a stop miss a line.

**5. A person has four choices.** They are approve, hold with a question, reject
with a reason, and answer. Each is recorded with a name and a time, and the
question, the reason, and the answer are kept. An approval takes no note, because
nothing would follow a condition written there.

**6. A held card needs a person.** Once someone has held a card, neither silence
nor an `Auto` line can approve it, even after the question is answered.

**7. An approval without a person says why.** `Decision.Approve` takes the policy
line and the veto window from the decision, not from the caller. For `Auto` it
approves at once and records the line. For `SilentAssent` it refuses until the
window has passed since the card was created, and records the window and the line.
The actor is `auto` or `silent-assent`.

No person can act under those names or as `system`, also with other capitals,
spaces around the name, or invisible characters. Letters that only look alike are
not caught. A `Decision` is a plain value, so code that fills one in by hand can
still approve: use only answers from `Decide`.

**8. An approval does not run at once, and it does not last for ever.** Execution
cannot begin until 60 seconds after the approval. Once a card has expired it
cannot be approved, begun, or retried.

**9. A repeat does no harm to the record.** A second tap changes nothing. A card
keeps one idempotency key for its whole life, and retries reuse it.

**10. Time is given, and does not go back.** The library never reads the clock. It
refuses a missing time, and a time before the card's last event. Equal times are
fine.

**11. History only grows, and it is checked when loaded.** `Replay` takes every
stored event through the same checks as the first time, and compares its time,
actor, and note with what the card would have written. A history that skips the
approval, for example, is refused. The expiry is part of the created event, so a
rebuilt card keeps it.

**12. Promises are flagged before they break.** `Sweep` reports a commitment that
is close to its deadline, not only one that has passed it.

## What the host application must do

The library runs nothing itself. [The example](examples/refunds/main.go) shows
most of these duties in code.

### Before an action

- **Know who is asking.** `Act` trusts the actor name it is given. Sign people in
  and check their role first. An answer may come from an agent.
- **Fix what is approved.** The library does not know the currency or the payee,
  and a card does not hold the amount. Fix all three when you make the card, show
  exactly those, and carry out only those. If one changes, make a new card. Store
  them with the `CitedLines` and `Version` from `Decide`. A stop does not raise the
  version, so keep the time and pattern of every stop too.
- **Use one unit for each domain.** Amounts are bare whole numbers. Give each
  currency its own domain, and count in its smallest unit.
- **Keep running totals.** A limit is for one action. Ten refunds of 40 all pass a
  limit of 50, so keep a total for each day or payee and ask a person above it.
- **Count a group decision.** For `Deliberate`, `Decision` holds the quorum and
  the roles. Collect the approvals yourself and call `Bless` once there are enough.
- **Show the card in time.** The veto window counts from the card's creation time,
  so create the card when people can see it. If it is held, show them the question.

### When it runs

- **Decide again before anything runs unattended.** Call `Decide` just before
  `Decision.Approve`. If no person approved the card, call it again before
  `BeginExecute` and before every `Retry`. Go on only if `AutoExecute` is still
  true. Otherwise the stop switch comes too late.
- **Store first, act second.** Call `BeginExecute` or `Retry`, store the new
  event, and act only if the store accepted it. Two workers can both begin the
  same card in memory, and only the store can refuse the second. It must refuse a
  second event with the same card and `Seq`.
- **After a crash, look before you retry.** A card found in `executing` may or may
  not have been paid. Ask the payment system, using the idempotency key, and then
  report `MarkExecuted` or `Fail`.
- **Pass on the idempotency key.** It prevents a double payment only if the
  system that pays honours it.
- **Stop a mistaken approval.** During the 60 seconds, do not call
  `BeginExecute`. The card has no undo step.

### Storage and servers

- **Store the history safely.** Keep each card's id, kind, and events, with every
  field. Keep times at full precision, or round them before you pass them to a
  card. `NewMemLog` is in memory only. `Replay` detects an
  impossible history, not a false one that could have happened.
- **Expect clocks to differ.** With several servers, one may be slightly behind
  the time of the last event, and the card then answers `ErrTimeBackwards`. Take
  the time from one source, such as the database. Or, if the difference is small,
  use the time of the last event instead. Treat a large difference as a fault.
- **Lock a card.** A `Card` is not safe for concurrent use. `Canon` and
  `NewMemLog` are.
- **Repeat a stop for each branch.** `InheritFrom` copies the parent once. A
  later stop in the parent does not reach the copies.
- **Check the skipped count.** `Simulate` can judge only cards whose created entry
  has a `MarkFacts` note. It counts the others in `Skipped`.
