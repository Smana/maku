import { describe, expect, it } from "vitest";
import { namePeople, personEl, personName, personOf } from "../src/person";

describe("personName", () => {
  it.each([
    ["the viewer", { principal: "human:291847362183", login: "lea" }, "you"],
    ["a login the page knows", { principal: "human:999999999999", login: "lea" }, "@lea"],
    ["a login that already has its @", { principal: "human:999999999999", login: "@lea" }, "@lea"],
    ["a login alone", { login: "lea" }, "@lea"],
    ["a GitHub principal", { principal: "github:lea" }, "@lea"],
    ["a long id with no login", { principal: "human:999999999999" }, "9999…"],
    ["a short id", { principal: "human:alice" }, "alice"],
    ["a run", { principal: "agent:ikely2yk" }, "ikely2yk"],
    ["the factory", { principal: "system:factory" }, "the factory"],
    ["a system the page has no name for", { principal: "system:other" }, "other"],
    ["nobody named", {}, "someone"],
  ])("%s", (_, p, want) => {
    expect(personName(p, "human:291847362183")).toBe(want);
    expect(want).not.toContain("human:");
  });
});

it("renames a person once their login is known, and keeps the whole id on hover", () => {
  const root = document.createElement("div");
  root.append(personEl("human:999999999999"));
  expect(root.textContent).toBe("9999…");
  namePeople(root, (p) => (p === "human:999999999999" ? "lea" : undefined));
  expect([root.textContent, root.querySelector("span")!.title]).toEqual(["@lea", "human:999999999999"]);
});

it("a hostile login stays text", () => {
  const s = personEl("human:1", { login: "<img src=x onerror=alert(1)>" });
  expect(s.querySelector("img")).toBeNull();
});

it("reads a principal and a bare login alike", () =>
  expect([personOf("github:lea"), personOf("lea"), personOf("system:scheduler")]).toEqual(["@lea", "@lea", "the scheduler"]));
