/** The approval modes, with the same values as policy.Mode in Go. */
export type Mode = "auto" | "propose" | "silent_assent" | "deliberate";

/** Details that a host may add for display. They are not part of the card's JSON. */
export interface CardExtras {
  /** Who prepared the card, for example the name of an agent. */
  persona?: { initials: string; name: string; kind?: string };
  /** The amount, already formatted. */
  amountLabel?: string;
  mode?: Mode;
  /** The question of a held card, for the person or agent who answers it. */
  question?: string;
  /** Sentences of the policy lines that apply. */
  cited?: string[];
  /** The card's lifecycle state, shown under the card. */
  state?: string;
}
