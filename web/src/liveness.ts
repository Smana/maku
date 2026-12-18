// SPDX-License-Identifier: Apache-2.0

// Motion is evidence of life (DESIGN.md, Motion): the room page's working animation (the status
// dot's sonar ring, the Now sentence's sheen, the transcript's live tail, the rail's live node)
// runs only while the socket is live, an agent runs, and the log moved within QUIET_AFTER_MS. A
// run that has gone quiet stands still and says for how long. Pure: the caller passes the clock.

// QUIET_AFTER_MS is how long a running agent may go without a room event before the page stops
// moving and says "quiet for N min".
export const QUIET_AFTER_MS = 2 * 60_000;

export interface Pulse {
  on: boolean; // animate
  quietMs?: number; // set when a live, running room has had no event for QUIET_AFTER_MS or more
}

export interface PulseIn {
  live: boolean; // the socket is live
  running: boolean; // an agent is present
  lastEventAt?: number; // the newest room event's time, epoch ms
  now: number;
}

export function pulse(i: PulseIn): Pulse {
  if (!i.live || !i.running || i.lastEventAt === undefined) return { on: false };
  const age = Math.max(0, i.now - i.lastEventAt);
  return age < QUIET_AFTER_MS ? { on: true } : { on: false, quietMs: age };
}
