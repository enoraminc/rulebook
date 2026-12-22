import type { CardStrings } from "./strings.js";

/** English. */
export const en: CardStrings = {
  verbs: { bless: "Approve", hold: "Hold", reject: "Reject", answer: "Answer" },
  severity: { info: "INFO", warning: "NEEDS ACTION", critical: "URGENT" },
  mode: {
    auto: "AUTOMATIC",
    propose: "PROPOSED",
    silent_assent: "RUNS UNLESS STOPPED",
    deliberate: "GROUP DECISION",
  },
  holdPlaceholder: "Your question…",
  rejectPlaceholder: "Reason (required)",
  answerPlaceholder: "Your answer…",
  send: "Send",
  cancel: "Cancel",
  expired: "Expired: this card can no longer be approved",
  stampBlessed: "APPROVED",
  stampRejected: "REJECTED",
  feedLoading: "Loading cards…",
  feedError: "Could not load the cards",
  feedEmpty: "Nothing needs your decision",
};
