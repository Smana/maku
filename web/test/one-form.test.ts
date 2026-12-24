import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const src = join(__dirname, "../src");
const files = readdirSync(src).filter((f) => f.endsWith(".ts"));

// Each shared part has one file. A second copy is how one date came to read five ways.
const rules: [what: string, pattern: RegExp, home: string[]][] = [
  ["a date formatted by hand", /toLocale(Date|Time)?String\(|Intl\.DateTimeFormat/, ["format.ts"]],
  ["an amount formatted by hand", /Intl\.NumberFormat|1e6\)\.toFixed/, ["format.ts"]],
  ["a principal cut by hand", /shortPrincipal|idTail|replace\("human:"/, ["person.ts"]],
  ["a clipboard write", /clipboard\??\.writeText/, ["copy.ts"]],
  ["a link out of the app", /target(: | = )"_blank"/, ["links.ts", "render.ts"]],
  ["a hand-made state or mode pill", /"(state-pill|mode-badge)"/, ["badges.ts", "class-card.ts", "settings.ts"]],
  ["a hand-made skeleton", /"sk-msg"/, ["states.ts", "room.ts", "view.ts"]],
  ["a filter written into the address by hand", /searchParams\.(set|delete)|new URLSearchParams\(location\.search\)/, ["query.ts", "room.ts", "view.ts", "main.ts"]],
  ["a count that agrees by hand", /=== 1 \? ""|(const|function) plural\b/, ["format.ts"]],
];

describe("one form for one thing", () => {
  it.each(rules)("%s", (_, pattern, home) => {
    const found = files.filter((f) => !home.includes(f) && pattern.test(readFileSync(join(src, f), "utf8")));
    expect(found).toEqual([]);
  });
});
