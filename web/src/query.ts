// SPDX-License-Identifier: Apache-2.0

// A page's filters live in its address: a reload, Back and a shared link all keep them.

export function readQuery(key: string): string {
  return new URLSearchParams(location.search).get(key)?.trim() ?? "";
}

// syncQuery writes values in place, no new history entry; an empty one goes, and a key it does not
// name stays. It touches nothing when the address already says so.
export function syncQuery(values: Record<string, string | undefined>): void {
  const u = new URL(location.href);
  for (const [k, v] of Object.entries(values)) {
    if (v) u.searchParams.set(k, v);
    else u.searchParams.delete(k);
  }
  if (u.href === location.href) return;
  try { history.replaceState(history.state, "", u); } catch { /* an origin that forbids it */ }
}
