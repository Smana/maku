import { afterEach, describe, expect, it } from "vitest";
import { keepPlace } from "../src/keep";

afterEach(() => document.body.replaceChildren());

const row = (id: string) => `<li data-keep="${id}"><details open><summary>${id}</summary></details><a href="/p">project</a><button data-act="stop">Stop</button></li>`;

describe("keepPlace", () => {
  it("keeps each row's fold and the focus, when rows move and arrive", () => {
    const host = document.createElement("ul");
    document.body.append(host);
    host.innerHTML = row("a") + row("b");
    const at = (id: string) => host.querySelector<HTMLElement>(`[data-keep="${id}"]`)!;
    at("b").querySelector("details")!.open = false;
    at("b").querySelector("a")!.focus();
    keepPlace(host, () => { host.innerHTML = row("new") + row("b") + row("a"); });
    expect(["new", "b", "a"].map((id) => at(id).querySelector("details")!.open)).toEqual([true, false, true]);
    expect(document.activeElement).toBe(at("b").querySelector("a")); // not the first link to the same page
  });

  it("leaves the focus alone when it was elsewhere, or when its row is gone", () => {
    const host = document.createElement("ul");
    const outside = document.createElement("button");
    document.body.append(host, outside);
    host.innerHTML = row("a");
    outside.focus();
    keepPlace(host, () => { host.innerHTML = row("a"); });
    expect(document.activeElement).toBe(outside);
    host.querySelector("a")!.focus();
    keepPlace(host, () => { host.innerHTML = row("b"); });
    expect(document.activeElement).toBe(document.body);
  });
});
