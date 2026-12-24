// SPDX-License-Identifier: Apache-2.0

// limiter runs what it is given, at most max at a time, in the order it came.
export function limiter(max: number): <T>(run: () => Promise<T>) => Promise<T> {
  let busy = 0;
  const waiting: (() => void)[] = [];
  return async (run) => {
    if (busy >= max) await new Promise<void>((go) => waiting.push(go));
    else busy++;
    try { return await run(); }
    finally {
      const next = waiting.shift();
      if (next) next(); // the place goes to it
      else busy--;
    }
  };
}
