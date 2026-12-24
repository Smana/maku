import { expect, it, vi } from "vitest";
import { emptyState, loadingSkeleton, renderFetchError } from "../src/states";

it("names what is loading", () => {
  const s = loadingSkeleton("Loading policies", 2);
  expect([s.getAttribute("role"), s.getAttribute("aria-label"), s.children.length]).toEqual(["status", "Loading policies", 2]);
});

it("offers a real Retry button beside a failed read's message", () => {
  const retry = vi.fn();
  const e = renderFetchError("<b>no</b>", retry);
  expect(e.querySelector('[role="alert"]')?.textContent).toBe("<b>no</b>");
  e.querySelector<HTMLButtonElement>('button[data-act="retry"]')!.click();
  expect(retry).toHaveBeenCalledOnce();
});

it("says what is missing and how to get one", () => {
  const a = document.createElement("a");
  a.textContent = "All projects";
  const e = emptyState({ title: "No such project", body: "It does not exist, or you cannot read it.", action: a });
  expect([...e.children].map((c) => c.textContent)).toEqual(["No such project", "It does not exist, or you cannot read it.", "All projects"]);
  expect(emptyState({ title: "t", body: "b" }).children).toHaveLength(2);
});
