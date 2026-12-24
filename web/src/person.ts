// SPDX-License-Identifier: Apache-2.0

// The one name of a person or a system on every page: "you", else "@login", else a short id. The kind
// a principal starts with ("human:") is never shown.

const SYSTEMS: Record<string, string> = {
  "system:factory": "the factory", "system:scheduler": "the scheduler", "system:room-broker": "the broker",
};

export function personName(p: { principal?: string; login?: string }, you?: string): string {
  const id = p.principal ?? "";
  if (id && id === you) return "you";
  const login = p.login?.trim().replace(/^@/, "") || (id.startsWith("github:") ? id.slice("github:".length) : "");
  if (login) return `@${login}`;
  if (Object.hasOwn(SYSTEMS, id)) return SYSTEMS[id];
  const tail = id.slice(id.indexOf(":") + 1);
  if (!tail) return "someone";
  return id.startsWith("human:") && tail.length > 8 ? `${tail.slice(0, 4)}…` : tail;
}

// personOf names a value the broker sends as a principal ("github:lea") or as a bare login ("lea").
export const personOf = (raw: string, you?: string): string => personName(raw.includes(":") ? { principal: raw } : { login: raw }, you);

// personEl is personName as an element: the whole id on hover, and data-principal, by which namePeople
// renames it once a login is known.
export function personEl(principal: string, o: { login?: string; you?: string; cls?: string } = {}): HTMLSpanElement {
  const s = document.createElement("span");
  s.className = o.cls ?? "principal";
  s.dataset.principal = principal;
  s.textContent = personName({ principal, login: o.login }, o.you);
  s.title = principal;
  return s;
}

// personNodes is personEl, and beside a cut id the whole one for assistive technology: never in a
// tooltip only.
export function personNodes(principal: string, o: { login?: string; you?: string; cls?: string } = {}): HTMLElement[] {
  const s = personEl(principal, o);
  if (!s.textContent!.includes("…")) return [s];
  const whole = document.createElement("span");
  whole.className = "sr-only who-id";
  whole.textContent = principal;
  return [s, whole];
}

// namePeople renames every person drawn under root: a login can arrive after the row that needs it.
export function namePeople(root: ParentNode, login: (principal: string) => string | undefined, you?: string): void {
  for (const s of root.querySelectorAll<HTMLElement>("[data-principal]")) {
    const name = personName({ principal: s.dataset.principal, login: login(s.dataset.principal!) }, you);
    if (s.textContent !== name) s.textContent = name;
  }
}
