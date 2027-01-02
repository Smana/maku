// SPDX-License-Identifier: Apache-2.0

// The one Copy button. It says Copied only after the clipboard took the text, for 2 s, and one polite
// live region at the end of the page says the same. A clipboard that is absent (an insecure origin) or
// refuses is said too: the text is on the page to select.

const COPIED_MS = 2000;

// The region is there before the first press: one that arrives with its words is often not read.
function region(): HTMLElement | null {
  if (typeof document === "undefined" || !document.body) return null;
  let live = document.getElementById("copy-live");
  if (!live) {
    live = document.createElement("span");
    live.id = "copy-live";
    live.className = "sr-only";
    live.setAttribute("role", "status");
    document.body.append(live);
  }
  return live;
}
const announce = (text: string) => {
  const live = region();
  if (live) live.textContent = text;
};

// copyText puts text on the clipboard and resolves whether it went.
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch { return false; }
}

// copyButton copies text, read at the press. onResult is told whether it went.
export function copyButton(label: string, text: string | (() => string), onResult?: (copied: boolean) => void): HTMLButtonElement {
  const b = document.createElement("button");
  b.type = "button";
  b.className = "copy";
  b.dataset.act = "copy";
  b.textContent = label;
  region();
  let back: ReturnType<typeof setTimeout> | undefined;
  b.onclick = async () => {
    let wasConnected = b.isConnected;
    const copied = await copyText(typeof text === "string" ? text : text());
    if (typeof document === "undefined" || (wasConnected && !b.isConnected)) return;
    wasConnected = wasConnected || b.isConnected;
    const words = copied ? "Copied" : "Copy failed: select the text";
    b.textContent = words;
    announce(words);
    clearTimeout(back);
    back = setTimeout(() => {
      if (typeof document === "undefined" || (wasConnected && !b.isConnected)) return;
      b.textContent = label;
      announce("");
    }, COPIED_MS);
    onResult?.(copied);
  };
  return b;
}
