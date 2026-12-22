import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { describe, expect, it } from "vitest";

// wire.ts is a copy of schema/card.ts. If this fails, copy the file again.
describe("wire.ts", () => {
  it("is the same as ../schema/card.ts", () => {
    const here = dirname(fileURLToPath(import.meta.url));
    const wire = readFileSync(join(here, "..", "wire.ts"), "utf8");
    const source = readFileSync(join(here, "..", "..", "..", "schema", "card.ts"), "utf8");
    expect(wire).toBe(source);
  });
});
