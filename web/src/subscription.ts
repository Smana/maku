// SPDX-License-Identifier: Apache-2.0

// The Notify me / Notifying you toggle, a follow in the API and the CLI, shared by the room header and project page: talks to
// PUT/DELETE /api/subscriptions/{kind}/{id} with accessible aria-pressed and aria-busy states.
// Unfollowing a room whose follow is inherited from a project sends PUT {"mode":"mute"} instead
// of DELETE so the single room actually unfollows.

import { setSubscription, SignInRequired } from "./api";

export interface FollowButtonOptions {
  kind: "room" | "project";
  id: string;
  initial?: boolean;
  inherited?: boolean;
  get?: typeof fetch;
  onError?: (msg: string) => void;
  onClearError?: () => void;
}

export interface FollowSetOptions {
  inherited?: boolean;
  // Ignore this update when a user toggle occurred after the caller captured ifEpoch.
  ifEpoch?: number;
}

export interface FollowButton {
  button: HTMLButtonElement;
  epoch(): number;
  set(following: boolean, opts?: FollowSetOptions): void;
  isFollowing(): boolean;
}

export function mountFollowButton(opts: FollowButtonOptions): FollowButton {
  let following = Boolean(opts.initial);
  let inherited = following && Boolean(opts.inherited);
  let busy = false;
  let version = 0;
  const button = document.createElement("button");
  button.type = "button";
  button.className = "follow-sub";
  button.dataset.act = `follow-${opts.kind}`;
  const render = () => {
    button.textContent = following ? "Notifying you" : "Notify me";
    button.setAttribute("aria-pressed", String(following));
    button.title = following ? `You get this ${opts.kind}'s notifications. Press to stop them.` : `Get this ${opts.kind}'s notifications`;
  };
  render();
  button.onclick = () => {
    if (busy) return;
    const want = !following;
    const mode: "follow" | "mute" | null = want ? "follow" : (opts.kind === "room" && inherited ? "mute" : null);
    version++;
    busy = true;
    button.disabled = true;
    button.setAttribute("aria-busy", "true");
    void setSubscription(opts.kind, opts.id, mode, opts.get).then(() => {
      following = want;
      if (!want || mode === "follow") inherited = false;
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
    epoch: () => version,
    set(next: boolean, setOpts?: FollowSetOptions) {
      if (busy) return;
      if (setOpts?.ifEpoch !== undefined && setOpts.ifEpoch !== version) return;
      const nextInherited = next && (setOpts?.inherited !== undefined ? setOpts.inherited : inherited);
      if (next === following && nextInherited === inherited) return;
      following = next;
      inherited = nextInherited;
      render();
    },
    isFollowing: () => following,
  };
}
