// SPDX-License-Identifier: Apache-2.0

// A length of time in a form: the page shows and takes "1 d 6 h", the configuration keeps Go's "30h0m0s".
// Unlike duration.ts's span, which rounds what has passed, nothing here is lost on the way.

const UNITS: [RegExp, number][] = [
  [/^(d|days?)$/, 86_400_000],
  [/^(h|hours?)$/, 3_600_000],
  [/^(m|min|mins|minutes?)$/, 60_000],
  [/^(s|sec|secs|seconds?)$/, 1000],
];

// durationMs reads "1 d", "1d", "90 min", "24h" or "24h0m0s"; null when it is none of those.
export function durationMs(text: string): number | null {
  const s = text.trim().toLowerCase();
  if (!/^(\d+(\.\d+)?\s*[a-z]+\s*)+$/.test(s)) return s === "0" ? 0 : null;
  let ms = 0;
  for (const [, n, unit] of s.matchAll(/(\d+(?:\.\d+)?)\s*([a-z]+)/g)) {
    const size = UNITS.find(([re]) => re.test(unit))?.[1];
    if (size === undefined) return null;
    ms += Number(n) * size;
  }
  return Math.round(ms);
}

// durationText is a duration as a form shows it; one it cannot read, or with part of a second, stays as written.
export function durationText(raw: string): string {
  const ms = durationMs(raw);
  if (ms === null || ms % 1000 !== 0) return raw.trim();
  return parts(ms, [["d", 86_400], ["h", 3600], ["min", 60], ["s", 1]], " ", " ") || "0 s";
}

// goDuration is text as Go's time.ParseDuration takes it, which has no day; null when text is not a duration.
export function goDuration(text: string): string | null {
  const ms = durationMs(text);
  return ms === null ? null : parts(ms, [["h", 3600], ["m", 60], ["s", 1]], "", "") || "0s";
}

function parts(ms: number, units: [string, number][], gap: string, between: string): string {
  let left = Math.round(ms / 1000);
  const out: string[] = [];
  for (const [name, size] of units) {
    const n = Math.floor(left / size);
    left -= n * size;
    if (n > 0) out.push(`${n}${gap}${name}`);
  }
  return out.join(between);
}
