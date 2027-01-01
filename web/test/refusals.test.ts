import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { reasonText } from "../src/reasons";
import { providerText } from "../src/refusals";

const go = (path: string) => readFileSync(join(__dirname, "../../internal", path), "utf8");
const all = (text: string, re: RegExp) => [...text.matchAll(re)].map((m) => m[1]);
// block is the Go list that starts at head: up to its closing brace.
const block = (text: string, head: string) => { const at = text.indexOf(head); expect(at, head).toBeGreaterThan(-1); return text.slice(at, text.indexOf("}\n", at)); };
const quoted = /"([a-z]+(?:_[a-z]+)*)"/g;

// Each list is read from the Go that sends it: a new code there with no words here fails.
const SENT: [string, () => string[]][] = [
  ["a refused API call", () => readdirSync(join(__dirname, "../../internal/humanapi")).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go"))
    .flatMap((f) => all(go(`humanapi/${f}`), /refuseJSON\(\w+, [^,]+, "(\w+)"/g))],
  ["a refused change to a workflow", () => all(go("factory/api/dryrun.go"), /(?:refuse\(w, [^,]+, |"error": )"(\w+)"/g)],
  ["a refused room act", () => all(go("humanapi/acts.go"), /reject\w+\s*=\s*"(\w+)"/g)],
  ["a refused act on a project", () => all(go("factory/api/project_acts.go"), /(?:refusal\{[^,]+|refuse\(w, [^,]+|failAct\(ctx, w, p\.ID), "(\w+)"/g)],
  ["a refused workflow", () => all(block(go("envelope/policy.go"), "var ProfileRefusalCodes"), quoted)],
  ["a stopped output", () => [...all(go("hardening/outputs.go"), /Refusal\s*=\s*"(\w+)"/g), ...all(go("hardening/shadow.go"), /WouldWait\s+ShadowVerdict = "(\w+)"/g)]],
];

describe("a code always has words", () => {
  it.each(SENT)("%s", (_, codes) => {
    const cs = codes();
    expect(cs.length).toBeGreaterThan(5);
    expect(cs.filter((c) => reasonText(c).includes("does not know"))).toEqual([]);
  });
  it("says it does not know an unknown one, prototype names included", () => {
    for (const c of ["brand_new", "constructor"]) expect(reasonText(c)).toBe(`Something this page does not know (${c})`);
  });
});

it.each([["litellm.RateLimitError", "too many requests"], ["AuthenticationError", "refused the key"], ["E1", "harness reported an error"]])(
  "says a provider's %s as a sentence", (code, words) => expect(providerText(code)).toContain(words));
