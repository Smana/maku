// SPDX-License-Identifier: Apache-2.0

// A maku command a page tells someone to run: shown as code, with a button that copies it.

import { copyButton } from "./copy";
import { sentenceNode } from "./sentence";

// commandText is text with its `code` as code, and a Copy button after each maku command in it.
export function commandText(text: string, cls: string, tag: "p" | "span" = "p"): HTMLElement {
  const node = sentenceNode(text, cls, tag);
  for (const code of node.querySelectorAll("code")) {
    const command = code.textContent ?? "";
    if (!command.startsWith("maku ")) continue;
    const copy = copyButton("Copy", command);
    copy.classList.add("copy-command");
    copy.setAttribute("aria-label", `Copy ${command}`);
    code.after(" ", copy);
  }
  return node;
}
