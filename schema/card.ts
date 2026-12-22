// TypeScript types for the JSON form of a card. They are written by hand to match
// card.schema.json and the Go type card.ActionCard. A Go test
// (card/actioncard_test.go) fails if a field, verb, or severity is missing here.

/** What a person can do to a card. The list is fixed. */
export type Verb = "bless" | "hold" | "reject" | "answer";

/** How urgent a card is, mildest first. */
export type Severity = "info" | "warning" | "critical";

/** Who issued the card, when, and for which surface. */
export interface Audit {
  by: string;
  /** RFC 3339. */
  at: string;
  /** Absent means every surface. */
  surface?: string;
}

/** A card as shown to a person. */
export interface ActionCard {
  id: string;
  /** The type of action, as named by the host application. */
  kind: string;
  severity: Severity;
  /** One line. */
  title: string;
  /** At most three. */
  facts?: string[];
  /** At least one, with no duplicates. */
  verbs: Verb[];
  /** The key to send with the real write. It never changes. */
  idempotencyKey: string;
  /** RFC 3339. Absent means the card never expires. */
  expiresAt?: string;
  audit: Audit;
  /** The card in one sentence, for a voice interface. */
  spokenTwin?: string;
}
