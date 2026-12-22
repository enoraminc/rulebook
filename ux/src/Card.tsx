"use client";

import { useEffect, useReducer, useRef, useState } from "react";
import type { ActionCard, Verb } from "./wire.js";
import type { CardExtras } from "./types.js";
import type { CardStrings } from "./locale/strings.js";

export interface CardProps {
  card: ActionCard;
  extras?: CardExtras;
  strings: CardStrings;
  /**
   * Send the person's decision to the host. Return true once it is recorded, or
   * false to leave the card, and any text typed, as it was.
   */
  onAct: (verb: Verb, note?: string) => Promise<boolean>;
  /** Called after a recorded decision, once any stamp has been shown. */
  onSettled?: (verb: Verb) => void;
  /** The clock used to judge the expiry. */
  now?: () => Date;
  /** How long to show the stamp before calling onSettled. */
  settleDelayMs?: number;
}

/** Verbs that need some text. */
const NEEDS_NOTE: readonly Verb[] = ["hold", "reject", "answer"];

export function Card({
  card,
  extras,
  strings,
  onAct,
  onSettled,
  now = () => new Date(),
  settleDelayMs = 600,
}: CardProps) {
  const [busy, setBusy] = useState(false);
  const [composer, setComposer] = useState<Verb | null>(null);
  const [note, setNote] = useState("");
  const [stamp, setStamp] = useState<Verb | null>(null);

  // Move the focus to the text box when a button opens it.
  const noteBox = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (composer) noteBox.current?.focus();
  }, [composer]);

  // Once a decision is sent or cancelled, give the focus back to the button that
  // started it, or to the message that replaced the buttons. A refused note keeps
  // its text box open, so the focus goes there. Do not take it from something else
  // on the page that the person has moved to.
  const root = useRef<HTMLElement>(null);
  const message = useRef<HTMLParagraphElement>(null);
  const opener = useRef<HTMLButtonElement>(null);
  const giveFocusBack = useRef(false);
  const noteRefused = useRef(false);
  useEffect(() => {
    if (!giveFocusBack.current || busy) return;
    giveFocusBack.current = false;
    const active = document.activeElement;
    if (active && active !== document.body && !root.current?.contains(active)) return;
    const target = noteRefused.current && noteBox.current ? noteBox.current : opener.current;
    (target?.isConnected ? target : message.current)?.focus();
  });

  // State is only as new as the last drawing, so two submits in the same moment
  // would both see "not busy". A ref changes at once.
  const inFlight = useRef(false);

  const settleTimer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(settleTimer.current), []);

  // An expiry that cannot be read counts as expired: the comparison with NaN is
  // false.
  const isExpired = () =>
    card.expiresAt !== undefined && !(now().getTime() < Date.parse(card.expiresAt));
  const expired = isExpired();
  const [, redraw] = useReducer((n: number) => n + 1, 0);

  async function act(verb: Verb, text?: string) {
    if (inFlight.current) return;
    // The card may have expired since it was drawn, so check again.
    if (isExpired()) {
      giveFocusBack.current = true;
      redraw();
      return;
    }
    if (NEEDS_NOTE.includes(verb) && !text?.trim()) return;
    inFlight.current = true;
    setBusy(true);
    let ok = false;
    try {
      ok = await onAct(verb, text?.trim() || undefined);
    } catch {
      ok = false;
    } finally {
      inFlight.current = false;
      noteRefused.current = !ok && text !== undefined;
      giveFocusBack.current = true;
      setBusy(false);
    }
    if (!ok) return;
    setComposer(null);
    setNote("");
    if (verb === "bless" || verb === "reject") {
      setStamp(verb);
      settleTimer.current = window.setTimeout(() => onSettled?.(verb), settleDelayMs);
    } else {
      onSettled?.(verb);
    }
  }

  function tap(verb: Verb, button: HTMLButtonElement) {
    opener.current = button;
    if (NEEDS_NOTE.includes(verb)) {
      setComposer((open) => (open === verb ? null : verb));
      setNote("");
      return;
    }
    void act(verb);
  }

  const placeholder =
    composer === "hold"
      ? strings.holdPlaceholder
      : composer === "answer"
        ? strings.answerPlaceholder
        : strings.rejectPlaceholder;
  const facts = (card.facts ?? []).slice(0, 3);

  return (
    <article ref={root} className={`rb-card rb-sev-${card.severity}`} data-card-id={card.id}>
      <header className="rb-head">
        {extras?.persona && (
          <span className="rb-persona">
            <span className="rb-avatar" aria-hidden>
              {extras.persona.initials}
            </span>
            <span>
              <span className="rb-persona-name">{extras.persona.name}</span>
              {extras.persona.kind && (
                <span className="rb-persona-kind"> · {extras.persona.kind}</span>
              )}
            </span>
          </span>
        )}
        <span className="rb-badges">
          <span className={`rb-sev rb-sev-badge-${card.severity}`}>
            {strings.severity[card.severity]}
          </span>
          {extras?.mode && (
            <span className={`rb-mode rb-mode-${extras.mode}`}>
              {strings.mode[extras.mode]}
            </span>
          )}
        </span>
      </header>

      <p className="rb-title">
        {card.title}
        {extras?.amountLabel && (
          <span className="rb-amount"> {extras.amountLabel}</span>
        )}
      </p>

      {facts.length > 0 && (
        <ul className="rb-facts">
          {facts.map((f, i) => (
            <li key={i} className="rb-fact">
              {f}
            </li>
          ))}
        </ul>
      )}

      {extras?.question && <p className="rb-question">{extras.question}</p>}

      {extras?.cited && extras.cited.length > 0 && (
        <p className="rb-cited">{extras.cited.join(" · ")}</p>
      )}

      {stamp ? (
        <p ref={message} tabIndex={-1} className={`rb-stamp rb-stamp-${stamp}`} role="status">
          {stamp === "bless" ? strings.stampBlessed : strings.stampRejected}
        </p>
      ) : expired ? (
        <p ref={message} tabIndex={-1} className="rb-expired" role="status">
          {strings.expired}
        </p>
      ) : (
        <div className="rb-verbs">
          {card.verbs.map((v) => (
            <button
              key={v}
              type="button"
              className={`rb-verb rb-verb-${v}`}
              disabled={busy}
              aria-expanded={NEEDS_NOTE.includes(v) ? composer === v : undefined}
              onClick={(e) => tap(v, e.currentTarget)}
            >
              {strings.verbs[v]}
            </button>
          ))}
        </div>
      )}

      {composer && !stamp && !expired && (
        <form
          className="rb-composer"
          onSubmit={(e) => {
            e.preventDefault();
            void act(composer, note);
          }}
        >
          <textarea
            ref={noteBox}
            className="rb-note"
            rows={2}
            aria-label={placeholder}
            placeholder={placeholder}
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
          <button
            type="submit"
            className="rb-send"
            disabled={busy || !note.trim()}
          >
            {strings.send}
          </button>
          <button
            type="button"
            className="rb-cancel"
            disabled={busy}
            onClick={() => {
              noteRefused.current = false;
              giveFocusBack.current = true;
              setComposer(null);
              setNote("");
            }}
          >
            {strings.cancel}
          </button>
        </form>
      )}

      <footer className="rb-foot">
        {card.id}
        {extras?.state ? ` · ${extras.state}` : ""}
      </footer>
    </article>
  );
}
