// SPDX-License-Identifier: Apache-2.0

// Follow / Following toggle button shared by the room header and project page: talks to
// PUT/DELETE /api/subscriptions/{kind}/{id} with accessible aria-pressed and aria-busy states.

import { setSubscription, SignInRequired } from "./api";

export interface FollowButtonOptions {
  kind: "room" | "project";
  id: string;
  initial?: boolean;
  get?: typeof fetch;
  onError?: (msg: string) => void;
  onClearError?: () => void;
}

export interface FollowButton {
  button: HTMLButtonElement;
  set(following: boolean): void;
  isFollowing(): boolean;
}

export function mountFollowButton(opts: FollowButtonOptions): FollowButton {
  let following = Boolean(opts.initial);
  let busy = false;
  const button = document.createElement("button");
  button.type = "button";
  button.className = "follow-sub";
  button.dataset.act = `follow-${opts.kind}`;
  const render = () => {
    button.textContent = following ? "Following" : "Follow";
    button.setAttribute("aria-pressed", String(following));
    button.title = following ? `Following this ${opts.kind} — click to unfollow` : `Follow this ${opts.kind}`;
  };
  render();
  button.onclick = () => {
    if (busy) return;
    const want = !following;
    busy = true;
    button.disabled = true;
    button.setAttribute("aria-busy", "true");
    void setSubscription(opts.kind, opts.id, want, opts.get).then(() => {
      following = want;
      opts.onClearError?.();
      render();
    }, (e) => {
      if (!(e instanceof SignInRequired)) {
        opts.onError?.(e instanceof Error ? e.message : String(e));
      }
    }).finally(() => {
      busy = false;
      button.disabled = false;
      button.removeAttribute("aria-busy");
    });
  };
  return {
    button,
    set(next: boolean) {
      if (busy || next === following) return;
      following = next;
      render();
    },
    isFollowing: () => following,
  };
}
