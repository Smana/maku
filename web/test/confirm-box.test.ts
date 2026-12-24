import { afterEach, describe, expect, it, vi } from "vitest";
import { askInPlace, confirmBox } from "../src/confirm-box";

afterEach(() => { document.body.replaceChildren(); vi.useRealTimers(); });

const opts = { title: "Stop L-1?", consequence: "The next runs no longer read it.", confirmLabel: "Stop" };
const press = (root: ParentNode, act: "confirm" | "cancel") => root.querySelector<HTMLButtonElement>(`[data-act="confirm-box-${act}"]`)!;
const place = () => {
  const b = document.createElement("button");
  document.body.append(b);
  return b;
};

describe("confirmBox", () => {
  it("says what will happen and what it may cost, and is named and described by them", () => {
    const box = confirmBox({ ...opts, cost: "Costs nothing.", onConfirm: () => Promise.resolve() });
    document.body.append(box);
    expect(document.getElementById(box.getAttribute("aria-labelledby")!)?.textContent).toBe("Stop L-1?");
    expect(document.getElementById(box.getAttribute("aria-describedby")!)?.textContent).toBe("The next runs no longer read it.Costs nothing.");
    expect([...box.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Stop", "Cancel"]);
  });

  it.each([[undefined, "primary"], ["destructive", "destructive"]] as const)("tone %s is the %s button", (tone, cls) => {
    expect(press(confirmBox({ ...opts, tone, onConfirm: () => Promise.resolve() }), "confirm").className).toBe(cls);
  });

  it("stays open and says why when the act is refused, and can be tried again", async () => {
    const onConfirm = vi.fn().mockRejectedValueOnce(new Error("The plan changed.")).mockResolvedValue(undefined);
    const b = place();
    askInPlace(b, { ...opts, onConfirm });
    press(document, "confirm").click();
    press(document, "confirm").click(); // a second press while the first runs does nothing
    await vi.waitFor(() => expect(document.querySelector('[role="alert"]')?.textContent).toBe("The plan changed."));
    expect(onConfirm).toHaveBeenCalledOnce();
    press(document, "confirm").click();
    await vi.waitFor(() => expect(document.body.contains(b)).toBe(true));
    expect(document.querySelector(".confirm-box")).toBeNull();
  });

  it("does not time out", () => {
    vi.useFakeTimers();
    askInPlace(place(), { ...opts, onConfirm: () => Promise.resolve() });
    vi.advanceTimersByTime(600_000);
    expect(document.querySelector(".confirm-box")).not.toBeNull();
  });

  it.each(["Cancel", "Escape"])("%s puts the button back, focused, and does nothing", (how) => {
    const onConfirm = vi.fn();
    const b = place();
    askInPlace(b, { ...opts, onConfirm });
    const box = document.querySelector<HTMLElement>(".confirm-box")!;
    expect(document.activeElement).toBe(box); // not Confirm: a held Enter confirms nothing
    if (how === "Cancel") { press(box, "cancel").focus(); press(box, "cancel").click(); }
    else box.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(document.activeElement).toBe(b);
    expect(onConfirm).not.toHaveBeenCalled();
  });
});
