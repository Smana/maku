import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const src = join(__dirname, "../src");
const files = readdirSync(src).filter((f) => f.endsWith(".ts"));

// Each shared part has one file. A second copy is how one date came to read five ways.
const rules: [what: string, pattern: RegExp, home: string[]][] = [
  ["a date formatted by hand", /toLocale(Date|Time)String\(|toLocaleString\(\)|Intl\.DateTimeFormat/, ["format.ts"]],
];

describe("one form for one thing", () => {
  it.each(rules)("%s", (_, pattern, home) => {
    const found = files.filter((f) => !home.includes(f) && pattern.test(readFileSync(join(src, f), "utf8")));
    expect(found).toEqual([]);
  });
});
