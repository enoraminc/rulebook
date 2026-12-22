"use client";

import type { ActionCard, Verb } from "./wire.js";
import type { CardExtras } from "./types.js";
import type { CardStrings } from "./locale/strings.js";
import { Card } from "./Card.js";

export interface CardFeedProps {
  status: "loading" | "error" | "ready";
  /** Shown as it is. Without it, strings.feedError is shown. */
  error?: string;
  cards: ActionCard[];
  /** Display details for one card. */
  extrasFor?: (card: ActionCard) => CardExtras | undefined;
  strings: CardStrings;
  onAct: (card: ActionCard, verb: Verb, note?: string) => Promise<boolean>;
  onSettled?: (card: ActionCard, verb: Verb) => void;
  now?: () => Date;
  settleDelayMs?: number;
}

export function CardFeed({
  status,
  error,
  cards,
  extrasFor,
  strings,
  onAct,
  onSettled,
  now,
  settleDelayMs,
}: CardFeedProps) {
  if (status === "loading") {
    return (
      <p className="rb-feed-loading" role="status">
        {strings.feedLoading}
      </p>
    );
  }
  if (status === "error") {
    return (
      <p className="rb-feed-error" role="alert">
        {error || strings.feedError}
      </p>
    );
  }
  if (cards.length === 0) {
    return <p className="rb-feed-empty">{strings.feedEmpty}</p>;
  }
  return (
    <div className="rb-feed">
      {cards.map((c) => (
        <Card
          key={c.id}
          card={c}
          extras={extrasFor?.(c)}
          strings={strings}
          onAct={(verb, note) => onAct(c, verb, note)}
          onSettled={onSettled ? (verb) => onSettled(c, verb) : undefined}
          now={now}
          settleDelayMs={settleDelayMs}
        />
      ))}
    </div>
  );
}
