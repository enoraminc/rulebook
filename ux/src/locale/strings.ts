import type { Severity, Verb } from "../wire.js";
import type { Mode } from "../types.js";

/** Every word the components show. Pass en, id, or your own. */
export interface CardStrings {
  verbs: Record<Verb, string>;
  severity: Record<Severity, string>;
  mode: Record<Mode, string>;
  /** Hint in the empty question box. */
  holdPlaceholder: string;
  /** Hint in the empty reason box. */
  rejectPlaceholder: string;
  /** Hint in the empty answer box. */
  answerPlaceholder: string;
  send: string;
  cancel: string;
  /** Shown instead of the buttons on an expired card. */
  expired: string;
  /** Shown after an approval. */
  stampBlessed: string;
  /** Shown after a rejection. */
  stampRejected: string;
  feedLoading: string;
  feedError: string;
  /** Shown when there are no cards. */
  feedEmpty: string;
}
