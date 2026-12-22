import type { ActionCard } from "../wire.js";

export function makeCard(overrides: Partial<ActionCard> = {}): ActionCard {
  return {
    id: "card-001",
    kind: "purchase.payment",
    severity: "warning",
    title: "Pay 1,250 to the office supplier",
    facts: ["Budget remaining: 18,200", "Supplier: Example Paper Co", "Due Friday"],
    verbs: ["bless", "hold", "reject"],
    idempotencyKey: "card-001",
    audit: { by: "purchasing-agent", at: "2026-07-16T02:00:00Z" },
    ...overrides,
  };
}
