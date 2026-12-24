// SPDX-License-Identifier: Apache-2.0

// The one link out of the app: a new tab, marked "↗" for the eye and "(opens in a new tab)" for assistive
// technology. A URL that is not https stays text, with the URL beside its label: many are agent-written.

export const isHttps = (url?: string): boolean => { try { return !!url && new URL(url).protocol === "https:"; } catch { return false; } };

export function outLink(label: string, url: string, cls = ""): Node {
  if (!isHttps(url)) return document.createTextNode(url ? `${label} (${url})` : label);
  const a = document.createElement("a");
  a.href = url;
  a.target = "_blank";
  a.rel = "noopener noreferrer";
  if (cls) a.className = cls;
  a.textContent = `${label} ↗`;
  a.setAttribute("aria-label", `${label} (opens in a new tab)`);
  return a;
}
