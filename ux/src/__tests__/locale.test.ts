import { describe, expect, it } from "vitest";
import { en } from "../locale/en.js";
import { id } from "../locale/id.js";
import type { CardStrings } from "../locale/strings.js";

const packs: [string, CardStrings][] = [
  ["en", en],
  ["id", id],
];

describe("locale packs", () => {
  it.each(packs)("%s covers every verb, severity, and mode", (_name, p) => {
    // The CardStrings type makes omissions a compile error; this guards empties.
    for (const v of ["bless", "hold", "reject", "answer"] as const) {
      expect(p.verbs[v]).toBeTruthy();
    }
    for (const s of ["info", "warning", "critical"] as const) {
      expect(p.severity[s]).toBeTruthy();
    }
    for (const m of ["auto", "propose", "silent_assent", "deliberate"] as const) {
      expect(p.mode[m]).toBeTruthy();
    }
    expect(p.feedEmpty).toBeTruthy();
    expect(p.expired).toBeTruthy();
  });

  it("en and id say the verbs in their own language", () => {
    expect(Object.values(en.verbs)).toEqual(["Approve", "Hold", "Reject", "Answer"]);
    expect(Object.values(id.verbs)).toEqual(["Setujui", "Tunda", "Tolak", "Jawab"]);
  });
});
